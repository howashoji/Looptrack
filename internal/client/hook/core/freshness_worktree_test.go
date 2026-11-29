package core

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/env"
)

// 作業ツリー（git worktree add）で開いたセッションでは、hook は CLAUDE_PROJECT_DIR（本体の作業ツリー）を根に器を作り、
// Bash ツールから実行する CLI には CLAUDE_PROJECT_DIR が無く作業ディレクトリ（作業ツリー）を根にする。
// 作業ツリーの中で実行した ack が、hook の見る器に届くことを確かめる。
// 対照として、本体の作業ツリーで実行した ack が届くことも同じテストで確かめる。
func TestFreshnessAckFromLinkedWorktreeReachesHookScope(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git が無い")
	}
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	const sid = "sess-this"

	setup := func(t *testing.T) (main, wt, hookScope string) {
		t.Helper()
		base, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		main = filepath.Join(base, "proj")
		wt = filepath.Join(main, ".claude", "worktrees", "wt")
		git("init", "-q", main)
		git("-C", main, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "init")
		git("-C", main, "worktree", "add", "-q", "-b", "wt", wt)

		// hook の側の器（hook と同じ関数で根を決める）
		hg := newGuard(&Call{Env: (&Env{Vars: ptr(env.FromMap(map[string]string{"CLAUDE_PROJECT_DIR": main})), Getwd: func() string { return wt }}).withDefaults()})
		hg.useScope(sid)
		hookScope = hg.scope
		if err := os.MkdirAll(hookScope, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(hookScope, "engaged"), []byte("TST-0001\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// 作業ツリーの側には、別のセッションが残した器がある（最後に記録された器に落ちる経路を通す）
		other := filepath.Join(wt, ".claude", ".looptrack-freshness", "sessions", "sess-other")
		if err := os.MkdirAll(other, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(other, "engaged"), []byte("TST-0002\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return main, wt, hookScope
	}
	ack := func(t *testing.T, cwd string) string {
		t.Helper()
		e := &Env{Vars: ptr(env.FromMap(map[string]string{"CLAUDE_CODE_SESSION_ID": sid, "LOOPTRACK_LANG": "ja"})), Getwd: func() string { return cwd }}
		var so, se bytes.Buffer
		if code := FreshnessMain(context.Background(), []string{"ack", "TST-0001"}, nil, &so, &se, e); code != 0 || se.Len() > 0 {
			t.Fatalf("ack: exit %d stderr %q", code, se.String())
		}
		return so.String()
	}
	acked := func(scope string) bool {
		b, _ := os.ReadFile(filepath.Join(scope, "acked"))
		return strings.Contains(string(b), "TST-0001")
	}

	t.Run("対照: 本体の作業ツリーで実行した ack は届く", func(t *testing.T) {
		main, _, hookScope := setup(t)
		ack(t, main)
		if !acked(hookScope) {
			t.Fatalf("前提が崩れています: 本体で実行した ack が hook の器 %s に届いていない", hookScope)
		}
	})
	t.Run("作業ツリーで実行した ack も届く", func(t *testing.T) {
		_, wt, hookScope := setup(t)
		ack(t, wt)
		if !acked(hookScope) {
			t.Errorf("作業ツリーで実行した ack が hook の器 %s に届いていない", hookScope)
		}
		if b, _ := os.ReadFile(filepath.Join(wt, ".claude", ".looptrack-freshness", "sessions", "sess-other", "acked")); len(b) > 0 {
			t.Errorf("別のセッションの器に ack を書いた: %q", b)
		}
	})
}

func ptr[T any](v T) *T { return &v }
