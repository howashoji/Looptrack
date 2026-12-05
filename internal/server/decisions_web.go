package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// 判断の依頼の受信箱（/p/{slug}/decisions）と回答の送信（POST /p/{slug}/decisions/{id}/answer）。
// どの依頼をどちらの表に出すか・並び順は service.DecisionInbox、回答の検査（回答者の本人・Web の経路・回答済み）は
// service.AnswerDecision が持つ。ここは結果を描くことと、フォームの値を渡すことだけを行う。

// decisionOptionView は選択肢 1 つ。Number は 1 から数える（回答のフォームの値）。
type decisionOptionView struct {
	Number      int
	Text        string
	Recommended bool
}

// decisionView は受信箱の依頼 1 件の表示。
type decisionView struct {
	service.DecisionInboxItem
	Options     []decisionOptionView
	KindText    string
	Created     string
	WaitingText string
	Expires     string
	Expired     bool
	TimeoutText string
	// ProceededText は、答えが無いまま期限を過ぎ推奨の案で進む依頼に添える 1 行（AI が先へ進んでいることがある）
	ProceededText string
	SessionText   string
	SessionState  string
	// Form は回答のフォームを出すか（自分が回答者の表だけ）
	Form bool
	// Lang・Slug・CSRF は 1 件を描く部分テンプレートに渡す画面の値
	Lang       i18n.Lang
	Slug, CSRF string
	// Cross は全プロジェクトの受信箱（/decisions）で描くか。プロジェクトの名前と、回答の後に戻る先の固定の値をフォームに添える。
	// ProjectName はその名前、Kind は戻った後も保つ絞り込みの種類（service.DecisionKindFilter で読んだ値）
	Cross       bool
	ProjectName string
	Kind        string
}

func (s *Server) decisionViews(lang i18n.Lang, slug, csrf string, items []service.DecisionInboxItem, form bool) []decisionView {
	out := make([]decisionView, 0, len(items))
	for _, it := range items {
		r := it.Request
		v := decisionView{DecisionInboxItem: it, Form: form, Lang: lang, Slug: slug, CSRF: csrf, Created: r.CreatedAt.In(s.svc.Loc).Format("2006-01-02 15:04"),
			WaitingText: decisionElapsed(lang, it.Waiting), Expired: it.State == domain.DecisionStateExpired}
		for i, o := range r.Options {
			v.Options = append(v.Options, decisionOptionView{Number: i + 1, Text: o, Recommended: int64(i+1) == r.Recommended})
		}
		v.KindText = i18n.T(lang, "server.web.decisions.kind_decision")
		if r.Kind == domain.DecisionKindApproval {
			v.KindText = i18n.T(lang, "server.web.decisions.kind_approval")
		}
		if !r.ExpiresAt.IsZero() {
			v.Expires = r.ExpiresAt.In(s.svc.Loc).Format("2006-01-02 15:04")
		}
		v.TimeoutText = i18n.T(lang, "server.web.decisions.timeout_wait")
		if r.OnTimeout == store.DecisionOnTimeoutRecommended {
			v.TimeoutText = i18n.T(lang, "server.web.decisions.timeout_recommended")
			if v.Expired {
				v.ProceededText = i18n.T(lang, "server.web.decisions.expired_recommended")
			}
		}
		if it.Session != nil {
			v.SessionText, v.SessionState = presenceStateText(lang, *it.Session), it.Session.State
		} else {
			v.SessionText = i18n.T(lang, "server.web.decisions.session_unknown")
		}
		out = append(out, v)
	}
	return out
}

// crossDecisionViews は全プロジェクトの受信箱の依頼を描く値にする。1 件の描き方は decisionViews と同じ。
func (s *Server) crossDecisionViews(lang i18n.Lang, csrf, kind string, items []service.CrossDecisionInboxItem, form bool) []decisionView {
	out := make([]decisionView, 0, len(items))
	for _, it := range items {
		v := s.decisionViews(lang, it.Project.Slug, csrf, []service.DecisionInboxItem{it.DecisionInboxItem}, form)[0]
		v.Cross, v.ProjectName, v.Kind = true, it.Project.Name, kind
		out = append(out, v)
	}
	return out
}

// decisionElapsed は待っている長さを分・時間と分・日と時間で出す。
func decisionElapsed(lang i18n.Lang, d time.Duration) string {
	if d < 48*time.Hour {
		return presenceElapsed(lang, d)
	}
	h := int(d / time.Hour)
	return i18n.T(lang, "server.web.decisions.elapsed_days", "days", h/24, "hours", h%24)
}

// decisionsPage は受信箱。プロジェクトを閲覧できない利用者にはほかの画面と同じ 404 の画面を返す。
func (s *Server) decisionsPage(w http.ResponseWriter, r *http.Request, p *principal) {
	s.renderDecisions(w, r, p, http.StatusOK, nil)
}

// renderDecisions は受信箱を描く。se があれば回答が拒まれた理由として画面の上に出し、その状態で返す。
func (s *Server) renderDecisions(w http.ResponseWriter, r *http.Request, p *principal, status int, se *service.Error) {
	lang := reqLang(r)
	a := service.Actor{UserID: p.User.ID, Via: "web", Lang: lang}
	box, err := s.svc.DecisionInbox(r.Context(), a, r.PathValue("slug"))
	if err != nil {
		s.memoryPageError(w, r, err)
		return
	}
	data := map[string]any{"User": p.User, "CSRF": p.Session.CSRFToken, "Base": s.cfg.BasePath, "Slug": box.Project.Slug,
		"Name": box.Project.Name, "RequestsOn": box.RequestsOn, "Truncated": box.Truncated,
		"Mine":   s.decisionViews(lang, box.Project.Slug, p.Session.CSRFToken, box.Mine, true),
		"Others": s.decisionViews(lang, box.Project.Slug, p.Session.CSRFToken, box.Others, false)}
	if se != nil {
		data["Error"], data["ErrorCode"] = i18n.Text(lang, se), se.Code
	}
	setProjectTabs(data, tabDecisions, box)
	s.render(w, r, status, "decisions.html", data)
}

// crossDecisionReturn はフォームの hidden の値 return が全プロジェクトの受信箱を指すときの固定の値。
// 戻り先はこの値かどうかだけで決め、送られた文字列を URL として使わない（任意の場所へ飛ばさない）。
const crossDecisionReturn = "cross"

// crossDecisionsPath は全プロジェクトの受信箱の URL。kind は service.DecisionKindFilter で読んだ値だけを付ける。
func (s *Server) crossDecisionsPath(kind string) string {
	if kind = service.DecisionKindFilter(kind); kind != "" {
		return s.cfg.BasePath + "/decisions?kind=" + kind
	}
	return s.cfg.BasePath + "/decisions"
}

// crossDecisionsPage は全プロジェクトの受信箱（GET {base}/decisions）。並べるのはハブと同じく参加しているプロジェクトだけで、
// 管理者も参加分だけにする。種類の絞り込みは ?kind=（知らない値は絞り込まない）。
func (s *Server) crossDecisionsPage(w http.ResponseWriter, r *http.Request, p *principal) {
	s.renderCrossDecisions(w, r, p, http.StatusOK, r.URL.Query().Get("kind"), nil)
}

// renderCrossDecisions は全プロジェクトの受信箱を描く。se があれば回答が拒まれた理由として画面の上に出し、その状態で返す。
func (s *Server) renderCrossDecisions(w http.ResponseWriter, r *http.Request, p *principal, status int, kind string, se *service.Error) {
	lang := reqLang(r)
	projects, _, err := s.listedProjects(r.Context(), p.User, false)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	a := service.Actor{UserID: p.User.ID, Via: "web", Lang: lang}
	box, err := s.svc.CrossDecisionInbox(r.Context(), a, projects, kind)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	truncated := make([]string, 0, len(box.Truncated))
	for _, pr := range box.Truncated {
		truncated = append(truncated, pr.Name)
	}
	type kindLink struct {
		Value, Text, Href string
		Current           bool
	}
	kinds := []kindLink{{"", i18n.T(lang, "server.web.cross_decisions.kind_all"), s.crossDecisionsPath(""), box.Kind == ""}}
	kinds = append(kinds,
		kindLink{domain.DecisionKindApproval, i18n.T(lang, "server.web.decisions.kind_approval"), s.crossDecisionsPath(domain.DecisionKindApproval), box.Kind == domain.DecisionKindApproval},
		kindLink{domain.DecisionKindDecision, i18n.T(lang, "server.web.decisions.kind_decision"), s.crossDecisionsPath(domain.DecisionKindDecision), box.Kind == domain.DecisionKindDecision})
	data := map[string]any{"User": p.User, "CSRF": p.Session.CSRFToken, "Base": s.cfg.BasePath, "Kinds": kinds,
		"Projects": len(projects), "Truncated": strings.Join(truncated, ", "),
		"Mine":   s.crossDecisionViews(lang, p.Session.CSRFToken, box.Kind, box.Mine, true),
		"Others": s.crossDecisionViews(lang, p.Session.CSRFToken, box.Kind, box.Others, false)}
	if se != nil {
		data["Error"], data["ErrorCode"] = i18n.Text(lang, se), se.Code
	}
	s.render(w, r, status, "cross_decisions.html", data)
}

// decisionAnswerSubmit は受信箱のフォームからの回答。検査は service.AnswerDecision に任せ、通れば受信箱へ 303 で戻す。
// 拒まれたら理由を受信箱の上に出し、service の種類に合った状態で返す。全プロジェクトの受信箱から送ったとき
// （hidden の return が crossDecisionReturn）は、戻る先も理由を出す画面も全プロジェクトの受信箱にする。
func (s *Server) decisionAnswerSubmit(w http.ResponseWriter, r *http.Request, p *principal) {
	slug := r.PathValue("slug")
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.notFoundPage(w, r, i18n.T(reqLang(r), "server.web.decisions.not_found", "id", r.PathValue("id")))
		return
	}
	// 選ばないときは 0（文章だけの回答）。数として読めない値は範囲の外として service に拒ませる
	choice := 0
	if v := strings.TrimSpace(r.PostFormValue("choice")); v != "" {
		if choice, err = strconv.Atoi(v); err != nil {
			choice = -1
		}
	}
	cross, kind := r.PostFormValue("return") == crossDecisionReturn, r.PostFormValue("kind")
	_, err = s.svc.AnswerDecision(r.Context(), actor(r), service.DecisionAnswerInput{Project: slug, ID: id, Choice: choice,
		Note: r.PostFormValue("note")})
	if err == nil {
		back := s.cfg.BasePath + "/p/" + slug + "/decisions"
		if cross {
			back = s.crossDecisionsPath(kind)
		}
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	var se *service.Error
	if !errors.As(err, &se) {
		s.internalError(w, r, err)
		return
	}
	status := map[service.Kind]int{service.Invalid: http.StatusBadRequest, service.NotFound: http.StatusNotFound,
		service.Forbidden: http.StatusForbidden, service.Conflict: http.StatusConflict, service.Rejected: http.StatusUnprocessableEntity,
		service.TooLarge: http.StatusRequestEntityTooLarge}[se.Kind]
	if status == 0 {
		status = http.StatusBadRequest
	}
	if cross {
		s.renderCrossDecisions(w, r, p, status, kind, se)
		return
	}
	s.renderDecisions(w, r, p, status, se)
}
