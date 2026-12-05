package server

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/howashoji/looptrack/internal/auth"
	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// ---- 利用者管理（管理者のみ） ----

// admin は管理者以外に 404 を返す（画面の存在を知らせない）。
func (s *Server) admin(next func(http.ResponseWriter, *http.Request, *principal)) http.HandlerFunc {
	return s.web(func(w http.ResponseWriter, r *http.Request, p *principal) {
		if p.User.Role != "admin" {
			s.notFoundPage(w, r, i18n.T(reqLang(r), "server.web.err.page_not_found"))
			return
		}
		next(w, r, p)
	})
}

type adminResult struct {
	Notice   string
	Error    string
	NewToken string
	// Generated は自動生成したパスワードの平文と、その持ち主の login。生成した POST の応答にだけ描く。
	Generated, GeneratedFor string
	status                  int
	form                    map[string]string // 追加に失敗したときの入力の戻し（パスワード以外）
	pending                 *replacementForm  // 参加を外すのに代わりの担当者が要るとき
}

// noStoreGenerated は、自動生成したパスワードを描く応答にキャッシュさせないヘッダを付ける
// （ServeHTTP が全画面に付けるものと同じ値。平文の載る応答では前段の設定に頼らず、ここでも明示する）。
func noStoreGenerated(w http.ResponseWriter, res adminResult) {
	if res.Generated != "" {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Pragma", "no-cache")
	}
}

func (s *Server) adminUsersPage(w http.ResponseWriter, r *http.Request, p *principal) {
	s.renderAdminUsers(w, r, p, adminResult{})
}

func (s *Server) renderAdminUsers(w http.ResponseWriter, r *http.Request, p *principal, res adminResult) {
	users, err := store.ListUsers(r.Context(), s.db)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	type row struct {
		Login, Name, Role, LastLogin string
		TOTP, Disabled               bool
	}
	rows := make([]row, 0, len(users))
	for _, u := range users {
		rows = append(rows, row{Login: u.Login, Name: u.DisplayName, Role: u.Role, LastLogin: s.fmtWebTime(u.LastLoginAt), TOTP: u.TOTPEnabled, Disabled: u.Disabled})
	}
	status := res.status
	if status == 0 {
		status = http.StatusOK
	}
	form := res.form
	if form == nil {
		form = map[string]string{"role": "member"}
	}
	policy, _, err := store.TwoFactorPolicy(r.Context(), s.db)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	noStoreGenerated(w, res)
	s.render(w, r, status, "admin_users.html", map[string]any{
		"TwoFactorLabel": store.TwoFactorLabel(reqLang(r), policy), "TwoFactorRequired": policy == store.TwoFactorRequired,
		"User": p.User, "CSRF": p.Session.CSRFToken, "Users": rows, "Notice": res.Notice, "Error": res.Error,
		"Form": form, "MinPassword": auth.MinPasswordLen,
		"Generated": res.Generated, "GeneratedFor": res.GeneratedFor,
	})
}

func (s *Server) adminCreateUser(w http.ResponseWriter, r *http.Request, p *principal) {
	ctx := r.Context()
	login := strings.TrimSpace(r.PostFormValue("login"))
	name := strings.TrimSpace(r.PostFormValue("name"))
	role := r.PostFormValue("role")
	form := map[string]string{"login": login, "name": name, "role": role}
	bad := func(msg string) {
		s.renderAdminUsers(w, r, p, adminResult{Error: msg, status: http.StatusBadRequest, form: form})
	}
	lang := reqLang(r)
	if !domain.ValidLogin(login) {
		bad(i18n.T(lang, "server.web.admin.err_login_name"))
		return
	}
	if len([]rune(name)) > 255 {
		bad(i18n.T(lang, "server.web.admin.err_display_name"))
		return
	}
	if role != "admin" && role != "member" {
		bad(i18n.T(lang, "server.web.admin.err_role"))
		return
	}
	if _, err := store.UserByLogin(ctx, s.db, login); err == nil {
		bad(i18n.T(lang, "server.web.admin.err_login_taken", "login", login))
		return
	} else if !errors.Is(err, store.ErrNotFound) {
		s.internalError(w, r, err)
		return
	}
	hash, generated, hashErr := s.adminNewPassword(ctx, r)
	if hashErr != nil {
		bad(i18n.Text(reqLang(r), hashErr))
		return
	}
	if _, err := store.CreateUser(ctx, s.db, login, name, hash, role); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.cfg.Logger.Info("admin", "action", "user_create", "actor", p.User.Login, "target", login, "role", role, "password_generated", generated != "")
	notice := i18n.T(lang, "server.web.admin.notice_user_added", "login", login, "role", role)
	if required, err := s.twoFactorRequired(ctx); err == nil && !required {
		notice += i18n.T(lang, "server.web.admin.notice_totp_optional")
	} else {
		notice += i18n.T(lang, "server.web.admin.notice_totp_required")
	}
	s.renderAdminUsers(w, r, p, adminResult{Notice: notice + i18n.T(lang, "server.web.admin.notice_grant_projects"),
		Generated: generated, GeneratedFor: login})
}

// targetUser はパスの {login} の利用者。見つからなければ 404 を返して false。
func (s *Server) targetUser(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	u, err := store.UserByLogin(r.Context(), s.db, r.PathValue("login"))
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.notFoundPage(w, r, i18n.T(reqLang(r), "server.web.err.user_not_found"))
		} else {
			s.internalError(w, r, err)
		}
		return u, false
	}
	return u, true
}

func (s *Server) adminUserPage(w http.ResponseWriter, r *http.Request, p *principal) {
	u, ok := s.targetUser(w, r)
	if !ok {
		return
	}
	s.renderAdminUser(w, r, p, u, adminResult{})
}

func (s *Server) renderAdminUser(w http.ResponseWriter, r *http.Request, p *principal, u store.User, res adminResult) {
	ctx := r.Context()
	// 操作の後の状態を出すため引き直す
	if fresh, err := store.UserByID(ctx, s.db, u.ID); err == nil {
		u = fresh
	}
	ms, err := store.UserMemberships(ctx, s.db, u.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	all, err := store.ListProjects(ctx, s.db)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	tokens, err := s.tokenViews(ctx, reqLang(r), u.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	type projRow struct {
		Slug, Name, Role string
	}
	roles := map[int64]string{}
	for _, m := range ms {
		roles[m.Project.ID] = m.Role
	}
	projects := make([]projRow, 0, len(all))
	for _, pr := range all {
		if pr.Archived { // アーカイブ済みは参加の付け外しの対象に出さない（戻すのはプロジェクト管理から）
			continue
		}
		projects = append(projects, projRow{Slug: pr.Slug, Name: pr.Name, Role: roles[pr.ID]})
	}
	status := res.status
	if status == 0 {
		status = http.StatusOK
	}
	noStoreGenerated(w, res)
	s.render(w, r, status, "admin_user.html", map[string]any{
		"User": p.User, "CSRF": p.Session.CSRFToken, "Target": u, "LastLogin": s.fmtWebTime(u.LastLoginAt),
		"Self": u.ID == p.User.ID, "Projects": projects, "MemberRoles": memberRoles, "Tokens": tokens,
		"Notice": res.Notice, "Error": res.Error, "MinPassword": auth.MinPasswordLen, "Pending": res.pending,
		"RevokeAction": s.cfg.BasePath + "/admin/users/" + u.Login + "/revoke",
		"Generated":    res.Generated, "GeneratedFor": res.GeneratedFor,
	})
}

// adminUserAction は /im/admin/users/{login}/{action} の POST。
func (s *Server) adminUserAction(w http.ResponseWriter, r *http.Request, p *principal) {
	ctx := r.Context()
	u, ok := s.targetUser(w, r)
	if !ok {
		return
	}
	action := r.PathValue("action")
	lang := reqLang(r)
	fail := func(status int, msg string) {
		s.renderAdminUser(w, r, p, u, adminResult{Error: msg, status: status})
	}
	done := func(msg string, attrs ...any) {
		s.cfg.Logger.Info("admin", append([]any{"action", action, "actor", p.User.Login, "target", u.Login}, attrs...)...)
		s.renderAdminUser(w, r, p, u, adminResult{Notice: msg})
	}
	self := u.ID == p.User.ID
	switch action {
	case "role", "disable", "enable", "password", "totp-reset":
		if self {
			fail(http.StatusBadRequest, i18n.T(lang, "server.web.admin.err_self"))
			return
		}
	}

	switch action {
	case "role":
		role := r.PostFormValue("role")
		if role != "admin" && role != "member" {
			fail(http.StatusBadRequest, i18n.T(lang, "server.web.admin.err_role"))
			return
		}
		if u.Role == "admin" && role != "admin" && !u.Disabled {
			if msg := s.keepAnAdmin(ctx, lang); msg != "" {
				fail(http.StatusConflict, msg)
				return
			}
		}
		if err := store.SetRole(ctx, s.db, u.ID, role); err != nil {
			s.internalError(w, r, err)
			return
		}
		done(i18n.T(lang, "server.web.admin.notice_role", "role", role), "role", role)
	case "disable", "enable":
		disable := action == "disable"
		if disable && u.Role == "admin" && !u.Disabled {
			if msg := s.keepAnAdmin(ctx, lang); msg != "" {
				fail(http.StatusConflict, msg)
				return
			}
		}
		if err := store.SetDisabled(ctx, s.db, u.ID, disable); err != nil && !errors.Is(err, store.ErrNotFound) {
			s.internalError(w, r, err)
			return
		}
		if disable {
			done(i18n.T(lang, "server.web.admin.notice_disabled"))
		} else {
			done(i18n.T(lang, "server.web.admin.notice_enabled"))
		}
	case "password":
		hash, generated, hashErr := s.adminNewPassword(ctx, r)
		if hashErr != nil {
			lang := reqLang(r)
			fail(http.StatusBadRequest, i18n.T(lang, "server.web.account.err_password_unchanged", "reason", hashErr))
			return
		}
		if err := store.SetPassword(ctx, s.db, u.ID, hash); err != nil {
			s.internalError(w, r, err)
			return
		}
		if generated == "" {
			done(i18n.T(lang, "server.web.admin.notice_password_reset"))
			return
		}
		s.cfg.Logger.Info("admin", "action", action, "actor", p.User.Login, "target", u.Login, "password_generated", true)
		s.renderAdminUser(w, r, p, u, adminResult{Notice: i18n.T(lang, "server.web.admin.notice_password_reset"),
			Generated: generated, GeneratedFor: u.Login})
	case "totp-reset":
		// 未登録の利用者は更新行が 0 件（ErrNotFound）になるが、結果は同じなので成功として扱う
		if err := store.ResetTOTP(ctx, s.db, u.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			s.internalError(w, r, err)
			return
		}
		if required, err := s.twoFactorRequired(ctx); err == nil && !required {
			done(i18n.T(lang, "server.web.admin.notice_totp_reset_optional"))
		} else {
			done(i18n.T(lang, "server.web.admin.notice_totp_reset"))
		}
	case "member":
		slug := r.PostFormValue("project")
		role := r.PostFormValue("role")
		pr, err := store.ProjectBySlug(ctx, s.db, slug)
		if err != nil {
			fail(http.StatusBadRequest, i18n.T(lang, "server.api.err.project_not_found", "project", slug))
			return
		}
		msg, status, need, err := s.setProjectMember(ctx, lang, p, pr, u, role, r.PostFormValue("replacement"))
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		if need != nil {
			s.renderAdminUser(w, r, p, u, adminResult{Error: msg, status: status,
				pending: newReplacementForm(lang, s.cfg.BasePath+"/admin/users/"+u.Login+"/member", p, "project", pr.Slug, pr, u, role, need)})
			return
		}
		if status != 0 {
			fail(status, msg)
			return
		}
		done(msg, "project", pr.Slug, "role", role, "replacement", r.PostFormValue("replacement"))
	case "revoke":
		id, err := strconv.ParseInt(r.PostFormValue("token"), 10, 64)
		if err == nil {
			err = store.RevokeUserToken(ctx, s.db, u.ID, id)
		}
		if err != nil {
			if errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange) {
				fail(http.StatusNotFound, i18n.T(lang, "server.web.account.err_token_missing"))
				return
			}
			s.internalError(w, r, err)
			return
		}
		done(i18n.T(lang, "server.web.admin.notice_token_revoked"), "token_id", id)
	default:
		s.notFoundPage(w, r, i18n.T(lang, "server.web.err.page_not_found"))
	}
}

// keepAnAdmin は、管理者を 1 人減らすと有効な管理者が 0 人になる場合にメッセージを返す。
func (s *Server) keepAnAdmin(ctx context.Context, lang i18n.Lang) string {
	n, err := store.CountActiveAdmins(ctx, s.db)
	if err != nil || n <= 1 {
		return i18n.T(lang, "server.web.admin.err_last_admin")
	}
	return ""
}

// setProjectMember はプロジェクトの権限を付ける・変える・外す（role が "" なら外す）。利用者の画面と
// プロジェクト管理の画面の両方がこれを使う（同じ操作は同じ結果になる）。
// プロジェクト権限は管理者の /im/admin/* の操作には関係しないため、自分自身の権限も変えられる（有効な管理者の数には
// 関係しない。ただし管理者も参加していないプロジェクトには書けない）。
// 外す・viewer に下げるとき、対象が担当の未クローズのイシューがあれば replacement（代わりの担当の login か "-"）が要る
// （service.SetMembership。無ければ 409 と、画面に出す件数・選択欄の中身 need を返す）。
// 返り値: 画面に出すメッセージ、失敗の HTTP ステータス（成功は 0）、代わりの担当が要るときの中身、内部エラー。
func (s *Server) setProjectMember(ctx context.Context, lang i18n.Lang, p *principal, pr store.Project, u store.User, role, replacement string) (string, int, *service.ReplacementNeeded, error) {
	if role != "" && !contains(memberRoles, role) {
		return i18n.T(lang, "server.web.admin.err_member_role"), http.StatusBadRequest, nil, nil
	}
	res, err := s.svc.SetMembership(ctx, service.Actor{UserID: p.User.ID, TokenID: p.TokenID, Via: "web", Lang: lang}, pr, u, role, replacement)
	var need *service.ReplacementError
	var se *service.Error
	switch {
	case errors.As(err, &need):
		return i18n.Text(lang, need.Err), http.StatusConflict, &need.Need, nil
	case errors.As(err, &se) && se.Kind == service.Invalid:
		return i18n.Text(lang, se), http.StatusBadRequest, nil, nil
	case err != nil:
		return "", 0, nil, err
	}
	return res.Message, 0, nil, nil
}

// replacementForm は、代わりの担当者を選ぶフォーム（setProjectMember が 409 を返したとき、同じ画面に出す）。
type replacementForm struct {
	Action, CSRF         string
	HiddenName, HiddenID string // プロジェクト管理は login、利用者の画面は project
	Slug, Login, Role    string
	What                 string // 参加を外す / 役割を viewer にする
	Issues               []string
	Candidates           []store.Assignable
}

func newReplacementForm(lang i18n.Lang, action string, p *principal, hiddenName, hiddenID string, pr store.Project, u store.User, role string, need *service.ReplacementNeeded) *replacementForm {
	what := i18n.T(lang, "server.web.admin.replace_remove")
	if role != "" {
		what = i18n.T(lang, "server.web.admin.replace_role", "role", role)
	}
	return &replacementForm{Action: action, CSRF: p.Session.CSRFToken, HiddenName: hiddenName, HiddenID: hiddenID,
		Slug: pr.Slug, Login: u.Login, Role: role, What: what, Issues: need.Issues, Candidates: need.Candidates}
}

// ---- プロジェクト管理（管理者のみ） ----
// 全プロジェクトと参加者・役割を並べ、付与・変更・解除する。自分が参加していないプロジェクトを開く導線もここに置く
// （ハブ・API の一覧・MCP は参加しているプロジェクトだけを出すため）。
