package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/auth"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// アカウント設定と利用者管理。
// イシューについて画面は閲覧のみ（DESIGN.md §1-1）。ここで扱うのはアカウントだけ。
// 変更はすべて POST（web() が TOTP 済みセッションと CSRF を検査する）。結果は同じ画面を再描画して伝える。

// tokenDays は画面で選べるトークンの有効日数（無期限は CLI の管理コマンドだけで作れる）。
var tokenDays = []int{30, 90, 180, 365}

const defaultTokenDays = 90

var memberRoles = service.MemberRoles

// tokenView は画面に出すトークン 1 件。
type tokenView struct {
	ID       int64
	Kind     string
	Name     string
	Prefix   string
	Created  string
	Expires  string
	LastUsed string
	State    string // 有効 / 期限切れ / 失効
	Active   bool
}

// tokenLists は画面のトークン一覧。失効・期限切れは既定で折りたたむため分けて持つ（行は消さない。
// comments / issue_events の token_id が操作したトークンを指すため）。
type tokenLists struct {
	Active   []tokenView
	Inactive []tokenView
}

func (s *Server) tokenViews(ctx context.Context, lang i18n.Lang, userID int64) (tokenLists, error) {
	var out tokenLists
	ts, err := store.ListTokens(ctx, s.db, userID)
	if err != nil {
		return out, err
	}
	now := s.cfg.Now()
	for i := len(ts) - 1; i >= 0; i-- { // 新しい順
		t := ts[i]
		v := tokenView{ID: t.ID, Kind: t.Kind, Name: t.Name, Prefix: t.Prefix, Created: s.fmtWebTime(sql.NullTime{Time: t.CreatedAt, Valid: true}),
			Expires: s.fmtWebTime(t.ExpiresAt), LastUsed: s.fmtWebTime(t.LastUsedAt), State: i18n.T(lang, "server.web.account.token_state_active"), Active: true}
		if !t.ExpiresAt.Valid {
			v.Expires = i18n.T(lang, "server.web.account.token_no_expiry")
		}
		switch {
		case t.RevokedAt.Valid:
			v.State, v.Active = i18n.T(lang, "server.web.account.token_state_revoked", "at", s.fmtWebTime(t.RevokedAt)), false
		case t.ExpiresAt.Valid && !t.ExpiresAt.Time.After(now):
			v.State, v.Active = i18n.T(lang, "server.web.account.token_state_expired"), false
		}
		if v.Active {
			out.Active = append(out.Active, v)
		} else {
			out.Inactive = append(out.Inactive, v)
		}
	}
	return out, nil
}

// fmtWebTime は画面に出す時刻をプロジェクトの現地時刻（svc.Loc）で描く。
// ?format=md・台帳・レポートと同じ時間帯にする（経路で時刻が食い違わないように、時間帯は svc.Loc だけに置く）。
func (s *Server) fmtWebTime(t sql.NullTime) string {
	if !t.Valid {
		return "-"
	}
	return t.Time.In(s.svc.Loc).Format("2006-01-02 15:04")
}

// ---- アカウント設定（全利用者） ----

// accountNotify は判断の依頼の知らせの送り先（Webhook の URL）を保存する。空にすると設定を消し、何も送らない状態に戻す。
// 検査（https・内向きの宛先の拒否）は service.SetNotifyWebhook の 1 か所にある。URL は鍵を兼ねうるのでログには host も出さない。
func (s *Server) accountNotify(w http.ResponseWriter, r *http.Request, p *principal) {
	v := r.PostFormValue("url")
	if r.PostFormValue("clear") != "" {
		v = ""
	}
	if err := s.svc.SetNotifyWebhook(r.Context(), actor(r), v); err != nil {
		var se *service.Error
		if errors.As(err, &se) {
			s.renderAccount(w, r, p, accountResult{Error: i18n.Text(reqLang(r), err), status: http.StatusBadRequest})
			return
		}
		s.internalError(w, r, err)
		return
	}
	done := "notify"
	if strings.TrimSpace(v) == "" {
		done = "notify-off"
	}
	s.cfg.Logger.Info("account", "action", "notify_webhook", "user", p.User.Login, "set", done == "notify")
	http.Redirect(w, r, s.cfg.BasePath+"/account?done="+done, http.StatusSeeOther)
}

type accountResult struct {
	Notice   string
	Error    string
	NewToken string // 発行直後だけ表示する平文
	NewName  string
	status   int
}

func (s *Server) accountPage(w http.ResponseWriter, r *http.Request, p *principal) {
	var res accountResult
	switch r.URL.Query().Get("done") {
	case "password":
		res.Notice = i18n.T(reqLang(r), "server.web.account.notice_password_changed")
	case "totp":
		res.Notice = i18n.T(reqLang(r), "server.web.account.notice_totp_on")
	case "totp-off":
		res.Notice = i18n.T(reqLang(r), "server.web.account.notice_totp_off")
	case "lang":
		res.Notice = i18n.T(reqLang(r), "server.web.account.notice_lang_changed")
	case "notify":
		res.Notice = i18n.T(reqLang(r), "server.web.account.notice_notify_saved")
	case "notify-off":
		res.Notice = i18n.T(reqLang(r), "server.web.account.notice_notify_cleared")
	}
	s.renderAccount(w, r, p, res)
}

func (s *Server) renderAccount(w http.ResponseWriter, r *http.Request, p *principal, res accountResult) {
	tokens, err := s.tokenViews(r.Context(), reqLang(r), p.User.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	policy, _, err := store.TwoFactorPolicy(r.Context(), s.db)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	notify, err := s.svc.NotifyWebhook(r.Context(), actor(r))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	var notifyLast map[string]string
	if l := notify.Last; l != nil {
		notifyLast = map[string]string{"At": s.fmtWebTime(sql.NullTime{Time: l.CreatedAt, Valid: true}), "Host": l.Host, "Detail": l.Detail,
			"Status": l.Status}
	}
	status := res.status
	if status == 0 {
		status = http.StatusOK
	}
	loginURL := s.publicBase(r) + s.cfg.BasePath
	s.render(w, r, status, "account.html", map[string]any{
		"User": p.User, "CSRF": p.Session.CSRFToken, "Tokens": tokens, "Days": tokenDays, "DefaultDays": defaultTokenDays,
		"Notice": res.Notice, "Error": res.Error, "NewToken": res.NewToken, "NewName": res.NewName,
		"MinPassword":  auth.MinPasswordLen,
		"BrowserLogin": s.placedCommandLines(reqLang(r), "issue login --browser --url "+loginURL),
		"PasteLogin":   s.placedCommandLines(reqLang(r), "issue login --url "+loginURL),
		"RevokeAction": s.cfg.BasePath + "/account/tokens/revoke", "TwoFactorRequired": policy == store.TwoFactorRequired,
		"NotifyHost": notify.Host, "NotifyLast": notifyLast,
	})
}

// commandLine は画面に出すコマンドの 1 行（label は OS の見出し。1 行だけのときは空）。
type commandLine struct{ Label, Command string }

// placedCommandLines は、setup が置いた looptrack で args を実行するコマンド（画面の案内用）。
// サーバは利用者の OS を知らないので、配っている OS ごとに置き場の絶対パスで並べる（macOS・Linux と Windows）。
// 組み方は setup の手順と同じ goSetup.run の 1 か所で、配布ディレクトリにどの OS 向けも無ければ PATH の looptrack になる。
func (s *Server) placedCommandLines(lang i18n.Lang, args string) []commandLine {
	g, err := s.goSetupOf(lang, setupIn{}, "", s.distBinaries(""))
	if err != nil { // 引数の無い呼び出しは誤りにならない。念のため PATH の looptrack に落とす
		return []commandLine{{Command: "looptrack " + args}}
	}
	c, w := g.run(args)
	if w == "" {
		return []commandLine{{Command: c}}
	}
	return []commandLine{
		{Label: i18n.T(lang, "server.web.account.cmd_posix"), Command: c},
		{Label: i18n.T(lang, "server.web.account.cmd_windows"), Command: w},
	}
}

// verifyCurrentPassword は再認証。ログインと同じ回数制限をかけ、失敗を記録する。
func (s *Server) verifyCurrentPassword(r *http.Request, u store.User, password string) (ok bool, locked bool, err error) {
	ctx := r.Context()
	ip := s.clientIP(r)
	locked, err = s.lockedOut(ctx, u.Login, ip)
	if err != nil {
		return false, false, err
	}
	if locked {
		return false, true, nil
	}
	select {
	case s.hashSlot <- struct{}{}:
	case <-ctx.Done():
		return false, false, ctx.Err()
	}
	ok, _ = auth.VerifyPassword(u.PasswordHash, password)
	<-s.hashSlot
	if !ok {
		_ = store.RecordLoginAttempt(ctx, s.db, u.Login, ip, "reauth", false)
	}
	return ok, false, nil
}

// hashNewPassword は 2 回の入力を照合してハッシュにする（同時実行枠を使う）。
// 失敗の理由は ID を持つ error で返す（ここは要求＝言語を知らないので、出す側が文面にする）。
func (s *Server) hashNewPassword(ctx context.Context, pw, confirm string) (string, error) {
	if pw != confirm {
		return "", i18n.Errorf("server.web.account.err_password_mismatch")
	}
	select {
	case s.hashSlot <- struct{}{}:
	case <-ctx.Done():
		return "", i18n.Errorf("server.web.account.err_interrupted")
	}
	hash, err := auth.HashPassword(pw)
	<-s.hashSlot
	if err != nil {
		if errors.Is(err, auth.ErrPasswordPolicy) {
			return "", err
		}
		return "", i18n.Errorf("server.web.account.err_password_unset")
	}
	return hash, nil
}

// adminNewPassword は管理者のフォームの新しいパスワードをハッシュにする。generate が選ばれていれば
// auth.GeneratePassword で生成し（入力欄は使わない）、平文を generated に返す。平文は POST の応答に 1 回だけ描き、
// ログ・リダイレクト・cookie には載せない。選ばれていなければ 2 回の入力を照合する（これまでの経路）。
func (s *Server) adminNewPassword(ctx context.Context, r *http.Request) (hash, generated string, err error) {
	if r.PostFormValue("generate") == "" {
		hash, err = s.hashNewPassword(ctx, r.PostFormValue("password"), r.PostFormValue("confirm"))
		return hash, "", err
	}
	pw, err := auth.GeneratePassword()
	if err != nil {
		return "", "", i18n.Errorf("server.web.account.err_password_unset")
	}
	if hash, err = s.hashNewPassword(ctx, pw, pw); err != nil {
		return "", "", err
	}
	return hash, pw, nil
}

func (s *Server) accountPassword(w http.ResponseWriter, r *http.Request, p *principal) {
	ctx := r.Context()
	ok, locked, err := s.verifyCurrentPassword(r, p.User, r.PostFormValue("current"))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if locked {
		s.renderAccount(w, r, p, accountResult{Error: msgLocked(reqLang(r)), status: http.StatusTooManyRequests})
		return
	}
	if !ok {
		s.renderAccount(w, r, p, accountResult{Error: i18n.T(reqLang(r), "server.web.account.err_current_password"), status: http.StatusUnauthorized})
		return
	}
	hash, hashErr := s.hashNewPassword(ctx, r.PostFormValue("new"), r.PostFormValue("confirm"))
	if hashErr != nil {
		lang := reqLang(r)
		s.renderAccount(w, r, p, accountResult{
			Error:  i18n.T(lang, "server.web.account.err_password_unchanged", "reason", hashErr),
			status: http.StatusBadRequest})
		return
	}
	// 全セッションを破棄してから、この画面のセッションだけ作り直す
	if err := store.SetPassword(ctx, s.db, p.User.ID, hash); err != nil {
		s.internalError(w, r, err)
		return
	}
	if err := s.startSession(w, r, p.User, true, p.Session.TOTPVerified, p.Session.Persistent); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.cfg.Logger.Info("account", "action", "password", "user", p.User.Login, "ip", s.clientIP(r))
	// 新しいセッションの CSRF トークンで描き直す必要があるため、画面は取り直させる
	http.Redirect(w, r, s.cfg.BasePath+"/account?done=password", http.StatusSeeOther)
}

// accountLang は表示の言語の設定を保存する。空（「設定なし」）に戻せる。
//
// 保存した言語は、この利用者のサーバ側の文面（Web・REST・MCP）に効く。端末の LOOPTRACK_LANG は
// これより強い（CLI が X-Looptrack-Lang として送る。優先順は langFor に 1 か所で置いてある）。
//
// ここの i18n.Parse は**利用者の入力を正規形に直し、直せなければ利用者に分かるエラー（400）を返す**
// ためのもので、値の制限そのものではない。制限は store.SetUserLang が持つ（そちらが最後の砦。
// SQLite には CHECK が無く、書き込み経路が増えても守られるようにドメイン操作の側に置いてある）。
func (s *Server) accountLang(w http.ResponseWriter, r *http.Request, p *principal) {
	v := strings.TrimSpace(r.PostFormValue("lang"))
	if v != "" {
		lang, ok := i18n.Parse(v)
		if !ok {
			// 画面の選択肢は「設定なし / 日本語 / English」の 3 つだけなので、ここへ来るのは
			// 画面を通らない要求だけ。それでも文面は利用者の言語で返す。
			s.renderAccount(w, r, p, accountResult{Error: i18n.T(reqLang(r), "server.web.account.err_lang"), status: http.StatusBadRequest})
			return
		}
		v = string(lang)
	}
	if err := store.SetUserLang(r.Context(), s.db, p.User.ID, v); err != nil {
		s.internalError(w, r, err)
		return
	}
	s.cfg.Logger.Info("account", "action", "lang", "user", p.User.Login, "lang", v)
	// 保存した言語で描き直すため、画面は取り直させる（p.User は要求の始めに読んだ古い値）。
	// 取り直した要求の知らせは、保存したばかりの言語で出る（設定が効いていることがそのまま見える）。
	http.Redirect(w, r, s.cfg.BasePath+"/account?done=lang", http.StatusSeeOther)
}

func (s *Server) accountCreateToken(w http.ResponseWriter, r *http.Request, p *principal) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	days, formErr := parseTokenForm(name, r.PostFormValue("days"))
	if formErr != nil {
		s.renderAccount(w, r, p, accountResult{Error: i18n.Text(reqLang(r), formErr), status: http.StatusBadRequest})
		return
	}
	tok, err := s.issueToken(r.Context(), p.User.ID, name, days)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	s.cfg.Logger.Info("account", "action", "token_create", "user", p.User.Login, "name", name, "days", days)
	s.renderAccount(w, r, p, accountResult{NewToken: tok, NewName: name})
}

// parseTokenForm はトークンの発行の入力を確かめる。理由は ID を持つ error で返す（出す側が文面にする）。
func parseTokenForm(name, daysRaw string) (int, error) {
	if name == "" {
		return 0, i18n.Errorf("server.web.account.err_token_name_empty")
	}
	if len([]rune(name)) > 255 {
		return 0, i18n.Errorf("server.web.account.err_token_name_long")
	}
	days, err := strconv.Atoi(daysRaw)
	if err != nil || !containsInt(tokenDays, days) {
		return 0, i18n.Errorf("server.web.account.err_token_days")
	}
	return days, nil
}

func (s *Server) issueToken(ctx context.Context, userID int64, name string, days int) (string, error) {
	tok, prefix, err := auth.NewPAT()
	if err != nil {
		return "", err
	}
	now := s.cfg.Now()
	exp := now.Add(time.Duration(days) * 24 * time.Hour)
	if _, err := store.CreateToken(ctx, s.db, userID, "pat", name, prefix, auth.HashToken(tok), &exp, now); err != nil {
		return "", err
	}
	return tok, nil
}

func (s *Server) accountRevokeToken(w http.ResponseWriter, r *http.Request, p *principal) {
	id, err := strconv.ParseInt(r.PostFormValue("token"), 10, 64)
	if err == nil {
		err = store.RevokeUserToken(r.Context(), s.db, p.User.ID, id)
	}
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange) {
			s.renderAccount(w, r, p, accountResult{Error: i18n.T(reqLang(r), "server.web.account.err_token_missing"), status: http.StatusNotFound})
			return
		}
		s.internalError(w, r, err)
		return
	}
	s.cfg.Logger.Info("account", "action", "token_revoke", "user", p.User.Login, "token_id", id)
	s.renderAccount(w, r, p, accountResult{Notice: i18n.T(reqLang(r), "server.web.account.notice_token_revoked")})
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
