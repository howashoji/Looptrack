package service

import (
	"context"
	"database/sql"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 工程の段階の読み取り（stages.go）のテスト。土台は decisionEnv（時計は固定で、e.clock を進めると s.Now も進む）。

const stagesOn = `{"decision":{"requests":true},"stages":{"view":true}}`

func newStagesEnv(t *testing.T) *decisionEnv {
	t.Helper()
	return newDecisionEnv(t, stagesOn)
}

func (e *decisionEnv) newIssue(in CreateInput) *Issue {
	e.t.Helper()
	if in.Title == "" {
		in.Title = "段階 " + in.Type
	}
	it, err := e.s.Create(e.ctx, e.editor, e.demo, in, i18n.JA)
	if err != nil {
		e.t.Fatal(err)
	}
	return it
}

func (e *decisionEnv) stages(it *Issue) *IssueStages {
	e.t.Helper()
	st, err := e.s.GetIssueStages(e.ctx, e.viewer, e.demo.Slug, it.Item.ID)
	if err != nil {
		e.t.Fatalf("段階 %s: %v", it.Item.ID, err)
	}
	return st
}

func stageIn(t *testing.T, st *IssueStages, key string) domain.StageResult {
	t.Helper()
	for _, s := range st.Stages {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("%s に段 %s が無い: %+v", st.Issue, key, st.Stages)
	return domain.StageResult{}
}

// 受け入れ条件 9: stages.view が切のプロジェクトでは 1 件の読み取りも一覧も stages_off で拒む。入れると同じ読み取りが通る（対照）。
// 参加していない利用者は入でも 404、viewer は読める。
func TestStagesOff(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	for _, rules := range []string{decisionOn, `{"stages":{"view":false}}`} {
		e.setRules(rules)
		if _, err := e.s.GetIssueStages(e.ctx, e.editor, e.demo.Slug, e.issue.Item.ID); memErrCode(err) != "stages_off" || errKind(err) != Rejected {
			t.Errorf("%s の 1 件: %v", rules, err)
		}
		if _, err := e.s.ListInProgressStages(e.ctx, e.editor, e.demo.Slug); memErrCode(err) != "stages_off" {
			t.Errorf("%s の一覧: %v", rules, err)
		}
	}
	e.setRules(stagesOn)
	st, err := e.s.GetIssueStages(e.ctx, e.viewer, e.demo.Slug, e.issue.Item.ID)
	if err != nil || st.Flow != domain.FlowFeature || st.Current != domain.StageSolution || len(st.Stages) != 8 {
		t.Fatalf("入の viewer: %+v %v", st, err)
	}
	if _, err := e.s.ListInProgressStages(e.ctx, e.viewer, e.demo.Slug); err != nil {
		t.Errorf("入の一覧: %v", err)
	}
	if _, err := e.s.GetIssueStages(e.ctx, e.outside, e.demo.Slug, e.issue.Item.ID); errKind(err) != NotFound {
		t.Errorf("参加していない利用者: %v", err)
	}
	if _, err := e.s.GetIssueStages(e.ctx, e.editor, e.demo.Slug, e.otherIssue.Item.ID); errKind(err) != NotFound {
		t.Errorf("別のプロジェクトのイシュー: %v", err)
	}
}

// 受け入れ条件 1・2・3 を記録の経路から: 赤だけの bug は到達が赤・いまが修正。緑は直近の verify が ok で添付があるときだけで、
// 後の失敗で外れる。経路 mcp の verify を根拠にした段には self_reported が付き、cli は付かない。
func TestStagesRedGreenFromRecords(t *testing.T) {
	e := newStagesEnv(t)
	p := e.demo
	bug := e.redIssue(p, "bug", redBody)
	e.red(p, bug, "fail", "ok")
	st := e.stages(bug)
	if st.Flow != domain.FlowBug || st.Reached != domain.StageRed || st.Current != domain.StageFix {
		t.Fatalf("赤だけ: flow=%s reached=%s current=%s", st.Flow, st.Reached, st.Current)
	}
	var redID int64
	if err := e.admin.QueryRowContext(e.ctx, "SELECT id FROM issue_events WHERE issue_id = ? AND kind = 'verify_red'", bug.Row.ID).Scan(&redID); err != nil {
		t.Fatal(err)
	}
	if r := stageIn(t, st, domain.StageRed); len(r.Evidence) != 1 || r.Evidence[0].Table != "issue_events" || r.Evidence[0].ID != redID ||
		r.Evidence[0].Via != "cli" || r.Evidence[0].SelfReported {
		t.Errorf("赤の根拠: %+v（id %d）", r, redID)
	}

	// 緑: 添付の無い ok では通らず、添付の付いた ok で通る（同じテストの対照）
	e.green(p, bug)
	if g := stageIn(t, e.stages(bug), domain.StageGreen); g.Passed {
		t.Errorf("添付の無い ok で緑: %+v", g)
	}
	at := e.mustAttach(e.editor, bug, "out.txt", "PASS")
	in := e.verifyIn(p, bug, "ok", "ok")
	in.Attachments = []int64{at.ID}
	rec, err := e.s.RecordVerify(e.ctx, e.editor, p, bug.Row.ID, in, i18n.JA)
	if err != nil {
		t.Fatal(err)
	}
	_ = rec
	g := stageIn(t, e.stages(bug), domain.StageGreen)
	if !g.Passed || len(g.Evidence) != 1 || g.Evidence[0].Table != "issue_events" || g.Evidence[0].SelfReported {
		t.Fatalf("添付の付いた ok: %+v", g)
	}
	if _, err := e.s.RecordVerify(e.ctx, e.editor, p, bug.Row.ID, e.verifyIn(p, bug, "ok", "fail"), i18n.JA); err != nil {
		t.Fatal(err)
	}
	if g := stageIn(t, e.stages(bug), domain.StageGreen); g.Passed || len(g.Evidence) != 0 {
		t.Errorf("後に失敗した verify があるのに緑: %+v", g)
	}

	// 経路 mcp: 赤と緑の根拠に self_reported が付く
	mcp := e.editor
	mcp.Via = "mcp"
	bug2 := e.redIssue(p, "bug", redBody)
	if _, err := e.s.RecordVerifyRed(e.ctx, mcp, p, bug2.Row.ID, e.verifyIn(p, bug2, "fail", "fail"), i18n.JA); err != nil {
		t.Fatal(err)
	}
	at2 := e.mustAttach(e.editor, bug2, "out.txt", "PASS")
	in2 := e.verifyIn(p, bug2, "ok", "ok")
	in2.Attachments = []int64{at2.ID}
	if _, err := e.s.RecordVerify(e.ctx, mcp, p, bug2.Row.ID, in2, i18n.JA); err != nil {
		t.Fatal(err)
	}
	st2 := e.stages(bug2)
	for _, key := range []string{domain.StageRed, domain.StageGreen} {
		if s := stageIn(t, st2, key); !s.Passed || !s.Evidence[0].SelfReported || s.Evidence[0].Via != "mcp" {
			t.Errorf("mcp の %s: %+v", key, s)
		}
	}
}

// 受け入れ条件 4: approval の依頼に Web の経路で approve_choice の選択肢が回答されると設計の段を通り、根拠は回答の出来事の id。
// 別の選択肢の回答と、答えの無いまま期限が切れた依頼では通らない。
func TestStagesDesignApproval(t *testing.T) {
	e := newStagesEnv(t)
	approval := func(issue string, expires time.Time) *Decision {
		in := e.askInput(issue)
		in.Kind, in.Stage, in.ApproveChoice = domain.DecisionKindApproval, domain.DecisionStageDesign, intPtr(1)
		if !expires.IsZero() {
			in.OnTimeout, in.ExpiresAt = domain.DecisionOnTimeoutRecommended, expires
		}
		return e.ask(e.editor, in)
	}
	ok := e.newIssue(CreateInput{Type: "task"})
	d := approval(ok.Item.ID, time.Time{})
	ans, err := e.answer(web(e.editor), d.Request.ID, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	s := stageIn(t, e.stages(ok), domain.StageDesign)
	if !s.Passed || len(s.Evidence) != 1 || s.Evidence[0].Table != "decision_request_events" || s.Evidence[0].ID != ans.Request.Event.ID || s.Evidence[0].Via != "web" {
		t.Errorf("承認の選択肢（通る対照）: %+v（回答の id %d）", s, ans.Request.Event.ID)
	}

	other := e.newIssue(CreateInput{Type: "task"})
	d2 := approval(other.Item.ID, time.Time{})
	if _, err := e.answer(web(e.editor), d2.Request.ID, 2, ""); err != nil {
		t.Fatal(err)
	}
	if s := stageIn(t, e.stages(other), domain.StageDesign); s.Passed {
		t.Errorf("別の選択肢の回答で設計を通った: %+v", s)
	}

	expired := e.newIssue(CreateInput{Type: "task"})
	d3 := approval(expired.Item.ID, e.clock.Add(time.Minute))
	e.clock = e.clock.Add(2 * time.Minute)
	if got, _ := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, d3.Request.ID); got == nil || got.State != domain.DecisionStateExpired {
		t.Fatalf("期限切れの前提が崩れています: %+v", got)
	}
	if s := stageIn(t, e.stages(expired), domain.StageDesign); s.Passed {
		t.Errorf("期限切れで設計を通った: %+v", s)
	}
}

// 受け入れ条件 5: 対象のイシューを traces で指す design のイシューの承認でも設計の段を通る。指さない design の承認では通らない（対照）。
func TestStagesDesignApprovalViaTraces(t *testing.T) {
	e := newStagesEnv(t)
	target := e.newIssue(CreateInput{Type: "requirement"})
	untraced := e.newIssue(CreateInput{Type: "requirement"})
	design := e.newIssue(CreateInput{Type: "design", Traces: []string{target.Item.ID}})
	in := e.askInput(design.Item.ID)
	in.Kind, in.Stage, in.ApproveChoice = domain.DecisionKindApproval, domain.DecisionStageDesign, intPtr(2)
	d := e.ask(e.editor, in)
	ans, err := e.answer(web(e.editor), d.Request.ID, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if s := stageIn(t, e.stages(target), domain.StageDesign); !s.Passed || s.Evidence[0].ID != ans.Request.Event.ID {
		t.Errorf("traces で指す design の承認: %+v", s)
	}
	if s := stageIn(t, e.stages(untraced), domain.StageDesign); s.Passed {
		t.Errorf("指さない design の承認で通った: %+v", s)
	}
	// design のイシューの承認は、対象の解決案には数えない
	if s := stageIn(t, e.stages(target), domain.StageSolution); s.Passed {
		t.Errorf("design のイシューの依頼で解決案を通った: %+v", s)
	}
}

// 受け入れ条件 6: 着手したセッションのコミットは実装の段の根拠になり（timeline_events の id を返す）、着手の前のコミットと
// 別のセッションのコミット、In Progress を出た後のコミットはならない。
func TestStagesImplementCommits(t *testing.T) {
	e := newStagesEnv(t)
	it := e.newIssue(CreateInput{Type: "task"})
	a := inSession(e.editor, "sess-impl")
	b := inSession(e.editor, "sess-other")
	commit := func(who Actor, sha string) int64 {
		t.Helper()
		e.clock = e.clock.Add(time.Minute)
		if _, err := e.s.RecordTimelineCommits(e.ctx, who, TimelineCommitsInput{Project: e.demo.Slug, Branch: "main",
			Commits: []TimelineCommit{{SHA: sha, Subject: "変更 " + sha}}}); err != nil {
			t.Fatalf("コミット %s: %v", sha, err)
		}
		var id int64
		if err := e.admin.QueryRowContext(e.ctx, "SELECT MAX(id) FROM timeline_events WHERE kind = 'commit'").Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	commit(a, "aaaaaaa") // 着手の前
	e.clock = e.clock.Add(time.Minute)
	if _, err := e.s.SetStatus(e.ctx, a, e.demo, it.Row.ID, "In Progress", "", ""); err != nil {
		t.Fatal(err)
	}
	in := commit(a, "bbbbbbb")
	commit(b, "ccccccc") // 別のセッション
	e.clock = e.clock.Add(time.Minute)
	if _, err := e.s.SetStatus(e.ctx, a, e.demo, it.Row.ID, "Todo", "", ""); err != nil {
		t.Fatal(err)
	}
	commit(a, "ddddddd") // 出た後

	s := stageIn(t, e.stages(it), domain.StageImplement)
	if !s.Passed || len(s.Evidence) != 1 || s.Evidence[0].Table != "timeline_events" || s.Evidence[0].ID != in {
		t.Errorf("実装の根拠: %+v（期待 %d）", s, in)
	}

	// 区間は別の機能からも読めるように store に置いてある。今 In Progress でないイシューの区間も返す
	spans, err := store.InProgressSpans(e.ctx, e.admin, e.demo.ID, nil)
	if err != nil || len(spans) != 1 || spans[0].IssueID != it.Row.ID || spans[0].SessionID != "sess-impl" || spans[0].To.IsZero() {
		t.Errorf("区間: %+v %v", spans, err)
	}
}

// 受け入れ条件 7: ラベル flow:docs の task は文書と小修正の段（実装・検査・マージ）を持ち、epic は段を持たない。
// 一覧は In Progress のイシューだけを返す（Todo の task は入らない）。
func TestStagesFlowLabelAndList(t *testing.T) {
	e := newStagesEnv(t)
	docs := e.newIssue(CreateInput{Type: "task", Labels: []string{"flow:docs"}, Status: "In Progress"})
	epic := e.newIssue(CreateInput{Type: "epic", Status: "In Progress"})
	todo := e.newIssue(CreateInput{Type: "task"})
	st := e.stages(docs)
	if st.Flow != domain.FlowDocs || st.FlowSource != domain.FlowSourceLabel || len(st.Stages) != 3 ||
		st.Stages[0].Key != domain.StageImplement || st.Stages[1].Key != domain.StageCheck || st.Stages[2].Key != domain.StageMerge {
		t.Errorf("flow:docs の task: %+v", st)
	}
	if st := e.stages(epic); st.Flow != "" || len(st.Stages) != 0 || st.Current != "" {
		t.Errorf("epic: %+v", st)
	}
	if st := e.stages(todo); st.Flow != domain.FlowFeature || st.FlowSource != domain.FlowSourceType {
		t.Errorf("task の既定（対照）: %+v", st)
	}
	list, err := e.s.ListInProgressStages(e.ctx, e.viewer, e.demo.Slug)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, l := range list {
		ids = append(ids, l.Issue)
	}
	if strings.Join(ids, ",") != docs.Item.ID+","+epic.Item.ID {
		t.Errorf("一覧: %v", ids)
	}
}

// 受け入れ条件 8 を経路から: CI・PR・マージの段は available が false で根拠が空。
func TestStagesUnavailableFromService(t *testing.T) {
	e := newStagesEnv(t)
	st := e.stages(e.newIssue(CreateInput{Type: "task"}))
	n := 0
	for _, s := range st.Stages {
		switch s.Key {
		case domain.StageCI, domain.StagePR, domain.StageMerge:
			n++
			if s.Available || s.Passed || s.Evidence == nil || len(s.Evidence) != 0 {
				t.Errorf("%s: %+v", s.Key, s)
			}
		default:
			if !s.Available {
				t.Errorf("%s が available でない", s.Key)
			}
		}
	}
	if n != 3 {
		t.Errorf("源の無い段の数: %d", n)
	}
}

// 受け入れ条件 10: stages.go は読み取りだけで、書き込む呼び出しを持たない。見るのは取引（inTx）・SQL の書き込み・store の書き込み・
// service の書き込みのメソッド（名前は service の実物から拾った接頭辞）。検査が空振りしない対照として、形ごとに書き込みの
// 断片を置き、どれも検出されることを同じテストで確かめる。
func TestStagesFileHasNoWrites(t *testing.T) {
	writes := regexp.MustCompile(`\binTx\b|ExecContext|store\.(Insert|Set|Save|Upsert|Delete|Lock|Link|Mark|Update|Create|Record|Touch|Ensure|Revoke)\w*\(|` +
		`\bs\.(Ack|Acquire|Add|Answer|Append|Ask|Assign|Attach|Break|Comment|Consume|Create|End|Extend|Link|Mark|Post|Purge|Record|Recover|` +
		`Register|Release|Remove|Rename|Repair|Report|Revise|See|Send|Set|Start|Update|Withdraw|Write|mutate|setStatus|record|apply|write|` +
		`flushTimeline|endLease|thin|purge|remove|seeTimeline)\w*\(`)
	for _, frag := range []string{
		`err := s.inTx(ctx, func(tx *sql.Tx) error { return nil })`,
		`q.ExecContext(ctx, "UPDATE issues SET x = 1")`,
		`store.InsertEvent(ctx, tx, ev)`,
		`store.EnsureTimelinePostHead(ctx, s.DB, p.ID, now)`,
		`store.RecordSettingChange(ctx, tx, ch)`,
		`store.TouchSession(ctx, q, id, now)`,
		`s.SetStatus(ctx, a, p, id, "Done", "", "")`,
		`s.RecordVerify(ctx, a, p, id, in, lang)`,
		`s.recordIssueEvent(ctx, tx, e)`,
		`s.AddComment(ctx, a, p, id, text)`,
		`s.AskDecision(ctx, a, in)`,
		`s.RecordTimelineCommits(ctx, a, in)`,
		`s.Update(ctx, a, p, id, in)`,
		`s.mutate(ctx, a, p, id, fn)`,
	} {
		if !writes.MatchString(frag) {
			t.Errorf("前提が崩れています: 書き込みの断片 %q を検出できない", frag)
		}
	}
	// 読み取りの呼び出しは当たらない（対照）
	for _, frag := range []string{`s.Locate(ctx, id, p.ID)`, `s.stageFronts(ctx, p)`, `store.StageVerifies(ctx, q, ids)`, `s.memoryAccess(ctx, a, slug)`} {
		if writes.MatchString(frag) {
			t.Errorf("前提が崩れています: 読み取りの断片 %q を書き込みと見た", frag)
		}
	}
	src, err := os.ReadFile("stages.go")
	if err != nil {
		t.Fatal(err)
	}
	if m := writes.FindAllString(string(src), -1); len(m) > 0 {
		t.Errorf("stages.go に書き込みの呼び出しがある: %v", m)
	}
}

// countingQueryer は読むクエリの本数を数える（一覧の読み出しがイシューの数で増えないことを確かめる）。
// 限界: 数えるのは渡した q を通るクエリだけで、関数の中で s.DB を直に使う読み出しは数えない（いまの stagesOf は q だけを使う）。
type countingQueryer struct {
	store.Queryer
	n int
}

func (c *countingQueryer) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	c.n++
	return c.Queryer.QueryContext(ctx, q, args...)
}

func (c *countingQueryer) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	c.n++
	return c.Queryer.QueryRowContext(ctx, q, args...)
}

func (c *countingQueryer) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	c.n++
	return c.Queryer.ExecContext(ctx, q, args...)
}

// 一覧の段階は、材料の種類ごとに 1 本ずつまとめて読む。In Progress のイシューが 1 件でも 4 件でもクエリの本数は同じで、
// 一覧の結果は 1 件ずつの読み取り（GetIssueStages）と同じ判定になる。
func TestListInProgressStagesQueryCount(t *testing.T) {
	e := newDecisionEnv(t, stagesVCSOn) // PR・CI・マージの事実の読み出しも数える
	p := e.demo
	count := func() (int, []IssueStages) {
		t.Helper()
		fronts, err := e.s.stageFronts(e.ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		c := &countingQueryer{Queryer: e.s.DB}
		out, err := listInProgressStages(e.ctx, c, p, fronts)
		if err != nil {
			t.Fatal(err)
		}
		return c.n, out
	}
	// 1 件ずつに赤・緑の記録・着手・コミット・判断の依頼の回答を持たせる（どの材料のクエリも空振りしない形）
	add := func(i int) *Issue {
		t.Helper()
		it := e.redIssue(p, "bug", redBody)
		sess := inSession(e.editor, "sess-q"+strconv.Itoa(i))
		e.clock = e.clock.Add(time.Minute)
		if _, err := e.s.SetStatus(e.ctx, sess, p, it.Row.ID, "In Progress", "", ""); err != nil {
			t.Fatal(err)
		}
		e.red(p, it, "fail", "ok")
		e.green(p, it)
		e.clock = e.clock.Add(time.Minute)
		if _, err := e.s.RecordTimelineCommits(e.ctx, sess, TimelineCommitsInput{Project: p.Slug, Branch: "main",
			Commits: []TimelineCommit{{SHA: strings.Repeat(strconv.Itoa(i), 7), Subject: "変更"}}}); err != nil {
			t.Fatal(err)
		}
		d := e.ask(e.editor, e.askInput(it.Item.ID))
		if _, err := e.answer(web(e.editor), d.Request.ID, 1, ""); err != nil {
			t.Fatal(err)
		}
		e.sendStageFact(ciFact(it.Item.ID, strings.Repeat(strconv.Itoa(i), 7), store.VCSCISuccess, e.clock))
		return it
	}
	add(1)
	one, list1 := count()
	for i := 2; i <= 4; i++ {
		add(i)
	}
	four, list4 := count()
	if len(list1) != 1 || len(list4) != 4 {
		t.Fatalf("一覧の件数: %d と %d", len(list1), len(list4))
	}
	if one == 0 || one != four {
		t.Errorf("クエリの本数が件数で変わった: 1 件で %d 本・4 件で %d 本", one, four)
	}
	for _, l := range list4 {
		got, err := e.s.GetIssueStages(e.ctx, e.viewer, p.Slug, l.Issue)
		if err != nil {
			t.Fatal(err)
		}
		if got.Reached != l.Reached || got.Current != l.Current || len(got.Stages) != len(l.Stages) {
			t.Errorf("%s: 一覧 %s/%s・1 件 %s/%s", l.Issue, l.Reached, l.Current, got.Reached, got.Current)
		}
		for i := range got.Stages {
			if got.Stages[i].Passed != l.Stages[i].Passed || len(got.Stages[i].Evidence) != len(l.Stages[i].Evidence) {
				t.Errorf("%s の %s: 一覧と 1 件で違う", l.Issue, got.Stages[i].Key)
			}
		}
		// 材料が振り分けられている: 赤と修正（自分のコミット）を通る
		if l.Reached == "" || !l.Stages[0].Passed || !l.Stages[1].Passed || len(l.Stages[1].Evidence) != 1 {
			t.Errorf("%s の振り分け: %+v", l.Issue, l.Stages)
		}
		// CI の事実もイシューごとに振り分けられている（根拠は自分の 1 行）
		if ci := stageIn(t, &l, domain.StageCI); !ci.Passed || len(ci.Evidence) != 1 {
			t.Errorf("%s の CI の振り分け: %+v", l.Issue, ci)
		}
	}
}

func intPtr(n int) *int { return &n }
