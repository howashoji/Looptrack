package domain

import (
	"slices"
	"strconv"
	"strings"

	"github.com/howashoji/looptrack/internal/i18n"
)

// 工程の型ごとのゲート（プロジェクト別ルール gates）。Done にするとき、工程の型（FlowOf）ごとに決めた段の証跡
// （DeriveStages が既にある記録から導く）がそろっていることを求める。判定はここ 1 か所で、service の状態の遷移が呼ぶ。
// 既定は切で、gates.enforce を入にしたプロジェクトだけに効く。
//
// 人の承認（解決案・設計・計画の段）は工程の型ごとに 1 回までにし、bug と文書の型には課さない（ParseRules が拒む）。
// 承認の段を求める型では、承認の前の編集を kit/loop の hook が止める（summary の gate_pending。早く気づくための補助で、
// 最後の判定はこのゲート）。

// GatesRule は工程の型ごとのゲート。Require は工程の型ごとに求める段（書かなかった型は DefaultGateStages）。
// 空の配列を書いた型には何も求めない。
type GatesRule struct {
	Enforce bool                `json:"enforce"`
	Require map[string][]string `json:"require,omitempty"`
}

// DefaultGateStages は gates.require を書かなかった工程の型で求める段。
var DefaultGateStages = map[string][]string{
	FlowBug:          {StageRed, StageGreen},
	FlowFeature:      {StageDesign, StageGreen},
	FlowDocs:         {StageCheck},
	FlowIrreversible: {StagePlan, StageConfirm},
}

// approvalStages は人の承認（判断の依頼への回答）を証跡にする段。
var approvalStages = []string{StageSolution, StageDesign, StagePlan}

// noApprovalFlows は承認を課さない工程の型。
var noApprovalFlows = []string{FlowBug, FlowDocs}

// IsApprovalStage は段が人の承認を証跡にするか。
func IsApprovalStage(stage string) bool { return slices.Contains(approvalStages, stage) }

// checkGates は gates の値を検査する（ParseRules から呼ぶ。vcsOn は vcs.facts が入か、decisionOn は decision.requests が入か）。
func checkGates(g *GatesRule, vcsOn, decisionOn bool) error {
	if g == nil {
		return nil
	}
	for flow, stages := range g.Require {
		name := "gates.require." + flow
		if !slices.Contains(FlowTypes, flow) {
			return i18n.Errorf("domain.rules.err.gates_flow", "name", name, "value", strconv.Quote(flow), "flows", strings.Join(FlowTypes, " / "))
		}
		approvals := 0
		for _, st := range stages {
			if !slices.Contains(FlowStages[flow], st) {
				return i18n.Errorf("domain.rules.err.gates_stage", "name", name, "value", strconv.Quote(st), "stages", strings.Join(gateStageChoices(flow), " / "))
			}
			if unavailableStages[st] {
				return i18n.Errorf("domain.rules.err.gates_unavailable", "name", name, "value", strconv.Quote(st))
			}
			if vcsStages[st] && !vcsOn {
				return i18n.Errorf("domain.rules.err.gates_vcs", "name", name, "value", strconv.Quote(st), "key", "vcs.facts")
			}
			if IsApprovalStage(st) {
				if slices.Contains(noApprovalFlows, flow) {
					return i18n.Errorf("domain.rules.err.gates_no_approval", "name", name, "value", strconv.Quote(st), "flow", flow)
				}
				approvals++
			}
		}
		if approvals > 1 {
			return i18n.Errorf("domain.rules.err.gates_one_approval", "name", name, "flow", flow)
		}
	}
	// 承認の段は判断の依頼への回答でしか通らない。依頼を出せないプロジェクトで求めると、上書き以外に Done へ進む道が無く、
	// hook も編集を止め続けるので、保存の時点で拒む。
	if g.Enforce && !decisionOn {
		r := Rules{Gates: g}
		for _, flow := range FlowTypes {
			if st := r.GateApprovalStage(flow); st != "" {
				return i18n.Errorf("domain.rules.err.gates_decision", "flow", flow, "value", strconv.Quote(st), "key", "decision.requests")
			}
		}
	}
	return nil
}

// gateStageChoices は工程の型で求められる段（証跡の源が無い段を除く）。
func gateStageChoices(flow string) []string {
	var out []string
	for _, st := range FlowStages[flow] {
		if !unavailableStages[st] {
			out = append(out, st)
		}
	}
	return out
}

// GatesEnforced はゲートを入にしたプロジェクトか（gates.enforce）。未設定なら false。
func (r *Rules) GatesEnforced() bool {
	return r != nil && r.Gates != nil && r.Gates.Enforce
}

// GateStages は工程の型 flow で Done に求める段。ゲートが切か、型が空（epic など）なら nil。
func (r *Rules) GateStages(flow string) []string {
	if !r.GatesEnforced() || flow == "" {
		return nil
	}
	if st, ok := r.Gates.Require[flow]; ok {
		return st
	}
	return DefaultGateStages[flow]
}

// GateApprovalStage は工程の型 flow で求める承認の段（無ければ空。1 つまでなので最初の 1 つ）。
func (r *Rules) GateApprovalStage(flow string) string {
	for _, st := range r.GateStages(flow) {
		if IsApprovalStage(st) {
			return st
		}
	}
	return ""
}

// GateMissing は rep（DeriveStages の結果）のうち、求める段で通っていないものを stages の順に返す。
func GateMissing(stages []string, rep StageReport) []string {
	var out []string
	for _, st := range stages {
		i := slices.IndexFunc(rep.Stages, func(s StageResult) bool { return s.Key == st })
		if i < 0 || !rep.Stages[i].Passed {
			out = append(out, st)
		}
	}
	return out
}

// GateCheck は Done にするときのゲートの判定材料。
type GateCheck struct {
	ID             string
	To             string
	Flow           string
	Missing        []string // 求める段で通っていないもの（GateMissing）
	Creating       bool     // 起票（ID はまだ無い。記録も無いので求める段は全部欠ける）
	OverrideReason string
}

// GateRule は上書きの記録（rule_override の detail.rule）と違反の規則の名前。
const GateRule = "gate_stages_required"

// CheckGate は gates.enforce を判定する。対象は Done だけ（Canceled は終わらせる状態なので見ない）。
// 欠けた段があれば、段ごとの次の行動を並べた違反を返す。理由付きで上書きでき、上書きは rule_override に残る
// （基準値の集計が rule ごとに数える）。
func (r *Rules) CheckGate(lang i18n.Lang, c GateCheck) (*Override, *Violation) {
	if c.To != "Done" || !r.GatesEnforced() || len(c.Missing) == 0 {
		return nil, nil
	}
	if reason := strings.TrimSpace(c.OverrideReason); reason != "" {
		return &Override{Rule: GateRule, Reason: reason}, nil
	}
	id := c.ID
	if c.Creating {
		id = "<ID>"
	}
	steps := make([]string, 0, len(c.Missing))
	for _, st := range c.Missing {
		steps = append(steps, "- "+GateNextStep(lang, id, st))
	}
	var m i18n.Msg
	if c.Creating {
		m = i18n.M("domain.rules.gate_stages_required.create", "status", c.To, "flow", c.Flow, "stages", strings.Join(c.Missing, ", "),
			"steps", strings.Join(steps, "\n"))
	} else {
		m = i18n.M("domain.rules.gate_stages_required", "id", c.ID, "flow", c.Flow, "stages", strings.Join(c.Missing, ", "),
			"steps", strings.Join(steps, "\n"))
	}
	v := violation(lang, GateRule, "", nil, m)
	v.Overridable = true
	return nil, v
}

// GateNextStep は欠けた段 1 つを通すための次の行動（lang の言語の 1 行）。
func GateNextStep(lang i18n.Lang, id, stage string) string {
	switch stage {
	case StageSolution, StageDesign, StagePlan:
		return i18n.T(lang, "domain.rules.gate_step.approval", "stage", stage, "id", id)
	case StageRed:
		return i18n.T(lang, "domain.rules.gate_step.red", "command", "looptrack issue verify "+id+" --expect-fail")
	case StageImplement, StageFix:
		return i18n.T(lang, "domain.rules.gate_step.commit", "stage", stage, "id", id)
	case StageGreen, StageCheck, StageConfirm:
		return i18n.T(lang, "domain.rules.gate_step.green", "stage", stage, "command", "looptrack issue verify "+id+" --attach-output")
	case StageCI, StagePR, StageMerge:
		return i18n.T(lang, "domain.rules.gate_step.vcs", "stage", stage, "command", "looptrack vcs sync "+id)
	}
	return stage
}
