package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
	"github.com/howashoji/looptrack/internal/hookio"
)

// SessionStart の summary と、取り消せないコマンドのルールの写し。
//   - loop の kit が入り、トークンがあり、届かず、写しが無いときだけ 1 行の知らせが出る（条件を 1 つ外すと出ない）
//   - 新しいサーバの応答は写しを書く。古いサーバ（欄が無い）の応答は写しのバイト列を変えず、知らせも出さない
//   - サーバの設定が無い構成では知らせを出さない
func TestSummaryIrreversibleCopy(t *testing.T) {
	const notice = "プロジェクト別ルール irreversible の写しもありません"
	input := map[string]any{"hook_event_name": "SessionStart", "session_id": "s1", "source": "startup"}
	rulesPath := func(s *sandbox, c call) string {
		m := s.envMap(c)
		e := env.FromMap(m)
		return filepath.Join(usagesnap.StateDir(e), "project-rules", usagesnap.ProjectKey(m["LOOPTRACK_API_URL"], m["LOOPTRACK_PROJECT"])+".json")
	}
	saveCopy := func(t *testing.T, s *sandbox, c call) {
		t.Helper()
		doc, err := jsonorder.DecodeObject([]byte(`{"irreversible_commands":[{"pattern":"^deploy\\b","decision":"deny","message":""}]}`))
		if err != nil {
			t.Fatal(err)
		}
		hookstate.SaveFromSummary(env.FromMap(s.envMap(c)), "s1", doc)
		if _, err := os.Stat(rulesPath(s, c)); err != nil {
			t.Fatalf("前提が崩れています（写しを置けていない）: %v", err)
		}
		// 置き場は sandbox の HOME の下（envMap が HOME・USERPROFILE・XDG_CONFIG_HOME を固定し、APPDATA は渡さないので
		// Windows でも USERPROFILE の下になる）
		if p := rulesPath(s, c); !strings.HasPrefix(p, s.home) {
			t.Fatalf("前提が崩れています（写しの置き場 %s が sandbox の外）", p)
		}
	}

	// 出る側と出ない側の対: loop あり・トークンあり・届かない・写しなし で出る。条件を 1 つずつ外すと出ない
	withLoop := func(s *sandbox) {
		p := filepath.Join(s.proj, ".claude", ".looptrack-kit.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"loop":{"installed":true}}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name           string
		loop, copy     bool
		noToken, reach bool
		want           bool
	}{
		{name: "loop あり・トークンあり・届かない・写しなし", loop: true, want: true},
		{name: "loop なし", loop: false},
		{name: "トークンなし", loop: true, noToken: true},
		{name: "届く（取得に成功）", loop: true, reach: true},
		{name: "写しあり", loop: true, copy: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newSandbox(t)
			s.api.summaryBody, s.api.installBody = summaryPlain, installCurrent
			if tc.loop {
				withLoop(s)
			}
			c := call{hook: "summary", agent: hookio.ClaudeCode, downAPI: !tc.reach, noToken: tc.noToken, input: input}
			if tc.copy {
				saveCopy(t, s, c)
			}
			g := s.runGo(c)
			if g.code != 0 {
				t.Fatalf("exit %d %q", g.code, g.out.Stdout)
			}
			if tc.reach && !strings.Contains(g.res.Context, "TST-0002") {
				t.Fatalf("前提が崩れています（要約が出ていない）: %q", g.out.Stdout)
			}
			if got := strings.Contains(g.out.Stdout, notice); got != tc.want {
				t.Fatalf("知らせ: %v want %v: %q", got, tc.want, g.out.Stdout)
			}
		})
	}
	t.Run("サーバの設定なし", func(t *testing.T) {
		s := newSandbox(t)
		withLoop(s)
		if g := s.runGo(call{hook: "summary", agent: hookio.ClaudeCode, noAPI: true, input: input}); strings.Contains(g.out.Stdout, notice) {
			t.Fatalf("設定の無い構成で知らせが出ました: %q", g.out.Stdout)
		}
	})
	t.Run("新しいサーバは写しを書く", func(t *testing.T) {
		s := newSandbox(t)
		s.api.summaryBody = strings.TrimSuffix(summaryPlain, "}") + `,"irreversible_commands":[{"pattern":"^gh release create\\b","decision":"ask","message":""}]}`
		s.api.installBody = installCurrent
		c := call{hook: "summary", agent: hookio.ClaudeCode, input: input}
		g := s.runGo(c)
		if g.code != 0 || !strings.Contains(g.res.Context, "TST-0002") || strings.Contains(g.res.Context, notice) {
			t.Fatalf("要約: exit %d %q", g.code, g.out.Stdout)
		}
		rules, known := hookstate.Rules(env.FromMap(s.envMap(c)))
		if !known || len(rules) != 1 || rules[0].Pattern != `^gh release create\b` {
			t.Fatalf("写し: %v %+v", known, rules)
		}
	})
	t.Run("古いサーバは写しを変えない", func(t *testing.T) {
		s := newSandbox(t)
		s.api.summaryBody, s.api.installBody = summaryPlain, installCurrent
		c := call{hook: "summary", agent: hookio.ClaudeCode, input: input}
		saveCopy(t, s, c)
		before, _ := os.ReadFile(rulesPath(s, c))
		g := s.runGo(c)
		if g.code != 0 || !strings.Contains(g.res.Context, "TST-0002") {
			t.Fatalf("前提が崩れています（要約が出ていない）: exit %d %q", g.code, g.out.Stdout)
		}
		if strings.Contains(g.res.Context, notice) {
			t.Errorf("古いサーバで知らせが出ました: %q", g.res.Context)
		}
		if after, _ := os.ReadFile(rulesPath(s, c)); string(after) != string(before) {
			t.Errorf("古いサーバの応答で写しが変わりました:\n%s\n%s", before, after)
		}
	})
	t.Run("古いサーバ・写しなしでも知らせない", func(t *testing.T) {
		s := newSandbox(t)
		s.api.summaryBody, s.api.installBody = summaryPlain, installCurrent
		g := s.runGo(call{hook: "summary", agent: hookio.ClaudeCode, input: input})
		if g.code != 0 || !strings.Contains(g.res.Context, "TST-0002") || strings.Contains(g.res.Context, notice) {
			t.Fatalf("exit %d %q", g.code, g.out.Stdout)
		}
	})
}
