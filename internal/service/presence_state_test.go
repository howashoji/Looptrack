package service

import (
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
)

// 在席の状態（presence.go の SessionStates と ProjectPresence）のテスト。土台は判断の依頼と同じ decisionEnv（時計は e.clock）。

func (e *decisionEnv) beat(a Actor, label string) {
	e.t.Helper()
	if err := e.report(a, PresenceInput{Agent: "claude-code", MachineLabel: label, Branch: "main", Directory: "repo"}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *decisionEnv) states(a Actor) []PresenceState {
	e.t.Helper()
	list, err := e.s.SessionStates(e.ctx, a, e.demo)
	if err != nil {
		e.t.Fatal(err)
	}
	return list
}

func stateOf(list []PresenceState, session string) (PresenceState, bool) {
	for _, st := range list {
		if st.SessionID == session {
			return st, true
		}
	}
	return PresenceState{}, false
}

// 未回答で期限の無い依頼を出したセッションは、在席が 15 分以内でも 16 分前でも waiting で件数 1。依頼の前は working（対照）。
// 15 分以内の行の範囲（ProjectPresence）は変わらず、その行の状態も waiting になる。
func TestPresenceStateWaitingFromDecision(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	me := inSession(e.editor, "s-wait")
	e.beat(me, "box-a")
	if st, ok := stateOf(e.states(e.viewer), "s-wait"); !ok || st.State != PresenceStateWorking || st.PendingDecisions != 0 || !st.WaitingSince.IsZero() {
		t.Fatalf("依頼の前（対照）: %+v %v", st, ok)
	}
	asked := e.clock
	e.ask(me, e.askInput(e.issue.Item.ID))
	st, ok := stateOf(e.states(e.viewer), "s-wait")
	if !ok || st.State != PresenceStateWaiting || st.PendingDecisions != 1 || !st.WaitingSince.Equal(asked) || st.NoPresence {
		t.Fatalf("15 分以内: %+v %v", st, ok)
	}
	if list, err := e.s.ProjectPresence(e.ctx, e.viewer, e.demo); err != nil || len(list) != 1 || list[0].State != PresenceStateWaiting || list[0].PendingDecisions != 1 {
		t.Fatalf("ProjectPresence の行: %+v %v", list, err)
	}
	e.clock = e.clock.Add(16 * time.Minute)
	st, ok = stateOf(e.states(e.viewer), "s-wait")
	if !ok || st.State != PresenceStateWaiting || st.PendingDecisions != 1 || st.Idle != 16*time.Minute {
		t.Fatalf("16 分前: %+v %v", st, ok)
	}
	if list, _ := e.s.ProjectPresence(e.ctx, e.viewer, e.demo); len(list) != 0 {
		t.Fatalf("15 分を過ぎた行が ProjectPresence に出た（範囲は変えない）: %+v", list)
	}
}

// 期限を過ぎた依頼は on_timeout が wait なら数え、recommended なら数えない。回答済みと取り下げ済みも数えない。
// どの場合も、数えない側を確かめる直前に数える側（対照）を確かめる。
func TestPresenceStateCountsOnlyWaitingDecisions(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	count := func(session string) int {
		t.Helper()
		st, ok := stateOf(e.states(e.viewer), session)
		if !ok {
			return -1
		}
		if (st.PendingDecisions > 0) != (st.State == PresenceStateWaiting) {
			t.Fatalf("件数と状態が合わない: %+v", st)
		}
		return st.PendingDecisions
	}
	withExpiry := func(onTimeout string) DecisionAskInput {
		in := e.askInput(e.issue.Item.ID)
		in.OnTimeout, in.ExpiresAt = onTimeout, e.clock.Add(time.Hour)
		return in
	}
	wait, rec := inSession(e.editor, "s-to-wait"), inSession(e.editor, "s-to-rec")
	e.beat(wait, "box-w")
	e.beat(rec, "box-r")
	e.ask(wait, withExpiry(domain.DecisionOnTimeoutWait))
	e.ask(rec, withExpiry(domain.DecisionOnTimeoutRecommended))
	if count("s-to-wait") != 1 || count("s-to-rec") != 1 {
		t.Fatalf("期限前はどちらも数える（対照）: wait=%d rec=%d", count("s-to-wait"), count("s-to-rec"))
	}
	e.clock = e.clock.Add(time.Hour) // 期限ちょうどは過ぎたと数える
	if n := count("s-to-wait"); n != 1 {
		t.Errorf("期限切れの wait: %d", n)
	}
	if n := count("s-to-rec"); n != 0 {
		t.Errorf("期限切れの recommended: %d", n)
	}

	ans, wd := inSession(e.editor, "s-answered"), inSession(e.editor, "s-withdrawn")
	e.beat(ans, "box-a")
	e.beat(wd, "box-d")
	da, dw := e.ask(ans, e.askInput(e.issue.Item.ID)), e.ask(wd, e.askInput(e.issue.Item.ID))
	if count("s-answered") != 1 || count("s-withdrawn") != 1 {
		t.Fatal("回答・取り下げの前は数える（対照）")
	}
	if _, err := e.answer(web(e.editor), da.Request.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.withdraw(wd, dw.Request.ID); err != nil {
		t.Fatal(err)
	}
	if n := count("s-answered"); n != 0 {
		t.Errorf("回答済み: %d", n)
	}
	if n := count("s-withdrawn"); n != 0 {
		t.Errorf("取り下げ済み: %d", n)
	}
}

// 依頼の無いセッションは 15 分以内で working、15 分を超え 24 時間以内で stopped、24 時間を超えたら出ない。Idle は最後の送信からの長さ。
func TestPresenceStateWorkingStoppedWindow(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	me := inSession(e.editor, "s-idle")
	e.beat(me, "box-i")
	check := func(after time.Duration, want string) {
		t.Helper()
		e.clock = e.clock.Add(after)
		st, ok := stateOf(e.states(e.viewer), "s-idle")
		if want == "" {
			if ok {
				t.Fatalf("24 時間を超えても出た: %+v", st)
			}
			return
		}
		if !ok || st.State != want || st.NoPresence {
			t.Fatalf("%s のはず: %+v %v", want, st, ok)
		}
	}
	check(PresenceActive, PresenceStateWorking)
	check(time.Second, PresenceStateStopped)
	if st, _ := stateOf(e.states(e.viewer), "s-idle"); st.Idle != PresenceActive+time.Second {
		t.Errorf("Idle: %v", st.Idle)
	}
	check(PresenceStopWindow-PresenceActive-time.Second, PresenceStateStopped) // ちょうど 24 時間はまだ出る
	check(time.Second, "")
}

// 在席の行が無いセッション（MCP の接続 ID）から出した依頼は、依頼の利用者・端末のラベル・セッションから作った行として waiting で出る。
// 在席を送ったセッション（対照）は NoPresence にならない。
func TestPresenceStateFromDecisionWithoutPresence(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	mcp := inSession(e.editor, "mcp-conn:abc")
	mcp.Via = "mcp"
	in := e.askInput(e.issue.Item.ID)
	in.MachineLabel = "box-m"
	e.ask(mcp, in)
	hooked := inSession(e.editor, "s-hooked")
	e.beat(hooked, "box-h")
	list := e.states(e.viewer)
	st, ok := stateOf(list, "mcp-conn:abc")
	if !ok || st.State != PresenceStateWaiting || !st.NoPresence || st.PendingDecisions != 1 || st.UserLogin != "ed" || st.MachineLabel != "box-m" || st.Idle != 0 {
		t.Fatalf("依頼から作った行: %+v %v", st, ok)
	}
	if h, ok := stateOf(list, "s-hooked"); !ok || h.NoPresence {
		t.Fatalf("在席のある行（対照）: %+v %v", h, ok)
	}
}

// 並びは waiting（WaitingSince の古い順）・working（新しい順）・stopped（新しい順）。
func TestPresenceStateOrder(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	stopped1, stopped2 := inSession(e.editor, "stop-old"), inSession(e.viewer, "stop-new")
	e.beat(stopped1, "b1")
	e.clock = e.clock.Add(time.Minute)
	e.beat(stopped2, "b2")
	e.clock = e.clock.Add(20 * time.Minute)
	waitOld := inSession(e.editor, "wait-old")
	e.beat(waitOld, "b3")
	e.ask(waitOld, e.askInput(e.issue.Item.ID))
	e.clock = e.clock.Add(time.Minute)
	work1 := inSession(e.viewer, "work-old")
	e.beat(work1, "b4")
	e.clock = e.clock.Add(time.Minute)
	waitNew := inSession(e.editor2, "wait-new")
	e.beat(waitNew, "b5")
	e.ask(waitNew, e.askInput(e.issue.Item.ID))
	e.clock = e.clock.Add(time.Minute)
	work2 := inSession(e.editor2, "work-new")
	e.beat(work2, "b6")
	e.beat(waitOld, "b3") // 返答待ちは在席を送り続けても waiting のまま、依頼の古い順に並ぶ

	want := []string{"wait-old", "wait-new", "work-new", "work-old", "stop-new", "stop-old"}
	list := e.states(e.viewer)
	if len(list) != len(want) {
		t.Fatalf("行数: %d %+v", len(list), list)
	}
	for i, w := range want {
		if list[i].SessionID != w {
			t.Errorf("%d 番目: %s（%s）, want %s", i, list[i].SessionID, list[i].State, w)
		}
	}
}

// 上限の行数は waiting と working から先に埋め、stopped は残りに入る。
func TestOrderSessionStatesCap(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	var all []PresenceState
	for i := range 3 {
		st := PresenceState{State: PresenceStateStopped}
		st.UserID, st.SessionID, st.LastSeenAt = int64(i+1), "stop", now.Add(-time.Hour*time.Duration(i+1))
		all = append(all, st)
	}
	for i := range 2 {
		st := PresenceState{State: PresenceStateWorking}
		st.UserID, st.SessionID, st.LastSeenAt = int64(i+1), "work", now.Add(-time.Minute*time.Duration(i+1))
		all = append(all, st)
	}
	got := orderSessionStates(all, 3)
	if len(got) != 3 || got[0].State != PresenceStateWorking || got[1].State != PresenceStateWorking || got[2].State != PresenceStateStopped || got[2].UserID != 1 {
		t.Fatalf("上限 3: %+v", got)
	}
	if got := orderSessionStates(all, 10); len(got) != 5 {
		t.Fatalf("上限より少なければ全部（対照）: %d", len(got))
	}
}

// 24 時間より前に在席を送り、依頼が未回答のまま残っているセッションは、残っている在席の行（端末のラベル・経過時間）で waiting に出る。
// 24 時間以内に在席を送った返答待ち（対照）も同じく在席の行で出る。
func TestPresenceStateWaitingWithOldPresence(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	old, recent := inSession(e.editor, "s-old"), inSession(e.editor, "s-recent")
	e.beat(old, "box-old")
	in := e.askInput(e.issue.Item.ID)
	in.MachineLabel = "box-asked"
	e.ask(old, in)
	e.clock = e.clock.Add(PresenceStopWindow + time.Hour)
	e.beat(recent, "box-recent")
	e.ask(recent, in)
	list := e.states(e.viewer)
	r, ok := stateOf(list, "s-recent")
	if !ok || r.State != PresenceStateWaiting || r.NoPresence || r.MachineLabel != "box-recent" {
		t.Fatalf("24 時間以内の返答待ち（対照）: %+v %v", r, ok)
	}
	o, ok := stateOf(list, "s-old")
	if !ok || o.State != PresenceStateWaiting || o.NoPresence || o.MachineLabel != "box-old" || o.Idle != PresenceStopWindow+time.Hour {
		t.Fatalf("24 時間より前の在席の返答待ち: %+v %v", o, ok)
	}
}
