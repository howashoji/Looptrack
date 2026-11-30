package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMainUnknownHookDebug は、知らない名前にデバッグを立てても panic せず、0 を返して stderr に知らせること。
// env を渡さない（nil）呼び方は実際の配線と同じで、Getenv が空のまま言語を決めると落ちた。
func TestMainUnknownHookDebug(t *testing.T) {
	t.Setenv("LOOPTRACK_HOOK_DEBUG", "1")
	t.Setenv("LOOPTRACK_LANG", "ja")
	t.Setenv("LOOPTRACK_LOOP_HOOK_LOG", "0")
	var out, errb bytes.Buffer
	code := Main(context.Background(), "zzz", nil, strings.NewReader("{}"), &out, &errb, nil)
	if code != 0 || out.Len() != 0 {
		t.Fatalf("exit %d stdout %q stderr %q", code, out.String(), errb.String())
	}
	if !strings.Contains(errb.String(), "loop: 知らない hook です: zzz") {
		t.Errorf("stderr に知らせが無い: %q", errb.String())
	}
	if strings.Contains(errb.String(), "panic") {
		t.Errorf("panic した: %q", errb.String())
	}
}

// TestMainRecoversBeforeRun は、hookio.Run に入る前（環境の読み取り）の panic でも 0 を返すこと。
func TestMainRecoversBeforeRun(t *testing.T) {
	env := &Env{Getenv: func(string) string { panic("boom") }}
	var out, errb bytes.Buffer
	code := Main(context.Background(), "session-start-rules", nil, strings.NewReader("{}"), &out, &errb, env)
	if code != 0 || out.Len() != 0 {
		t.Fatalf("exit %d stdout %q stderr %q", code, out.String(), errb.String())
	}
}

// TestMainUnknownHookLogged は、知らない名前がデバッグを立てなくても error の記録の置き場に 1 行残り、
// stdout には何も出ず 0 のままであること。対照として、記録を切ると置き場ができないことも確かめる。
func TestMainUnknownHookLogged(t *testing.T) {
	proj, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	envFor := func(logMode string) *Env {
		return &Env{Getenv: func(k string) string {
			switch k {
			case "CLAUDECODE":
				return "1"
			case "CLAUDE_PROJECT_DIR":
				return proj
			case "LOOPTRACK_LOOP_HOOK_LOG":
				return logMode
			}
			return ""
		}, Getwd: func() string { return proj }}
	}
	cwd, _ := json.Marshal(proj)
	in := `{"hook_event_name":"Stop","session_id":"sess-9","cwd":` + string(cwd) + `}`
	run := func(mode string) (int, string) {
		var out, errb bytes.Buffer
		code := Main(context.Background(), "zzz", []string{"--agent", "claude-code"}, strings.NewReader(in), &out, &errb, envFor(mode))
		return code, out.String() + errb.String()
	}
	if code, o := run("0"); code != 0 || o != "" {
		t.Fatalf("記録を切った回: exit %d %q", code, o)
	}
	if _, err := os.Stat(filepath.Join(proj, ".claude")); err == nil {
		t.Fatal("記録を切ったのに置き場ができた")
	}
	if code, o := run(""); code != 0 || o != "" {
		t.Fatalf("exit %d %q", code, o)
	}
	b, err := os.ReadFile(filepath.Join(proj, ".claude", ".looptrack-freshness", "hook-log-errors.jsonl"))
	if err != nil {
		t.Fatalf("error の記録が無い: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 1 {
		t.Fatalf("行数 %d: %q", len(lines), b)
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec["hook"] != "zzz" || rec["decision"] != "error" {
		t.Errorf("記録の中身: %v", rec)
	}
}

// TestMainNoNameNoLog は、名前なしは記録も stdin の読み取りもせず 0 で返すこと。
// 対照は TestMainUnknownHookLogged（同じ環境で名前 zzz なら error の行が残る）。
func TestMainNoNameNoLog(t *testing.T) {
	proj, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := &Env{Getenv: func(k string) string {
		switch k {
		case "CLAUDECODE":
			return "1"
		case "CLAUDE_PROJECT_DIR":
			return proj
		case "LOOPTRACK_HOOK_DEBUG":
			return "1"
		}
		return ""
	}, Getwd: func() string { return proj }}
	var out, errb bytes.Buffer
	code := Main(context.Background(), "", []string{"--agent", "claude-code"}, readFailer{t}, &out, &errb, env)
	if code != 0 || out.Len() != 0 || errb.Len() != 0 {
		t.Fatalf("exit %d stdout %q stderr %q", code, out.String(), errb.String())
	}
	if _, err := os.Stat(filepath.Join(proj, ".claude")); err == nil {
		t.Fatal("名前なしで記録の置き場ができた")
	}
}

// readFailer は読まれたら失敗する stdin。
type readFailer struct{ t *testing.T }

func (r readFailer) Read([]byte) (int, error) {
	r.t.Error("名前なしで stdin を読んだ")
	return 0, io.EOF
}
