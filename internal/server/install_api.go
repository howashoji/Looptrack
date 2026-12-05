package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// ---------------------------------------------------------------- 導入済み通知（REST）

var sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

type installRequest struct {
	Agent         string            `json:"agent"`
	Trigger       string            `json:"trigger"` // hook（フックから）/ manual（looptrack issue installed）
	Source        string            `json:"source"`
	Files         map[string]string `json:"files"`
	ClientVersion string            `json:"client_version"`
	Host          string            `json:"host"`
	Workspace     string            `json:"workspace"`
	// SelfRepo は looptrack 自身のリポジトリ（kit の正本）からの通知。クライアントが判定して送る
	// （internal/client/cli の IsSelfRepo）。立っていれば kit は配布物と比べない
	SelfRepo bool `json:"self_repo"`
	// 導入セット。.claude/.looptrack-kit.json の控え。古い CLI は送らない（loop は none として扱う）
	Core *kitCoreReport `json:"core,omitempty"`
	Loop *kitLoopReport `json:"loop,omitempty"`
	// 実行ファイル。Go 版の CLI（looptrack）が送る。古さを版で判定し、files は 0 件でもよい
	// （入口を置かない導入には配布スクリプトが無い）。送らない通知は撤去した以前の CLI（files が 1 件以上）からのもので、
	// 導入状態は stale（looptrack への置き換えを求める）
	Client *clientReport `json:"client,omitempty"`
}

type clientReport struct {
	Version string `json:"version"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}

var clientPlatformRe = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

type kitCoreReport struct {
	Bundle string `json:"bundle_sha256"`
}

type kitLoopReport struct {
	Installed bool   `json:"installed"`
	Declined  bool   `json:"declined"` // declined_at がある（入っていないときだけ意味を持つ）
	Bundle    string `json:"bundle_sha256"`
	Version   string `json:"version"`
}

// apiPostInstall は POST /projects/{slug}/install。閲覧のみの利用者も送れる（閲覧だけでもフックと CLI は使う）。
func (s *Server) apiPostInstall(w http.ResponseWriter, r *http.Request) {
	pr, _, ok := s.projectFor(w, r, r.PathValue("slug"))
	if !ok {
		return
	}
	var req installRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	lang := reqLang(r)
	bad := func(msg string) { writeError(w, http.StatusBadRequest, "invalid_argument", msg) }
	req.Agent = strings.ToLower(strings.TrimSpace(req.Agent))
	switch {
	case !contains(agentKinds, req.Agent):
		bad(i18n.T(lang, "server.mcp.setup.err.agent", "kinds", strings.Join(agentKinds, " / ")))
		return
	case req.Trigger != "hook" && req.Trigger != "manual":
		bad(i18n.T(lang, "server.mcp.setup.err.trigger"))
		return
	case req.Source != "" && !contains([]string{"link", "copy", "server"}, req.Source):
		bad(i18n.T(lang, "server.mcp.setup.err.source"))
		return
	case len(req.Files) > 32 || (len(req.Files) == 0 && req.Client == nil):
		bad(i18n.T(lang, "server.mcp.setup.err.files"))
		return
	}
	if c := req.Client; c != nil {
		c.Version = strings.TrimSpace(c.Version)
		switch {
		case c.Version == "" || len(c.Version) > 64:
			bad(i18n.T(lang, "server.mcp.setup.err.client_version"))
			return
		case !clientPlatformRe.MatchString(c.OS) || !clientPlatformRe.MatchString(c.Arch):
			bad(i18n.T(lang, "server.mcp.setup.err.client_platform"))
			return
		}
	}
	for n, h := range req.Files {
		if len(n) > 64 || strings.ContainsAny(n, "/\\") || !sha256Re.MatchString(h) {
			bad(i18n.T(lang, "server.mcp.setup.err.file_format", "name", n))
			return
		}
	}
	p := principalFrom(r.Context())
	inst := store.AgentInstall{UserID: p.User.ID, ProjectID: pr.ID, Agent: req.Agent, Source: req.Source, Files: req.Files,
		BundleSHA256: bundleSHA256(req.Files), ClientVersion: req.ClientVersion, Host: req.Host, Workspace: req.Workspace,
		SelfRepo: req.SelfRepo}
	if req.Files == nil {
		inst.Files = map[string]string{}
	}
	if c := req.Client; c != nil {
		inst.ClientVersion, inst.ClientOS, inst.ClientArch = c.Version, c.OS, c.Arch
	}
	if req.Core != nil {
		if req.Core.Bundle != "" && !sha256Re.MatchString(req.Core.Bundle) {
			bad(i18n.T(lang, "server.mcp.setup.err.core_bundle"))
			return
		}
		inst.CoreBundle = req.Core.Bundle
	}
	if l := req.Loop; l != nil {
		switch {
		case l.Bundle != "" && !sha256Re.MatchString(l.Bundle):
			bad(i18n.T(lang, "server.mcp.setup.err.loop_bundle"))
			return
		case len(l.Version) > 64:
			bad(i18n.T(lang, "server.mcp.setup.err.loop_version"))
			return
		case l.Installed:
			inst.LoopState, inst.LoopBundle, inst.LoopVersion = "installed", l.Bundle, l.Version
		case l.Declined:
			inst.LoopState = "declined"
		default:
			inst.LoopState = "none"
		}
	}
	if err := store.UpsertAgentInstall(r.Context(), s.db, inst, req.Trigger == "hook", s.cfg.Now()); err != nil {
		s.internalError(w, r, err)
		return
	}
	st, err := s.installState(r.Context(), lang, p.User.ID, pr, req.Agent)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// apiGetInstall は GET /projects/{slug}/install（自分の導入状態。AI の種類ごと）。
func (s *Server) apiGetInstall(w http.ResponseWriter, r *http.Request) {
	pr, _, ok := s.projectFor(w, r, r.PathValue("slug"))
	if !ok {
		return
	}
	p, lang := principalFrom(r.Context()), reqLang(r)
	out := []installStateJSON{}
	for _, a := range agentKinds {
		st, err := s.installState(r.Context(), lang, p.User.ID, pr, a)
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		out = append(out, st)
	}
	latest, _ := latestDist()
	writeJSON(w, http.StatusOK, map[string]any{"project": pr.Slug, "installs": out,
		"latest_core_bundle_sha256": latest.Core, "latest_loop_bundle_sha256": latest.Loop})
}

// ---------------------------------------------------------------- 取得券（トークンの無い端末から配布物を取る）

// newSetupTicket は配布物の取得だけに使える期限つきの券を作る（LOOPTRACK_SECRET_KEY で暗号化。DB に置かない）。
// MCP の接続（OAuth）はあるが CLI のトークンがまだ無い端末が、setup の手順で配布物を取るために使う。
func (s *Server) newSetupTicket(userID int64) (string, time.Time, error) {
	if s.cfg.Box == nil {
		return "", time.Time{}, i18n.Errorf("server.setup.err.no_secret_key")
	}
	exp := s.cfg.Now().Add(setupTicketTTL)
	sealed, err := s.cfg.Box.Seal([]byte(fmt.Sprintf("%s|%d|%d", setupTicketKind, userID, exp.Unix())))
	if err != nil {
		return "", time.Time{}, err
	}
	return base64.RawURLEncoding.EncodeToString(sealed), exp, nil
}

func (s *Server) checkSetupTicket(r *http.Request, ticket string) bool {
	if s.cfg.Box == nil {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(ticket)
	if err != nil {
		return false
	}
	plain, err := s.cfg.Box.Open(raw)
	if err != nil {
		return false
	}
	parts := strings.Split(string(plain), "|")
	if len(parts) != 3 || parts[0] != setupTicketKind {
		return false
	}
	uid, err1 := strconv.ParseInt(parts[1], 10, 64)
	exp, err2 := strconv.ParseInt(parts[2], 10, 64)
	if err1 != nil || err2 != nil || s.cfg.Now().Unix() > exp {
		return false
	}
	u, err := store.UserByID(r.Context(), s.db, uid)
	return err == nil && !u.Disabled
}

func (s *Server) setupTicketError(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusForbidden, "invalid_ticket", i18n.T(reqLang(r), "server.mcp.setup.err.ticket"))
}

// setupDistList は GET /setup/{ticket}/（配布物の一覧。GET /api/v1/dist と同じ形）。
func (s *Server) setupDistList(w http.ResponseWriter, r *http.Request) {
	if !s.checkSetupTicket(r, r.PathValue("ticket")) {
		s.setupTicketError(w, r)
		return
	}
	s.apiDist(w, r)
}

// setupDistFile は GET /setup/{ticket}/{name}（本体。X-Looptrack-SHA256 にハッシュ）。
func (s *Server) setupDistFile(w http.ResponseWriter, r *http.Request) {
	if !s.checkSetupTicket(r, r.PathValue("ticket")) {
		s.setupTicketError(w, r)
		return
	}
	s.apiDistFile(w, r)
}
