package service

import (
	"context"
	"slices"
	"strings"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 工程の型ごとのゲート（プロジェクト別ルール gates.enforce）。判定の規則は domain の gates.go の 1 か所で、ここは
// 段階の材料を集めて渡すだけ。Done への遷移はすべて setStatus（checkRules）を通り、起票は Create が同じ判定を呼ぶ。
// 段階は書き込む欄を持たないので、ゲートを通すには既にある記録（verify・添付・判断の依頼への回答・コミット・事実）が要る。

// gateReport はイシュー 1 件の工程の型と段階（読む先 q はトランザクションの中から呼ぶため受け取る）。
func gateReport(ctx context.Context, q store.Queryer, p store.Project, issueID int64) (*IssueStages, error) {
	stored, err := store.LoadFronts(ctx, q, p.ID)
	if err != nil {
		return nil, err
	}
	fronts := make([]stageFront, 0, len(stored))
	for _, st := range stored {
		fronts = append(fronts, stageFront{rowID: st.ID, item: domain.FromDocument(st.Doc)})
	}
	i := slices.IndexFunc(fronts, func(f stageFront) bool { return f.rowID == issueID })
	if i < 0 {
		return nil, nil
	}
	out, err := stagesOf(ctx, q, p, fronts[i:i+1], fronts)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return &out[0], nil
}

// checkGate は Done にするときのゲートを判定する（gates.enforce が切・Done 以外・段を持たない型は何も見ない）。
func (s *Service) checkGate(ctx context.Context, q store.Queryer, a Actor, rules *domain.Rules, p store.Project, issueID int64,
	cur domain.Issue, status, overrideReason string) (*domain.Override, error) {
	if status != "Done" || !rules.GatesEnforced() {
		return nil, nil
	}
	flow, _ := domain.FlowOf(cur.Type, cur.Labels)
	need := rules.GateStages(flow)
	if len(need) == 0 {
		return nil, nil
	}
	rep, err := gateReport(ctx, q, p, issueID)
	if err != nil || rep == nil {
		return nil, err
	}
	override, v := rules.CheckGate(a.Lang, domain.GateCheck{ID: cur.ID, To: status, Flow: flow,
		Missing: domain.GateMissing(need, rep.StageReport), OverrideReason: overrideReason})
	if v != nil {
		return nil, ruleError(v)
	}
	return override, nil
}

// checkGateCreate は Done で起票するときのゲート（記録はまだ無いので、求める段は全部欠ける）。
func checkGateCreate(lang i18n.Lang, rules *domain.Rules, in CreateInput) (*domain.Override, error) {
	if in.Status != "Done" || !rules.GatesEnforced() {
		return nil, nil
	}
	flow, _ := domain.FlowOf(in.Type, in.Labels)
	need := rules.GateStages(flow)
	if len(need) == 0 {
		return nil, nil
	}
	override, v := rules.CheckGate(lang, domain.GateCheck{To: in.Status, Flow: flow, Missing: need, Creating: true,
		OverrideReason: in.OverrideReason})
	if v != nil {
		return nil, ruleError(v)
	}
	return override, nil
}

// GatePending は着手中のイシューのうち、ゲートが求める人の承認の段をまだ通っていないもの（承認の前の編集を hook が止める材料）。
type GatePending struct {
	Flow  string
	Stage string
}

// GatePendings は ids（イシューの表示の ID）のうち、承認の段を求められていてまだ通っていないものを返す。
// gates.enforce が切なら何も読まずに空を返す。
func (s *Service) GatePendings(ctx context.Context, p store.Project, ids []string) (map[string]GatePending, error) {
	out := map[string]GatePending{}
	rules, err := rulesOf(p)
	if err != nil || !rules.GatesEnforced() || len(ids) == 0 {
		return out, err
	}
	stored, err := store.LoadFronts(ctx, s.DB, p.ID)
	if err != nil {
		return nil, err
	}
	fronts := make([]stageFront, 0, len(stored))
	var targets []stageFront
	for _, st := range stored {
		f := stageFront{rowID: st.ID, item: domain.FromDocument(st.Doc)}
		fronts = append(fronts, f)
		if slices.ContainsFunc(ids, func(id string) bool { return strings.EqualFold(id, f.item.ID) }) {
			flow, _ := domain.FlowOf(f.item.Type, f.item.Labels)
			if rules.GateApprovalStage(flow) != "" {
				targets = append(targets, f)
			}
		}
	}
	if len(targets) == 0 {
		return out, nil
	}
	reps, err := stagesOf(ctx, s.DB, p, targets, fronts)
	if err != nil {
		return nil, err
	}
	for _, r := range reps {
		stage := rules.GateApprovalStage(r.Flow)
		if len(domain.GateMissing([]string{stage}, r.StageReport)) > 0 {
			out[r.Issue] = GatePending{Flow: r.Flow, Stage: stage}
		}
	}
	return out, nil
}
