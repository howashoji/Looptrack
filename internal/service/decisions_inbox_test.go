package service

import (
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
)

// 受信箱（decisions_inbox.go）のテスト。土台は decisionEnv（demo の editor は ed と ed2、viewer は vi）。

func (e *decisionEnv) createIssue(title string, blockedBy ...string) string {
	e.t.Helper()
	it, err := e.s.Create(e.ctx, e.editor, e.demo, CreateInput{Title: title, BlockedBy: blockedBy}, i18n.JA)
	if err != nil {
		e.t.Fatalf("起票 %s: %v", title, err)
	}
	return it.Item.ID
}

func inboxIDs(items []DecisionInboxItem) []int64 {
	out := []int64{}
	for _, it := range items {
		out = append(out, it.Request.ID)
	}
	return out
}

func sameIDs(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// 並び: 止めているイシューの数（blocked_by を逆にたどり、クローズしたものは数えない）の多い順、同じ数なら待っている時間の長い順。
// 自分が回答者の依頼は Mine、ほかの人が回答者の依頼は Others に分かれ、回答済み・取り下げは出ない（同じテストに出る側の対照）。
func TestDecisionInboxOrderAndTables(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	me := inSession(e.editor, "sess-a")
	a, b := e.issue.Item.ID, e.issue2.Item.ID
	c := e.createIssue("A を待つ", a)
	e.createIssue("C を待つ", c) // A から 2 段たどる
	closedWaiter := e.createIssue("A を待っていたがやめた", a)
	e.createIssue("やめたものを待つ", closedWaiter) // クローズしたイシューの先はたどらない
	row, err := e.s.Locate(e.ctx, closedWaiter, e.demo.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetStatus(e.ctx, e.editor, e.demo, row.ID, "Canceled", "やめます", ""); err != nil {
		t.Fatal(err)
	}
	e.createIssue("B を待つ", b)
	g, h := e.createIssue("単独 G"), e.createIssue("単独 H")

	base := e.clock
	reqH := e.ask(me, e.askInput(h)).Request.ID // 数 1・後から待ち始めた（id は小さい）
	e.clock = base.Add(-time.Hour)
	reqG := e.ask(me, e.askInput(g)).Request.ID // 数 1・1 時間長く待っている（id は大きい）
	e.clock = base
	reqA := e.ask(me, e.askInput(a)).Request.ID // 数 3（A・C・C を待つもの）
	reqB := e.ask(me, e.askInput(b)).Request.ID // 数 2
	toEd2 := e.askInput(g)
	toEd2.Answerer = "ed2"
	reqOther := e.ask(me, toEd2).Request.ID
	answered := e.ask(me, e.askInput(g)).Request.ID
	withdrawn := e.ask(me, e.askInput(g)).Request.ID
	if _, err := e.answer(web(e.editor), answered, 1, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.withdraw(me, withdrawn); err != nil {
		t.Fatal(err)
	}

	box, err := e.s.DecisionInbox(e.ctx, e.editor, e.demo.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int64{reqA, reqB, reqG, reqH}; !sameIDs(inboxIDs(box.Mine), want) {
		t.Errorf("自分の表の並び: %v（%v のはず）", inboxIDs(box.Mine), want)
	}
	counts := map[int64]int{}
	for _, it := range box.Mine {
		counts[it.Request.ID] = it.Blocking
	}
	if counts[reqA] != 3 || counts[reqB] != 2 || counts[reqG] != 1 || counts[reqH] != 1 {
		t.Errorf("止めている数: %v", counts)
	}
	if !sameIDs(inboxIDs(box.Others), []int64{reqOther}) {
		t.Errorf("ほかの人の表: %v（%d だけのはず）", inboxIDs(box.Others), reqOther)
	}
	if !box.RequestsOn || box.Truncated {
		t.Errorf("入のプロジェクト: on=%v truncated=%v", box.RequestsOn, box.Truncated)
	}
	// 回答者の側から見ると、表が入れ替わる
	box2, err := e.s.DecisionInbox(e.ctx, e.editor2, e.demo.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if !sameIDs(inboxIDs(box2.Mine), []int64{reqOther}) || len(box2.Others) != 4 {
		t.Errorf("ed2 の受信箱: mine=%v others=%v", inboxIDs(box2.Mine), inboxIDs(box2.Others))
	}
	// viewer も読める（答えられるかは AnswerDecision が決める）
	if _, err := e.s.DecisionInbox(e.ctx, e.viewer, e.demo.Slug); err != nil {
		t.Errorf("viewer の受信箱: %v", err)
	}
	// 参加していない利用者には見せない
	if _, err := e.s.DecisionInbox(e.ctx, e.outside, e.demo.Slug); errKind(err) != NotFound {
		t.Errorf("参加していない利用者: %v", err)
	}
}

// 依頼を出したセッションの状態は表示にだけ添え、並びを変えない。数の多い依頼のセッションを working（在席を送り、返答待ちの依頼は
// 推奨で進む期限切れだけ）、数の少ない依頼のセッションを waiting にしても、数の多い依頼が先のまま（状態で並べると waiting が先に来る）。
// 対照として、2 つの状態が実際に違って添えられていることを同じテストで確かめる。
func TestDecisionInboxSessionStateIsDisplayOnly(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	e.createIssue("A を待つ", e.issue.Item.ID)
	in := e.askInput(e.issue.Item.ID)
	in.OnTimeout, in.ExpiresAt = domain.DecisionOnTimeoutRecommended, e.clock.Add(time.Minute)
	many := e.ask(inSession(e.editor, "sess-many"), in).Request.ID
	e.clock = e.clock.Add(2 * time.Minute)
	few := e.ask(inSession(e.editor, "sess-few"), e.askInput(e.issue2.Item.ID)).Request.ID
	if err := e.s.ReportPresence(e.ctx, inSession(e.editor, "sess-many"), PresenceInput{Project: e.demo.Slug, MachineLabel: "box-many"}); err != nil {
		t.Fatal(err)
	}
	box, err := e.s.DecisionInbox(e.ctx, e.editor, e.demo.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if !sameIDs(inboxIDs(box.Mine), []int64{many, few}) {
		t.Fatalf("並び: %v（%d, %d のはず）", inboxIDs(box.Mine), many, few)
	}
	if s := box.Mine[0].Session; s == nil || s.State != PresenceStateWorking || s.MachineLabel != "box-many" {
		t.Errorf("数の多い依頼のセッション: %+v（working のはず）", s)
	}
	if s := box.Mine[1].Session; s == nil || s.State != PresenceStateWaiting || !s.NoPresence {
		t.Errorf("数の少ない依頼のセッション: %+v（在席の無い waiting のはず）", s)
	}
}

// 期限切れでまだ答えていない依頼も並ぶ（答えられるため）。切のプロジェクトでも残っている依頼は並び、RequestsOn が false になる。
func TestDecisionInboxExpiredAndRulesOff(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	in := e.askInput(e.issue.Item.ID)
	in.OnTimeout, in.ExpiresAt = domain.DecisionOnTimeoutRecommended, e.clock.Add(time.Minute)
	expired := e.ask(e.editor, in).Request.ID
	pending := e.ask(e.editor, e.askInput(e.issue2.Item.ID)).Request.ID
	e.clock = e.clock.Add(2 * time.Minute)
	e.setRules("")
	box, err := e.s.DecisionInbox(e.ctx, e.editor, e.demo.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if box.RequestsOn {
		t.Error("切のプロジェクトで RequestsOn が true")
	}
	states := map[int64]string{}
	for _, it := range box.Mine {
		states[it.Request.ID] = it.State
	}
	if states[expired] != domain.DecisionStateExpired || states[pending] != domain.DecisionStatePending || len(states) != 2 {
		t.Errorf("切のプロジェクトの受信箱: %v", states)
	}
}
