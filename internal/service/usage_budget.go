package service

import (
	"context"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/usage"
)

// イシューに帰属する消費の集計と、イシューごとの上限の判定（DESIGN.md §9-5「入力換算と上限」）。
// 集計は REST の GET /issues/{id}/usage・MCP の issue_usage・上限の判定で同じ関数を使う
// （一覧の合計と上限の知らせの数が経路によってずれないように）。

// IssueUsage は 1 件のイシューに帰属する区間と合計。
type IssueUsage struct {
	// Stages はこのイシューに帰属する区間（時刻順。同時刻はスナップショットの ID 順）。
	Stages []usage.Stage
	// Total はレポート対象の区間の合計、Excluded はレポート対象外の会話の区間の合計。
	Total, Excluded usage.Counters
	// Inconsistent は累計が巻き戻っていた区間の数。
	Inconsistent int
}

// IssueUsage はイシューに帰属する消費を集める。差分は会話ごとに計算する（usage.Stages）。
func (s *Service) IssueUsage(ctx context.Context, q store.Queryer, projectID, issueID int64) (*IssueUsage, error) {
	snaps, err := store.UsageForIssue(ctx, q, projectID, issueID)
	if err != nil {
		return nil, err
	}
	all := usage.Stages(snaps, domain.ClosedStatuses)
	usage.SortByTime(all)
	out := &IssueUsage{}
	var counted, excluded []usage.Stage
	for _, st := range all {
		if st.IssueID != issueID {
			continue
		}
		out.Stages = append(out.Stages, st)
		if st.Inconsist {
			out.Inconsistent++
		}
		if st.Excluded {
			excluded = append(excluded, st)
		} else {
			counted = append(counted, st)
		}
	}
	out.Total, out.Excluded = usage.Sum(counted), usage.Sum(excluded)
	return out, nil
}

// IssueUsageReport は IssueUsage に、表示に使う入力換算と上限を添えたもの（usage show・issue_usage）。
type IssueUsageReport struct {
	*IssueUsage
	Weights   domain.UsageWeights
	Weighted  int64  // Total の入力換算
	Budget    int64  // このイシューの型に効く上限（無ければ 0）
	BudgetKey string // 上限を決めた usage.budget のキー（型か default。無ければ空）
}

// IssueUsageReport はイシューの消費を集め、プロジェクト別ルールの重みで換算し、型に効く上限を添える。
// 上限の判定（budgetNotice）と同じ集計・同じ重みを使う。
// ルールが壊れていて読めないプロジェクトでも、消費の一覧は止めずに既定の重み・上限なしで返す
// （換算と上限は添え物で、消費の表示を止める理由にならない）。
func (s *Service) IssueUsageReport(ctx context.Context, q store.Queryer, p store.Project, issueID int64) (*IssueUsageReport, error) {
	rules, err := rulesOf(p)
	if err != nil {
		rules = nil
	}
	u, err := s.IssueUsage(ctx, q, p.ID, issueID)
	if err != nil {
		return nil, err
	}
	out := &IssueUsageReport{IssueUsage: u, Weights: rules.UsageWeights()}
	out.Weighted = Weigh(out.Weights, u.Total)
	if rules != nil && rules.Usage != nil && len(rules.Usage.Budget) > 0 { // 上限の無いプロジェクトは本文を読まない
		doc, err := store.LoadDocument(ctx, q, issueID)
		if err != nil {
			return nil, err
		}
		out.Budget, out.BudgetKey = rules.UsageBudgetOf(domain.FromDocument(doc.Doc).Type)
	}
	return out, nil
}

// Weigh は本体とサブエージェントの消費を合わせて入力に換算する。
func Weigh(w domain.UsageWeights, c usage.Counters) int64 {
	return w.Weigh(
		domain.UsageTokens{Input: c.Main.Input, CacheCreate: c.Main.CacheCreate, CacheRead: c.Main.CacheRead, Output: c.Main.Output},
		domain.UsageTokens{Input: c.Sub.Input, CacheCreate: c.Sub.CacheCreate, CacheRead: c.Sub.CacheRead, Output: c.Sub.Output})
}

// budgetNotice は、イシューの消費（入力換算）がプロジェクト別ルールの上限（usage.budget）を超えていれば知らせる 1 行。
// 上限の無い型・上限の無いプロジェクトでは DB を引かずに空を返す（応答はこの判定の無いときと同じ）。
// 親イシューに子の消費は足さない（UsageForIssue はそのイシューに直接付いたスナップショットの会話だけを見る）。
func (s *Service) budgetNotice(ctx context.Context, q store.Queryer, lang i18n.Lang, rules *domain.Rules, p store.Project,
	issueID int64, displayID, issueType string) (string, error) {
	if rules.UsageBudget(issueType) <= 0 {
		return "", nil
	}
	u, err := s.IssueUsage(ctx, q, p.ID, issueID)
	if err != nil {
		return "", err
	}
	return rules.UsageBudgetNotice(lang, domain.UsageBudgetCheck{ID: displayID, Type: issueType, Weighted: Weigh(rules.UsageWeights(), u.Total)}), nil
}

// budgetNoticeOnStatus は状態の変更の応答に載せる上限超過の知らせ。人に諮る（In Review）・クローズする変更では、
// 知らせの勧める操作がもう済んでいるか意味を失うので出さない。
func (s *Service) budgetNoticeOnStatus(ctx context.Context, lang i18n.Lang, rules *domain.Rules, p store.Project, it *Issue, to string) (string, error) {
	if to == "In Review" {
		return "", nil
	}
	for _, c := range domain.ClosedStatuses {
		if to == c {
			return "", nil
		}
	}
	return s.budgetNotice(ctx, s.DB, lang, rules, p, it.Row.ID, it.Item.ID, it.Item.Type)
}

// budgetNoticeSafe は budgetNoticeOnStatus の結果。状態の変更は済んでいるので、集計に失敗しても変更を失敗にはせず、
// 判定できなかったことを知らせる 1 行を返す（黙って空にすると、上限を超えていても気づけない）。
func (s *Service) budgetNoticeSafe(ctx context.Context, lang i18n.Lang, rules *domain.Rules, p store.Project, it *Issue, to string) string {
	n, err := s.budgetNoticeOnStatus(ctx, lang, rules, p, it, to)
	if err != nil {
		return i18n.T(lang, "service.usage.budget_failed", "id", it.Item.ID, "reason", err.Error())
	}
	return n
}
