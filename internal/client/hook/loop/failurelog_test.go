package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/client/proc"
	"github.com/howashoji/looptrack/internal/hookio"
)

// 内部の失敗で通した回の記録（hookio の failure.go）を hook ごとに確かめる。
// どのケースも、失敗を起こした回の記録が decision error と控えの語になること、出力と終了コードが記録を切った同じ実行と
// 変わらないことを見る。対照として、正常な「該当なし」（または正常に出した回）は既定で記録しないことを同じテストに置く。
// 失敗は一時ディレクトリ・差し替えの口（Env.Run・Env.Procs）・手元の httptest で起こし、利用者の置き場やネットワークには触らない。

// flProj は一時のプロジェクト（実パス）。
func flProj(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func flLogPath(proj string) string {
	return filepath.Join(proj, ".claude", ".looptrack-freshness", "hook-log.jsonl")
}

// flErrLogPath は error と timeout を別に書く記録（deny などは flLogPath の main に書く）。
func flErrLogPath(proj string) string { return hookio.ErrorLogPath(flLogPath(proj)) }

// flEnv はプロジェクト proj の hook の環境（vars は足す環境変数。CLAUDE_PROJECT_DIR と言語は既定で入れる）。
func flEnv(proj string, vars map[string]string, mod func(*Env)) *Env {
	m := map[string]string{"CLAUDECODE": "1", "CLAUDE_PROJECT_DIR": proj, "LOOPTRACK_LANG": "ja", "HOME": proj, "USERPROFILE": proj,
		"XDG_CONFIG_HOME": filepath.Join(proj, "xdg"), "APPDATA": filepath.Join(proj, "xdg")}
	for k, v := range vars {
		m[k] = v
	}
	e := &Env{Getenv: func(k string) string { return m[k] }, Environ: func() []string { return nil }, Getwd: func() string { return proj },
		Run: func(context.Context, Command) ([]byte, int, error) {
			return nil, 1, errors.New("テストでは起動しない")
		},
		Spawn: func([]string, string, []string) error { return errors.New("テストでは切り離さない") }}
	if mod != nil {
		mod(e)
	}
	return e
}

// flRun は hook を 1 回動かし、出力を返す。記録を切った同じ実行（同じ準備）と出力・終了コードが同じであることも確かめる。
// prepare は実行の前に毎回呼ぶ（1 回目の実行が状態を変える hook のため）。記録は 2 回目（既定）の分だけが残る。
func flRun(t *testing.T, proj, hook string, args []string, in map[string]any, vars map[string]string, mod func(*Env), prepare func()) string {
	t.Helper()
	b, _ := json.Marshal(in)
	off := map[string]string{hookio.HookLogEnv: "0"}
	for k, v := range vars {
		off[k] = v
	}
	argv := append([]string{"--agent", "claude-code"}, args...)
	if prepare != nil {
		prepare()
	}
	var offOut, offErr bytes.Buffer
	offCode := Main(context.Background(), hook, argv, bytes.NewReader(b), &offOut, &offErr, flEnv(proj, off, mod))
	if prepare != nil {
		prepare()
	}
	var out, errb bytes.Buffer
	code := Main(context.Background(), hook, argv, bytes.NewReader(b), &out, &errb, flEnv(proj, vars, mod))
	if code != 0 || code != offCode || out.String() != offOut.String() || errb.String() != offErr.String() {
		t.Errorf("%s: 記録の有無で出力か終了コードが変わった: %d %q / %d %q", hook, code, out.String(), offCode, offOut.String())
	}
	return out.String()
}

// flWant は記録が decision error・kind の 1 行だけであることを確かめ、記録を消す。kind が "" なら記録が無いことを確かめる。
func flWant(t *testing.T, proj, hook, kind string) {
	t.Helper()
	b, err := os.ReadFile(flErrLogPath(proj))
	defer os.Remove(flErrLogPath(proj))
	if kind == "" {
		if err == nil {
			t.Errorf("%s: 正常に通した回なのに記録した: %s", hook, b)
		}
		return
	}
	if err != nil {
		t.Errorf("%s: 失敗して通したのに記録が無い（want kind %q）", hook, kind)
		return
	}
	var rec map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(b), &rec); err != nil || rec["hook"] != hook || rec["decision"] != hookio.DecisionError || rec["kind"] != kind {
		t.Errorf("%s: 記録 %s, want decision error kind %q の 1 行", hook, b, kind)
	}
}

// flLock は path を読めなくする（Windows と root では作れないので飛ばす）。
func flLock(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows ではファイルの読み取りの禁止を chmod で作れない")
	}
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	if b, err := os.ReadFile(path); err == nil {
		t.Skipf("読み取りを禁じたファイルが読めた（root で動いている）: %d バイト", len(b))
	}
}

func flWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// flGit は git の呼び出しを引数の並びで答える Runner（answers の鍵は引数を空白でつないだもの。無ければ終了コード 1）。
func flGit(answers map[string]struct {
	out  string
	code int
}) Runner {
	return func(_ context.Context, c Command) ([]byte, int, error) {
		if c.Name != "git" {
			return nil, 1, errors.New("git でない")
		}
		if a, ok := answers[strings.Join(c.Args, " ")]; ok {
			return []byte(a.out), a.code, nil
		}
		return nil, 1, nil
	}
}

type gitAns = struct {
	out  string
	code int
}

func ssIn(proj string) map[string]any {
	return map[string]any{"hook_event_name": "SessionStart", "session_id": "S1", "cwd": proj, "source": "startup"}
}

func stopIn(proj string) map[string]any {
	return map[string]any{"hook_event_name": "Stop", "session_id": "S1", "cwd": proj}
}

func TestFailureLogRules(t *testing.T) {
	proj := flProj(t)
	dir := filepath.Join(proj, "rules")
	flWrite(t, filepath.Join(dir, "a.md"), "# A\n\n## 要点\n<!-- looptrack:inject session -->\n読める規律\n")
	vars := map[string]string{"LOOPTRACK_LOOP_RULES_DIR": dir}
	if out := flRun(t, proj, "session-start-rules", nil, ssIn(proj), vars, nil, nil); !strings.Contains(out, "読める規律") {
		t.Fatalf("前提が崩れています（読める rules を注入しない）: %q", out)
	}
	flWant(t, proj, "session-start-rules", "") // 対照: 正常に注入した回（context）は既定で記録しない

	if out := flRun(t, proj, "session-start-rules", nil, ssIn(proj), map[string]string{"LOOPTRACK_LOOP_RULES_DIR": filepath.Join(proj, "nope")}, nil, nil); out != "" {
		t.Errorf("指した置き場が無いときの出力が変わった: %q", out)
	}
	flWant(t, proj, "session-start-rules", "rules: dir_missing")

	flWrite(t, filepath.Join(dir, "b.md"), "# B\n\n## 要点\n<!-- looptrack:inject session -->\n読めない規律\n")
	flLock(t, filepath.Join(dir, "b.md"))
	out := flRun(t, proj, "session-start-rules", nil, ssIn(proj), vars, nil, nil)
	if !strings.Contains(out, "読める規律") || strings.Contains(out, "読めない規律") {
		t.Errorf("読めるファイルの注入は続けるはず: %q", out)
	}
	flWant(t, proj, "session-start-rules", "rules: read_failed")
}

func TestFailureLogMemoriesFile(t *testing.T) {
	proj := flProj(t)
	handoff := filepath.Join(proj, ".claude", "memories", "handoff.md")
	flWrite(t, handoff, "# 引き継ぎ\n本文\n")
	if out := flRun(t, proj, "session-start-memories", nil, ssIn(proj), nil, nil, nil); !strings.Contains(out, "本文") {
		t.Fatalf("前提が崩れています（引き継ぎを注入しない）: %q", out)
	}
	flWant(t, proj, "session-start-memories", "")

	flLock(t, handoff)
	if out := flRun(t, proj, "session-start-memories", nil, ssIn(proj), nil, nil, nil); out == "" || strings.Contains(out, "本文") {
		t.Errorf("読めない引き継ぎのときの出力が変わった: %q", out)
	}
	flWant(t, proj, "session-start-memories", "memories: read_failed")
}

// flUnavailable は全部の要求に 503 を返す手元のサーバ（設定はあるのに答えられない形）。
func flUnavailable(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"error":{"code":"unavailable","message":"x"}}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func flServerVars(url string) map[string]string {
	return map[string]string{"LOOPTRACK_API_URL": url, "LOOPTRACK_PROJECT": "p", "LOOPTRACK_TOKEN": "tok"}
}

func TestFailureLogMemoriesServer(t *testing.T) {
	proj := flProj(t)
	// 対照: 置き場が file で記憶の置き場が無い（該当なし）
	if out := flRun(t, proj, "session-start-memories", nil, ssIn(proj), nil, nil, nil); out != "" {
		t.Fatalf("前提が崩れています（置き場が無いのに出した）: %q", out)
	}
	flWant(t, proj, "session-start-memories", "")

	vars := flServerVars(flUnavailable(t))
	vars["LOOPTRACK_LOOP_HANDOFF_BACKEND"] = "server"
	if out := flRun(t, proj, "session-start-memories", nil, ssIn(proj), vars, nil, nil); out == "" {
		t.Error("サーバに読めないときも届かない旨は注入するはず")
	}
	flWant(t, proj, "session-start-memories", "memories: server_failed")
}

func TestFailureLogMessages(t *testing.T) {
	proj := flProj(t)
	// 対照: 届くサーバで連絡が無く、タイムラインの経路を持たない（古いサーバ）。出すものが無い
	quiet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/inbox") {
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": []any{}, "unread": 0, "unread_ids": []any{}})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "unknown_api", "message": "x"}})
	}))
	t.Cleanup(quiet.Close)
	in := map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": "S1", "cwd": proj, "prompt": "x"}
	if out := flRun(t, proj, "user-prompt-messages", nil, in, flServerVars(quiet.URL), nil, nil); out != "" {
		t.Fatalf("前提が崩れています（連絡が無いのに出した）: %q", out)
	}
	flWant(t, proj, "user-prompt-messages", "")
	// 対照: サーバの設定が無い（該当なし）
	flRun(t, proj, "user-prompt-messages", nil, in, nil, nil, nil)
	flWant(t, proj, "user-prompt-messages", "")

	if out := flRun(t, proj, "user-prompt-messages", nil, in, flServerVars(flUnavailable(t)), nil, nil); out != "" {
		t.Errorf("届かないときの出力が変わった: %q", out)
	}
	flWant(t, proj, "user-prompt-messages", "messages: unreachable")

	// 締切に間に合わない（タイムラインの位置を送る前に持ち時間が尽きる）
	srv, _ := fakeTimeline(t)
	defer func(prev func(context.Context)) { timelineBeforeSeen = prev }(timelineBeforeSeen)
	timelineBeforeSeen = func(ctx context.Context) {
		if d, ok := ctx.Deadline(); ok {
			time.Sleep(time.Until(d) - 100*time.Millisecond)
		}
	}
	if out := flRun(t, proj, "user-prompt-messages", nil, in, flServerVars(srv.URL), nil, nil); out != "" {
		t.Errorf("締切に間に合わないときの出力が変わった: %q", out)
	}
	flWant(t, proj, "user-prompt-messages", "messages: deadline")
}

func TestFailureLogWorktrees(t *testing.T) {
	proj := flProj(t)
	// 対照: git のリポジトリでない（git も失敗するが、該当なし）
	if out := flRun(t, proj, "session-start-worktrees", nil, ssIn(proj), nil, nil, nil); out != "" {
		t.Fatalf("前提が崩れています: %q", out)
	}
	flWant(t, proj, "session-start-worktrees", "")

	if err := os.Mkdir(filepath.Join(proj, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out := flRun(t, proj, "session-start-worktrees", nil, ssIn(proj), nil, nil, nil); out != "" {
		t.Errorf("git が失敗したときの出力が変わった: %q", out)
	}
	flWant(t, proj, "session-start-worktrees", "worktrees: git_failed")
}

func TestFailureLogRemoteSync(t *testing.T) {
	base := map[string]gitAns{
		"rev-parse --abbrev-ref HEAD":                             {"main\n", 0},
		"config --get branch.main.remote":                         {"origin\n", 0},
		"rev-parse --abbrev-ref --symbolic-full-name @{upstream}": {"origin/main\n", 0},
		"rev-list --left-right --count HEAD...origin/main":        {"0\t0\n", 0},
	}
	fetch := "-c gc.auto=0 -c maintenance.auto=false fetch --quiet origin"
	cases := []struct {
		name, kind string
		set        map[string]gitAns
	}{
		{"差の無い正常な回（対照）", "", map[string]gitAns{fetch: {"", 0}}},
		{"リモートの設定が無い（該当なし）", "", map[string]gitAns{fetch: {"", 128}}},
		{"リモートはあるのに fetch できない", "remote-sync: fetch_failed",
			map[string]gitAns{fetch: {"", 128}, "config --get remote.origin.url": {"https://example.invalid/r.git\n", 0}}},
		{"差を数えられない", "remote-sync: git_failed",
			map[string]gitAns{fetch: {"", 0}, "rev-list --left-right --count HEAD...origin/main": {"", 128}}},
	}
	for _, c := range cases {
		proj := flProj(t)
		if err := os.Mkdir(filepath.Join(proj, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		ans := map[string]gitAns{}
		for k, v := range base {
			ans[k] = v
		}
		for k, v := range c.set {
			ans[k] = v
		}
		marker := filepath.Join(proj, ".git", remoteSyncMarkerName("origin"))
		out := flRun(t, proj, "session-start-remote-sync", nil, ssIn(proj), nil, func(e *Env) { e.Run = flGit(ans) },
			func() { _ = os.Remove(marker) }) // 印を消して、2 回とも fetch させる
		if out != "" {
			t.Errorf("%s: 出力 %q（差が無い・数えられないときは何も出さない）", c.name, out)
		}
		flWant(t, proj, "session-start-remote-sync", c.kind)
	}
}

func TestFailureLogStaleBase(t *testing.T) {
	in := func(proj string) map[string]any {
		return map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": "S1", "cwd": proj, "prompt": "x"}
	}
	for _, c := range []struct {
		name, kind string
		ans        map[string]gitAns
	}{
		{"基準のブランチが無い（該当なし）", "", nil},
		{"git がリポジトリとして読めない（128）", "stale-base: git_failed", map[string]gitAns{
			"rev-parse --verify --quiet origin/main^{commit}": {"", 128},
		}},
		{"分岐点のコミットを読めない", "stale-base: git_failed", map[string]gitAns{
			"rev-parse --verify --quiet origin/main^{commit}": {"tip\n", 0},
			"merge-base HEAD origin/main":                     {"base\n", 0},
		}},
	} {
		proj := flProj(t)
		if err := os.Mkdir(filepath.Join(proj, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if out := flRun(t, proj, "user-prompt-stale-base", nil, in(proj), nil, func(e *Env) { e.Run = flGit(c.ans) }, nil); out != "" {
			t.Errorf("%s: 出力 %q", c.name, out)
		}
		flWant(t, proj, "user-prompt-stale-base", c.kind)
	}
}

func TestFailureLogTaskMode(t *testing.T) {
	proj := flProj(t)
	in := map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": "S1", "cwd": proj, "prompt": "記憶を確認して"}
	state := filepath.Join(proj, ".claude")
	clean := func() { _ = os.RemoveAll(filepath.Join(state, "task-mode.d")) }
	if out := flRun(t, proj, "user-prompt-task-mode", nil, in, nil, nil, clean); !strings.Contains(out, "確認モード") {
		t.Fatalf("前提が崩れています: %q", out)
	}
	flWant(t, proj, "user-prompt-task-mode", "") // 対照: 記録できた回（context）は既定で記録しない

	blockDir := func() { clean(); flWrite(t, filepath.Join(state, "task-mode.d"), "x") } // 置き場の途中がファイル
	out := flRun(t, proj, "user-prompt-task-mode", nil, in, nil, nil, blockDir)
	if !strings.Contains(out, "確認モード") || !strings.Contains(out, "systemMessage") {
		t.Errorf("記録できないときも文脈と知らせは出すはず: %q", out)
	}
	flWant(t, proj, "user-prompt-task-mode", "task-mode: record_failed")
}

func TestFailureLogTaskModeGuard(t *testing.T) {
	proj := flProj(t)
	in := map[string]any{"hook_event_name": "PreToolUse", "session_id": "S1", "cwd": proj, "tool_name": "Edit",
		"tool_input": map[string]any{"file_path": filepath.Join(proj, "a.go")}}
	if out := flRun(t, proj, "pre-edit-task-mode-guard", nil, in, nil, nil, nil); out != "" {
		t.Fatalf("前提が崩れています（記録が無いのに止めた）: %q", out)
	}
	flWant(t, proj, "pre-edit-task-mode-guard", "") // 対照: 確認モードの記録が無い（該当なし）

	marker := filepath.Join(proj, ".claude", "task-mode.d", "S1")
	flWrite(t, marker, "investigate\n")
	if out := flRun(t, proj, "pre-edit-task-mode-guard", nil, in, nil, nil, nil); !strings.Contains(out, "deny") {
		t.Fatalf("前提が崩れています（確認モードで止めない）: %q", out)
	}
	_ = os.Remove(flLogPath(proj)) // 止めた回（deny）は既定で記録する。ここでは見ない
	flLock(t, marker)
	if out := flRun(t, proj, "pre-edit-task-mode-guard", nil, in, nil, nil, nil); out != "" {
		t.Errorf("記録を読めないときの出力が変わった: %q", out)
	}
	flWant(t, proj, "pre-edit-task-mode-guard", "task-mode-guard: read_failed")
}

func TestFailureLogSessionScope(t *testing.T) {
	proj := flProj(t)
	tr := filepath.Join(proj, "t.jsonl")
	flWrite(t, tr, `{"type":"assistant","message":{"usage":{"input_tokens":10}}}`+"\n")
	in := map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": "S1", "cwd": proj, "prompt": "x", "transcript_path": tr}
	if out := flRun(t, proj, "session-scope-guard", nil, in, nil, nil, nil); out != "" {
		t.Fatalf("前提が崩れています: %q", out)
	}
	flWant(t, proj, "session-scope-guard", "") // 対照: 読めて小さい（警告しない）

	flLock(t, tr)
	if out := flRun(t, proj, "session-scope-guard", nil, in, nil, nil, nil); out != "" {
		t.Errorf("読めないときの出力が変わった: %q", out)
	}
	flWant(t, proj, "session-scope-guard", "session-scope: read_failed")
}

func TestFailureLogScopeGuard(t *testing.T) {
	proj := flProj(t)
	in := map[string]any{"hook_event_name": "PreToolUse", "session_id": "S1", "cwd": proj, "tool_name": "Edit",
		"tool_input": map[string]any{"file_path": filepath.Join(proj, "a.go")}}
	flWrite(t, filepath.Join(proj, ".git"), "gitdir: "+filepath.Join(proj, "real.git")+"\n")
	if err := os.MkdirAll(filepath.Join(proj, "real.git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out := flRun(t, proj, "pre-tool-scope-guard", nil, in, nil, nil, nil); out != "" {
		t.Fatalf("前提が崩れています（同じリポジトリの編集で確認した）: %q", out)
	}
	flWant(t, proj, "pre-tool-scope-guard", "") // 対照: .git を読めて、同じリポジトリ

	flLock(t, filepath.Join(proj, ".git"))
	if out := flRun(t, proj, "pre-tool-scope-guard", nil, in, nil, nil, nil); out != "" {
		t.Errorf(".git を読めないときの出力が変わった: %q", out)
	}
	flWant(t, proj, "pre-tool-scope-guard", "scope: git_unreadable")
}

func TestFailureLogHandoffMark(t *testing.T) {
	proj := flProj(t)
	state := filepath.Join(proj, ".claude")
	in := map[string]any{"hook_event_name": "PostToolUse", "session_id": "S1", "cwd": proj, "tool_name": "Bash",
		"tool_input": map[string]any{"command": "looptrack issue status TST-0004 Done"}, "tool_response": "x"}
	clean := func() { _ = os.RemoveAll(filepath.Join(state, "handoff-pending.d")) }
	if out := flRun(t, proj, "post-work-complete-handoff-mark", nil, in, nil, nil, clean); !strings.Contains(out, "TST-0004") {
		t.Fatalf("前提が崩れています（完了を積まない）: %q", out)
	}
	flWant(t, proj, "post-work-complete-handoff-mark", "") // 対照: 積めた回（context）は既定で記録しない

	out := flRun(t, proj, "post-work-complete-handoff-mark", nil, in, nil, nil, func() {
		clean()
		flWrite(t, filepath.Join(state, "handoff-pending.d"), "x")
	})
	if !strings.Contains(out, "systemMessage") {
		t.Errorf("積めないときも知らせは出すはず: %q", out)
	}
	flWant(t, proj, "post-work-complete-handoff-mark", "handoff: record_failed")
}

func TestFailureLogHandoffFreshness(t *testing.T) {
	pend := func(proj string) string { return filepath.Join(proj, ".claude", "handoff-pending.d", "S1") }
	t.Run("印が無い（該当なし）", func(t *testing.T) {
		proj := flProj(t)
		if out := flRun(t, proj, "stop-handoff-freshness", nil, stopIn(proj), nil, nil, nil); out != "" {
			t.Fatalf("前提が崩れています: %q", out)
		}
		flWant(t, proj, "stop-handoff-freshness", "")
	})
	t.Run("印を読めない", func(t *testing.T) {
		proj := flProj(t)
		flWrite(t, pend(proj), "2026-11-29 10:00:00\tcommit\n")
		flLock(t, pend(proj))
		if out := flRun(t, proj, "stop-handoff-freshness", nil, stopIn(proj), nil, nil, nil); out != "" {
			t.Errorf("出力が変わった: %q", out)
		}
		flWant(t, proj, "stop-handoff-freshness", "handoff: read_failed")
	})
	cmdVars := map[string]string{"LOOPTRACK_LOOP_HANDOFF_BACKEND": "command", "LOOPTRACK_LOOP_HANDOFF_CHECK_CMD": "check"}
	bashRC := func(rc int) func(*Env) {
		return func(e *Env) {
			e.Run = func(_ context.Context, c Command) ([]byte, int, error) {
				if c.Name == "bash" {
					return nil, rc, nil
				}
				return nil, 1, errors.New("起動しない")
			}
		}
	}
	t.Run("判定のコマンドが新しいと答えた（対照）", func(t *testing.T) {
		proj := flProj(t)
		out := flRun(t, proj, "stop-handoff-freshness", nil, stopIn(proj), cmdVars, bashRC(0),
			func() { flWrite(t, pend(proj), "2026-11-29 10:00:00\tcommit\n") })
		if out != "" {
			t.Fatalf("前提が崩れています: %q", out)
		}
		flWant(t, proj, "stop-handoff-freshness", "")
	})
	t.Run("判定のコマンドが失敗した", func(t *testing.T) {
		proj := flProj(t)
		flWrite(t, pend(proj), "2026-11-29 10:00:00\tcommit\n")
		if out := flRun(t, proj, "stop-handoff-freshness", nil, stopIn(proj), cmdVars, bashRC(3), nil); out != "" {
			t.Errorf("出力が変わった: %q", out)
		}
		flWant(t, proj, "stop-handoff-freshness", "handoff: check_failed")
	})
	t.Run("要約を取れない（置き場 issue）", func(t *testing.T) {
		proj := flProj(t)
		flWrite(t, pend(proj), "2026-11-29 10:00:00\tcommit\n")
		cliPath := filepath.Join(proj, "looptrack-cli")
		flWrite(t, cliPath, "")
		vars := map[string]string{"LOOPTRACK_LOOP_HANDOFF_BACKEND": "issue", "LOOPTRACK_LOOP_ISSUE_CLI": cliPath}
		if out := flRun(t, proj, "stop-handoff-freshness", nil, stopIn(proj), vars, nil, nil); !strings.Contains(out, "systemMessage") {
			t.Errorf("要約を取れないときも知らせは出すはず: %q", out)
		}
		flWant(t, proj, "stop-handoff-freshness", "handoff: digest_unreachable")
	})
	t.Run("版の履歴を読めない（置き場 server）", func(t *testing.T) {
		proj := flProj(t)
		flWrite(t, pend(proj), "2026-11-29 10:00:00\tcommit\n")
		vars := flServerVars(flUnavailable(t))
		vars["LOOPTRACK_LOOP_HANDOFF_BACKEND"] = "server"
		if out := flRun(t, proj, "stop-handoff-freshness", nil, stopIn(proj), vars, nil, nil); !strings.Contains(out, "systemMessage") {
			t.Errorf("読めないときも知らせは出すはず: %q", out)
		}
		flWant(t, proj, "stop-handoff-freshness", "handoff: server_failed")
	})
}

// TestFailureLogHandoffRuleUnchecked は、ルールの要約を確かめる持ち時間が残っていないとき、本体が失敗を控えること
// （持ち時間を縮めた ctx で本体を直接呼ぶ。控えから記録への写しは hookio と上のテストが確かめる）。
// 対照: 持ち時間が足りれば、ルールの要約を取れなかったこと（CLI が無い）は控えない（ルールが分からないのは該当なし）。
func TestFailureLogHandoffRuleUnchecked(t *testing.T) {
	proj := flProj(t)
	cliPath := filepath.Join(proj, "looptrack-cli")
	flWrite(t, cliPath, "")
	flWrite(t, filepath.Join(proj, ".claude", "memories", "handoff.md"), "# 引き継ぎ\n")
	run := func(limit time.Duration) string {
		flWrite(t, filepath.Join(proj, ".claude", "handoff-pending.d", "S1"), "2026-01-01 10:00:00\tcommit\n")
		past := time.Now().Add(-time.Hour)
		_ = os.Chtimes(filepath.Join(proj, ".claude", "handoff-pending.d", "S1"), past, past) // 引き継ぎのほうが新しい
		e := flEnv(proj, map[string]string{"LOOPTRACK_LOOP_ISSUE_CLI": cliPath}, nil)
		ctx, failure := hookio.WithFailureNote(WithEnv(context.Background(), e))
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		ev := hookio.Event{Name: hookio.Stop, ProjectDir: proj, CWD: proj, Raw: map[string]any{"session_id": "S1"}}
		if _, err := StopHandoffFreshness(ctx, ev); err != nil {
			t.Fatal(err)
		}
		return failure()
	}
	if got := run(8 * time.Second); got != "" {
		t.Errorf("持ち時間が足りるのに控えた: %q", got)
	}
	if got := run(500 * time.Millisecond); got != "handoff: rule_unchecked" {
		t.Errorf("控え %q, want handoff: rule_unchecked", got)
	}
}

func TestFailureLogRunaway(t *testing.T) {
	proj := flProj(t)
	if out := flRun(t, proj, "stop-runaway-background-process", nil, stopIn(proj), nil,
		func(e *Env) { e.Procs = func(context.Context) ([]proc.Proc, error) { return nil, nil } }, nil); out != "" {
		t.Fatalf("前提が崩れています: %q", out)
	}
	flWant(t, proj, "stop-runaway-background-process", "") // 対照: 一覧が空（該当なし）

	if out := flRun(t, proj, "stop-runaway-background-process", nil, stopIn(proj), nil,
		func(e *Env) {
			e.Procs = func(context.Context) ([]proc.Proc, error) { return nil, errors.New("ps を起動できない") }
		}, nil); out != "" {
		t.Errorf("一覧を取れないときの出力が変わった: %q", out)
	}
	flWant(t, proj, "stop-runaway-background-process", "runaway: ps_failed")

	// 一覧のファイルを読めない。正規表現の誤りの知らせは失敗しても出す（判定は続ける）
	ps := filepath.Join(proj, "ps.txt")
	flWrite(t, ps, "")
	flLock(t, ps)
	out := flRun(t, proj, "stop-runaway-background-process", nil, stopIn(proj),
		map[string]string{"LOOPTRACK_LOOP_RUNAWAY_PS_FILE": ps, "LOOPTRACK_LOOP_RUNAWAY_ALLOW": "(?=x)"}, nil, nil)
	if !strings.Contains(out, "LOOPTRACK_LOOP_RUNAWAY_ALLOW") {
		t.Errorf("正規表現の誤りの知らせが消えた: %q", out)
	}
	flWant(t, proj, "stop-runaway-background-process", "runaway: ps_failed")
}

func TestFailureLogCombined(t *testing.T) {
	const name = "zz-failing-part"
	RegisterPart(name, time.Second, func(context.Context, hookio.Getenv, func() string, func() time.Time, []string, hookio.Event) (hookio.Result, error) {
		return hookio.Result{}, errors.New("部分の失敗")
	})
	t.Cleanup(func() { delete(partHooks, name) })
	proj := flProj(t)
	if out := flRun(t, proj, CombinedSessionStart, []string{"--parts", "session-start-rules"}, ssIn(proj), nil, nil, nil); out == "" {
		t.Fatal("前提が崩れています（rules の文脈が出ない）")
	}
	flWant(t, proj, CombinedSessionStart, "") // 対照: 部分が全部返った

	ok := flRun(t, proj, CombinedSessionStart, []string{"--parts", "session-start-rules"}, ssIn(proj), nil, nil, nil)
	_ = os.Remove(flLogPath(proj))
	if out := flRun(t, proj, CombinedSessionStart, []string{"--parts", "session-start-rules," + name}, ssIn(proj), nil, nil, nil); out != ok {
		t.Errorf("部分が失敗したときも残りの文脈は同じに出すはず: %q / %q", out, ok)
	}
	flWant(t, proj, CombinedSessionStart, "combined: part_failed")
}

// TestFailureLogRemoteSyncMarker は、間隔の内側にある前回の印で fetch を省いた回の扱い。
// 別のセッションが fetch している最中（印が fetching）は何も失敗していないので記録しない。
// 対照: 前回の fetch が失敗した印（failed）で、リモートの URL があれば error にする。
func TestFailureLogRemoteSyncMarker(t *testing.T) {
	ans := map[string]gitAns{
		"rev-parse --abbrev-ref HEAD":     {"main\n", 0},
		"config --get branch.main.remote": {"origin\n", 0},
		"config --get remote.origin.url":  {"https://example.invalid/r.git\n", 0},
	}
	for _, c := range []struct{ state, kind string }{
		{remoteSyncActive, ""},
		{remoteSyncFailed, "remote-sync: fetch_failed"},
	} {
		proj := flProj(t)
		if err := os.Mkdir(filepath.Join(proj, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(proj, ".git", remoteSyncMarkerName("origin"))
		write := func() { writeRemoteSyncMarker(marker, time.Now(), c.state) }
		if out := flRun(t, proj, "session-start-remote-sync", nil, ssIn(proj), nil, func(e *Env) { e.Run = flGit(ans) }, write); out != "" {
			t.Errorf("%s: 出力 %q（印で fetch を省いた回は何も出さない）", c.state, out)
		}
		flWant(t, proj, "session-start-remote-sync", c.kind)
	}
}

// TestFailureLogStaleBaseRealGit は、実物の git で「基準が無い」（rev-parse が 1）と「リポジトリとして読めない」（中身の無い .git。128）を
// 分けること。git を起動できないとき（起動の誤り）も失敗に数える。
func TestFailureLogStaleBaseRealGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git が無い")
	}
	in := func(proj string) map[string]any {
		return map[string]any{"hook_event_name": "UserPromptSubmit", "session_id": "S1", "cwd": proj, "prompt": "x"}
	}
	realGit := func(e *Env) { e.Run = execRun; e.Environ = os.Environ }
	// 対照: 基準（origin/main など）の無い正常なリポジトリ
	ok := flProj(t)
	cmd := exec.Command("git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "init", "-q")
	cmd.Dir = ok
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if out := flRun(t, ok, "user-prompt-stale-base", nil, in(ok), nil, realGit, nil); out != "" {
		t.Errorf("基準が無いリポジトリで出した: %q", out)
	}
	flWant(t, ok, "user-prompt-stale-base", "")

	broken := flProj(t)
	if err := os.Mkdir(filepath.Join(broken, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out := flRun(t, broken, "user-prompt-stale-base", nil, in(broken), nil, realGit, nil); out != "" {
		t.Errorf("壊れたリポジトリの出力が変わった: %q", out)
	}
	flWant(t, broken, "user-prompt-stale-base", "stale-base: git_failed")

	// git を起動できない（flEnv の既定の Runner は起動の誤りを返す）
	if out := flRun(t, broken, "user-prompt-stale-base", nil, in(broken), nil, nil, nil); out != "" {
		t.Errorf("git を起動できないときの出力が変わった: %q", out)
	}
	flWant(t, broken, "user-prompt-stale-base", "stale-base: git_failed")
}
