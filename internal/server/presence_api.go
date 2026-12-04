package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
)

// 在席（docs/server/DESIGN.md §9-9）の REST と画面。動いているかの判定・権限・検査は service（presence.go）にあり、
// ここでは HTTP の形だけを決める。セッションは X-Looptrack-Session で受け取る。
//
//	POST   /api/v1/projects/{slug}/presence  在席を送る（{agent, machine_label, branch, head_sha, directory, start}。start はセッションの開始の印）
//	DELETE /api/v1/projects/{slug}/presence  セッションの終わり（在席を外す）
//	GET    /api/v1/projects/{slug}/presence  セッションを状態つきで返す（作業中・返答待ち・停止。参加者が読め、自分のセッションも含む）

// presenceJSON は動いているセッション 1 本。
type presenceJSON struct {
	User         string   `json:"user"`
	Agent        string   `json:"agent"`
	MachineLabel string   `json:"machine_label"`
	SessionID    string   `json:"session_id"`
	Branch       string   `json:"branch"`
	HeadSHA      string   `json:"head_sha"`
	Directory    string   `json:"directory"`
	Issues       []string `json:"issues"`
	LastSeenAt   string   `json:"last_seen_at"`
	// State は working・waiting・stopped のどれか
	State string `json:"state"`
	// PendingDecisions は返答待ちに数える判断の依頼の件数
	PendingDecisions int `json:"pending_decisions"`
	// WaitingSince は返答待ちの依頼のうち最も古いものを出した時刻（無ければ空）
	WaitingSince string `json:"waiting_since"`
	// IdleSeconds は最後に送ってからの秒数（在席の行が無く依頼から作った行は null）
	IdleSeconds *int64 `json:"idle_seconds"`
}

func presencesJSON(list []service.PresenceState) []presenceJSON {
	out := make([]presenceJSON, 0, len(list))
	for _, p := range list {
		issues := p.Issues
		if issues == nil {
			issues = []string{}
		}
		j := presenceJSON{User: p.UserLogin, Agent: p.Agent, MachineLabel: p.MachineLabel, SessionID: p.SessionID, Branch: p.Branch,
			HeadSHA: p.HeadSHA, Directory: p.Directory, Issues: issues, LastSeenAt: p.LastSeenAt.UTC().Format(time.RFC3339),
			State: p.State, PendingDecisions: p.PendingDecisions}
		if !p.WaitingSince.IsZero() {
			j.WaitingSince = p.WaitingSince.UTC().Format(time.RFC3339)
		}
		if p.NoPresence { // 送った時刻が無い行（依頼から作った行）は時刻を空にする
			j.LastSeenAt = ""
		} else {
			idle := int64(p.Idle / time.Second)
			j.IdleSeconds = &idle
		}
		out = append(out, j)
	}
	return out
}

// presenceLines は動いているセッションを人が読む行にする（MCP の project_summary）。
func presenceLines(list []service.PresenceState, loc *time.Location) string {
	lines := make([]string, 0, len(list))
	for _, p := range list {
		lines = append(lines, strings.Join([]string{p.UserLogin, presenceClaim(p.MachineLabel), orDashText(p.Agent), presenceClaim(p.Branch), orDashText(presenceHead(p.HeadSHA)),
			presenceClaim(p.Directory), orDashText(strings.Join(p.Issues, ",")), p.LastSeenAt.In(loc).Format("2006-01-02 15:04")}, "  "))
	}
	return strings.Join(lines, "\n")
}

// presenceClaim は参加者が名乗った値をバッククォートで囲む（AI の文脈で地の文に見えないように。値にバッククォートは入らない）。
func presenceClaim(v string) string {
	if v == "" {
		return "-"
	}
	return "`" + v + "`"
}

func presenceHead(sha string) string {
	return sha[:min(len(sha), 8)]
}

type presenceRequest struct {
	Agent        string `json:"agent,omitempty"`
	MachineLabel string `json:"machine_label,omitempty"`
	Branch       string `json:"branch,omitempty"`
	HeadSHA      string `json:"head_sha,omitempty"`
	Directory    string `json:"directory,omitempty"`
	// Start はセッションの開始の印（SessionStart の送信だけが付ける。古いクライアントは送らない）
	Start bool `json:"start,omitempty"`
}

// apiReportPresence は POST /projects/{slug}/presence。
func (s *Server) apiReportPresence(w http.ResponseWriter, r *http.Request) {
	var req presenceRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	err := s.svc.ReportPresence(r.Context(), actor(r), service.PresenceInput{Project: r.PathValue("slug"), Agent: req.Agent, MachineLabel: req.MachineLabel,
		Branch: req.Branch, HeadSHA: req.HeadSHA, Directory: req.Directory, Start: req.Start})
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiEndPresence は DELETE /projects/{slug}/presence。
func (s *Server) apiEndPresence(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.EndPresence(r.Context(), actor(r), r.PathValue("slug")); err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// apiListPresence は GET /projects/{slug}/presence。状態の規則と権限は service（SessionStates・memoryAccess）にある。
func (s *Server) apiListPresence(w http.ResponseWriter, r *http.Request) {
	list, _, err := s.svc.ListSessionStates(r.Context(), actor(r), r.PathValue("slug"))
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": presencesJSON(list)})
}

// presenceListPage は /p/{slug}/presence（セッションを状態つきで並べる一覧。閲覧だけ）。状態の規則と権限は service（SessionStates・memoryAccess）にある。
func (s *Server) presenceListPage(w http.ResponseWriter, r *http.Request, p *principal) {
	lang := reqLang(r)
	a := service.Actor{UserID: p.User.ID, Via: "web", Lang: lang}
	list, pr, err := s.svc.ListSessionStates(r.Context(), a, r.PathValue("slug"))
	if err != nil {
		s.memoryPageError(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, "presence.html", map[string]any{"User": p.User, "CSRF": p.Session.CSRFToken, "Base": s.cfg.BasePath,
		"Slug": pr.Slug, "Name": pr.Name, "Sessions": s.presenceRows(lang, list),
		"Minutes": int(service.PresenceActive / time.Minute), "Hours": int(service.PresenceStopWindow / time.Hour)})
}

// presenceRow は在席の画面とダッシュボードのセッションの区画の 1 行（表示の形だけ。状態は service が決めた値）。
type presenceRow struct {
	service.PresenceState
	Head, Seen, IssueList, StateText string
}

// presenceRows は状態つきの一覧を画面の行にする。依頼から作った行（送った時刻が無い）の時刻は「-」にする。
func (s *Server) presenceRows(lang i18n.Lang, list []service.PresenceState) []presenceRow {
	rows := make([]presenceRow, 0, len(list))
	for _, x := range list {
		seen := "-"
		if !x.NoPresence {
			seen = x.LastSeenAt.In(s.svc.Loc).Format("2006-01-02 15:04")
		}
		rows = append(rows, presenceRow{x, presenceHead(x.HeadSHA), seen, strings.Join(x.Issues, ", "), presenceStateText(lang, x)})
	}
	return rows
}

// presenceStateText は状態を文字で出す。返答待ちには未回答の依頼の件数を、停止には最後に送ってからの経過時間を添える。
func presenceStateText(lang i18n.Lang, x service.PresenceState) string {
	switch x.State {
	case service.PresenceStateWaiting:
		return i18n.TN(lang, "server.web.presence.state_waiting", x.PendingDecisions, "count", x.PendingDecisions)
	case service.PresenceStateStopped:
		return i18n.T(lang, "server.web.presence.state_stopped", "elapsed", presenceElapsed(lang, x.Idle))
	}
	return i18n.T(lang, "server.web.presence.state_working")
}

// presenceElapsed は経過時間を分か「時間と分」で出す（停止は PresenceStopWindow までなので日の単位は要らない）。
func presenceElapsed(lang i18n.Lang, d time.Duration) string {
	m := int(d / time.Minute)
	if m < 60 {
		return i18n.T(lang, "server.web.presence.elapsed_minutes", "minutes", m)
	}
	return i18n.T(lang, "server.web.presence.elapsed_hours", "hours", m/60, "minutes", m%60)
}
