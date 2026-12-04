package domain

import (
	"testing"
	"time"
)

var stageT0 = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func stageAt(min int) time.Time { return stageT0.Add(time.Duration(min) * time.Minute) }

func stageOf(t *testing.T, rep StageReport, key string) StageResult {
	t.Helper()
	for _, s := range rep.Stages {
		if s.Key == key {
			return s
		}
	}
	t.Fatalf("段 %s が無い: %+v", key, rep.Stages)
	return StageResult{}
}

// 工程の型はイシューの型の既定で決まり、ラベル flow:<型> が上書きする。epic はラベルがあっても段を持たない。
func TestFlowOf(t *testing.T) {
	for _, c := range []struct {
		typ    string
		labels []string
		flow   string
		source string
	}{
		{"bug", nil, FlowBug, FlowSourceType},
		{"test", nil, FlowBug, FlowSourceType},
		{"requirement", nil, FlowFeature, FlowSourceType},
		{"task", nil, FlowFeature, FlowSourceType},
		{"design", nil, FlowDocs, FlowSourceType},
		{"epic", nil, "", FlowSourceType},
		{"task", []string{"api", "flow:docs"}, FlowDocs, FlowSourceLabel},
		{"bug", []string{"flow:irreversible", "flow:feature"}, FlowIrreversible, FlowSourceLabel},
		{"task", []string{"flow:unknown"}, FlowFeature, FlowSourceType}, // 知らない値は上書きしない
		{"epic", []string{"flow:feature"}, "", FlowSourceType},
	} {
		if f, s := FlowOf(c.typ, c.labels); f != c.flow || s != c.source {
			t.Errorf("%s %v: %q %q（期待 %q %q）", c.typ, c.labels, f, s, c.flow, c.source)
		}
	}
}

// 受け入れ条件 7 の段の並び: flow:docs の task は文書と小修正（実装・検査・マージ）、epic は段を持たない（対照に task の既定）。
func TestDeriveStagesFlowStages(t *testing.T) {
	keys := func(rep StageReport) []string {
		var out []string
		for _, s := range rep.Stages {
			out = append(out, s.Key)
		}
		return out
	}
	f, src := FlowOf("task", []string{"flow:docs"})
	if got := keys(DeriveStages(f, src, StageMaterial{})); len(got) != 3 || got[0] != StageImplement || got[1] != StageCheck || got[2] != StageMerge {
		t.Errorf("flow:docs の task: %v", got)
	}
	f, src = FlowOf("epic", nil)
	if rep := DeriveStages(f, src, StageMaterial{}); len(rep.Stages) != 0 || rep.Current != "" || rep.Reached != "" {
		t.Errorf("epic: %+v", rep)
	}
	f, src = FlowOf("task", nil)
	if got := keys(DeriveStages(f, src, StageMaterial{})); len(got) != 8 || got[0] != StageSolution {
		t.Errorf("task の既定（対照）: %v", got)
	}
}

// 受け入れ条件 1: 赤の記録（verify_red の fail か timeout）だけがある bug は、到達した段が赤・いまの段が修正で、根拠は issue_events の id。
// 対照: 赤の記録が ok と skipped だけなら赤を通らない。
func TestDeriveStagesRedOnly(t *testing.T) {
	for _, st := range []string{"fail", "timeout"} {
		rep := DeriveStages(FlowBug, FlowSourceType, StageMaterial{Verifies: []StageVerify{
			{EventID: 41, Red: true, At: stageAt(1), Via: "cli", Statuses: []string{"ok", st}},
		}})
		if rep.Reached != StageRed || rep.Current != StageFix {
			t.Errorf("%s: reached=%q current=%q", st, rep.Reached, rep.Current)
		}
		red := stageOf(t, rep, StageRed)
		if !red.Passed || len(red.Evidence) != 1 || red.Evidence[0].Table != StageTableIssueEvents || red.Evidence[0].ID != 41 ||
			red.Evidence[0].Via != "cli" || !red.Evidence[0].At.Equal(stageAt(1)) || red.Evidence[0].SelfReported {
			t.Errorf("%s: 赤の根拠 %+v", st, red)
		}
	}
	rep := DeriveStages(FlowBug, FlowSourceType, StageMaterial{Verifies: []StageVerify{
		{EventID: 42, Red: true, At: stageAt(1), Via: "cli", Statuses: []string{"ok", "skipped"}},
	}})
	if rep.Reached != "" || rep.Current != StageRed || stageOf(t, rep, StageRed).Passed {
		t.Errorf("赤の無い verify_red（対照）: %+v", rep)
	}
}

// 受け入れ条件 2: 直近の verify が ok で attachments が空でなければ緑を通り、その後に失敗した verify があると外れる。
// 添付の無い ok と、verify_red の後置きは緑の判定を変えない。
func TestDeriveStagesGreen(t *testing.T) {
	ok := StageVerify{EventID: 50, At: stageAt(2), Via: "cli", OK: true, Statuses: []string{"ok"}, Attachments: 1}
	rep := DeriveStages(FlowBug, FlowSourceType, StageMaterial{Verifies: []StageVerify{ok}})
	g := stageOf(t, rep, StageGreen)
	if !g.Passed || len(g.Evidence) != 1 || g.Evidence[0].ID != 50 || g.Evidence[0].Table != StageTableIssueEvents {
		t.Errorf("緑（通る対照）: %+v", g)
	}
	failed := StageVerify{EventID: 51, At: stageAt(3), Via: "cli", OK: false, Statuses: []string{"fail"}}
	if g := stageOf(t, DeriveStages(FlowBug, FlowSourceType, StageMaterial{Verifies: []StageVerify{ok, failed}}), StageGreen); g.Passed || len(g.Evidence) != 0 {
		t.Errorf("後に失敗した verify があるのに緑: %+v", g)
	}
	noAttach := ok
	noAttach.EventID, noAttach.Attachments = 52, 0
	if g := stageOf(t, DeriveStages(FlowBug, FlowSourceType, StageMaterial{Verifies: []StageVerify{noAttach}}), StageGreen); g.Passed {
		t.Errorf("添付の無い ok で緑: %+v", g)
	}
	red := StageVerify{EventID: 53, Red: true, At: stageAt(4), Via: "cli", Statuses: []string{"fail"}}
	if g := stageOf(t, DeriveStages(FlowBug, FlowSourceType, StageMaterial{Verifies: []StageVerify{ok, red}}), StageGreen); !g.Passed || g.Evidence[0].ID != 50 {
		t.Errorf("後の verify_red で緑が外れた: %+v", g)
	}
	// 文書と小修正の検査、取り返しのつかない操作の確認も同じ証跡で通る
	for _, c := range []struct{ flow, key string }{{FlowDocs, StageCheck}, {FlowIrreversible, StageConfirm}, {FlowFeature, StageGreen}} {
		if s := stageOf(t, DeriveStages(c.flow, FlowSourceType, StageMaterial{Verifies: []StageVerify{ok}}), c.key); !s.Passed {
			t.Errorf("%s の %s: %+v", c.flow, c.key, s)
		}
	}
}

// 受け入れ条件 3: 経路 mcp の verify（と detail の印）を根拠にした段には self_reported が付く。経路 cli は付かない（対照）。
func TestDeriveStagesSelfReported(t *testing.T) {
	for _, c := range []struct {
		via  string
		mark bool
		want bool
	}{{"mcp", false, true}, {"cli", true, true}, {"cli", false, false}} {
		m := StageMaterial{Verifies: []StageVerify{
			{EventID: 60, Red: true, At: stageAt(1), Via: c.via, SelfReported: c.mark, Statuses: []string{"fail"}},
			{EventID: 61, At: stageAt(2), Via: c.via, SelfReported: c.mark, OK: true, Statuses: []string{"ok"}, Attachments: 2},
		}}
		rep := DeriveStages(FlowBug, FlowSourceType, m)
		for _, key := range []string{StageRed, StageGreen} {
			s := stageOf(t, rep, key)
			if !s.Passed || s.Evidence[0].SelfReported != c.want {
				t.Errorf("%s（印 %v）の %s: %+v", c.via, c.mark, key, s)
			}
		}
	}
}

// 受け入れ条件 4 の規則: approval の依頼に Web の経路で approve_choice が回答されると設計の段を通る。別の選択肢・取り下げ・
// 人の経路（Web と prompt）以外・kind decision・別の段は通らない。解決案は対象のイシュー自身の kind decision の回答だけで通る。
func TestDeriveStagesApproval(t *testing.T) {
	approved := StageDecision{Own: true, Kind: DecisionKindApproval, Stage: DecisionStageDesign, ApproveChoice: 1, HasApproveChoice: true,
		EventID: 70, Action: DecisionActionAnswer, Choice: 1, HasChoice: true, Via: "web", At: stageAt(5)}
	rep := DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{approved}})
	d := stageOf(t, rep, StageDesign)
	if !d.Passed || len(d.Evidence) != 1 || d.Evidence[0].Table != StageTableDecisionEvents || d.Evidence[0].ID != 70 || d.Evidence[0].Via != "web" {
		t.Errorf("承認（通る対照）: %+v", d)
	}
	for name, mut := range map[string]func(*StageDecision){
		"別の選択肢":        func(x *StageDecision) { x.Choice = 2 },
		"選択肢の無い回答":     func(x *StageDecision) { x.Choice, x.HasChoice = 0, false },
		"取り下げ":         func(x *StageDecision) { x.Action = DecisionActionWithdraw },
		"人の経路でない mcp":  func(x *StageDecision) { x.Via = "mcp" },
		"人の経路でない api":  func(x *StageDecision) { x.Via = "api" },
		"人の経路でない cli":  func(x *StageDecision) { x.Via = "cli" },
		"kind が判断":     func(x *StageDecision) { x.Kind = DecisionKindDecision },
		"段が計画":         func(x *StageDecision) { x.Stage = DecisionStagePlan },
		"承認の選択肢が無い":    func(x *StageDecision) { x.HasApproveChoice = false },
		"出来事が無い（期限切れ）": func(x *StageDecision) { x.EventID, x.Action = 0, "" },
	} {
		x := approved
		mut(&x)
		if d := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{x}}), StageDesign); d.Passed {
			t.Errorf("%s で設計の段を通った: %+v", name, d)
		}
	}
	// 質問のツールの答えを hook が送った経路 prompt の承認も、Web と同じく設計の段に数える
	viaPrompt := approved
	viaPrompt.Via = "prompt"
	if d := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{viaPrompt}}), StageDesign); !d.Passed ||
		d.Evidence[0].Via != "prompt" {
		t.Errorf("経路 prompt の承認: %+v", d)
	}
	// traces で指す design のイシューの承認（Own が false）も設計の段に数える
	other := approved
	other.Own = false
	if d := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{other}}), StageDesign); !d.Passed {
		t.Errorf("design のイシューの承認: %+v", d)
	}
	// 解決案: 自身の kind decision の回答で通り、他のイシューの回答では通らない
	sol := StageDecision{Own: true, Kind: DecisionKindDecision, EventID: 71, Action: DecisionActionAnswer, Choice: 2, HasChoice: true, Via: "web", At: stageAt(1)}
	if s := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{sol}}), StageSolution); !s.Passed || s.Evidence[0].ID != 71 {
		t.Errorf("解決案: %+v", s)
	}
	sol.Own = false
	if s := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{sol}}), StageSolution); s.Passed {
		t.Errorf("他のイシューの回答で解決案を通った: %+v", s)
	}
	// 計画の段は stage plan の承認で通る
	plan := approved
	plan.Stage = DecisionStagePlan
	if s := stageOf(t, DeriveStages(FlowIrreversible, FlowSourceLabel, StageMaterial{Decisions: []StageDecision{plan}}), StagePlan); !s.Passed {
		t.Errorf("計画: %+v", s)
	}
}

// 受け入れ条件 8: vcs.facts が切（VCSEnabled が false）なら CI・PR・マージの段は、実行の段はいつも、available が false で根拠が空
// （材料があっても通らない）。対照に赤は available。入にしたときは TestDeriveStagesVCS。
func TestDeriveStagesUnavailable(t *testing.T) {
	m := StageMaterial{
		Verifies: []StageVerify{{EventID: 80, At: stageAt(1), Via: "cli", OK: true, Statuses: []string{"ok"}, Attachments: 1}},
		Commits:  []StageCommit{{EventID: 81, At: stageAt(2), Via: "cli", SHA: "abc1234"}},
		VCS: []StageVCSFact{{EventID: 82, Kind: VCSKindCI, HeadSHA: "abc1234", CIState: VCSCISuccess, Source: "gh", Via: "cli", ObservedAt: stageAt(3)},
			{EventID: 83, Kind: VCSKindPRMerged, Source: "gh", Via: "cli", ObservedAt: stageAt(3)}},
	}
	for _, flow := range FlowTypes {
		for _, s := range DeriveStages(flow, FlowSourceType, m).Stages {
			want := s.Key != StageCI && s.Key != StagePR && s.Key != StageMerge && s.Key != StageExecute
			if s.Available != want {
				t.Errorf("%s の %s: available=%v", flow, s.Key, s.Available)
			}
			if !s.Available && (s.Passed || s.Evidence == nil || len(s.Evidence) != 0) {
				t.Errorf("%s の %s: 源の無い段に根拠 %+v", flow, s.Key, s)
			}
		}
	}
	// いまの段は源の無い段でも順に見て最初に通っていないもの（緑まで通った bug は ci）
	m.Verifies = append([]StageVerify{{EventID: 79, Red: true, At: stageT0, Via: "cli", Statuses: []string{"fail"}}}, m.Verifies...)
	if rep := DeriveStages(FlowBug, FlowSourceType, m); rep.Current != StageCI || rep.Reached != StageGreen {
		t.Errorf("緑まで通った bug: current=%q reached=%q", rep.Current, rep.Reached)
	}
}

// 着手の区間: In Progress にした時点から出た時点まで。In Progress のまま別のセッションが着手し直すと前の区間を閉じる。
// 受け入れ条件 6 の規則: 着手したセッションのコミットだけが区間に入り、着手の前・別のセッション・別の利用者・出た後は入らない。
func TestInProgressSpansAndCommits(t *testing.T) {
	ts := []InProgressTransition{
		{EventID: 1, IssueID: 7, At: stageAt(0), ToStatus: "Todo", UserID: 1, SessionID: "s-a"},
		{EventID: 2, IssueID: 7, At: stageAt(10), ToStatus: "In Progress", UserID: 1, SessionID: "s-a"},
		{EventID: 3, IssueID: 8, At: stageAt(11), ToStatus: "In Progress", UserID: 2, SessionID: "s-x"},
		{EventID: 4, IssueID: 7, At: stageAt(20), ToStatus: "In Progress", UserID: 1, SessionID: "", LinkedSessionID: "s-m"},
		{EventID: 5, IssueID: 7, At: stageAt(30), ToStatus: "In Review", UserID: 1, SessionID: "s-m"},
	}
	spans := InProgressSpans(ts)
	if len(spans) != 3 {
		t.Fatalf("区間: %+v", spans)
	}
	if s := spans[0]; s.IssueID != 7 || s.StartEventID != 2 || !s.From.Equal(stageAt(10)) || !s.To.Equal(stageAt(20)) || s.SessionID != "s-a" {
		t.Errorf("1 つ目: %+v", s)
	}
	if s := spans[1]; s.IssueID != 8 || !s.To.IsZero() {
		t.Errorf("続いている区間: %+v", s)
	}
	if s := spans[2]; s.StartEventID != 4 || s.LinkedSessionID != "s-m" || !s.To.Equal(stageAt(30)) {
		t.Errorf("引き取った区間: %+v", s)
	}
	var mine []InProgressSpan
	for _, s := range spans {
		if s.IssueID == 7 {
			mine = append(mine, s)
		}
	}
	commits := []StageCommit{
		{EventID: 100, UserID: 1, Session: "s-a", At: stageAt(5)},  // 着手の前
		{EventID: 101, UserID: 1, Session: "s-a", At: stageAt(10)}, // 着手の時刻ちょうど（含む）
		{EventID: 102, UserID: 1, Session: "s-b", At: stageAt(12)}, // 別のセッション
		{EventID: 103, UserID: 2, Session: "s-a", At: stageAt(13)}, // 別の利用者が同じセッション ID を名乗った
		{EventID: 104, UserID: 1, Session: "s-a", At: stageAt(20)}, // 引き取られた時刻（含まない）
		{EventID: 105, UserID: 1, Session: "s-m", At: stageAt(25)}, // 会話に結んだ値で当たる
		{EventID: 106, UserID: 1, Session: "s-m", At: stageAt(30)}, // 出た時刻（含まない）
		{EventID: 107, UserID: 2, Session: "s-x", At: stageAt(40)}, // 別のイシューの区間
	}
	got := CommitsInSpans(mine, commits)
	if len(got) != 2 || got[0].EventID != 101 || got[1].EventID != 105 {
		t.Errorf("結んだコミット: %+v", got)
	}
}

// 承認を数える元は、対象自身と対象を traces で指す design のイシューだけ（traces で指す task・指さない design は入らない）。
func TestApprovalSources(t *testing.T) {
	issues := []Issue{
		{ID: "AB-0001", Type: "task"},
		{ID: "AB-0002", Type: "design", Traces: []string{"ab-0001"}},
		{ID: "AB-0003", Type: "task", Traces: []string{"AB-0001"}},
		{ID: "AB-0004", Type: "design", Traces: []string{"AB-0009"}},
		{ID: "AB-0005", Type: "design", Traces: []string{"AB-0009", "AB-0001"}},
	}
	got := ApprovalSources("AB-0001", issues)
	if len(got) != 3 || got[0] != "AB-0001" || got[1] != "AB-0002" || got[2] != "AB-0005" {
		t.Errorf("元: %v", got)
	}
}

// 段が solution の approval に承認の選択肢が Web で回答されると解決案の段を通り、別の選択肢の回答では通らない（同じテストの対照）。
// traces で指す design のイシューの solution の承認は、対象の解決案に数えない。
func TestDeriveStagesSolutionApproval(t *testing.T) {
	ok := StageDecision{Own: true, Kind: DecisionKindApproval, Stage: DecisionStageSolution, ApproveChoice: 2, HasApproveChoice: true,
		EventID: 90, Action: DecisionActionAnswer, Choice: 2, HasChoice: true, Via: "web", At: stageAt(1)}
	s := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{ok}}), StageSolution)
	if !s.Passed || len(s.Evidence) != 1 || s.Evidence[0].ID != 90 || s.Evidence[0].Table != StageTableDecisionEvents {
		t.Errorf("solution の承認（通る対照）: %+v", s)
	}
	other := ok
	other.Choice = 1
	if s := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{other}}), StageSolution); s.Passed {
		t.Errorf("別の選択肢で解決案を通った: %+v", s)
	}
	traced := ok
	traced.Own = false
	if s := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{traced}}), StageSolution); s.Passed {
		t.Errorf("design のイシューの solution の承認で通った: %+v", s)
	}
	// kind decision の回答と並ぶと、根拠は出来事の ID の順に両方並ぶ
	dec := StageDecision{Own: true, Kind: DecisionKindDecision, EventID: 95, Action: DecisionActionAnswer, Choice: 1, HasChoice: true, Via: "web", At: stageAt(2)}
	s = stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{dec, ok}}), StageSolution)
	if len(s.Evidence) != 2 || s.Evidence[0].ID != 90 || s.Evidence[1].ID != 95 {
		t.Errorf("両方の根拠: %+v", s)
	}
	// 段が solution の approval は設計の段には数えない
	if d := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{ok}}), StageDesign); d.Passed {
		t.Errorf("solution の承認で設計を通った: %+v", d)
	}
}

// 承認の根拠は出来事の ID の順に並ぶ（材料が traces で指す design のイシューの依頼を先に並べていても）。
func TestDeriveStagesApprovalEvidenceOrder(t *testing.T) {
	ap := func(own bool, id int64) StageDecision {
		return StageDecision{Own: own, Kind: DecisionKindApproval, Stage: DecisionStageDesign, ApproveChoice: 1, HasApproveChoice: true,
			EventID: id, Action: DecisionActionAnswer, Choice: 1, HasChoice: true, Via: "web", At: stageAt(int(id))}
	}
	d := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, StageMaterial{Decisions: []StageDecision{ap(true, 30), ap(false, 10), ap(false, 20)}}), StageDesign)
	if len(d.Evidence) != 3 || d.Evidence[0].ID != 10 || d.Evidence[1].ID != 20 || d.Evidence[2].ID != 30 {
		t.Errorf("承認の根拠の並び: %+v", d.Evidence)
	}
}

// CI・PR・マージの段（vcs.facts が入）: CI は読んだ時刻で最後の CI の行が success のときだけその 1 行を根拠にし、PR は pr_open と
// pr_merged、マージは pr_merged と merge の行を ID の順に根拠にする。根拠の表は issue_vcs_events で出どころを持つ。
// 切にすると同じ材料で available が false に戻る（対照）。実行の段は入でも available にならない。
func TestDeriveStagesVCS(t *testing.T) {
	ci := func(id int64, sha, state string, at int) StageVCSFact {
		return StageVCSFact{EventID: id, Kind: VCSKindCI, HeadSHA: sha, CIState: state, Source: "gh", Via: "cli", ObservedAt: stageAt(at)}
	}
	m := StageMaterial{VCSEnabled: true, VCS: []StageVCSFact{
		ci(1, "aaa1111", VCSCISuccess, 5),
		ci(2, "bbb2222", "failure", 1), // 後から届いたが読んだ時刻が古い
		{EventID: 4, Kind: VCSKindMerge, Source: "git", Via: "cli", ObservedAt: stageAt(7)},
		{EventID: 3, Kind: VCSKindPROpen, Source: "gh", Via: "mcp", ObservedAt: stageAt(6)},
		{EventID: 5, Kind: "pr_closed", Source: "gh", Via: "cli", ObservedAt: stageAt(8)},
	}}
	rep := DeriveStages(FlowFeature, FlowSourceType, m)
	if s := stageOf(t, rep, StageCI); !s.Available || !s.Passed || len(s.Evidence) != 1 || s.Evidence[0].ID != 1 ||
		s.Evidence[0].Table != StageTableVCSEvents || s.Evidence[0].Source != "gh" || !s.Evidence[0].At.Equal(stageAt(5)) {
		t.Errorf("CI: %+v", s)
	}
	if s := stageOf(t, rep, StagePR); !s.Passed || len(s.Evidence) != 1 || s.Evidence[0].ID != 3 || s.Evidence[0].Via != "mcp" {
		t.Errorf("PR: %+v", s)
	}
	if s := stageOf(t, rep, StageMerge); !s.Passed || len(s.Evidence) != 1 || s.Evidence[0].ID != 4 || s.Evidence[0].Source != "git" {
		t.Errorf("マージ: %+v", s)
	}
	// 同じ時刻なら ID の大きい行が新しい。新しい head_sha の失敗で CI は外れる
	m.VCS = append(m.VCS, ci(6, "ccc3333", "failure", 5))
	if s := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, m), StageCI); !s.Available || s.Passed || len(s.Evidence) != 0 {
		t.Errorf("新しい head_sha の失敗の後の CI: %+v", s)
	}
	// 同じ head_sha の後の pending でも外れる（直近の 1 件で読む）
	m.VCS = append(m.VCS, ci(7, "ccc3333", VCSCISuccess, 9), ci(8, "ccc3333", "pending", 10))
	if s := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, m), StageCI); s.Passed {
		t.Errorf("pending の後の CI: %+v", s)
	}
	m.VCS = m.VCS[:len(m.VCS)-1]
	if s := stageOf(t, DeriveStages(FlowFeature, FlowSourceType, m), StageCI); !s.Passed || s.Evidence[0].ID != 7 {
		t.Errorf("同じ head_sha の success の後の CI: %+v", s)
	}
	// 実行の段は入でも源が無い
	if s := stageOf(t, DeriveStages(FlowIrreversible, FlowSourceLabel, m), StageExecute); s.Available {
		t.Errorf("実行: %+v", s)
	}
	// 対照: 切なら同じ材料でも available が false
	m.VCSEnabled = false
	for _, s := range DeriveStages(FlowFeature, FlowSourceType, m).Stages {
		if (s.Key == StageCI || s.Key == StagePR || s.Key == StageMerge) && (s.Available || s.Passed || len(s.Evidence) != 0) {
			t.Errorf("切の %s: %+v", s.Key, s)
		}
	}
}
