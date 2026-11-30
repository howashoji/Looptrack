package core

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/hookio"
)

// coreLog は sandbox の hook の判定の記録の行（無ければ nil）。
func coreLog(t *testing.T, s *sandbox) []map[string]any {
	t.Helper()
	// deny などの main の記録に、error と timeout を別に書く記録（hookio.ErrorLogPath）を足して読む
	mainLog := filepath.Join(s.proj, ".claude", ".looptrack-freshness", "hook-log.jsonl")
	var b []byte
	for _, p := range []string{mainLog, hookio.ErrorLogPath(mainLog)} {
		if x, err := os.ReadFile(p); err == nil {
			b = append(b, x...)
		}
	}
	if len(b) == 0 {
		return nil
	}
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		m := map[string]any{}
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("記録の 1 行が JSON でない: %q", l)
		}
		out = append(out, m)
	}
	return out
}

// runCoreHook は core の hook を 1 回動かし、出力と終了コードを返す。記録を切った同じ実行の出力と同じであることも確かめる
// （記録の側だけが変わり、出力と終了コードは変わらない）。
func runCoreHook(t *testing.T, s *sandbox, hook, in string, extra map[string]string) (string, int) {
	t.Helper()
	off := map[string]string{hookio.HookLogEnv: "0"}
	for k, v := range extra {
		off[k] = v
	}
	var offOut, offErr bytes.Buffer
	offCode := Main(context.Background(), hook, []string{"--agent", "claude-code"}, strings.NewReader(in), &offOut, &offErr, testEnv(s, off))
	var out, errb bytes.Buffer
	code := Main(context.Background(), hook, []string{"--agent", "claude-code"}, strings.NewReader(in), &out, &errb, testEnv(s, extra))
	if out.String() != offOut.String() || errb.String() != offErr.String() || code != offCode {
		t.Errorf("%s: 記録の有無で出力が変わった: %q / %q", hook, out.String(), offOut.String())
	}
	return out.String(), code
}

func wantOneFailure(t *testing.T, s *sandbox, hook, kind string) {
	t.Helper()
	lines := coreLog(t, s)
	if len(lines) != 1 || lines[0]["hook"] != hook || lines[0]["decision"] != hookio.DecisionError || lines[0]["kind"] != kind {
		t.Errorf("%s: 記録 %v, want decision error kind %q の 1 行", hook, lines, kind)
	}
	mainLog := filepath.Join(s.proj, ".claude", ".looptrack-freshness", "hook-log.jsonl")
	os.Remove(mainLog)
	os.Remove(hookio.ErrorLogPath(mainLog))
}

func wantNoLog(t *testing.T, s *sandbox, what string) {
	t.Helper()
	if lines := coreLog(t, s); lines != nil {
		t.Errorf("%s: 既定で記録しない回なのに記録した: %v", what, lines)
	}
}

// unavailable は全部の要求に 503 を返すサーバ（届かない＝5xx。サーバの設定はあるのに答えられない形）。
func unavailable(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"unavailable","message":"x"}}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// TestFailureLogFreshnessCheck は、鮮度ガードがサーバに聞けずに通した回の記録が error になり、
// 聞けて古いものが無かった回（正常に通した回）は既定で記録しないこと。出力（止めない）は変わらない。
func TestFailureLogFreshnessCheck(t *testing.T) {
	sid := "s1"
	scenario{name: "聞けなかった回だけ error", setup: freshSetup, steps: []step{
		engage("TST-0001", sid), doWork(sid),
		{name: "サーバが答えられない", do: func(s *sandbox) { s.api.activityStatus = 500 }},
		stopStep("聞けなくても止めない", sid, false, wantQuiet),
		{name: "error の 1 行が残る", do: func(s *sandbox) { wantOneFailure(t, s, "issue-freshness-check", "issue-freshness: unreachable") }},
		{name: "サーバが戻り、イシューも更新された", do: func(s *sandbox) { s.api.activityStatus = 0; s.api.setUpdated("TST-0001", now()+1) }},
		stopStep("聞けて古いものが無ければ通る", sid, false, wantQuiet),
		{name: "正常に通した回は記録しない（対照）", do: func(s *sandbox) { wantNoLog(t, s, "聞けて通した Stop") }},
	}}.run(t)
}

// TestFailureLogSummary は、サーバとプロジェクトの設定があるのに要約を取れない回が error になり、
// サーバの設定が無い作業場所（該当なし）では記録しないこと。
func TestFailureLogSummary(t *testing.T) {
	s := newSandbox(t)
	in := `{"hook_event_name":"SessionStart","session_id":"sess-sum","source":"startup"}`

	// 対照: サーバの URL が無い（looptrack を使っていない作業場所・サーバを使わない構成）
	if _, code := runCoreHook(t, s, "summary", in, map[string]string{"LOOPTRACK_API_URL": ""}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	wantNoLog(t, s, "サーバの設定が無い summary")
	// 対照: 届くサーバでは要約を出し、既定では記録しない
	s.api.summaryBody = summaryLayered
	if out, _ := runCoreHook(t, s, "summary", in, nil); !strings.Contains(out, "additionalContext") {
		t.Fatalf("前提が崩れています（届くサーバで要約が出ない）: %q", out)
	}
	wantNoLog(t, s, "要約を出した summary")

	if _, code := runCoreHook(t, s, "summary", in, map[string]string{"LOOPTRACK_API_URL": unavailable(t)}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	wantOneFailure(t, s, "summary", "summary: failed")
}

// TestFailureLogSessionBind は、合鍵を送れなかった回（5xx）が error になり、サーバが答えた回（204・4xx）は記録しないこと。
func TestFailureLogSessionBind(t *testing.T) {
	s := newSandbox(t)
	api := newBindAPI(t)
	in := preToolUse("mcp__looptrack__next", "toolu_f1", "S-f")
	for _, c := range []struct {
		name   string
		status int
		fail   bool
	}{{"届いた（204）", 0, false}, {"拒否（403）はサーバが答えた", http.StatusForbidden, false}, {"5xx は届かない", http.StatusBadGateway, true}} {
		api.mu.Lock()
		api.status, api.body = c.status, `{"error":{"code":"x","message":"x"}}`
		api.mu.Unlock()
		out, code := runCoreHook(t, s, "issue-session-bind", in, map[string]string{"LOOPTRACK_API_URL": api.srv.URL + "/im"})
		if out != "" || code != 0 {
			t.Errorf("%s: 出力 %q exit %d（何も出さないはず）", c.name, out, code)
		}
		if c.fail {
			wantOneFailure(t, s, "issue-session-bind", "session-bind: unreachable")
		} else {
			wantNoLog(t, s, c.name)
		}
	}
	if reqs, _ := api.received(); len(reqs) != 6 {
		t.Errorf("前提が崩れています（送った回数 %d、want 6 = 3 通り × 記録の有無）", len(reqs))
	}
}
