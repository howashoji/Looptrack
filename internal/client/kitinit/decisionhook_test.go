package kitinit

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/jsonorder"
)

// 判断の依頼への答えを送る hook（post-ask-decision-answer）は core の配線に入る。loop を入れない Claude Code の
// プロジェクトでも配線し、Codex・Copilot には配線しない。loop の配線として置いた以前の導入にやり直しても 1 本にそろえ、
// loop を外しても残る（core の hook なので）。

const decisionHook = "post-ask-decision-answer"

// decisionWires は settings の中の post-ask-decision-answer の配線（イベント・matcher・timeout）の一覧。
func decisionWires(t *testing.T, p string) []string {
	t.Helper()
	o, err := jsonorder.DecodeObject([]byte(read(t, p)))
	if err != nil {
		t.Fatal(err)
	}
	hooks := o.Object("hooks")
	if hooks == nil {
		return nil
	}
	var out []string
	for _, ev := range hooks.Keys() {
		v, _ := hooks.Get(ev)
		for _, g := range objList(v) {
			gobj := asObj(g)
			hv, _ := gobj.Get("hooks")
			for _, h := range objList(hv) {
				ho := asObj(h)
				if c := classify(cmdOf(ho)); c.kind == kindNew && c.id == decisionHook {
					to, _ := ho.Get("timeout")
					out = append(out, ev+"|"+matcherOf(gobj)+"|"+strings.TrimSpace(jsonorder.Compact(to)))
				}
			}
		}
	}
	return out
}

// TestDecisionHookWiredByCore は、loop を入れない Claude Code の導入でも post-ask-decision-answer を
// PostToolUse・matcher AskUserQuestion・timeout 5 で 1 本だけ配線し、verify を通ることを確かめる。
// 対照: Codex・Copilot の導入には配線しない（相当する質問のツールの PostToolUse が無い）。
func TestDecisionHookWiredByCore(t *testing.T) {
	stubs(t, true)
	root := newRoot(t)
	r := runInit(t, root, "", "--project", "demo", "--agent", "claude-code")
	if r.code != 0 {
		t.Fatalf("init が失敗しました（code %d）\nstdout:\n%s\nstderr:\n%s", r.code, r.stdout, r.stderr)
	}
	settings := filepath.Join(root, "ws", ".claude", "settings.json")
	if got := decisionWires(t, settings); strings.Join(got, ",") != "PostToolUse|AskUserQuestion|5" {
		t.Errorf("loop なしの Claude Code の配線 = %v（PostToolUse|AskUserQuestion|5 を 1 本のはず）\n%s", got, read(t, settings))
	}
	if strings.Contains(read(t, settings), "session-start-rules") {
		t.Fatalf("前提が崩れています: loop を入れていないのに loop の配線があります")
	}

	for _, c := range []struct{ agent, file string }{
		{"codex", filepath.Join(".codex", "hooks.json")},
		{"copilot", copilotHooks},
	} {
		root := newRoot(t)
		r := runInit(t, root, "", "--project", "demo", "--agent", c.agent, "--loop")
		if r.code != 0 {
			t.Fatalf("%s: init が失敗しました（前提が崩れています。code %d）\n%s", c.agent, r.code, r.stderr)
		}
		got := read(t, filepath.Join(root, "ws", c.file))
		if !strings.Contains(got, "hook usage --agent "+c.agent) {
			t.Fatalf("%s: 前提が崩れています: core の配線がありません:\n%s", c.agent, got)
		}
		if strings.Contains(got, decisionHook) {
			t.Errorf("%s に %s を配線しています:\n%s", c.agent, decisionHook, got)
		}
	}
}

// oldLoopWiredSettings は、以前の init が loop の配線として post-ask-decision-answer を置いた .claude/settings.json の形。
const oldLoopWiredSettings = `{
  "hooks": {
    "PostToolUse": [
      {"matcher": "AskUserQuestion", "hooks": [
        {"type": "command", "command": "looptrack hook post-ask-decision-answer --agent claude-code", "timeout": 5}
      ]}
    ]
  }
}
`

// TestDecisionHookStaysOneOnReinit は、loop の配線として置いた以前の導入に init をやり直しても、
// post-ask-decision-answer が 1 本のまま（重ねて足さず、外しもしない）で verify を通ることを確かめる。
// loop を入れ直す・入れない・--remove-loop のどれでも 1 本のまま残る（core の hook なので loop を外しても外れない）。
func TestDecisionHookStaysOneOnReinit(t *testing.T) {
	stubs(t, true)
	for _, c := range []struct {
		name string
		args [][]string
	}{
		{"loop を入れ直す", [][]string{{"--project", "demo", "--agent", "claude-code", "--loop"}}},
		{"loop を入れない", [][]string{{"--project", "demo", "--agent", "claude-code"}}},
		{"loop を入れた後に --remove-loop", [][]string{{"--project", "demo", "--agent", "claude-code", "--loop"}, {"--remove-loop"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := newRoot(t)
			settings := filepath.Join(root, "ws", ".claude", "settings.json")
			write(t, settings, oldLoopWiredSettings)
			for _, args := range c.args {
				r := runInit(t, root, "", args...)
				if r.code != 0 {
					t.Fatalf("init %v が失敗しました（code %d）\nstdout:\n%s\nstderr:\n%s", args, r.code, r.stdout, r.stderr)
				}
				if got := decisionWires(t, settings); strings.Join(got, ",") != "PostToolUse|AskUserQuestion|5" {
					t.Errorf("init %v の後の配線 = %v（1 本のはず）\n%s", args, got, read(t, settings))
				}
			}
		})
	}
}
