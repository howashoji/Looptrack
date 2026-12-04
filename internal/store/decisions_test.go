package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/howashoji/looptrack/migrations"
)

// decisionFixture は判断の依頼のテストに使うプロジェクト・利用者・イシュー。
type decisionFixture struct {
	ctx                 context.Context
	db                  *sql.DB
	pid, other          int64
	requester, answerer int64
	stranger, issueID   int64
	otherIssueID        int64
	now                 time.Time
	projectOf           map[int64]int64 // 依頼の id → プロジェクト
}

func newDecisionFixture(t *testing.T, db *sql.DB) *decisionFixture {
	t.Helper()
	ctx := context.Background()
	f := &decisionFixture{ctx: ctx, db: db, now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC), projectOf: map[int64]int64{}}
	var err error
	if f.pid, err = CreateProject(ctx, db, Project{Slug: "dd", Prefix: "DD", Width: 4, Name: "dd"}); err != nil {
		t.Fatal(err)
	}
	if f.other, err = CreateProject(ctx, db, Project{Slug: "ee", Prefix: "EE", Width: 4, Name: "ee"}); err != nil {
		t.Fatal(err)
	}
	user := func(login string) int64 {
		id, err := CreateUser(ctx, db, login, login, "x", "member")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.requester, f.answerer, f.stranger = user("requester"), user("answerer"), user("stranger")
	issue := func(projectID int64, display string) int64 {
		res, err := db.ExecContext(ctx, "INSERT INTO issues (project_id, number, display_id, file_name, front_keys, body_main) VALUES (?, 1, ?, ?, '[]', '')",
			projectID, display, display+"-x.md")
		if err != nil {
			t.Fatal(err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.issueID, f.otherIssueID = issue(f.pid, "DD-0001"), issue(f.other, "EE-0001")
	return f
}

// request は session が出した依頼を 1 件足して id を返す。
func (f *decisionFixture) request(t *testing.T, projectID int64, userID int64, session string) int64 {
	t.Helper()
	issueID := f.issueID
	if projectID == f.other {
		issueID = f.otherIssueID
	}
	id, err := InsertDecisionRequest(f.ctx, f.db, DecisionRequest{ProjectID: projectID, IssueID: issueID, Kind: DecisionKindDecision, Question: "どちらにしますか",
		Options: []string{"A", "B"}, Recommended: 1, Rationale: "理由", OnTimeout: DecisionOnTimeoutWait, AnswererUserID: f.answerer, RequesterUserID: userID,
		RequesterSession: session, Via: "cli", CreatedAt: f.now})
	if err != nil {
		t.Fatal(err)
	}
	f.projectOf[id] = projectID
	return id
}

func (f *decisionFixture) event(t *testing.T, requestID int64, action string) {
	t.Helper()
	e := DecisionRequestEvent{RequestID: requestID, ProjectID: f.projectOf[requestID], Action: action, Note: "", ActorUserID: f.answerer, Via: "web", CreatedAt: f.now.Add(time.Minute)}
	if action == DecisionActionAnswer {
		e.Choice, e.HasChoice = 0, true
	}
	if _, err := InsertDecisionRequestEvent(f.ctx, f.db, e); err != nil {
		t.Fatal(err)
	}
}

// TestDecisionRequestRoundTrip は、依頼の全部の列が書いた値で読め、出来事が無いうちは Event が nil で、回答を足すと
// 選んだ番号つきで付くことと、別のプロジェクトからは見えないことを確かめる。
func TestDecisionRequestRoundTrip(t *testing.T) {
	f := newDecisionFixture(t, usageTestDB(t))
	expires := f.now.Add(2 * time.Hour)
	in := DecisionRequest{ProjectID: f.pid, IssueID: f.issueID, Kind: DecisionKindApproval, Question: "出してよいですか",
		Options: []string{"出す", "待つ", "やめる"}, Recommended: 2, Rationale: "検査が緑", BlockingSession: "s-block",
		OnTimeout: DecisionOnTimeoutRecommended, ExpiresAt: expires, AnswererUserID: f.answerer, RequesterUserID: f.requester,
		RequesterMachine: "laptop", RequesterSession: "s-1", Via: "mcp", CreatedAt: f.now}
	id, err := InsertDecisionRequest(f.ctx, f.db, in)
	if err != nil || id == 0 {
		t.Fatalf("依頼の挿入: %d %v", id, err)
	}
	got, err := DecisionRequestByID(f.ctx, f.db, f.pid, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.IssueDisplay != "DD-0001" || got.Kind != DecisionKindApproval || got.Question != in.Question || len(got.Options) != 3 || got.Options[1] != "待つ" ||
		got.Recommended != 2 || got.Rationale != in.Rationale || got.BlockingSession != "s-block" || got.OnTimeout != DecisionOnTimeoutRecommended ||
		!got.ExpiresAt.Equal(expires) || got.AnswererLogin != "answerer" || got.RequesterLogin != "requester" || got.RequesterMachine != "laptop" ||
		got.RequesterSession != "s-1" || got.Via != "mcp" || !got.CreatedAt.Equal(f.now) {
		t.Errorf("読んだ依頼が書いた値と違う: %+v", got)
	}
	if got.Event != nil {
		t.Errorf("出来事の無い依頼に Event が付いた: %+v", got.Event)
	}
	if _, err := InsertDecisionRequestEvent(f.ctx, f.db, DecisionRequestEvent{RequestID: id, ProjectID: f.pid, Action: DecisionActionAnswer,
		Choice: 0, HasChoice: true, Note: "出してください", ActorUserID: f.answerer, ActorMachine: "desk", Via: "web", CreatedAt: f.now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	got, err = DecisionRequestByID(f.ctx, f.db, f.pid, id)
	if err != nil || got.Event == nil {
		t.Fatalf("回答の後の依頼: %+v %v", got, err)
	}
	if e := got.Event; e.Action != DecisionActionAnswer || !e.HasChoice || e.Choice != 0 || e.Note != "出してください" || e.ActorLogin != "answerer" || e.ActorMachine != "desk" || e.Via != "web" {
		t.Errorf("回答の出来事: %+v", e)
	}
	if _, err := DecisionRequestByID(f.ctx, f.db, f.other, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("別のプロジェクトからの取得: %v（ErrNotFound のはず）", err)
	}

	// 取り下げは選んだ番号を持たない（NULL のまま読める）
	wid := f.request(t, f.pid, f.requester, "s-1")
	f.event(t, wid, DecisionActionWithdraw)
	if w, err := DecisionRequestByID(f.ctx, f.db, f.pid, wid); err != nil || w.Event == nil || w.Event.Action != DecisionActionWithdraw || w.Event.HasChoice {
		t.Errorf("取り下げの出来事: %+v %v", w.Event, err)
	}
}

// TestDecisionRequestEventOnePerRequest は、同じ依頼に回答の後で取り下げを入れると 2 行目が一意の索引で拒まれ、
// 先に入った回答が残ることを確かめる。対照: 1 行目の回答と、別の依頼への取り下げは入る。
func TestDecisionRequestEventOnePerRequest(t *testing.T) {
	f := newDecisionFixture(t, usageTestDB(t))
	id, other := f.request(t, f.pid, f.requester, "s"), f.request(t, f.pid, f.requester, "s")
	answer := DecisionRequestEvent{RequestID: id, ProjectID: f.pid, Action: DecisionActionAnswer, Choice: 1, HasChoice: true, ActorUserID: f.answerer, Via: "web", CreatedAt: f.now}
	if _, err := InsertDecisionRequestEvent(f.ctx, f.db, answer); err != nil {
		t.Fatalf("前提が崩れています: 1 行目の回答が入らない: %v", err)
	}
	withdraw := DecisionRequestEvent{RequestID: id, ProjectID: f.pid, Action: DecisionActionWithdraw, ActorUserID: f.requester, Via: "cli", CreatedAt: f.now}
	if _, err := InsertDecisionRequestEvent(f.ctx, f.db, withdraw); !IsDuplicateKey(err) {
		t.Errorf("同じ依頼への 2 行目: err = %v（一意の索引で拒まれるはず）", err)
	}
	withdraw.RequestID = other
	if _, err := InsertDecisionRequestEvent(f.ctx, f.db, withdraw); err != nil {
		t.Errorf("対照: 別の依頼への取り下げが入らない: %v", err)
	}
	got, err := DecisionRequestByID(f.ctx, f.db, f.pid, id)
	if err != nil || got.Event == nil || got.Event.Action != DecisionActionAnswer || got.Event.Choice != 1 {
		t.Errorf("残った出来事: %+v %v（先に入った回答のはず）", got.Event, err)
	}
}

// TestListDecisionRequestsPendingOnly は、待ちだけに絞ると回答済みと取り下げ済みが外れ、待ちが残ることを確かめる。
// 対照: 絞らなければ 3 件とも出る。別のプロジェクトの依頼はどちらでも出ない。
func TestListDecisionRequestsPendingOnly(t *testing.T) {
	f := newDecisionFixture(t, usageTestDB(t))
	pending, answered, withdrawn := f.request(t, f.pid, f.requester, "s"), f.request(t, f.pid, f.requester, "s"), f.request(t, f.pid, f.requester, "s")
	f.request(t, f.other, f.requester, "s")
	f.event(t, answered, DecisionActionAnswer)
	f.event(t, withdrawn, DecisionActionWithdraw)
	ids := func(pendingOnly bool) []int64 {
		t.Helper()
		rs, err := ListDecisionRequests(f.ctx, f.db, f.pid, pendingOnly, 50)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, r := range rs {
			out = append(out, r.ID)
		}
		return out
	}
	if got := ids(true); len(got) != 1 || got[0] != pending {
		t.Errorf("待ちだけ: %v（%d だけのはず）", got, pending)
	}
	if got := ids(false); len(got) != 3 || got[0] != pending || got[1] != answered || got[2] != withdrawn {
		t.Errorf("対照: 絞らない一覧: %v（%d・%d・%d のはず）", got, pending, answered, withdrawn)
	}
	if rs, err := ListDecisionRequests(f.ctx, f.db, f.pid, false, 2); err != nil || len(rs) != 2 {
		t.Errorf("件数の上限: %d %v", len(rs), err)
	}
}

// TestDecisionAnswersToDeliver は、回答済みで未配達の依頼だけがそれを出したセッションに返り、届いた記録を足すと外れることと、
// 記録の 2 度目は何も足さないことを確かめる。待ち・取り下げ・別のセッション・別の利用者・別のプロジェクトの依頼は返らない。
// 届いた記録は届け先のセッションの deliver だけが効き、別のセッションの記録と期限切れ（expire）の記録では外れない
// （対照: 別のセッションにはそのセッションの回答が返り、記録の後も残る）。
func TestDecisionAnswersToDeliver(t *testing.T) {
	f := newDecisionFixture(t, usageTestDB(t))
	answered := f.request(t, f.pid, f.requester, "s-1")
	f.request(t, f.pid, f.requester, "s-1") // 待ち
	withdrawn := f.request(t, f.pid, f.requester, "s-1")
	otherSession := f.request(t, f.pid, f.requester, "s-2")
	otherUser := f.request(t, f.pid, f.stranger, "s-1")
	otherProject := f.request(t, f.other, f.requester, "s-1")
	seenElsewhere := f.request(t, f.pid, f.requester, "s-1") // 別のセッションだけが受け取った回答
	for _, id := range []int64{answered, otherSession, otherUser, otherProject, seenElsewhere} {
		f.event(t, id, DecisionActionAnswer)
	}
	f.event(t, withdrawn, DecisionActionWithdraw)
	deliver := func(session string) []int64 {
		t.Helper()
		rs, err := DecisionAnswersToDeliver(f.ctx, f.db, f.pid, f.requester, session, 50)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, r := range rs {
			if r.Event == nil || r.Event.Action != DecisionActionAnswer {
				t.Errorf("回答の無い依頼が返った: %+v", r)
			}
			out = append(out, r.ID)
		}
		return out
	}
	if _, err := InsertDecisionRequestReceipts(f.ctx, f.db, DecisionReceiptDeliver, []DecisionRequestReceipt{
		{RequestID: seenElsewhere, UserID: f.requester, SessionID: "s-2", CreatedAt: f.now}}); err != nil {
		t.Fatal(err)
	}
	if _, err := InsertDecisionRequestReceipts(f.ctx, f.db, DecisionReceiptExpire, []DecisionRequestReceipt{
		{RequestID: answered, UserID: f.requester, SessionID: "s-1", CreatedAt: f.now}}); err != nil {
		t.Fatal(err)
	}
	if got := deliver("s-1"); len(got) != 2 || got[0] != answered || got[1] != seenElsewhere {
		t.Fatalf("s-1 に届ける回答: %v（%d・%d だけのはず。別のプロジェクトの %d は返らない）", got, answered, seenElsewhere, otherProject)
	}
	rs := []DecisionRequestReceipt{{RequestID: answered, UserID: f.requester, SessionID: "s-1", CreatedAt: f.now}}
	if n, err := InsertDecisionRequestReceipts(f.ctx, f.db, DecisionReceiptDeliver, rs); err != nil || n != 1 {
		t.Fatalf("届いた記録: %d %v", n, err)
	}
	if n, err := InsertDecisionRequestReceipts(f.ctx, f.db, DecisionReceiptDeliver, rs); err != nil || n != 0 {
		t.Errorf("2 度目の記録: %d %v（何も足さないはず）", n, err)
	}
	if n, err := InsertDecisionRequestReceipts(f.ctx, f.db, DecisionReceiptDeliver, nil); err != nil || n != 0 {
		t.Errorf("空の記録: %d %v", n, err)
	}
	if got := deliver("s-1"); len(got) != 1 || got[0] != seenElsewhere {
		t.Errorf("記録の後の s-1: %v（%d だけのはず）", got, seenElsewhere)
	}
	if got := deliver("s-2"); len(got) != 1 || got[0] != otherSession {
		t.Errorf("対照: s-2 に届ける回答: %v（%d のはず）", got, otherSession)
	}
	if got := deliver(""); len(got) != 0 {
		t.Errorf("セッションの無い読み手: %v（空のはず）", got)
	}
}

// TestDecisionRequestTablesAppendOnlySQLite は、SQLite で 3 つの表の UPDATE・DELETE がトリガで拒まれ、行が変わらないことを確かめる。
// 対照: 同じ接続で 3 つの表への INSERT は通り、追記専用でない表（users）の UPDATE も通る。MySQL はアプリ用の利用者の権限
// （deploy/grants.sql）で守り、このテストの接続は管理用なので、SQLite だけで確かめる。
func TestDecisionRequestTablesAppendOnlySQLite(t *testing.T) {
	db, _ := sqliteTestDB(t)
	if _, err := Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	f := newDecisionFixture(t, db)
	id := f.request(t, f.pid, f.requester, "s")
	f.event(t, id, DecisionActionAnswer)
	if _, err := InsertDecisionRequestReceipts(f.ctx, db, DecisionReceiptDeliver, []DecisionRequestReceipt{{RequestID: id, UserID: f.requester, SessionID: "s",
		CreatedAt: f.now}}); err != nil {
		t.Fatalf("前提が崩れています: 届いた記録（INSERT）を足せない: %v", err)
	}
	count := func(q string) int {
		t.Helper()
		var n int
		if err := db.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count("SELECT COUNT(*) FROM decision_requests") != 1 || count("SELECT COUNT(*) FROM decision_request_events") != 1 ||
		count("SELECT COUNT(*) FROM decision_request_receipts") != 1 {
		t.Fatal("前提が崩れています: 3 つの表の行の数が違う")
	}
	for _, stmt := range []string{
		"UPDATE decision_requests SET question = 'x'", "DELETE FROM decision_requests",
		"UPDATE decision_request_events SET note = 'x'", "DELETE FROM decision_request_events",
		"UPDATE decision_request_receipts SET session_id = 'x'", "DELETE FROM decision_request_receipts",
	} {
		if _, err := db.Exec(stmt); !IsAppendOnlyViolation(err) {
			t.Errorf("%s: err = %v（追記専用の拒否のはず）", stmt, err)
		}
	}
	if count("SELECT COUNT(*) FROM decision_requests WHERE question <> 'x'") != 1 || count("SELECT COUNT(*) FROM decision_request_events WHERE note <> 'x'") != 1 ||
		count("SELECT COUNT(*) FROM decision_request_receipts WHERE session_id = 's'") != 1 {
		t.Error("行が書き換わった・消えた")
	}
	if _, err := db.Exec("UPDATE users SET display_name = display_name WHERE id = ?", f.requester); err != nil {
		t.Errorf("前提が崩れています: users を UPDATE できない: %v", err)
	}
}

// TestDecisionRequestConstraints は表の制約を MySQL と SQLite の両方で確かめる。どれも拒まれる側と通る側を同じテストに置く。
//   - decision_requests の issue_id と answerer_user_id は NULL を拒む（対照: 値を入れた同じ行は入る）
//   - 取り下げに選んだ番号を付けると拒まれる（対照: 番号の無い取り下げ、番号の無い回答、番号のある回答は入る）
//   - 届いた記録は deliver の後に expire が別の行として入り、それ以外の種類は拒まれる
func TestDecisionRequestConstraints(t *testing.T) {
	f := newDecisionFixture(t, usageTestDB(t))
	insert := func(issue, answerer any) error {
		_, err := f.db.ExecContext(f.ctx, `INSERT INTO decision_requests (project_id, issue_id, kind, question, options, recommended, rationale,
  on_timeout, answerer_user_id, requester_user_id, via, created_at) VALUES (?, ?, 'decision', 'q', '[]', 0, '', 'wait', ?, ?, 'cli', ?)`,
			f.pid, issue, answerer, f.requester, f.now)
		return err
	}
	if err := insert(f.issueID, f.answerer); err != nil {
		t.Fatalf("前提が崩れています: 値をそろえた依頼が入らない: %v", err)
	}
	if err := insert(nil, f.answerer); err == nil {
		t.Error("issue_id が NULL の依頼が入った（拒まれるはず）")
	}
	if err := insert(f.issueID, nil); err == nil {
		t.Error("answerer_user_id が NULL の依頼が入った（拒まれるはず）")
	}

	ev := func(action string, hasChoice bool) error {
		t.Helper()
		id := f.request(t, f.pid, f.requester, "s")
		_, err := InsertDecisionRequestEvent(f.ctx, f.db, DecisionRequestEvent{RequestID: id, ProjectID: f.pid, Action: action, Choice: 1, HasChoice: hasChoice,
			Note: "n", ActorUserID: f.answerer, Via: "web", CreatedAt: f.now})
		return err
	}
	if err := ev(DecisionActionWithdraw, true); err == nil {
		t.Error("選んだ番号つきの取り下げが入った（拒まれるはず）")
	}
	for _, c := range []struct {
		action    string
		hasChoice bool
	}{{DecisionActionWithdraw, false}, {DecisionActionAnswer, false}, {DecisionActionAnswer, true}} {
		if err := ev(c.action, c.hasChoice); err != nil {
			t.Errorf("対照: %s（番号あり=%v）が入らない: %v", c.action, c.hasChoice, err)
		}
	}

	id := f.request(t, f.pid, f.requester, "s")
	rs := []DecisionRequestReceipt{{RequestID: id, UserID: f.requester, SessionID: "s", CreatedAt: f.now}}
	for _, kind := range []string{DecisionReceiptDeliver, DecisionReceiptExpire} {
		if n, err := InsertDecisionRequestReceipts(f.ctx, f.db, kind, rs); err != nil || n != 1 {
			t.Errorf("%s の記録: %d %v（別の行として 1 件入るはず）", kind, n, err)
		}
	}
	var n int
	if err := f.db.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM decision_request_receipts WHERE request_id = ?", id).Scan(&n); err != nil || n != 2 {
		t.Errorf("記録の行の数: %d %v（deliver と expire の 2 行のはず）", n, err)
	}
	// INSERT IGNORE は MySQL でも SQLite でも CHECK の違反を飛ばすので、エラーではなく「足さない」になる。行の数で確かめる
	if n, err := InsertDecisionRequestReceipts(f.ctx, f.db, "receive", rs); err == nil && n != 0 {
		t.Errorf("deliver と expire 以外の種類の記録が入った: %d（拒まれるはず）", n)
	}
	if err := f.db.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM decision_request_receipts WHERE request_id = ?", id).Scan(&n); err != nil || n != 2 {
		t.Errorf("ほかの種類の後の行の数: %d %v（2 行のままのはず）", n, err)
	}
}

// TestDecisionRequestStageColumns は、承認する段と承認に当たる番号が書いた値で読め、番号の無い依頼は HasApproveChoice が false で
// 読めることを確かめる。表の CHECK は段に 4 値（空・solution・design・plan）以外を拒む（対照: plan は入る）。
func TestDecisionRequestStageColumns(t *testing.T) {
	f := newDecisionFixture(t, usageTestDB(t))
	base := DecisionRequest{ProjectID: f.pid, IssueID: f.issueID, Kind: DecisionKindApproval, Question: "設計を承認しますか",
		Options: []string{"承認する", "差し戻す"}, Recommended: 1, Rationale: "理由", OnTimeout: DecisionOnTimeoutWait,
		AnswererUserID: f.answerer, RequesterUserID: f.requester, Via: "cli", CreatedAt: f.now}
	in := base
	in.Stage, in.ApproveChoice, in.HasApproveChoice = "design", 1, true
	id, err := InsertDecisionRequest(f.ctx, f.db, in)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecisionRequestByID(f.ctx, f.db, f.pid, id)
	if err != nil || got.Stage != "design" || !got.HasApproveChoice || got.ApproveChoice != 1 {
		t.Errorf("段つきの依頼: stage=%q approve=%d/%v %v", got.Stage, got.ApproveChoice, got.HasApproveChoice, err)
	}
	plain := f.request(t, f.pid, f.requester, "s-1")
	if got, err := DecisionRequestByID(f.ctx, f.db, f.pid, plain); err != nil || got.Stage != "" || got.HasApproveChoice {
		t.Errorf("段の無い依頼: stage=%q approve=%d/%v %v", got.Stage, got.ApproveChoice, got.HasApproveChoice, err)
	}

	ok := base
	ok.Stage, ok.ApproveChoice, ok.HasApproveChoice = "plan", 2, true
	if _, err := InsertDecisionRequest(f.ctx, f.db, ok); err != nil {
		t.Fatalf("前提が崩れています: 段 plan の依頼が入らない: %v", err)
	}
	bad := base
	bad.Stage, bad.ApproveChoice, bad.HasApproveChoice = "review", 1, true
	if _, err := InsertDecisionRequest(f.ctx, f.db, bad); err == nil {
		t.Error("段 review の依頼が表の CHECK で拒まれない")
	}
}

// 0022 は段の列を足すだけで、足す前に作った依頼は段が空・承認に当たる番号が無い（NULL）で読める。
// 対照: 0022 の後に足した依頼は段と番号を持って読める。
func TestMigrateDecisionStagesKeepsOldRows(t *testing.T) {
	run := func(t *testing.T, db *sql.DB) {
		if _, err := Migrate(context.Background(), db, migrationsBefore(t, "0022")); err != nil {
			t.Fatal(err)
		}
		f := newDecisionFixture(t, db)
		res, err := db.ExecContext(f.ctx, `INSERT INTO decision_requests (project_id, issue_id, kind, question, options, recommended, rationale,
  on_timeout, answerer_user_id, requester_user_id, via, created_at) VALUES (?, ?, 'approval', '出してよいですか', '["出す","待つ"]', 1, '理由', 'wait', ?, ?, 'cli', ?)`,
			f.pid, f.issueID, f.answerer, f.requester, f.now)
		if err != nil {
			t.Fatal(err)
		}
		old, err := res.LastInsertId()
		if err != nil {
			t.Fatal(err)
		}
		applied, err := Migrate(f.ctx, db, migrations.FS)
		if err != nil {
			t.Fatal(err)
		}
		if len(applied) == 0 || applied[0] != "0022_decision_request_stages.sql" { // 後の番号が続いても、0022 から適用することだけを見る
			t.Fatalf("適用した migrate: %v", applied)
		}
		got, err := DecisionRequestByID(f.ctx, db, f.pid, old)
		if err != nil || got.Kind != DecisionKindApproval || got.Stage != "" || got.HasApproveChoice {
			t.Errorf("足す前の依頼: kind=%q stage=%q approve=%d/%v %v", got.Kind, got.Stage, got.ApproveChoice, got.HasApproveChoice, err)
		}
		id, err := InsertDecisionRequest(f.ctx, db, DecisionRequest{ProjectID: f.pid, IssueID: f.issueID, Kind: DecisionKindApproval, Stage: "plan",
			Question: "計画を承認しますか", Options: []string{"承認", "差し戻し"}, Recommended: 1, ApproveChoice: 1, HasApproveChoice: true, Rationale: "理由",
			OnTimeout: DecisionOnTimeoutWait, AnswererUserID: f.answerer, RequesterUserID: f.requester, Via: "cli", CreatedAt: f.now})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := DecisionRequestByID(f.ctx, db, f.pid, id); err != nil || got.Stage != "plan" || !got.HasApproveChoice || got.ApproveChoice != 1 {
			t.Errorf("前提が崩れています: 足した後の依頼が段を持たない: stage=%q approve=%d/%v %v", got.Stage, got.ApproveChoice, got.HasApproveChoice, err)
		}
	}
	t.Run("sqlite", func(t *testing.T) {
		db, err := Open(SQLitePrefix + filepath.Join(t.TempDir(), "d.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		run(t, db)
	})
	t.Run("mysql", func(t *testing.T) {
		db, _, _ := testDB(t)
		run(t, db)
	})
}
