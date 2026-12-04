package service

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 工程の段階の読み取り。段階は書き込む欄を持たず、読む時点で既にある記録から導く（規則は domain の stages.go）。
// このファイルは材料を集めて domain に渡すだけで、書き込む関数を持たない（AI が段を「通った」にする経路を作らないため）。
//
// 読めるのはプロジェクトの参加者（イシューの 1 件を読む REST と同じ AccessibleProjects の判定。役割は問わない）で、
// プロジェクト別ルール stages.view が入のプロジェクトだけ。切のプロジェクトは stages_off で拒む。

// IssueStages は 1 件のイシューの段階。
type IssueStages struct {
	Issue   string
	Project string
	Type    string
	Status  string
	domain.StageReport
}

// stagesProject は読む利用者が参加しているプロジェクトを引き、stages.view が入かを確かめる。
func (s *Service) stagesProject(ctx context.Context, a Actor, slug string) (store.Project, error) {
	_, p, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return p, err
	}
	rules, err := rulesOf(p)
	if err != nil {
		return p, err
	}
	if !rules.StagesViewEnabled() {
		return p, errm(Rejected, "stages_off", i18n.M("service.err.stages.off", "slug", p.Slug, "key", "stages.view"))
	}
	return p, nil
}

// stageFront はプロジェクトのイシュー 1 件の項目（frontmatter）と行の ID。
type stageFront struct {
	rowID int64
	item  domain.Issue
}

func (s *Service) stageFronts(ctx context.Context, p store.Project) ([]stageFront, error) {
	stored, err := store.LoadFronts(ctx, s.DB, p.ID)
	if err != nil {
		return nil, err
	}
	out := make([]stageFront, 0, len(stored))
	for _, st := range stored {
		out = append(out, stageFront{rowID: st.ID, item: domain.FromDocument(st.Doc)})
	}
	return out, nil
}

// GetIssueStages はイシュー 1 件の段階を返す。
func (s *Service) GetIssueStages(ctx context.Context, a Actor, slug, id string) (*IssueStages, error) {
	p, err := s.stagesProject(ctx, a, slug)
	if err != nil {
		return nil, err
	}
	row, err := s.Locate(ctx, strings.TrimSpace(id), p.ID)
	if err != nil {
		return nil, err
	}
	fronts, err := s.stageFronts(ctx, p)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(fronts, func(f stageFront) bool { return f.rowID == row.ID })
	if i < 0 {
		return nil, notFound(id)
	}
	out, err := stagesOf(ctx, s.DB, p, fronts[i:i+1], fronts)
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// ListInProgressStages はプロジェクトの In Progress のイシューの段階を ID の順に返す。
func (s *Service) ListInProgressStages(ctx context.Context, a Actor, slug string) ([]IssueStages, error) {
	p, err := s.stagesProject(ctx, a, slug)
	if err != nil {
		return nil, err
	}
	fronts, err := s.stageFronts(ctx, p)
	if err != nil {
		return nil, err
	}
	return listInProgressStages(ctx, s.DB, p, fronts)
}

// listInProgressStages は fronts のうち In Progress のものの段階を ID の順に返す（読む先 q はテストが数えるために受け取る）。
func listInProgressStages(ctx context.Context, q store.Queryer, p store.Project, fronts []stageFront) ([]IssueStages, error) {
	var targets []stageFront
	for _, f := range fronts {
		if f.item.Status == "In Progress" {
			targets = append(targets, f)
		}
	}
	out, err := stagesOf(ctx, q, p, targets, fronts)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(x, y IssueStages) int { return strings.Compare(x.Issue, y.Issue) })
	return out, nil
}

// stagesOf は targets の材料をまとめて読み（材料の種類ごとに 1 本。イシューの数でクエリは増えない）、Go で振り分けてから
// 1 件ずつ段階を導く。1 件の読み取りも一覧もここを通る。fronts はプロジェクトの全イシュー（承認を数える design のイシューを探す）。
func stagesOf(ctx context.Context, q store.Queryer, p store.Project, targets, fronts []stageFront) ([]IssueStages, error) {
	out := make([]IssueStages, 0, len(targets))
	items := make([]domain.Issue, len(fronts))
	rowOf := map[string]int64{}
	for i, f := range fronts {
		items[i] = f.item
		rowOf[strings.ToUpper(f.item.ID)] = f.rowID
	}
	// 段を持つイシューと、その承認の元（自身と traces で指す design のイシュー）
	var flowed, decisionIDs []int64
	sources := map[int64][]int64{}
	for _, t := range targets {
		if flow, _ := domain.FlowOf(t.item.Type, t.item.Labels); flow == "" {
			continue
		}
		flowed = append(flowed, t.rowID)
		for _, id := range domain.ApprovalSources(t.item.ID, items) {
			if r, ok := rowOf[strings.ToUpper(id)]; ok {
				sources[t.rowID] = append(sources[t.rowID], r)
				if !slices.Contains(decisionIDs, r) {
					decisionIDs = append(decisionIDs, r)
				}
			}
		}
	}
	decisions, err := store.StageDecisions(ctx, q, p.ID, decisionIDs)
	if err != nil {
		return nil, err
	}
	verifies, err := store.StageVerifies(ctx, q, flowed)
	if err != nil {
		return nil, err
	}
	spans, commits, err := stageCommits(ctx, q, p, flowed)
	if err != nil {
		return nil, err
	}
	// PR・CI・マージの事実は vcs.facts が入のプロジェクトでだけ読む（切なら段は証跡の源が無いものとして扱う）
	rules, err := rulesOf(p)
	if err != nil {
		return nil, err
	}
	vcsOn := rules.VCSFactsEnabled()
	vcs := map[int64][]domain.StageVCSFact{}
	if vcsOn {
		if vcs, err = store.StageVCSEvents(ctx, q, p.ID, flowed); err != nil {
			return nil, err
		}
	}
	for _, t := range targets {
		it := t.item
		st := IssueStages{Issue: it.ID, Project: p.Slug, Type: it.Type, Status: it.Status}
		flow, source := domain.FlowOf(it.Type, it.Labels)
		var m domain.StageMaterial
		if flow != "" {
			for _, src := range sources[t.rowID] {
				for _, d := range decisions[src] {
					d.Own = src == t.rowID
					m.Decisions = append(m.Decisions, d)
				}
			}
			m.Verifies = verifies[t.rowID]
			m.Commits = domain.CommitsInSpans(spans[t.rowID], commits)
			m.VCS = vcs[t.rowID]
		}
		m.VCSEnabled = vcsOn
		st.StageReport = domain.DeriveStages(flow, source, m)
		out = append(out, st)
	}
	return out, nil
}

// stageCommits はイシューごとの着手の区間と、その区間の着手者のセッションが送ったコミットをまとめて読む。
// コミットをイシューに結ぶのは domain.CommitsInSpans（送ったセッションが、そのときそのイシューを In Progress にしていたもの）。
func stageCommits(ctx context.Context, q store.Queryer, p store.Project, issueIDs []int64) (map[int64][]domain.InProgressSpan, []domain.StageCommit, error) {
	byIssue := map[int64][]domain.InProgressSpan{}
	if len(issueIDs) == 0 {
		return byIssue, nil, nil
	}
	spans, err := store.InProgressSpans(ctx, q, p.ID, issueIDs)
	if err != nil || len(spans) == 0 {
		return byIssue, nil, err
	}
	var sessions []string
	since := spans[0].From
	for _, sp := range spans {
		byIssue[sp.IssueID] = append(byIssue[sp.IssueID], sp)
		for _, sess := range []string{sp.SessionID, sp.LinkedSessionID} {
			if sess != "" && !slices.Contains(sessions, sess) {
				sessions = append(sessions, sess)
			}
		}
		since = earlier(since, sp.From)
	}
	commits, err := store.SessionCommits(ctx, q, p.ID, sessions, since)
	return byIssue, commits, err
}

func earlier(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}
