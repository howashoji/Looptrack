package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/client/cli"
	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hook/core"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// デスクトップ版の窓（CLAUDE_CODE_HOST_SESSION_ID だけが渡る）で CLI の decision ask を出し、
// 質問のツールの答えを PostToolUse の hook（post-ask-decision-answer。会話のセッション ID を送る）で送る通しの確かめ。
// CLI・hook・サーバをすべて実物で通す。
type hostDecisionBox struct {
	t    *testing.T
	vars map[string]string
}

func newHostDecisionBox(t *testing.T, slug string) (*env, *hostDecisionBox, *apiClient) {
	t.Helper()
	e := newEnvWith(t, func(cfg *Config) { cfg.AllowNoAdmin = true; cfg.Now = time.Now })
	pr := decisionProject(t, e, slug, true)
	ed := timelinePostMember(t, e, pr, slug+"-ed", "editor", "")
	delete(ed.header, "X-Looptrack-Session")
	ed.json(http.StatusCreated, "POST", "/projects/"+slug+"/issues", map[string]any{"title": "止められているイシュー"}, nil)
	dir, home := t.TempDir(), t.TempDir()
	// 作業場所に答えを記録する hook の配線を置く（無いと CLI は質問のツールの手順の代わりに受信箱を案内する）
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(`{"hooks":{"PostToolUse":[{"matcher":"AskUserQuestion","hooks":[`+
		`{"type":"command","command":"looptrack hook post-ask-decision-answer --agent claude-code","timeout":5}]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	b := &hostDecisionBox{t: t, vars: map[string]string{"HOME": home, "USERPROFILE": home, "APPDATA": filepath.Join(home, ".config"),
		"CLAUDE_PROJECT_DIR": dir, "LOOPTRACK_LANG": "ja", "LOOPTRACK_API_URL": e.srv.URL + "/im", "LOOPTRACK_PROJECT": slug,
		"LOOPTRACK_TOKEN": ed.token, "LOOPTRACK_MACHINE_LABEL": "box"}}
	return e, b, ed
}

// ask は CLI の decision ask を b.vars に extra を重ねた環境で動かし、依頼の ID と標準出力を返す。
func (b *hostDecisionBox) ask(issue string, extra map[string]string) (int64, string) {
	b.t.Helper()
	vars := map[string]string{}
	for k, v := range b.vars {
		vars[k] = v
	}
	for k, v := range extra {
		vars[k] = v
	}
	var out, errb bytes.Buffer
	code := cli.DecisionMain([]string{"ask", issue, "どちらの案で進めますか", "--option", "案 A", "--option", "案 B",
		"--recommended", "1", "--rationale", "A は表を変えずに済むためです", "--on-timeout", "wait"}, cli.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, clientenv.FromMap(vars))
	if code != 0 {
		b.t.Fatalf("decision ask: exit %d: %s", code, errb.String())
	}
	var id int64
	for _, f := range strings.FieldsFunc(out.String(), func(r rune) bool { return r < '0' || r > '9' }) {
		if n, err := strconv.ParseInt(f, 10, 64); err == nil {
			id = n
			break
		}
	}
	if id == 0 {
		b.t.Fatalf("decision ask の出力に ID が無い: %s", out.String())
	}
	return id, out.String()
}

// answer は post-ask-decision-answer を、会話のセッション ID sid と b.vars に extra を重ねた環境で動かし、文脈に入れた文を返す。
func (b *hostDecisionBox) answer(id int64, sid string, extra map[string]string) string {
	b.t.Helper()
	vars := map[string]string{}
	for k, v := range b.vars {
		vars[k] = v
	}
	for k, v := range extra {
		vars[k] = v
	}
	q := "判断 #" + strconv.FormatInt(id, 10) + ": どちらの案で進めますか"
	in := map[string]any{"session_id": sid, "cwd": vars["CLAUDE_PROJECT_DIR"], "hook_event_name": "PostToolUse", "tool_name": "AskUserQuestion",
		"tool_input":    map[string]any{"questions": []any{map[string]any{"question": q, "header": "判断", "multiSelect": false}}},
		"tool_response": map[string]any{"answers": map[string]any{q: "案 B"}}}
	raw, _ := json.Marshal(in)
	var out, errb bytes.Buffer
	cv := clientenv.FromMap(vars)
	le := &core.Env{Vars: &cv, Getwd: func() string { return vars["CLAUDE_PROJECT_DIR"] }}
	if code := core.Main(context.Background(), "post-ask-decision-answer", []string{"--agent", "claude-code"}, bytes.NewReader(raw), &out, &errb, le); code != 0 {
		b.t.Fatalf("post-ask-decision-answer: exit %d: %s", code, errb.String())
	}
	got := map[string]any{}
	if s := strings.TrimSpace(out.String()); s != "" {
		if err := json.Unmarshal([]byte(s), &got); err != nil {
			b.t.Fatalf("hook の出力を読めない: %v: %s", err, s)
		}
	}
	spec, _ := got["hookSpecificOutput"].(map[string]any)
	s, _ := spec["additionalContext"].(string)
	return s
}

func hostDecisionState(t *testing.T, e *env, id int64) (requester string, answered bool) {
	t.Helper()
	ctx := context.Background()
	var r store.DecisionRequest
	if err := e.db.QueryRowContext(ctx, "SELECT requester_session FROM decision_requests WHERE id = ?", id).Scan(&r.RequesterSession); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := e.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM decision_request_events WHERE request_id = ? AND action = 'answer'", id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return r.RequesterSession, n > 0
}

// TestDecisionPromptAnswerHostSession: 器の ID だけが渡る窓の CLI で出した依頼は、プロンプトの答えを記録できない。
// その理由と代わりの経路（Web の受信箱）を依頼の応答の案内に出し、AskUserQuestion の手順は出さない。
// 案内は CLI の出力・REST の prompt_howto・MCP の decision_ask の結果で同じになる。
// 通す側は広げない（器の窓の依頼への会話のセッション ID の答えは今までどおり拒む）。
// 対照として、会話のセッション ID が渡る窓の依頼は AskUserQuestion の手順が出て、同じ hook の答えが記録される。
func TestDecisionPromptAnswerHostSession(t *testing.T) {
	e, b, ed := newHostDecisionBox(t, "dhs")
	const askTool = "AskUserQuestion"

	// 対照: CLAUDE_CODE_SESSION_ID が渡る窓
	convEnv := map[string]string{"CLAUDE_CODE_SESSION_ID": "conv-1", "CLAUDE_CODE_HOST_SESSION_ID": "host-1"}
	conv, convOut := b.ask("DHS-0001", convEnv)
	if req, _ := hostDecisionState(t, e, conv); req != "conv-1" {
		t.Fatalf("前提が崩れています: 会話の ID が渡る窓の依頼者のセッション = %q", req)
	}
	if !strings.Contains(convOut, askTool) {
		t.Errorf("会話の ID が渡る窓の CLI の案内が質問のツールの手順でない: %s", convOut)
	}
	if s := b.answer(conv, "conv-1", convEnv); !strings.Contains(s, "記録しました") {
		t.Errorf("会話の ID が渡る窓の依頼への答えが記録されない: %q", s)
	}
	if _, ok := hostDecisionState(t, e, conv); !ok {
		t.Errorf("会話の ID が渡る窓の依頼への答えの出来事が無い")
	}

	// 本件: 器の ID だけが渡る窓
	host := map[string]string{"CLAUDE_CODE_HOST_SESSION_ID": "host-1"}
	id, out := b.ask("DHS-0001", host)
	if req, _ := hostDecisionState(t, e, id); req != "host-1" {
		t.Fatalf("前提が崩れています: 器の窓の依頼者のセッション = %q", req)
	}
	want := i18n.T("ja", "server.decision.prompt_howto_inbox", "id", id)
	if !strings.Contains(out, want) || strings.Contains(out, askTool+" を使い") || !strings.Contains(want, "受信箱") {
		t.Errorf("器の窓の CLI の案内に受信箱の経路が出ない: %s", out)
	}
	// 通す側は広げない: 会話のセッション ID の答えは記録しない
	if s := b.answer(id, "conv-1", host); !strings.Contains(s, "記録できませんでした") {
		t.Errorf("器の窓の依頼への会話の ID の答え: %q（拒むはず）", s)
	}
	if _, ok := hostDecisionState(t, e, id); ok {
		t.Errorf("器の窓の依頼への会話の ID の答えが記録された（通す側が広がっている）")
	}

	// REST: 器の印つきの要求の prompt_howto も同じ案内。印の無い要求は質問のツールの手順
	var one struct {
		Decision    decisionJSON `json:"decision"`
		PromptHowto string       `json:"prompt_howto"`
	}
	ed.header["X-Looptrack-Session"], ed.header["X-Looptrack-Session-Kind"] = "host-1", "host"
	ed.json(http.StatusCreated, "POST", "/projects/dhs/decisions", decisionAskBody("DHS-0001"), &one)
	if w := i18n.T("ja", "server.decision.prompt_howto_inbox", "id", one.Decision.ID); one.PromptHowto != w {
		t.Errorf("REST の器の窓の prompt_howto = %q（期待 %q）", one.PromptHowto, w)
	}
	delete(ed.header, "X-Looptrack-Session-Kind")
	ed.header["X-Looptrack-Session"] = "conv-1"
	ed.json(http.StatusCreated, "POST", "/projects/dhs/decisions", decisionAskBody("DHS-0001"), &one)
	if !strings.Contains(one.PromptHowto, askTool) {
		t.Errorf("REST の会話の ID の prompt_howto = %q（質問のツールの手順のはず）", one.PromptHowto)
	}

	// MCP: 器の印つきの接続の decision_ask の結果も同じ案内。印の無い接続は質問のツールの手順
	args := decisionAskBody("DHS-0001")
	args["project"] = "dhs"
	m := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": "dhs", "X-Looptrack-Session": "host-1", "X-Looptrack-Session-Kind": "host"})
	text, data := m.call("decision_ask", args, false)
	dd, _ := data["decision"].(map[string]any)
	mid, _ := dd["id"].(float64)
	if w := i18n.T("ja", "server.decision.prompt_howto_inbox", "id", int64(mid)); mid == 0 || !strings.Contains(text, w) || strings.Contains(text, askTool+" を使い") {
		t.Errorf("MCP の器の窓の decision_ask の案内: %q", text)
	}
	mc := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": "dhs", "X-Looptrack-Session": "conv-1"})
	if text, _ := mc.call("decision_ask", args, false); !strings.Contains(text, askTool) {
		t.Errorf("MCP の会話の ID の decision_ask の案内: %q（質問のツールの手順のはず）", text)
	}
}
