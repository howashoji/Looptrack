package server

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

func urlQueryEscape(s string) string { return url.QueryEscape(s) }

// templateURL は自前で組み立てた data: URL をテンプレートに渡す（html/template は data: を既定で無害化するため）。
func templateURL(s string) template.URL { return template.URL(s) } //nolint:gosec // サーバが生成した PNG の data URL のみ

func (s *Server) apiMe(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"login": p.User.Login, "display_name": p.User.DisplayName, "role": p.User.Role, "via": p.Via,
	})
}

type projectJSON struct {
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Prefix      string `json:"prefix"`
	Width       int    `json:"width"`
	Role        string `json:"role"`
	// Member は利用者がプロジェクトに参加している（project_members に行がある）か。プロジェクトの一覧と
	// 1 件の取得だけに付ける。admin の利用者が参加していないプロジェクトを slug で開いたときは false。
	Member *bool `json:"member,omitempty"`
}

// resolveProject は利用者が見られるプロジェクトを slug で引く。権限が無い場合も「存在しない」と同じ NotFound にする。
func (s *Server) resolveProject(ctx context.Context, lang i18n.Lang, u store.User, slug string) (store.Project, string, error) {
	projects, roles, err := store.AccessibleProjects(ctx, s.db, u)
	if err != nil {
		return store.Project{}, "", err
	}
	for _, pr := range projects {
		if pr.Slug == slug {
			return pr, roles[pr.ID], nil
		}
	}
	return store.Project{}, "", &service.Error{Kind: service.NotFound, Code: "not_found", Message: i18n.T(lang, "server.api.err.project_not_found", "project", slug)}
}

// projectFor は resolveProject の HTTP 版（エラーは応答に書く）。
func (s *Server) projectFor(w http.ResponseWriter, r *http.Request, slug string) (store.Project, string, bool) {
	pr, role, err := s.resolveProject(r.Context(), reqLang(r), principalFrom(r.Context()).User, slug)
	if err != nil {
		s.serviceError(w, r, err)
		return store.Project{}, "", false
	}
	return pr, role, true
}

// actor は認証情報から変更の主体を作る。CLI は X-Looptrack-Client: cli、コーディング AI のセッションは X-Looptrack-Session、
// セッション ID で分からない AI（Copilot）は X-Looptrack-Agent で伝える。
func actor(r *http.Request) service.Actor {
	p := principalFrom(r.Context())
	a := service.Actor{UserID: p.User.ID, TokenID: p.TokenID, Via: "web", Lang: reqLang(r)}
	if p.Via == "api" {
		a.Via = "api"
		if strings.EqualFold(r.Header.Get("X-Looptrack-Client"), "cli") {
			a.Via = "cli"
		}
	}
	if sid := strings.TrimSpace(r.Header.Get("X-Looptrack-Session")); sid != "" && len(sid) <= 128 {
		a.SessionID = sid
	}
	// X-Looptrack-Agent: CLI を動かしている AI を CLI が環境変数から判定して送る（今は GitHub Copilot だけ）。
	// VS Code の Copilot はセッション ID を渡さないので、これが「セッション ID なしの AI の操作」の目印になる
	// （issue_events.detail の "agent"。人が端末から打った操作には付かない）。知らない値は読み捨てる。
	if ag := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Looptrack-Agent"))); ag != "" && ag != agentOther && contains(agentKinds, ag) {
		a.Agent = ag
	}
	// X-Looptrack-Session-Kind: セッション ID の種類。host は器（デスクトップ版の窓）の ID で、会話記録と結び付かない
	// （トークン情報を付けられないので付与の対象から外す。§9-5）。知らない値は読み捨てる＝今までどおり会話のセッション ID として扱う
	// （印を送らない古い CLI と同じ判定になる）。
	if a.SessionID != "" && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Looptrack-Session-Kind")), service.SessionKindHost) {
		a.SessionKind = service.SessionKindHost
	}
	return a
}

// serviceError はサービスのエラーを HTTP の応答にする。
func (s *Server) serviceError(w http.ResponseWriter, r *http.Request, err error) {
	var se *service.Error
	if !errors.As(err, &se) {
		s.internalError(w, r, err)
		return
	}
	status := map[service.Kind]int{
		service.Invalid: http.StatusBadRequest, service.NotFound: http.StatusNotFound, service.Forbidden: http.StatusForbidden,
		service.Conflict: http.StatusConflict, service.Rejected: http.StatusUnprocessableEntity,
		service.PreconditionRequired: http.StatusPreconditionRequired, service.TooLarge: http.StatusRequestEntityTooLarge,
	}[se.Kind]
	if status == 0 {
		status = http.StatusInternalServerError
	}
	var body struct {
		Error struct {
			Code        string `json:"code"`
			Message     string `json:"message"`
			Rule        string `json:"rule,omitempty"`
			Overridable bool   `json:"overridable,omitempty"`
			// Current は今の値: 版の衝突ではイシューの全文（issueDetailJSON）、会話記録の連番の衝突（transcript_seq）では今の seq（数）
			Current any `json:"current,omitempty"`
		} `json:"error"`
	}
	// 文面は要求ごとの言語で作る（se.Message は日本語。i18n.Text が Unwrap の先の ID から訳す）。
	body.Error.Code, body.Error.Message, body.Error.Rule, body.Error.Overridable = se.Code, i18n.Text(reqLang(r), se), se.Rule, se.Overridable
	if se.Current != nil {
		cur := toDetailJSON(se.Current)
		body.Error.Current = &cur
	} else if se.CurrentSeq != nil {
		body.Error.Current = *se.CurrentSeq
	} else if se.Lease != nil {
		body.Error.Current = toLeaseJSON(*se.Lease)
	}
	writeJSON(w, status, body)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", i18n.T(reqLang(r), "server.api.err.invalid_json", "reason", err.Error()))
		return false
	}
	return true
}

// resolveIssue は ID のイシューを、権限を確かめて引く。slug があればそのプロジェクト内だけを探す
// （ファイルモードの CLI はプロジェクト内だけを探すため）。権限の無いプロジェクトのイシューは「見つからない」。
// write なら変更の権限（editor 以上）も確かめる。
func (s *Server) resolveIssue(ctx context.Context, lang i18n.Lang, u store.User, id, slug string, write bool) (store.Project, store.IssueRow, error) {
	projects, roles, err := store.AccessibleProjects(ctx, s.db, u)
	if err != nil {
		return store.Project{}, store.IssueRow{}, err
	}
	byID := map[int64]store.Project{}
	var scope int64
	for _, pr := range projects {
		byID[pr.ID] = pr
		if pr.Slug == slug {
			scope = pr.ID
		}
	}
	if slug != "" && scope == 0 {
		return store.Project{}, store.IssueRow{}, &service.Error{Kind: service.NotFound, Code: "not_found", Message: i18n.T(lang, "server.api.err.project_not_found", "project", slug)}
	}
	row, err := s.svc.Locate(ctx, id, scope)
	if err == nil {
		if _, ok := byID[row.ProjectID]; !ok {
			err = &service.Error{Kind: service.NotFound, Code: "not_found", Message: i18n.T(lang, "server.api.err.issue_not_found", "id", strings.ToUpper(id))}
		}
	}
	if err != nil {
		return store.Project{}, store.IssueRow{}, err
	}
	pr := byID[row.ProjectID]
	if write && !canWrite(roles[pr.ID]) {
		return store.Project{}, store.IssueRow{}, forbidden(lang, pr.Slug, i18n.T(lang, "server.api.err.what_update"))
	}
	return pr, row, nil
}

// forbidden は閲覧のみの権限で変更しようとしたときのエラー。what は訳し終えた語を渡す
// （ID を変数で渡すと、訳の抜けを見つけるテストが拾えない）。
func forbidden(lang i18n.Lang, slug, what string) *service.Error {
	return &service.Error{Kind: service.Forbidden, Code: "forbidden",
		Message: i18n.T(lang, "server.api.err.forbidden", "project", slug, "what", what)}
}

// issueFor は resolveIssue の HTTP 版（?project=<slug>。エラーは応答に書く）。
func (s *Server) issueFor(w http.ResponseWriter, r *http.Request, write bool) (store.Project, store.IssueRow, bool) {
	pr, row, err := s.resolveIssue(r.Context(), reqLang(r), principalFrom(r.Context()).User, r.PathValue("id"), r.URL.Query().Get("project"), write)
	if err != nil {
		s.serviceError(w, r, err)
		return store.Project{}, store.IssueRow{}, false
	}
	return pr, row, true
}

func canWrite(role string) bool { return service.CanWrite(role) }

func (s *Server) stamp() string { return s.svc.Now().In(s.svc.Loc).Format("2006-01-02 15:04") }
