package loop

import (
	"bytes"
	"context"
	"path"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/kit"
)

// writeKitRules は kit の rules（日本語の正本）を dir に置く（導入先に init が置くのと同じ 1 言語の本文）。
func writeKitRules(s *sandbox, dir string) {
	n := 0
	for _, name := range kit.Names() {
		rest, ok := strings.CutPrefix(name, "kit/loop/rules/")
		if !ok || strings.Contains(rest, "/") || path.Ext(rest) != ".md" {
			continue
		}
		b, err := kit.ReadFileLang(name, "ja")
		if err != nil {
			s.t.Fatal(err)
		}
		s.write(dir+"/"+rest, string(b))
		n++
	}
	if n == 0 {
		s.t.Fatal("前提が崩れています: kit/loop/rules の md が 1 つも無い")
	}
}

// TestRulesClaudeCodeReadsRulesItself は、Claude Code が起動時に全文を読む置き場（<ルート>/.claude/rules/ の下）の rules を、
// SessionStart で重ねて注入しないことを確かめる。Claude Code が読まない置き場（kit に埋め込んだ rules・外を指す
// LOOPTRACK_LOOP_RULES_DIR・paths の frontmatter で条件つきにしたファイル）と、rules を自分では読まない AI（Codex・Copilot）は
// 従来どおり注入する（同じテストの中の対照）。毎ターンの要点（UserPromptSubmit）は Claude Code でも入れる。
func TestRulesClaudeCodeReadsRulesItself(t *testing.T) {
	proj := func(s *sandbox) map[string]string {
		return map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj"), "LOOPTRACK_LANG": "ja"}
	}
	sessionKit := []string{"全作業共通の規律", "要点（secrets-discipline.md）"}
	scenario{name: "導入先の .claude/rules の rules",
		setup: func(s *sandbox) {
			writeKitRules(s, s.p("proj", ".claude", "rules", "looptrack-loop"))
			writeKitRules(s, s.p("ext"))
			s.write(s.p("cond", ".claude", "rules", "looptrack-loop", "a.md"),
				"---\npaths:\n  - \"src/**\"\n---\n# A\n\n## 条件つき\n<!-- looptrack:inject session -->\n条件つきの本文\n")
			s.write(s.p("cond", ".claude", "rules", "looptrack-loop", "b.md"),
				"# B\n\n## 常に読む\n<!-- looptrack:inject session -->\n常に読む本文\n")
		},
		steps: []step{
			{name: "Claude Code の SessionStart は何も出さない（rules は Claude Code が全文を読む）",
				mk:   func(s *sandbox) call { return call{hook: "session-start-rules", env: proj(s), input: "{}"} },
				want: wantQuiet},
			{name: "置き場を LOOPTRACK_LOOP_RULES_DIR で同じ .claude/rules の下に指しても出さない",
				mk: func(s *sandbox) call {
					env := proj(s)
					env["LOOPTRACK_LOOP_RULES_DIR"] = s.p("proj", ".claude", "rules", "looptrack-loop")
					return call{hook: "session-start-rules", env: env, input: "{}"}
				},
				want: wantQuiet},
			{name: "Claude Code の毎ターンの要点は入れる",
				mk:   func(s *sandbox) call { return call{hook: "user-prompt-rules", env: proj(s), input: "{}"} },
				want: wantContext("UserPromptSubmit", []string{"[作業規律]", "[出力規律]", "[秘密の規律]"}, nil)},
			{name: "対照: Codex は同じ置き場でも従来どおり注入する",
				mk: func(s *sandbox) call {
					return call{hook: "session-start-rules", agent: hookio.Codex, env: proj(s), input: "{}"}
				},
				want: wantContext("SessionStart", append([]string{"要点（iteration-discipline.md）"}, sessionKit...), nil)},
			{name: "対照: Copilot も従来どおり注入する",
				mk: func(s *sandbox) call {
					env := proj(s)
					env["LOOPTRACK_LOOP_AGENT"] = "copilot"
					return call{hook: "session-start-rules", agent: hookio.Copilot, env: env,
						input: `{"hook_event_name":"SessionStart","session_id":"cp1","timestamp":"2026-09-18T12:00:00.000Z","source":"new"}`}
				},
				want: wantContext("SessionStart", sessionKit, nil)},
			{name: "対照: Claude Code でも .claude/rules の外を指す置き場なら注入する",
				mk: func(s *sandbox) call {
					env := proj(s)
					env["LOOPTRACK_LOOP_RULES_DIR"] = s.p("ext")
					return call{hook: "session-start-rules", env: env, input: "{}"}
				},
				want: wantContext("SessionStart", append([]string{"毎セッションの要点"}, sessionKit...), nil)},
			{name: "対照: Claude Code でも導入先に rules が無ければ kit の rules を注入する",
				mk: func(s *sandbox) call {
					return call{hook: "session-start-rules", env: map[string]string{"CLAUDE_PROJECT_DIR": s.p("none"), "LOOPTRACK_LANG": "ja"}, input: "{}"}
				},
				want: wantContext("SessionStart", append([]string{"毎セッションの要点"}, sessionKit...), nil)},
			{name: "paths の frontmatter で条件つきにしたファイルの節だけは Claude Code でも注入する",
				mk: func(s *sandbox) call {
					return call{hook: "session-start-rules", env: map[string]string{"CLAUDE_PROJECT_DIR": s.p("cond")}, input: "{}"}
				},
				want: wantContext("SessionStart", []string{"条件つきの本文"}, []string{"常に読む本文"})},
		}}.run(t)
}

// TestRulesClaudeCodeGuessedAgentInjects は、配線に --agent が無く AI を推しただけのときは、Claude Code と決めつけずに
// 従来どおり注入することを確かめる（Claude Code でなければ rules は読まれないので、注入を外す側に倒さない）。
func TestRulesClaudeCodeGuessedAgentInjects(t *testing.T) {
	root := t.TempDir()
	s := &sandbox{t: t, root: root}
	writeKitRules(s, s.p(".claude", "rules", "looptrack-loop"))
	env := map[string]string{"CLAUDE_PROJECT_DIR": root, "LOOPTRACK_LANG": "ja", "CLAUDECODE": "1"}
	run := func(args []string) string {
		var out bytes.Buffer
		Main(context.Background(), "session-start-rules", args, strings.NewReader("{}"), &out, nil,
			&Env{Getenv: func(k string) string { return env[k] }, Getwd: func() string { return root }})
		return out.String()
	}
	if got := run([]string{"--agent", "claude-code"}); strings.Contains(got, "全作業共通の規律") {
		t.Fatalf("前提が崩れています: --agent claude-code で注入が外れていない: %q", got)
	}
	if got := run(nil); !strings.Contains(got, "全作業共通の規律") {
		t.Errorf("--agent の無い配線では従来どおり注入するはず: %q", got)
	}
}
