package server

import (
	"context"
	"net/http"
	"slices"
	"sort"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// GET {base}/api/v1/overview: 参加しているプロジェクトを横断した要約（ハブのカードの上の 4 区画）。
// 数え方と規則はここに書かない。あなたの作業はハブのカードと同じ projectAttention（service.ProjectAttention）、
// セッションは在席の画面と同じ service.SessionStates、イシューは service.ProjectIssues の domain.Set から取り、
// ここではプロジェクトをまたいで並べ直して上限で切るだけにする。
// 1 つのプロジェクトの読み取りに失敗しても応答は返す。その分を欠けさせて failed に挙げ、ログに残す。

// overviewTop は区画ごとに返す行の上限。超えた分は more に件数だけを返す。
const overviewTop = 8

// overviewIssueJSON は区画のイシュー 1 行。どのプロジェクトのものかを slug と name で持つ。
type overviewIssueJSON struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Type     string `json:"type"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
	Updated  string `json:"updated"`
	Assignee string `json:"assignee,omitempty"`
}

// overviewAttentionRowJSON はあなたの作業のプロジェクト 1 行（件数はハブのカードの attention と同じもの）。
type overviewAttentionRowJSON struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	attentionJSON
	Total int `json:"total"`
}

// overviewSessionJSON は動いている AI のセッション 1 行。状態の文は在席の画面と同じ presenceStateText。
type overviewSessionJSON struct {
	Slug      string   `json:"slug"`
	Name      string   `json:"name"`
	User      string   `json:"user"`
	Machine   string   `json:"machine"`
	Agent     string   `json:"agent"`
	Branch    string   `json:"branch"`
	State     string   `json:"state"`
	StateText string   `json:"state_text"`
	Issues    []string `json:"issues"`
	Seen      string   `json:"seen"`
}

type overviewYoursJSON struct {
	attentionJSON
	Total int                        `json:"total"`
	Rows  []overviewAttentionRowJSON `json:"rows"`
	More  int                        `json:"more"`
}

type overviewIssuesJSON struct {
	Count  int                 `json:"count"`
	Issues []overviewIssueJSON `json:"issues"`
	More   int                 `json:"more"`
}

type overviewProgressJSON struct {
	overviewIssuesJSON
	Sessions     []overviewSessionJSON `json:"sessions"`
	SessionsMore int                   `json:"sessions_more"`
}

type overviewProjectRefJSON struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type overviewJSON struct {
	Generated  string                   `json:"generated"`
	Projects   int                      `json:"projects"`
	Failed     []overviewProjectRefJSON `json:"failed"`
	Yours      overviewYoursJSON        `json:"yours"`
	InProgress overviewProgressJSON     `json:"in_progress"`
	Bugs       overviewIssuesJSON       `json:"bugs"`
	Recent     overviewIssuesJSON       `json:"recent"`
}

// overviewSessionRow は並べ替えに使う値と一緒に持つセッションの行。
type overviewSessionRow struct {
	json  overviewSessionJSON
	state service.PresenceState
}

func (s *Server) apiOverview(w http.ResponseWriter, r *http.Request) {
	ctx, lang := r.Context(), reqLang(r)
	p := principalFrom(ctx)
	// 管理者も参加しているプロジェクトだけ（ハブのカードと全プロジェクトの受信箱と同じ）
	projects, _, err := s.listedProjects(ctx, p.User, false)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	a := actor(r)
	out := overviewJSON{Generated: s.stamp(), Projects: len(projects), Failed: []overviewProjectRefJSON{},
		Yours:      overviewYoursJSON{Rows: []overviewAttentionRowJSON{}},
		InProgress: overviewProgressJSON{overviewIssuesJSON: overviewIssuesJSON{Issues: []overviewIssueJSON{}}, Sessions: []overviewSessionJSON{}},
		Bugs:       overviewIssuesJSON{Issues: []overviewIssueJSON{}}, Recent: overviewIssuesJSON{Issues: []overviewIssueJSON{}}}
	var inProgress, bugs, recent []overviewIssueJSON
	var sessions []overviewSessionRow
	for _, pr := range projects {
		failed := false
		set, rows, err := s.svc.ProjectIssues(ctx, pr)
		if err != nil {
			s.cfg.Logger.Warn("overview issues", "project", pr.Slug, "err", err)
			out.Failed = append(out.Failed, overviewProjectRefJSON{pr.Slug, pr.Name})
			continue
		}
		byID := map[string]*service.Issue{}
		for i := range rows {
			byID[rows[i].Item.ID] = &rows[i]
		}
		row := func(it domain.Issue) overviewIssueJSON {
			x := overviewIssueJSON{Slug: pr.Slug, Name: pr.Name, ID: it.ID, Title: it.Title, Type: it.Type, Status: it.Status,
				Priority: it.Priority, Updated: it.Updated}
			if sr, ok := byID[it.ID]; ok {
				x.Assignee = sr.Row.Assignee.Login
			}
			return x
		}
		for _, it := range set.List(domain.Filter{Status: "In Progress"}, "priority", false) {
			inProgress = append(inProgress, row(it))
		}
		for _, it := range set.List(domain.Filter{Type: "bug"}, "priority", false) {
			bugs = append(bugs, row(it))
		}
		for _, it := range set.List(domain.Filter{All: true}, "updated", false) {
			recent = append(recent, row(it))
		}
		if att := s.projectAttention(ctx, pr, set); att == nil {
			failed = true
		} else if n := att.Decisions + att.InReview + att.Feedback; n > 0 {
			out.Yours.Decisions += att.Decisions
			out.Yours.InReview += att.InReview
			out.Yours.Feedback += att.Feedback
			out.Yours.Rows = append(out.Yours.Rows, overviewAttentionRowJSON{Slug: pr.Slug, Name: pr.Name, attentionJSON: *att, Total: n})
		}
		list, err := s.svc.SessionStates(ctx, a, pr)
		if err != nil {
			s.cfg.Logger.Warn("overview sessions", "project", pr.Slug, "err", err)
			failed = true
		}
		for _, st := range list {
			if st.State == service.PresenceStateStopped { // 区画に出すのは動いているもの（作業中と返答待ち）だけ
				continue
			}
			seen := ""
			if !st.NoPresence {
				seen = st.LastSeenAt.In(s.svc.Loc).Format("2006-01-02 15:04")
			}
			issues := st.Issues
			if issues == nil {
				issues = []string{}
			}
			sessions = append(sessions, overviewSessionRow{overviewSessionJSON{Slug: pr.Slug, Name: pr.Name, User: st.UserLogin,
				Machine: st.MachineLabel, Agent: st.Agent, Branch: st.Branch, State: st.State, StateText: presenceStateText(lang, st),
				Issues: issues, Seen: seen}, st})
		}
		if failed {
			out.Failed = append(out.Failed, overviewProjectRefJSON{pr.Slug, pr.Name})
		}
	}
	out.Yours.Total = out.Yours.Decisions + out.Yours.InReview + out.Yours.Feedback
	sort.SliceStable(out.Yours.Rows, func(i, j int) bool { return out.Yours.Rows[i].Total > out.Yours.Rows[j].Total })
	out.Yours.Rows, out.Yours.More = overviewCut(out.Yours.Rows)

	byPriority := func(list []overviewIssueJSON) {
		sort.SliceStable(list, func(i, j int) bool {
			if a, b := overviewPriorityRank(list[i].Priority), overviewPriorityRank(list[j].Priority); a != b {
				return a < b
			}
			return list[i].Updated > list[j].Updated
		})
	}
	byPriority(inProgress)
	byPriority(bugs)
	sort.SliceStable(recent, func(i, j int) bool { return recent[i].Updated > recent[j].Updated })
	out.InProgress.Count, out.Bugs.Count, out.Recent.Count = len(inProgress), len(bugs), len(recent)
	if len(inProgress) > 0 {
		out.InProgress.Issues, out.InProgress.More = overviewCut(inProgress)
	}
	if len(bugs) > 0 {
		out.Bugs.Issues, out.Bugs.More = overviewCut(bugs)
	}
	if len(recent) > 0 {
		out.Recent.Issues, out.Recent.More = overviewCut(recent)
	}

	// 返答待ち（人の番）を先に、その中では古い依頼から。作業中は最後に送った時刻の新しい順（SessionStates の並びと同じ考え方）
	rank := map[string]int{service.PresenceStateWaiting: 0, service.PresenceStateWorking: 1}
	sort.SliceStable(sessions, func(i, j int) bool {
		x, y := sessions[i].state, sessions[j].state
		if rank[x.State] != rank[y.State] {
			return rank[x.State] < rank[y.State]
		}
		if x.State == service.PresenceStateWaiting && !x.WaitingSince.Equal(y.WaitingSince) {
			return x.WaitingSince.Before(y.WaitingSince)
		}
		return x.LastSeenAt.After(y.LastSeenAt)
	})
	for i, x := range sessions {
		if i == overviewTop {
			out.InProgress.SessionsMore = len(sessions) - overviewTop
			break
		}
		out.InProgress.Sessions = append(out.InProgress.Sessions, x.json)
	}
	writeJSON(w, http.StatusOK, out)
}

// overviewCut は上位 overviewTop 行と、切り捨てた行の数を返す。
func overviewCut[T any](list []T) ([]T, int) {
	if len(list) <= overviewTop {
		return list, 0
	}
	return list[:overviewTop], len(list) - overviewTop
}

// overviewPriorityRank は優先度の並びの位置（知らない値は後ろ）。
func overviewPriorityRank(p string) int {
	if i := slices.Index(domain.Priorities, p); i >= 0 {
		return i
	}
	return len(domain.Priorities)
}

// projectAttention はプロジェクトの人の対応が要るものの件数（service.ProjectAttention）を応答の形にする。
// 読めなければ nil を返してログに残す（ハブのカードと横断の要約は、その分を出さないだけで応答は返す）。
func (s *Server) projectAttention(ctx context.Context, pr store.Project, set *domain.Set) *attentionJSON {
	att, err := s.svc.ProjectAttention(ctx, pr, set)
	if err != nil {
		s.cfg.Logger.Warn("projects attention", "project", pr.Slug, "err", err)
		return nil
	}
	return &attentionJSON{Decisions: att.Decisions, InReview: att.InReview, Feedback: att.Feedback}
}
