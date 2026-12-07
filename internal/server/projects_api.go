package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// --- プロジェクト

type projectSummaryJSON struct {
	projectJSON
	Counter int             `json:"counter"`
	Rules   json.RawMessage `json:"rules"`
	Counts  *countsJSON     `json:"counts,omitempty"`
	// Attention は人の対応が要るものの件数（一覧だけが返す。数え方はダッシュボードのタイルと同じ service.ProjectAttention）
	Attention *attentionJSON `json:"attention,omitempty"`
}

type attentionJSON struct {
	Decisions int `json:"decisions"`
	InReview  int `json:"in_review"`
	Feedback  int `json:"feedback"`
}

type countsJSON struct {
	Total      int            `json:"total"`
	Closed     int            `json:"closed"`
	Updated    string         `json:"updated"`
	Open       int            `json:"open"`
	InProgress int            `json:"in_progress"`
	InReview   int            `json:"in_review"`
	Ready      int            `json:"ready"`
	OpenBugs   int            `json:"open_bugs"`
	ByStatus   map[string]int `json:"by_status"`
	// summary だけに付ける（DESIGN.md §9-3-7）: 48 時間超の In Review・未応答のフィードバックの件数
	InReviewStale   *int `json:"in_review_stale,omitempty"`
	FeedbackPending *int `json:"feedback_pending,omitempty"`
}

func counts(set *domain.Set) *countsJSON {
	c := &countsJSON{ByStatus: map[string]int{}, Ready: len(set.Ready())}
	for _, it := range set.Items {
		if it.ID == "" {
			continue
		}
		c.Total++
		c.ByStatus[it.Status]++
		if it.Updated > c.Updated {
			c.Updated = it.Updated
		}
		if it.IsClosed() {
			c.Closed++
			continue
		}
		c.Open++
		if it.Type == "bug" {
			c.OpenBugs++
		}
	}
	c.InProgress, c.InReview = c.ByStatus["In Progress"], c.ByStatus["In Review"]
	return c
}

func summaryOf(pr store.Project, role string) projectSummaryJSON {
	rules := pr.Rules
	if rules == nil {
		rules = json.RawMessage("null")
	}
	return projectSummaryJSON{projectJSON: projectJSON{Slug: pr.Slug, Name: pr.Name, Description: pr.Description, Prefix: pr.Prefix, Width: pr.Width, Role: role}, Counter: pr.Counter, Rules: rules}
}

// apiProjects はプロジェクトの一覧。既定は参加しているプロジェクトだけ（admin の利用者も同じ。役割は
// project_members の値）。?all=1 は admin の利用者だけが使え、全プロジェクトを返す（参加していないものは
// 役割 viewer・member false。解決の役割と同じ閲覧のみ）。admin 以外が ?all=1 を付けると 403（黙って参加分を返すと取り違えるため）。
func (s *Server) apiProjects(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	all, ok := allParam(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_argument", i18n.T(reqLang(r), "server.api.err.all_param"))
		return
	}
	if all && p.User.Role != "admin" {
		writeError(w, http.StatusForbidden, "forbidden", i18n.T(reqLang(r), "server.api.err.all_admin_only"))
		return
	}
	projects, roles, err := s.listedProjects(r.Context(), p.User, all)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	out := make([]projectSummaryJSON, 0, len(projects))
	// 1 つのプロジェクトの読み取りに失敗しても一覧は返す。そのカードだけを欠けさせて failed に挙げ、
	// ログに残す（横断の要約 overview_api.go と同じ扱い）
	failed := []overviewProjectRefJSON{}
	for _, pr := range projects {
		set, _, err := s.svc.ProjectIssues(r.Context(), pr)
		if err != nil {
			s.cfg.Logger.Warn("projects issues", "project", pr.Slug, "err", err)
			failed = append(failed, overviewProjectRefJSON{pr.Slug, pr.Name})
			continue
		}
		role, member := roles[pr.ID], true
		if role == "" { // ?all=1 で参加していないプロジェクト
			role, member = store.NonMemberAdminRole, false
		}
		sum := summaryOf(pr, role)
		sum.Member = &member
		sum.Counts = counts(set)
		// 対応の要るものが読めないときは attention を付けない（一覧そのものは返す。ハブは目立たせないだけ）。
		// 横断の要約（overview_api.go）のあなたの作業も同じ projectAttention で数える
		sum.Attention = s.projectAttention(r.Context(), pr, set)
		out = append(out, sum)
	}
	writeJSON(w, http.StatusOK, map[string]any{"projects": out, "failed": failed, "generated": s.stamp()})
}

// allParam は ?all= を読む（無ければ false）。
func allParam(r *http.Request) (bool, bool) {
	switch strings.ToLower(r.URL.Query().Get("all")) {
	case "", "0", "false":
		return false, true
	case "1", "true":
		return true, true
	}
	return false, false
}

// listedProjects は一覧に出すプロジェクトと、参加しているものの役割（project_members の値）を返す。
// all なら全プロジェクト（呼び出し側で admin に限る）。参加していないものは roles に入らない。
func (s *Server) listedProjects(ctx context.Context, u store.User, all bool) ([]store.Project, map[int64]string, error) {
	projects, roles, err := store.MemberProjects(ctx, s.db, u.ID)
	if err != nil || !all {
		return projects, roles, err
	}
	everything, err := store.ListProjects(ctx, s.db)
	if err != nil {
		return nil, nil, err
	}
	projects = projects[:0:0]
	for _, pr := range everything {
		if !pr.Archived { // アーカイブ済みは一覧に出さない（AccessibleProjects と同じ扱い）
			projects = append(projects, pr)
		}
	}
	return projects, roles, nil
}

func (s *Server) apiProject(w http.ResponseWriter, r *http.Request) {
	pr, role, ok := s.projectFor(w, r, r.PathValue("slug"))
	if !ok {
		return
	}
	u := principalFrom(r.Context()).User
	member := true
	if u.Role == "admin" {
		mr, err := store.MemberRole(r.Context(), s.db, pr.ID, u.ID)
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		member = mr != ""
	}
	sum := summaryOf(pr, role)
	sum.Member = &member
	writeJSON(w, http.StatusOK, sum)
}
