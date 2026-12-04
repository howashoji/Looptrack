package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// post-ask-decision-answer のテスト。入力の形は Claude Code の PostToolUse の AskUserQuestion（tool_input の questions と、
// tool_response の answers が問いの文から選んだ label への対応）に合わせる。

// promptReq はサーバが受け取った経路 prompt の回答 1 件。
type promptReq struct {
	Path    string
	Session string
	Option  string
}

// fakePromptServer は prompt-answer を受けて記録するサーバ。reject の ID には 403 を返す。
func fakePromptServer(t *testing.T, reject int64) (*httptest.Server, func() []promptReq) {
	t.Helper()
	var mu sync.Mutex
	var got []promptReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/prompt-answer") {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "unknown_api", "message": "x"}})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Option string `json:"option"`
		}
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		got = append(got, promptReq{Path: r.URL.Path, Session: r.Header.Get("X-Looptrack-Session"), Option: body.Option})
		mu.Unlock()
		if reject != 0 && strings.Contains(r.URL.Path, "/decisions/"+itoa(reject)+"/") {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "decision_prompt_session", "message": "別のセッションです"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"decision": map[string]any{"id": 1, "state": "answered"}})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []promptReq {
		mu.Lock()
		defer mu.Unlock()
		return append([]promptReq(nil), got...)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// askEvent は AskUserQuestion の PostToolUse の入力（問いの文と選んだ label の組）。
func askEvent(tool string, answers map[string]string) []byte {
	var questions []map[string]any
	ans := map[string]any{}
	for q, a := range answers {
		questions = append(questions, map[string]any{"question": q, "header": "判断", "multiSelect": false,
			"options": []map[string]any{{"label": "承認する", "description": ""}, {"label": "差し戻す", "description": ""}}})
		ans[q] = a
	}
	in, _ := json.Marshal(map[string]any{"session_id": "sess-q", "hook_event_name": "PostToolUse", "tool_name": tool,
		"tool_input":    map[string]any{"questions": questions},
		"tool_response": map[string]any{"questions": questions, "answers": ans}, "tool_use_id": "toolu_1"})
	return in
}

func runAskHook(t *testing.T, srvURL string, in []byte) string {
	t.Helper()
	dir, home := t.TempDir(), t.TempDir()
	vars := map[string]string{"LOOPTRACK_API_URL": srvURL, "LOOPTRACK_PROJECT": "p", "LOOPTRACK_TOKEN": "tok", "LOOPTRACK_LANG": "ja",
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": home, "APPDATA": home, "CLAUDE_PROJECT_DIR": dir}
	env := &Env{Getenv: func(k string) string { return vars[k] }, Environ: func() []string { return nil }, Getwd: func() string { return dir }}
	var out, errb bytes.Buffer
	if code := Main(context.Background(), "post-ask-decision-answer", []string{"--agent", "claude-code"}, bytes.NewReader(in), &out, &errb, env); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	return out.String()
}

// 印の付いた問いの答えだけを、依頼の ID の経路にセッション ID と選んだ label で送り、結果を文脈に入れる。
// 同じ呼び出しの印の無い問いと、印の無い質問・ほかのツールでは何も送らない（送る側の対照を同じテストに置く）。
func TestPostAskDecisionAnswer(t *testing.T) {
	srv, got := fakePromptServer(t, 0)
	out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{
		"設計 docs/design/04.md の節 3.2 を承認しますか（判断 #12）": "承認する",
		"ついでに README も直しますか":                          "はい",
	}))
	reqs := got()
	if len(reqs) != 1 || !strings.HasSuffix(reqs[0].Path, "/projects/p/decisions/12/prompt-answer") || reqs[0].Option != "承認する" ||
		reqs[0].Session != "sess-q" {
		t.Fatalf("送った回答: %+v", reqs)
	}
	if !strings.Contains(out, "判断の依頼 #12 の回答として記録しました") || !strings.Contains(out, "承認する") {
		t.Errorf("文脈に入れる結果: %s", out)
	}

	// 印の無い質問では何も送らず、何も出さない
	if out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{"どちらの案で進めますか": "案 A"})); out != "" {
		t.Errorf("印の無い質問の出力: %q", out)
	}
	// 質問のツール以外（同じ形の入力でも）は何も送らない
	if out := runAskHook(t, srv.URL, askEvent("Bash", map[string]string{"判断 #13 を承認しますか": "承認する"})); out != "" {
		t.Errorf("ほかのツールの出力: %q", out)
	}
	if n := len(got()); n != 1 {
		t.Errorf("印の無い質問とほかのツールで送った: %d 件", n)
	}
}

// サーバが拒んだ答え（別のセッションなど）は記録されなかったと文脈に入れ、Web の受信箱へ案内する。
func TestPostAskDecisionAnswerRejected(t *testing.T) {
	srv, got := fakePromptServer(t, 21)
	out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{"Approve the design? (Decision #21)": "承認する"}))
	if len(got()) != 1 {
		t.Fatalf("送った回答: %+v", got())
	}
	if !strings.Contains(out, "判断の依頼 #21 への答えを記録できませんでした") || !strings.Contains(out, "Web の受信箱") {
		t.Errorf("拒まれたときの文脈: %s", out)
	}
}
