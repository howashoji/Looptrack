package domain

import (
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// gates の値の検査: 人の承認は型ごとに 1 回まで・bug と文書には課さない・型に無い段・証跡の源が無い段・vcs.facts の無い CI は拒む。
// 通る対照を同じ表に置く。
func TestParseGates(t *testing.T) {
	cases := []struct {
		raw string
		ok  bool
	}{
		{`{"decision":{"requests":true},"gates":{"enforce":true}}`, true},
		{`{"gates":{"enforce":false,"require":{"feature":["solution","green"]}}}`, true},
		{`{"decision":{"requests":true},"gates":{"enforce":true,"require":{"bug":[]}}}`, true},
		{`{"decision":{"requests":true},"vcs":{"facts":true},"gates":{"enforce":true,"require":{"feature":["design","ci","merge"]}}}`, true},
		{`{"decision":{"requests":true},"gates":{"enforce":true,"require":{"irreversible":["plan","confirm"]}}}`, true},
		{`{"gates":{"enforce":true,"require":{"feature":["green"],"irreversible":["confirm"]}}}`, true}, // 承認の段が無ければ decision.requests は要らない
		{`{"gates":{"enforce":true}}`, false},                                             // 既定の feature は承認の段を求めるのに decision.requests が切
		{`{"gates":{"enforce":true,"require":{"feature":["green"]}}}`, false},             // irreversible の既定に承認の段が残る
		{`{"gates":{"enforce":true,"require":{"feature":["solution","design"]}}}`, false}, // 承認が 2 回
		{`{"gates":{"enforce":true,"require":{"bug":["design"]}}}`, false},                // bug に承認の段は無い
		{`{"gates":{"enforce":true,"require":{"docs":["design"]}}}`, false},               // 文書に承認の段は無い
		{`{"gates":{"enforce":true,"require":{"feature":["fix"]}}}`, false},               // 型に無い段
		{`{"gates":{"enforce":true,"require":{"irreversible":["execute"]}}}`, false},      // 証跡の源が無い
		{`{"gates":{"enforce":true,"require":{"feature":["ci"]}}}`, false},                // vcs.facts が無い
		{`{"gates":{"enforce":true,"require":{"epic":["green"]}}}`, false},                // 工程の型でない
		{`{"gates":{"enforce":true,"strict":true}}`, false},                               // 未知のキー
	}
	for _, c := range cases {
		_, err := ParseRules([]byte(c.raw))
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v（通るはず: %v）", c.raw, err, c.ok)
		}
	}
	// 承認を課さない型の既定にも承認の段が無いこと（既定の表が規則を破らない）
	for flow, st := range DefaultGateStages {
		if err := checkGates(&GatesRule{Enforce: true, Require: map[string][]string{flow: st}}, false, true); err != nil {
			t.Errorf("既定の %s が検査を通らない: %v", flow, err)
		}
	}
}

// CheckGate: 入のプロジェクトで欠けた段があれば、段ごとの次の行動を並べた上書きできる違反。上書きは Override を返す。
// Done 以外・ゲートが切・欠けた段が無いときは何も返さない（同じテストの対照）。
func TestCheckGate(t *testing.T) {
	on, err := ParseRules([]byte(`{"decision":{"requests":true},"gates":{"enforce":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := GateCheck{ID: "DEMO-0001", To: "Done", Flow: FlowBug, Missing: []string{StageRed, StageGreen}}
	o, v := on.CheckGate(i18n.JA, c)
	if o != nil || v == nil || !v.Overridable || v.Rule != GateRule {
		t.Fatalf("欠けた段の Done が違反にならない: %+v %+v", o, v)
	}
	for _, want := range []string{"looptrack issue verify DEMO-0001 --expect-fail", "looptrack issue verify DEMO-0001 --attach-output", "red, green"} {
		if !strings.Contains(v.Message, want) {
			t.Errorf("文面に %q が無い: %s", want, v.Message)
		}
	}
	if en := v.Msg.In(i18n.EN); !strings.Contains(en, "Next steps") || !strings.Contains(en, "--expect-fail") {
		t.Errorf("英語の文面: %s", en)
	}
	c.OverrideReason = "利用者の指示"
	if o, v := on.CheckGate(i18n.JA, c); v != nil || o == nil || o.Rule != GateRule || o.Reason != "利用者の指示" {
		t.Errorf("上書き: %+v %+v", o, v)
	}
	c.OverrideReason = ""
	for _, x := range []struct {
		name string
		r    *Rules
		c    GateCheck
	}{
		{"Canceled", on, GateCheck{ID: c.ID, To: "Canceled", Flow: FlowBug, Missing: c.Missing}},
		{"欠けなし", on, GateCheck{ID: c.ID, To: "Done", Flow: FlowBug}},
		{"ルールなし", nil, c},
		{"切", &Rules{Gates: &GatesRule{}}, c},
	} {
		if o, v := x.r.CheckGate(i18n.JA, x.c); o != nil || v != nil {
			t.Errorf("%s で判定が出た: %+v %+v", x.name, o, v)
		}
	}
	if st := on.GateStages(FlowFeature); len(st) != 2 || on.GateApprovalStage(FlowFeature) != StageDesign || on.GateApprovalStage(FlowBug) != "" {
		t.Errorf("既定の段: %v", st)
	}
	if (*Rules)(nil).GateStages(FlowBug) != nil {
		t.Error("ルールなしで段を求めた")
	}
}

// GateMissing は求める段のうち通っていないものを、求めた順に返す。
func TestGateMissing(t *testing.T) {
	rep := DeriveStages(FlowBug, FlowSourceType, StageMaterial{Verifies: []StageVerify{{EventID: 1, Red: true, Statuses: []string{"fail"}}}})
	if got := GateMissing([]string{StageGreen, StageRed}, rep); len(got) != 1 || got[0] != StageGreen {
		t.Errorf("赤だけの bug: %v", got)
	}
}

// 承認の段を求める型があるのに decision.requests が切なら、保存の時点で拒み、文面に入れるキーを示す。
// 同じルールに decision.requests を足すと通る（対照）。
func TestGatesNeedDecisionRequests(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.JA, i18n.EN} {
		_, err := ParseRules([]byte(`{"gates":{"enforce":true}}`))
		if err == nil {
			t.Fatalf("%s: decision.requests が切のまま承認の段を求めるルールが通った", lang)
		}
		if msg := i18n.Text(lang, err); !strings.Contains(msg, "decision.requests") || !strings.Contains(msg, "feature") || !strings.Contains(msg, "design") {
			t.Errorf("%s: 文面に次の行動が無い: %s", lang, msg)
		}
	}
	r, err := ParseRules([]byte(`{"decision":{"requests":true},"gates":{"enforce":true}}`))
	if err != nil || r.GateApprovalStage(FlowFeature) != StageDesign {
		t.Errorf("前提が崩れています: decision.requests を足したルールが通らない: %v", err)
	}
}
