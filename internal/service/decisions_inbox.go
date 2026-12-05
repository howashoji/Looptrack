package service

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/store"
)

// 判断の依頼の受信箱（人が Web で答える画面の一覧）。どの依頼を誰の表に出すかと並び順の規則はここの 1 か所に置き、
// 画面のハンドラは結果を描くだけにする。回答の検査は AnswerDecision が持つ。

// maxDecisionInbox は受信箱に読む未回答の依頼の上限。依頼は id の順に読むので、超えたときは新しい依頼から落ちる
// （待っている時間の長い依頼を先に残す）。落ちたことは DecisionInbox.Truncated で画面に出す。
const maxDecisionInbox = 500

// DecisionInboxItem は受信箱の依頼 1 件。
type DecisionInboxItem struct {
	Decision
	// Blocking は依頼が止めているイシューの数。止めているイシュー自身と、それを blocked_by でたどって待っているイシューのうち
	// クローズしていないものを数える
	Blocking int
	// Waiting は依頼を出してからの長さ（サーバの時計で数える）
	Waiting time.Duration
	// Session は依頼を出したセッションの状態（SessionStates の結果。並びに使わず表示にだけ使う。見つからなければ nil）
	Session *PresenceState
}

// DecisionInbox は受信箱の中身。Mine は自分が回答者の未回答、Others はほかの人が回答者の未回答。
type DecisionInbox struct {
	Project store.Project
	// RequestsOn はプロジェクト別ルール decision.requests が入か（切でも残っている依頼は並べ、回答もできる）
	RequestsOn bool
	Mine       []DecisionInboxItem
	Others     []DecisionInboxItem
	// Truncated は未回答の依頼が maxDecisionInbox を超え、読み切れなかったか
	Truncated bool
}

// decisionInInbox は受信箱に並べる依頼か。出来事（回答・取り下げ）の無いものを並べる。期限切れも答えられるので残す。
func decisionInInbox(d Decision) bool {
	return d.State == domain.DecisionStatePending || d.State == domain.DecisionStateExpired
}

// DecisionInbox は Actor の受信箱を返す。プロジェクトの参加者なら読める（回答できるかは AnswerDecision が決める）。
// 並びは、止めているイシューの数の多い順、同じ数なら待っている時間の長い順（同じ時刻なら id の順）。
// 依頼を出したセッションの状態は表示のために添えるだけで、並びには使わない。
func (s *Service) DecisionInbox(ctx context.Context, a Actor, slug string) (*DecisionInbox, error) {
	u, p, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return nil, err
	}
	rules, err := rulesOf(p)
	if err != nil {
		return nil, err
	}
	rows, err := store.ListDecisionRequests(ctx, s.DB, p.ID, true, maxDecisionInbox+1)
	if err != nil {
		return nil, err
	}
	out := &DecisionInbox{Project: p, RequestsOn: rules.DecisionRequestsEnabled(), Mine: []DecisionInboxItem{}, Others: []DecisionInboxItem{}}
	if len(rows) > maxDecisionInbox {
		rows, out.Truncated = rows[:maxDecisionInbox], true
	}
	if len(rows) == 0 {
		return out, nil
	}
	set, _, err := s.ProjectIssues(ctx, p)
	if err != nil {
		return nil, err
	}
	blocking := decisionBlockingCounter(set)
	states, err := s.SessionStates(ctx, a, p)
	if err != nil {
		return nil, err
	}
	byKey := make(map[presenceKey]*PresenceState, len(states))
	for i := range states {
		byKey[presenceKey{states[i].UserID, states[i].SessionID}] = &states[i]
	}
	now := s.Now()
	for _, r := range rows {
		d := s.decisionOf(r)
		if !decisionInInbox(d) {
			continue
		}
		it := DecisionInboxItem{Decision: d, Blocking: blocking(r.IssueDisplay), Waiting: max(now.Sub(r.CreatedAt), 0),
			Session: byKey[presenceKey{r.RequesterUserID, r.BlockingSession}]}
		if r.AnswererUserID == u.ID {
			out.Mine = append(out.Mine, it)
		} else {
			out.Others = append(out.Others, it)
		}
	}
	sortDecisionInbox(out.Mine)
	sortDecisionInbox(out.Others)
	return out, nil
}

// sortDecisionInbox は止めているイシューの数の多い順、同じ数なら依頼の古い順（待っている時間の長い順）、同じ時刻なら id の順に並べる。
func sortDecisionInbox(items []DecisionInboxItem) {
	sort.SliceStable(items, func(i, j int) bool { return decisionInboxLess(items[i], items[j]) })
}

// decisionInboxLess は受信箱の並びの比較。プロジェクトごとの受信箱と全プロジェクトの受信箱が同じ規則で並ぶよう 1 か所に置く。
func decisionInboxLess(a, b DecisionInboxItem) bool {
	if a.Blocking != b.Blocking {
		return a.Blocking > b.Blocking
	}
	if !a.Request.CreatedAt.Equal(b.Request.CreatedAt) {
		return a.Request.CreatedAt.Before(b.Request.CreatedAt)
	}
	return a.Request.ID < b.Request.ID
}

// CrossDecisionInboxItem は全プロジェクトの受信箱の依頼 1 件。どのプロジェクトの依頼かを添える。
type CrossDecisionInboxItem struct {
	DecisionInboxItem
	Project store.Project
}

// CrossDecisionInbox は全プロジェクトの受信箱の中身。Mine と Others の分け方はプロジェクトごとの受信箱と同じ。
type CrossDecisionInbox struct {
	// Kind は絞り込んだ種類（domain.DecisionKinds のどれか。絞り込まないときは空）
	Kind   string
	Mine   []CrossDecisionInboxItem
	Others []CrossDecisionInboxItem
	// Truncated は未回答の依頼が maxDecisionInbox を超え、読み切れなかったプロジェクト
	Truncated []store.Project
}

// DecisionKindFilter は絞り込みの種類の値を読む。知らない値と空は絞り込まない（空を返す）。
func DecisionKindFilter(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if slices.Contains(domain.DecisionKinds, v) {
		return v
	}
	return ""
}

// CrossDecisionInbox は渡されたプロジェクトの受信箱をまとめて返す。どのプロジェクトを並べるか（利用者が参加しているもの）は
// 呼び出し側が決める。各プロジェクトの中身は DecisionInbox をそのまま使い、どの依頼を誰の表に出すかの規則を写さない。
// kind（DecisionKindFilter で読んだ値）が空でなければその種類の依頼だけを残す。並びは DecisionInbox と同じ規則で、
// プロジェクトをまたいで並べ直す。閲覧できなくなったプロジェクト（アーカイブ・参加の取り消しの直後）は飛ばす。
func (s *Service) CrossDecisionInbox(ctx context.Context, a Actor, projects []store.Project, kind string) (*CrossDecisionInbox, error) {
	kind = DecisionKindFilter(kind)
	out := &CrossDecisionInbox{Kind: kind, Mine: []CrossDecisionInboxItem{}, Others: []CrossDecisionInboxItem{}}
	keep := func(p store.Project, items []DecisionInboxItem, dst *[]CrossDecisionInboxItem) {
		for _, it := range items {
			if kind == "" || it.Request.Kind == kind {
				*dst = append(*dst, CrossDecisionInboxItem{DecisionInboxItem: it, Project: p})
			}
		}
	}
	for _, p := range projects {
		box, err := s.DecisionInbox(ctx, a, p.Slug)
		if err != nil {
			var se *Error
			if errors.As(err, &se) && (se.Kind == NotFound || se.Kind == Forbidden) {
				continue
			}
			return nil, err
		}
		if box.Truncated {
			out.Truncated = append(out.Truncated, box.Project)
		}
		keep(box.Project, box.Mine, &out.Mine)
		keep(box.Project, box.Others, &out.Others)
	}
	sortCrossDecisionInbox(out.Mine)
	sortCrossDecisionInbox(out.Others)
	return out, nil
}

// sortCrossDecisionInbox は DecisionInbox と同じ規則で並べ、同じ順位ならプロジェクトの slug の順にする。
func sortCrossDecisionInbox(items []CrossDecisionInboxItem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if decisionInboxLess(a.DecisionInboxItem, b.DecisionInboxItem) {
			return true
		}
		if decisionInboxLess(b.DecisionInboxItem, a.DecisionInboxItem) {
			return false
		}
		return a.Project.Slug < b.Project.Slug
	})
}

// decisionBlockingCounter は、イシューの ID から「それ自身と、それを blocked_by でたどって待っているイシュー」のうち
// クローズしていないものの数を返す関数を作る。クローズしたイシューの先はたどらない。循環した blocked_by でも 1 件は 1 回だけ数える。
func decisionBlockingCounter(set *domain.Set) func(id string) int {
	// 逆向きの辺（待たれている ID → 待っているイシューの ID）。ID は大文字小文字を区別しない（domain.Set.Get と同じ）
	waiters := map[string][]string{}
	closed := map[string]bool{}
	for _, it := range set.Items {
		if it.ID == "" {
			continue
		}
		id := strings.ToUpper(it.ID)
		closed[id] = it.IsClosed()
		for _, dep := range it.BlockedBy {
			d := strings.ToUpper(strings.TrimSpace(dep))
			if d != "" && !slices.Contains(waiters[d], id) {
				waiters[d] = append(waiters[d], id)
			}
		}
	}
	memo := map[string]int{}
	return func(id string) int {
		start := strings.ToUpper(id)
		if n, ok := memo[start]; ok {
			return n
		}
		seen := map[string]bool{start: true}
		queue := []string{start}
		n := 0
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			c, ok := closed[cur]
			if ok && !c {
				n++
			}
			// クローズしたイシューはもう待っていないので、その先はたどらない（止めているイシュー自身は除く）
			if cur != start && (!ok || c) {
				continue
			}
			for _, w := range waiters[cur] {
				if !seen[w] {
					seen[w] = true
					queue = append(queue, w)
				}
			}
		}
		memo[start] = n
		return n
	}
}
