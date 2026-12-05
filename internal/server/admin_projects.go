package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

func (s *Server) adminProjectsPage(w http.ResponseWriter, r *http.Request, p *principal) {
	s.renderAdminProjects(w, r, p, adminResult{})
}

func (s *Server) renderAdminProjects(w http.ResponseWriter, r *http.Request, p *principal, res adminResult) {
	ctx := r.Context()
	projects, err := store.ListProjects(ctx, s.db)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	members, err := store.AllMembers(ctx, s.db)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	users, err := store.ListUsers(ctx, s.db)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	type userOpt struct{ Login, Name string }
	type projRow struct {
		Slug, Name, Prefix, MyRole string
		Members                    []store.ProjectMember
		Candidates                 []userOpt // まだ参加していない利用者（追加の選択肢）
		SendPrompts                gateRow   // 指示文の作業名を送るか（usage.send_prompts）と直近の変更
	}
	rows := make([]projRow, 0, len(projects))
	var archived []projRow // アーカイブ済み（名前と slug と「戻す」だけを出す）
	for _, pr := range projects {
		if pr.Archived {
			archived = append(archived, projRow{Slug: pr.Slug, Name: pr.Name, Prefix: pr.Prefix})
			continue
		}
		row := projRow{Slug: pr.Slug, Name: pr.Name, Prefix: pr.Prefix, Members: members[pr.ID]}
		if row.SendPrompts, err = s.sendPromptsRowOf(ctx, reqLang(r), pr); err != nil {
			s.internalError(w, r, err)
			return
		}
		in := map[string]bool{}
		for _, m := range row.Members {
			in[m.Login] = true
			if m.Login == p.User.Login {
				row.MyRole = m.Role
			}
		}
		for _, u := range users {
			if !in[u.Login] && !u.Disabled {
				row.Candidates = append(row.Candidates, userOpt{u.Login, u.DisplayName})
			}
		}
		rows = append(rows, row)
	}
	status := res.status
	if status == 0 {
		status = http.StatusOK
	}
	// どこでも切のままの、既定で切の機能（判定は service の 1 か所。この画面は管理者だけが開ける）
	type featureOff struct{ Notice, Hint string }
	var featuresOff []featureOff
	for _, f := range service.FeaturesOffEverywhere(projects) {
		featuresOff = append(featuresOff, featureOff{service.FeatureOffNotice(reqLang(r), f), service.FeatureEnableHint(reqLang(r), f)})
	}
	s.render(w, r, status, "admin_projects.html", map[string]any{
		"User": p.User, "CSRF": p.Session.CSRFToken, "Projects": rows, "Archived": archived, "MemberRoles": memberRoles,
		"Notice": res.Notice, "Error": res.Error, "Pending": res.pending, "Form": res.form, "FeaturesOff": featuresOff,
	})
}

// adminCreateProject は POST /im/admin/projects（slug・prefix・name。管理者だけ・CSRF は s.web が検査）。
// プロジェクトを作り、作った人を admin で参加させる（1 つのトランザクション。service.CreateProject。MCP の create_project と同じ処理）。
// 作ったらそのプロジェクトの画面へ移る。
func (s *Server) adminCreateProject(w http.ResponseWriter, r *http.Request, p *principal) {
	ctx := r.Context()
	pr := service.NewProjectDefaults(store.Project{
		Slug:   r.PostFormValue("slug"),
		Prefix: r.PostFormValue("prefix"),
		Name:   r.PostFormValue("name"),
	})
	form := map[string]string{"slug": pr.Slug, "prefix": pr.Prefix, "name": pr.Name}
	fail := func(status int, msg string) {
		s.renderAdminProjects(w, r, p, adminResult{Error: msg, status: status, form: form})
	}
	_, err := s.svc.CreateProject(ctx, p.User, pr)
	var se *service.Error
	switch {
	case errors.As(err, &se) && se.Kind == service.Invalid:
		fail(http.StatusBadRequest, i18n.Text(reqLang(r), se))
		return
	case errors.As(err, &se) && se.Kind == service.Conflict:
		fail(http.StatusConflict, i18n.T(reqLang(r), "server.web.admin.err_project_exists", "slug", pr.Slug, "prefix", pr.Prefix))
		return
	case err != nil:
		s.internalError(w, r, err)
		return
	}
	s.cfg.Logger.Info("admin", "action", "project_create", "actor", p.User.Login, "project", pr.Slug, "prefix", pr.Prefix)
	http.Redirect(w, r, s.cfg.BasePath+"/p/"+pr.Slug+"/", http.StatusSeeOther)
}

// adminProjectMember は /im/admin/projects/{slug}/member の POST（login・role。role が空なら外す）。
func (s *Server) adminProjectMember(w http.ResponseWriter, r *http.Request, p *principal) {
	ctx := r.Context()
	lang := reqLang(r)
	fail := func(status int, msg string) {
		s.renderAdminProjects(w, r, p, adminResult{Error: msg, status: status})
	}
	pr, err := store.ProjectBySlug(ctx, s.db, r.PathValue("slug"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(http.StatusNotFound, i18n.T(lang, "server.api.err.project_not_found", "project", r.PathValue("slug")))
		} else {
			s.internalError(w, r, err)
		}
		return
	}
	login := strings.TrimSpace(r.PostFormValue("login"))
	u, err := store.UserByLogin(ctx, s.db, login)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(http.StatusBadRequest, i18n.T(lang, "server.web.admin.err_choose_user"))
		} else {
			s.internalError(w, r, err)
		}
		return
	}
	role := r.PostFormValue("role")
	msg, status, need, err := s.setProjectMember(ctx, lang, p, pr, u, role, r.PostFormValue("replacement"))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if need != nil {
		s.renderAdminProjects(w, r, p, adminResult{Error: msg, status: status,
			pending: newReplacementForm(lang, s.cfg.BasePath+"/admin/projects/"+pr.Slug+"/member", p, "login", u.Login, pr, u, role, need)})
		return
	}
	if status != 0 {
		fail(status, msg)
		return
	}
	s.cfg.Logger.Info("admin", "action", "member", "actor", p.User.Login, "target", u.Login, "project", pr.Slug, "role", role,
		"replacement", r.PostFormValue("replacement"), "via", "projects")
	s.renderAdminProjects(w, r, p, adminResult{Notice: msg})
}
