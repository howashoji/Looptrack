package loop

import (
	"testing"

	"github.com/howashoji/looptrack/internal/hookio"
)

// TestRulesCopilotReadsRulesItself は、Copilot も <ルート>/.claude/rules/ の下の rules を起動時に指示として読むので、
// SessionStart で重ねて注入しないことを確かめる。Codex は rules を読まないので同じ置き場でも注入する（対照）。
// Copilot でも、frontmatter に paths: か applyTo: を持つファイル（本文として読まれないことがある）と、
// .claude/rules の外を指す LOOPTRACK_LOOP_RULES_DIR の rules は注入する。
func TestRulesCopilotReadsRulesItself(t *testing.T) {
	copilot := func(env map[string]string) call {
		env["LOOPTRACK_LOOP_AGENT"] = "copilot"
		return call{hook: "session-start-rules", agent: hookio.Copilot, env: env,
			input: `{"hook_event_name":"SessionStart","session_id":"cp1","timestamp":"2026-09-18T12:00:00.000Z","source":"new"}`}
	}
	proj := func(s *sandbox) map[string]string {
		return map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj"), "LOOPTRACK_LANG": "ja"}
	}
	sessionKit := []string{"全作業共通の規律", "要点（secrets-discipline.md）"}
	scenario{name: "Copilot と導入先の .claude/rules の rules",
		setup: func(s *sandbox) {
			writeKitRules(s, s.p("proj", ".claude", "rules", "looptrack-loop"))
			writeKitRules(s, s.p("ext"))
			d := s.p("cond", ".claude", "rules", "looptrack-loop")
			s.write(d+"/a.md", "---\npaths:\n  - \"src/**\"\n---\n# A\n\n## 条件つき\n<!-- looptrack:inject session -->\npaths の本文\n")
			s.write(d+"/b.md", "---\napplyTo: \"src/**\"\n---\n# B\n\n## 条件つき\n<!-- looptrack:inject session -->\napplyTo の本文\n")
			s.write(d+"/c.md", "# C\n\n## 常に読む\n<!-- looptrack:inject session -->\n常に読む本文\n")
		},
		steps: []step{
			{name: "Copilot の SessionStart は何も出さない（rules は Copilot が指示として読む）",
				mk:   func(s *sandbox) call { return copilot(proj(s)) },
				want: wantQuiet},
			{name: "対照: Codex は同じ置き場でも従来どおり注入する",
				mk: func(s *sandbox) call {
					return call{hook: "session-start-rules", agent: hookio.Codex, env: proj(s), input: "{}"}
				},
				want: wantContext("SessionStart", append([]string{"要点（iteration-discipline.md）"}, sessionKit...), nil)},
			{name: "Copilot でも paths: か applyTo: のあるファイルの節は注入する",
				mk: func(s *sandbox) call {
					return copilot(map[string]string{"CLAUDE_PROJECT_DIR": s.p("cond")})
				},
				want: wantContext("SessionStart", []string{"paths の本文", "applyTo の本文"}, []string{"常に読む本文"})},
			{name: "Copilot でも .claude/rules の外を指す置き場なら注入する",
				mk: func(s *sandbox) call {
					env := proj(s)
					env["LOOPTRACK_LOOP_RULES_DIR"] = s.p("ext")
					return copilot(env)
				},
				want: wantContext("SessionStart", sessionKit, nil)},
		}}.run(t)
}
