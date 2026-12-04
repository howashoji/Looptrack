package server

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// 在席の状態の一覧（GET /presence）と、summary・MCP の active_sessions に増えた欄。状態の規則の本体は service（presence.go）にあり、
// ここでは経路が service を通って同じ形を返すことと、権限と行の範囲を確かめる。

type presenceList struct {
	Sessions []presenceJSON `json:"sessions"`
}

func presenceOf(list []presenceJSON, session string) (presenceJSON, bool) {
	for _, p := range list {
		if p.SessionID == session {
			return p, true
		}
	}
	return presenceJSON{}, false
}

// 期限の無い依頼を出したセッションは、在席が 15 分以内でも 16 分前でも state=waiting・pending_decisions=1。
// summary の active_sessions は 15 分以内の行だけで、既存の 9 欄の値は変わらず 4 欄が増える。16 分前のセッションは出ない。
func TestPresenceStateAPI(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "pst", true)
	ed := timelinePostMember(t, e, pr, "pst-ed", "editor", "s-ed")
	vi := timelinePostMember(t, e, pr, "pst-vi", "viewer", "s-vi")
	ed.json(http.StatusCreated, "POST", "/projects/pst/issues", map[string]any{"title": "止められているイシュー"}, nil)
	start := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	e.setClock(start)
	beat := map[string]any{"agent": "claude-code", "machine_label": "box-e", "branch": "main", "head_sha": "abcdef0", "directory": "repo"}
	ed.json(http.StatusOK, "POST", "/projects/pst/presence", beat, nil)

	list := func(c *apiClient) []presenceJSON {
		t.Helper()
		var l presenceList
		c.json(http.StatusOK, "GET", "/projects/pst/presence", nil, &l)
		if l.Sessions == nil {
			t.Fatal("sessions が null")
		}
		return l.Sessions
	}
	// 依頼の前は working（対照）。自分のセッションも一覧に出る
	if p, ok := presenceOf(list(ed), "s-ed"); !ok || p.State != "working" || p.PendingDecisions != 0 || p.WaitingSince != "" || p.IdleSeconds == nil || *p.IdleSeconds != 0 {
		t.Fatalf("依頼の前: %+v %v", p, ok)
	}
	ed.json(http.StatusCreated, "POST", "/projects/pst/decisions", decisionAskBody("PST-0001"), nil)
	p, ok := presenceOf(list(vi), "s-ed")
	if !ok || p.State != "waiting" || p.PendingDecisions != 1 || p.WaitingSince != start.Format(time.RFC3339) {
		t.Fatalf("15 分以内: %+v %v", p, ok)
	}

	// summary（viewer のセッションから）: 9 欄の値はそのまま、4 欄が増える
	var sum struct {
		Others []map[string]any `json:"active_sessions"`
	}
	vi.json(http.StatusOK, "GET", "/projects/pst/summary", nil, &sum)
	if len(sum.Others) != 1 {
		t.Fatalf("summary の active_sessions: %+v", sum.Others)
	}
	row := sum.Others[0]
	want := map[string]any{"user": "pst-ed", "agent": "claude-code", "machine_label": "box-e", "session_id": "s-ed", "branch": "main",
		"head_sha": "abcdef0", "directory": "repo", "last_seen_at": start.Format(time.RFC3339),
		"state": "waiting", "pending_decisions": float64(1), "waiting_since": start.Format(time.RFC3339), "idle_seconds": float64(0)}
	for k, v := range want {
		if row[k] != v {
			t.Errorf("summary の %s: %#v, want %#v", k, row[k], v)
		}
	}
	if issues, ok := row["issues"].([]any); !ok || len(issues) != 0 {
		t.Errorf("summary の issues: %#v", row["issues"])
	}
	if len(row) != 13 {
		t.Errorf("欄の数: %d %v", len(row), row)
	}
	// MCP の project_summary も同じ形
	m := e.mcpAs(vi.token, map[string]string{"X-Looptrack-Project": "pst", "X-Looptrack-Session": "s-vi"})
	_, sc := m.call("project_summary", map[string]any{}, false)
	raw, _ := json.Marshal(sc["active_sessions"])
	var mcpRows []presenceJSON
	if err := json.Unmarshal(raw, &mcpRows); err != nil || len(mcpRows) != 1 || mcpRows[0].State != "waiting" || mcpRows[0].PendingDecisions != 1 {
		t.Fatalf("MCP の active_sessions: %v %s", err, raw)
	}

	// 16 分前: 一覧では waiting のまま、summary からは今と同じく外れる
	e.setClock(start.Add(16 * time.Minute))
	p, ok = presenceOf(list(vi), "s-ed")
	if !ok || p.State != "waiting" || p.PendingDecisions != 1 || p.IdleSeconds == nil || *p.IdleSeconds != 16*60 {
		t.Fatalf("16 分前: %+v %v", p, ok)
	}
	sum.Others = nil
	vi.json(http.StatusOK, "GET", "/projects/pst/summary", nil, &sum)
	if len(sum.Others) != 0 {
		t.Errorf("16 分前のセッションが summary に出た: %+v", sum.Others)
	}
}

// 在席の行が無いセッション（MCP の接続 ID）の依頼は、waiting で idle_seconds が null の行として出る。
func TestPresenceStateAPIWithoutPresence(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "psn", true)
	ed := timelinePostMember(t, e, pr, "psn-ed", "editor", "mcp-conn:xyz")
	vi := timelinePostMember(t, e, pr, "psn-vi", "viewer", "s-vi")
	ed.json(http.StatusCreated, "POST", "/projects/psn/issues", map[string]any{"title": "止められているイシュー"}, nil)
	ed.json(http.StatusCreated, "POST", "/projects/psn/decisions", decisionAskBody("PSN-0001"), nil)
	var raw struct {
		Sessions []map[string]any `json:"sessions"`
	}
	vi.json(http.StatusOK, "GET", "/projects/psn/presence", nil, &raw)
	if len(raw.Sessions) != 1 {
		t.Fatalf("行数: %+v", raw.Sessions)
	}
	r := raw.Sessions[0]
	if v, has := r["idle_seconds"]; !has || v != nil {
		t.Errorf("idle_seconds: %#v %v", v, has)
	}
	if r["state"] != "waiting" || r["session_id"] != "mcp-conn:xyz" || r["user"] != "psn-ed" || r["machine_label"] != "box-a" || r["pending_decisions"] != float64(1) {
		t.Errorf("依頼から作った行: %v", r)
	}
	// 在席を送ったセッション（対照）は idle_seconds が数になる
	vi.json(http.StatusOK, "POST", "/projects/psn/presence", map[string]any{"agent": "claude-code"}, nil)
	var l presenceList
	vi.json(http.StatusOK, "GET", "/projects/psn/presence", nil, &l)
	if p, ok := presenceOf(l.Sessions, "s-vi"); !ok || p.IdleSeconds == nil || p.State != "working" {
		t.Errorf("在席のある行: %+v %v", p, ok)
	}
}

// プロジェクトの参加者でない利用者の GET は、在席の POST と同じ応答で拒まれる。参加者は 200（対照）。
func TestPresenceStateAPIRejectsOutsider(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "pso", true)
	member := timelinePostMember(t, e, pr, "pso-ed", "editor", "s-in")
	out := timelinePostMember(t, e, pr, "pso-out", "", "s-out")
	member.json(http.StatusOK, "GET", "/projects/pso/presence", nil, nil)
	pc, _, pb := out.do("POST", "/projects/pso/presence", map[string]any{"agent": "claude-code"})
	gc, _, gb := out.do("GET", "/projects/pso/presence", nil)
	if pc == http.StatusOK || gc != pc || errCode(gb) != errCode(pb) || errCode(gb) == "" {
		t.Errorf("参加者でない: POST %d %s / GET %d %s", pc, pb, gc, gb)
	}
}
