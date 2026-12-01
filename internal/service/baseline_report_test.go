package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/testutil"
	"github.com/howashoji/looptrack/internal/usage"
)

// 基準値の集計（baseline_report.go）。数え方は合成の行で確かめ、DB からの読み出しは MySQL と SQLite で
// 同じ行を入れて結果を突き合わせる。

var baselineLoc = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		loc = time.FixedZone("JST", 9*60*60)
	}
	return loc
}()

// jst は日本時間の 2026-11-<day> <hh>:<mm> を UTC で返す。
func jst(day, hh, mm int) time.Time {
	return time.Date(2026, 11, day, hh, mm, 0, 0, baselineLoc).UTC()
}

func segJSON(t *testing.T, rows ...map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func seg(start *time.Time, kind string, idle *float64, work float64) map[string]any {
	m := map[string]any{"kind": kind, "work_m": work, "idle_m": nil, "start": nil, "responses": 1, "sub_responses": 0, "main": 10, "sub": 0}
	if start != nil {
		m["start"] = start.UTC().Format("2006-01-02T15:04:05.000000Z")
	}
	if idle != nil {
		m["idle_m"] = *idle
	}
	return m
}

func tp(t time.Time) *time.Time { return &t }
func fp(v float64) *float64     { return &v }

func ev(issue int64, kind, via, actor string, at time.Time, detail string) store.BaselineReportEvent {
	e := store.BaselineReportEvent{IssueID: issue, Kind: kind, Via: via, At: at, Actor: actor}
	if detail != "" {
		e.Detail = json.RawMessage(detail)
	}
	return e
}

// TestBaselineReportCounts は 5 つの値と 2 つの指標の数え方を合成の行で確かめる。
// 再開した会話（c1）は同じ区間を 2 つのスナップショットに持つ。重なった区間を 2 回数えないこと、
// 重なりは後に届いたスナップショットの値（伸びた所要）を採ることを確かめる。
func TestBaselineReportCounts(t *testing.T) {
	from, to := jst(2, 0, 0), jst(16, 0, 0) // 2026-11-02（月）〜 11-16（月）の 2 週
	before := time.Date(2026, 10, 30, 9, 0, 0, 0, baselineLoc).UTC()
	snaps := []store.BaselineReportSnapshot{
		// c1 の 1 回目: 期間の前の区間・start・human 2 件・始まりの時刻の無い区間
		{ID: 1, ConversationID: "c1", At: jst(3, 10, 0), Segments: segJSON(t,
			seg(tp(before), segHuman, fp(0.5), 1),
			seg(tp(jst(3, 9, 0)), segStart, nil, 2),
			seg(tp(jst(3, 9, 5)), segHuman, fp(1), 10),
			seg(tp(jst(3, 9, 30)), segHuman, fp(3), 5),
			seg(nil, segHuman, nil, 0),
		)},
		// c1 の再開: 同じ区間を全部持ち直し、09:30 の区間は所要が伸びている。intr と auto が増える
		{ID: 2, ConversationID: "c1", At: jst(4, 10, 0), Segments: segJSON(t,
			seg(tp(before), segHuman, fp(0.5), 1),
			seg(tp(jst(3, 9, 0)), segStart, nil, 2),
			seg(tp(jst(3, 9, 5)), segHuman, fp(1), 10),
			seg(tp(jst(3, 9, 30)), segHuman, fp(3), 8),
			seg(nil, segHuman, nil, 0),
			seg(tp(jst(4, 9, 0)), segIntr, fp(20), 4),
			seg(tp(jst(4, 9, 10)), segAuto, fp(0), 6),
		)},
		// c1 の操作のスナップショット（区間なし）
		{ID: 3, ConversationID: "c1", At: jst(4, 11, 0)},
		// c2 はレポート対象外: 区間があっても数えない
		{ID: 4, ConversationID: "c2", At: jst(5, 10, 0), Excluded: true, Segments: segJSON(t, seg(tp(jst(5, 9, 0)), segHuman, fp(2), 30))},
		// c3 は区間を持たない会話
		{ID: 5, ConversationID: "c3", At: jst(6, 10, 0)},
	}
	const (
		toReview   = `{"from":"Todo","to":"In Review"}`
		fromReview = `{"from":"In Review","to":"Todo"}`
	)
	events := []store.BaselineReportEvent{
		// 1: 期間の前に起票、期間に In Review を 50 時間通る
		ev(1, "create", "mcp", store.EventActorAI, jst(1, 9, 0), `{"status":"Todo"}`),
		ev(1, "status", "mcp", store.EventActorAI, jst(3, 10, 0), toReview),
		ev(1, "status", "cli", store.EventActorHuman, jst(5, 12, 0), fromReview),
		// 2: In Review で起票し、2 時間で In Progress へ
		ev(2, "create", "mcp", store.EventActorAI, jst(6, 9, 0), `{"status":"In Review"}`),
		ev(2, "status", "web", "", jst(6, 11, 0), `{"from":"In Review","to":"In Progress"}`),
		// 3: 期間の終わりに In Review に残っている（ちょうど 48 時間なので超えていない）
		ev(3, "status", "mcp", store.EventActorAI, jst(14, 0, 0), toReview),
		// 4: 入った記録の無い出（取り込み分）
		ev(4, "status", "api", "", jst(7, 9, 0), `{"from":"In Review","to":"Done"}`),
		// 5: verify_red → 失敗の verify → 全成功の verify。上書きも 1 件
		ev(5, "verify_red", "cli", store.EventActorAI, jst(3, 9, 0), `{"ok":false,"failed":1}`),
		ev(5, "verify", "cli", store.EventActorAI, jst(3, 10, 0), `{"ok":false,"passed":1,"failed":1}`),
		ev(5, "verify", "cli", store.EventActorAI, jst(3, 12, 0), `{"ok":true,"passed":2,"failed":0}`),
		ev(5, "rule_override", "cli", store.EventActorAI, jst(4, 9, 0), `{"rule":"verify.require_on_close","reason":"x"}`),
		// 6: 失敗のまま期間が終わる。担当の上書きも 1 件
		ev(6, "assignee_override", "cli", store.EventActorHuman, jst(11, 9, 0), `{"assignee":"a","reason":"r"}`),
		ev(6, "verify", "mcp", store.EventActorAI, jst(12, 9, 0), `{"ok":false,"passed":0,"failed":2}`),
	}
	comments := []store.BaselineReportComment{
		{CreatedAt: time.Date(2026, 10, 20, 9, 0, 0, 0, baselineLoc).UTC(), Lead: domain.LeadDecision}, // 期間の前
		{CreatedAt: jst(3, 11, 0), Lead: domain.LeadDecision},
		{CreatedAt: jst(10, 9, 0), Lead: domain.LeadSendback},
		{CreatedAt: jst(10, 10, 0), Lead: domain.LeadFeedback},
	}
	rep := buildBaselineReport(snaps, events, comments, 7, from, to, baselineLoc)

	if !reflect.DeepEqual(rep.Weeks, []string{"2026-11-02", "2026-11-09"}) {
		t.Fatalf("週: %v", rep.Weeks)
	}
	c := rep.Conversation
	// 重なった 09:05 と 09:30 の human・09:00 の start は 1 回ずつ。期間の前の human は入らない
	if c.Human != 2 || c.Intr != 1 || c.Auto != 1 || c.Start != 1 || c.Count != 3 || c.Conversations != 1 {
		t.Errorf("区間の件数（重なりを 2 回数えていないか）: %+v", c)
	}
	// 所要は human 10 + 8（伸びた後の値）+ intr 4 + auto 6。start の 2 分は別
	if c.WorkM != 28 || c.StartWorkM != 2 {
		t.Errorf("所要: work=%v start=%v", c.WorkM, c.StartWorkM)
	}
	if c.Wait.N != 2 || *c.Wait.Median != 2 || *c.Lt5Pct != 100 {
		t.Errorf("待ち: %+v lt5=%v", c.Wait, *c.Lt5Pct)
	}
	if c.FirstAt == nil || !c.FirstAt.Equal(jst(3, 9, 0)) || !c.LastAt.Equal(jst(4, 9, 10)) {
		t.Errorf("区間の最初と最後: %v %v", c.FirstAt, c.LastAt)
	}
	if w := c.Weeks[0]; w.Human != 2 || w.Intr != 1 || w.Auto != 1 || w.Start != 1 || w.WorkM != 28 || w.StartWorkM != 2 {
		t.Errorf("1 週目: %+v", w)
	}

	m := rep.Metrics
	if m.AIMinutesPerHumanInput == nil || *m.AIMinutesPerHumanInput != 9.3 || m.StartSegments != 1 || m.StartWorkM != 2 {
		t.Errorf("人の入力 1 回あたりの AI の所要（start を入れない）: %+v", m)
	}
	if *m.UtterancesPerReviewExit != 1 || *m.UtterancesPerJudgmentComment != 1.5 {
		t.Errorf("判断の記録 1 件あたりの発言: %v %v", *m.UtterancesPerReviewExit, *m.UtterancesPerJudgmentComment)
	}

	r := rep.Review
	if r.Count != 3 || r.Entered != 3 || r.ExitsWithoutEntry != 1 || r.OverLong != 1 || r.PendingAtEnd != 1 || r.PendingOverLong != 0 {
		t.Errorf("In Review: %+v", r)
	}
	if r.Hours.N != 2 || *r.Hours.Median != 26 || *r.Hours.P90 != 45.2 {
		t.Errorf("判断までの時間: %+v", r.Hours)
	}
	if !reflect.DeepEqual(r.ExitsByTo, []BaselineCount{{"Done", 1}, {"In Progress", 1}, {"Todo", 1}}) {
		t.Errorf("出た先: %+v", r.ExitsByTo)
	}

	j := rep.Judgment
	if j.Decision != 1 || j.Sendback != 1 || j.Feedback != 1 || j.RuleOverride != 1 || j.AssigneeOverride != 1 || j.Count != 5 {
		t.Errorf("先頭語と上書き: %+v", j)
	}
	if !reflect.DeepEqual(j.RuleOverrideByKey, []BaselineCount{{"verify.require_on_close", 1}}) {
		t.Errorf("上書きの規則: %+v", j.RuleOverrideByKey)
	}

	g := rep.RedGreen
	if g.Count != 4 || g.FromRed.Reds != 1 || g.FromRed.Pairs != 1 || *g.FromRed.Hours.Median != 3 ||
		g.FromFailed.Reds != 2 || g.FromFailed.Pairs != 1 || *g.FromFailed.Hours.Median != 2 || g.FromFailed.OpenAtEnd != 1 || g.VerifyPassed != 1 {
		t.Errorf("赤から緑: %+v", g)
	}

	v := rep.Via
	if v.Count != len(events)-1 { // 期間の前の起票だけが外れる
		t.Errorf("経路の件数: %d", v.Count)
	}
	wantVia := map[string]BaselineViaRow{
		"api": {Via: "api", Total: 1, Other: 1},
		"cli": {Via: "cli", Total: 6, AI: 4, Human: 2},
		"mcp": {Via: "mcp", Total: 4, AI: 4},
		"web": {Via: "web", Total: 1, Other: 1},
	}
	for _, row := range v.ByVia {
		if row != wantVia[row.Via] {
			t.Errorf("経路 %s: %+v", row.Via, row)
		}
	}

	l := rep.Limits
	if l.ConversationsWithoutSegments != 1 || l.SegmentsWithoutStart != 1 || l.ExcludedConversations != 1 || l.UntimedComments != 7 {
		t.Errorf("データの限界: %+v", l)
	}
	if !reflect.DeepEqual(l.NotCounted, BaselineNotes) {
		t.Errorf("数え方の上で入らないもの: %v", l.NotCounted)
	}
	empty := map[string][]string{}
	for _, e := range l.EmptyWeeks {
		empty[e.Value] = e.Weeks
	}
	if !reflect.DeepEqual(empty[BaselineValueConversation], []string{"2026-11-09"}) || len(empty[BaselineValueVia]) != 0 {
		t.Errorf("記録の無い週: %v", empty)
	}
	for _, rec := range l.Records {
		if rec.Value == BaselineValueConversation && !rec.FirstAt.Equal(before) {
			t.Errorf("区間の記録の始まり（期間の前を含む）: %v", rec.FirstAt)
		}
	}
}

// TestBaselineReportPeriodBoundaries は期間と週の境界（from を含み to を含まない・月曜 0:00 はその週）と、
// 重複を除くキーの kind と会話 ID がそれぞれ効くことを確かめる。区間とイベントは Go の側だけで期間に切るので、
// SQL では境界を確かめられない。
func TestBaselineReportPeriodBoundaries(t *testing.T) {
	from, to := jst(2, 0, 0), jst(16, 0, 0)
	monday := jst(9, 0, 0) // 2 週目の始まり
	snaps := []store.BaselineReportSnapshot{
		{ID: 1, ConversationID: "c1", At: jst(16, 1, 0), Segments: segJSON(t,
			seg(tp(from), segHuman, fp(1), 1),          // ちょうど from: 入る（1 週目）
			seg(tp(monday), segHuman, fp(1), 1),        // 月曜 0:00 ちょうど: 2 週目
			seg(tp(monday), segIntr, nil, 1),           // 同じ start で kind が違う: 別の区間
			seg(tp(to), segHuman, fp(1), 1),            // ちょうど to（--to の日の 0:00）: 入らない
			seg(tp(jst(10, 9, 0)), segHuman, fp(1), 1), // 別の会話と同じ start
		)},
		{ID: 2, ConversationID: "c2", At: jst(11, 0, 0), Segments: segJSON(t,
			seg(tp(jst(10, 9, 0)), segHuman, fp(1), 1), // 別の会話の同じ start: 別の区間
		)},
	}
	events := []store.BaselineReportEvent{
		ev(1, "status", "mcp", store.EventActorAI, from, `{"from":"Todo","to":"In Review"}`),
		ev(1, "status", "mcp", store.EventActorAI, monday, `{"from":"In Review","to":"Todo"}`),
		ev(1, "status", "mcp", store.EventActorAI, to, `{"from":"Todo","to":"In Review"}`), // ちょうど to: 入らない
	}
	rep := buildBaselineReport(snaps, events, nil, 0, from, to, baselineLoc)
	c := rep.Conversation
	if c.Human != 4 || c.Intr != 1 {
		t.Errorf("区間の件数（from を含み to を含まない・kind と会話 ID で別の区間）: human=%d intr=%d", c.Human, c.Intr)
	}
	if w0, w1 := c.Weeks[0], c.Weeks[1]; w0.Human != 1 || w0.Intr != 0 || w1.Human != 3 || w1.Intr != 1 {
		t.Errorf("区間の週（月曜 0:00 は 2 週目）: %+v %+v", w0, w1)
	}
	if c.LastAt == nil || !c.LastAt.Equal(jst(10, 9, 0)) {
		t.Errorf("区間の最後（to ちょうどは入らない）: %v", c.LastAt)
	}
	r := rep.Review
	if r.Entered != 1 || r.Count != 1 || r.Weeks[0].Entered != 1 || r.Weeks[1].Exited != 1 || r.PendingAtEnd != 1 {
		t.Errorf("In Review の境界（from を含み to を含まない・月曜 0:00 は 2 週目）: %+v", r)
	}
	if rep.Via.Count != 2 || rep.Via.Weeks[0].ByVia["mcp"] != 1 || rep.Via.Weeks[1].ByVia["mcp"] != 1 {
		t.Errorf("経路の境界: %+v", rep.Via)
	}
}

// TestBaselineFromBeforeDST は、--to だけを渡したときの始まり（4 週前）を現地時刻で計算することを確かめる。
// 夏時間のある時間帯で UTC のまま 28 日引くと、切り替えを挟んで月曜 0:00 が 1:00 にずれる。
func TestBaselineFromBeforeDST(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-11-01 に夏時間が終わる。11-09（月）0:00 の 4 週前は 10-12（月）0:00（夏時間）
	to := time.Date(2026, 11, 9, 0, 0, 0, 0, ny)
	got := BaselineFromBefore(to.UTC(), ny).In(ny)
	if want := time.Date(2026, 10, 12, 0, 0, 0, 0, ny); !got.Equal(want) || got.Weekday() != time.Monday || got.Hour() != 0 {
		t.Errorf("4 週前の始まり: %v、want %v", got, want)
	}
	from, end := BaselineDefaultPeriod(time.Date(2026, 11, 10, 12, 0, 0, 0, ny), ny)
	if f := from.In(ny); !end.Equal(to) || f.Weekday() != time.Monday || f.Hour() != 0 || f.Day() != 12 {
		t.Errorf("既定の期間（夏時間をまたぐ）: %v 〜 %v", from.In(ny), end.In(ny))
	}
}

// TestBaselineDefaultPeriod は既定の期間が直近の完了した 4 週（月曜始まり・プロジェクトの時間帯）になることを確かめる。
func TestBaselineDefaultPeriod(t *testing.T) {
	// 2026-12-01（火）10:00 日本時間 → 11-02（月）〜 11-30（月）
	from, to := BaselineDefaultPeriod(time.Date(2026, 12, 1, 10, 0, 0, 0, baselineLoc), baselineLoc)
	if !from.Equal(jst(2, 0, 0)) || !to.Equal(jst(30, 0, 0)) {
		t.Errorf("既定の期間: %v 〜 %v", from, to)
	}
	// 月曜 0:00 ちょうどはその週の始まり（その週はまだ完了していない）
	_, to = BaselineDefaultPeriod(jst(30, 0, 0), baselineLoc)
	if !to.Equal(jst(30, 0, 0)) {
		t.Errorf("月曜 0:00 の既定の終わり: %v", to)
	}
	// 日曜の 23:59 日本時間は UTC では日曜の 14:59。週はプロジェクトの時間帯で切る
	if w := BaselineWeekStart(jst(29, 23, 59), baselineLoc); !w.Equal(jst(23, 0, 0)) {
		t.Errorf("日曜の週の始まり: %v", w)
	}
}

// TestBaselineReportSameOnMySQLAndSQLite は、同じ行を MySQL と SQLite に入れて集計し、結果が同じになることを確かめる。
// 読み出しの SQL（先頭語の判定・AI と人の判定・JSON の列）に方言の違いがあると、ここで食い違う。
// 対照として、数えた値が 0 でないこと（読み出しが空振りしていないこと）も確かめる。
func TestBaselineReportSameOnMySQLAndSQLite(t *testing.T) {
	my := testutil.MySQLDB(t)
	lite := testutil.SQLiteDB(t)
	from, to := jst(2, 0, 0), jst(16, 0, 0)
	got := map[string]*BaselineReport{}
	for name, db := range map[string]*sql.DB{"mysql": my, "sqlite": lite} {
		got[name] = seedBaseline(t, db, from, to)
	}
	a, _ := json.Marshal(got["mysql"])
	b, _ := json.Marshal(got["sqlite"])
	if string(a) != string(b) {
		t.Fatalf("MySQL と SQLite で結果が違います\nmysql:  %s\nsqlite: %s", a, b)
	}
	r := got["sqlite"]
	if r.Conversation.Count != 2 || r.Conversation.Start != 1 || r.Review.Count != 1 || r.Judgment.Decision != 1 || r.Judgment.Sendback != 1 ||
		r.Judgment.Feedback != 1 || r.RedGreen.FromRed.Pairs != 1 || r.Limits.UntimedComments != 1 || r.Limits.ExcludedConversations != 1 ||
		r.Limits.SegmentsWithoutStart != 1 {
		t.Errorf("前提が崩れています（読み出しが空振りしている）: %s", b)
	}
	var ai, human, other int
	for _, row := range r.Via.ByVia {
		ai, human, other = ai+row.AI, human+row.Human, other+row.Other
	}
	if ai == 0 || human == 0 || other == 0 {
		t.Errorf("前提が崩れています（AI と人の判定が当たっていない）: ai=%d human=%d other=%d", ai, human, other)
	}
}

// seedBaseline は db にプロジェクト・イシュー・イベント・コメント・スナップショットを入れて集計する。
func seedBaseline(t *testing.T, db *sql.DB, from, to time.Time) *BaselineReport {
	t.Helper()
	ctx := context.Background()
	clock := jst(1, 9, 0)
	s := New(db, func() time.Time { return clock })
	s.Loc = baselineLoc
	pid, err := store.CreateProject(ctx, db, store.Project{Slug: "demo", Prefix: "DEMO", Width: 4, Name: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.ProjectByID(ctx, db, pid)
	if err != nil {
		t.Fatal(err)
	}
	uid, err := store.CreateUser(ctx, db, "ed", "ed", "x", "member")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetMember(ctx, db, pid, uid, "editor"); err != nil {
		t.Fatal(err)
	}
	ed := Actor{UserID: uid, Via: "cli", Lang: i18n.JA}
	var ids []int64
	for _, title := range []string{"a", "b"} {
		it, err := s.Create(ctx, ed, p, CreateInput{Title: title}, i18n.JA)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, it.Row.ID)
	}
	event := func(issue int64, kind, via, session string, at time.Time, detail map[string]any, agent string) {
		t.Helper()
		if err := store.InsertEvent(ctx, db, store.Event{ProjectID: pid, IssueID: issue, Kind: kind, SessionID: session,
			Author: store.Author{UserID: uid, Via: via, At: at, Agent: agent}, Detail: detail}); err != nil {
			t.Fatal(err)
		}
	}
	event(ids[0], "status", "mcp", "", jst(3, 10, 0), map[string]any{"from": "Todo", "to": "In Review"}, "claude-code")
	event(ids[0], "status", "cli", "", jst(5, 12, 0), map[string]any{"from": "In Review", "to": "Todo"}, "")
	event(ids[1], "verify_red", "cli", "sess-1", jst(3, 9, 0), map[string]any{"ok": false, "failed": 1}, "")
	event(ids[1], "verify", "cli", "sess-1", jst(3, 12, 0), map[string]any{"ok": true, "passed": 1, "failed": 0}, "")
	event(ids[1], "rule_override", "web", "", jst(4, 9, 0), map[string]any{"rule": "verify.require_on_close", "reason": "x"}, "")
	event(ids[1], "comment", "cli", "", jst(4, 10, 0), map[string]any{"seq": 1}, "copilot") // セッション ID なしでも AI と分かる操作
	comment := func(issue int64, seq int, content string, at *time.Time) {
		t.Helper()
		var created any
		if at != nil {
			created = at.UTC()
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO comments (issue_id, seq, ts, content, created_at, via) VALUES (?, ?, ?, ?, ?, ?)`,
			issue, seq, "2026-11-03 10:00", content, created, "cli"); err != nil {
			t.Fatal(err)
		}
	}
	comment(ids[0], 101, "判断: 進める", tp(jst(3, 11, 0)))
	comment(ids[0], 102, "Changes requested: fix it", tp(jst(10, 9, 0)))
	comment(ids[0], 103, "フィードバック：見にくい", tp(jst(10, 10, 0)))
	comment(ids[0], 104, "ふつうのコメント", tp(jst(10, 11, 0)))
	comment(ids[1], 105, "判断: 取り込み分", nil)
	snap := func(conv string, at time.Time, excluded bool, segs json.RawMessage) {
		t.Helper()
		if _, _, err := store.InsertUsageSnapshot(ctx, db, store.UsageSnapshot{ProjectID: pid, UserID: uid, Client: "claude-code",
			SessionID: "s-" + conv, ConversationID: conv, Trigger: usage.TriggerStop, At: at, Counters: usage.Counters{},
			Human: json.RawMessage(`{"pure":1}`), Segments: segs, Excluded: excluded, DedupeKey: conv + at.String(), ReceivedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	snap("c1", jst(3, 10, 0), false, segJSON(t, seg(tp(jst(3, 9, 0)), segStart, nil, 2), seg(tp(jst(3, 9, 5)), segHuman, fp(1), 10)))
	snap("c1", jst(4, 10, 0), false, segJSON(t, seg(tp(jst(3, 9, 0)), segStart, nil, 2), seg(tp(jst(3, 9, 5)), segHuman, fp(1), 12),
		seg(tp(jst(4, 9, 0)), segIntr, fp(20), 4), seg(nil, segHuman, nil, 0)))
	snap("c2", jst(5, 10, 0), true, segJSON(t, seg(tp(jst(5, 9, 0)), segHuman, fp(2), 30)))
	rep, err := s.BaselineReport(ctx, db, p, from, to)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}
