package loop

// pre-tool-scope-guard の工程の型ごとのゲート（pretool_changescope.go の gateVerdict）。承認を待つ印（summary の gate_pending）は
// 写しにテストが直接書き、取り直しの応答はスタブの CLI が返す。

import (
	"path/filepath"
	"testing"
	"time"
)

func gateOwn(id, scope string) string {
	s := `{"id":"` + id + `","own_session":true,"gate_pending":{"flow":"feature","stage":"design"}`
	if scope != "" {
		s += `,"change_scope":` + scope
	}
	return s + `}`
}

// csAge は写しの取得の時刻を d だけ前にずらす（中身はそのまま）。
func csAge(s *sandbox, items string, d time.Duration) {
	s.t.Helper()
	past := time.Now().Add(-d).UTC().Format(time.RFC3339Nano)
	s.write(filepath.Join(csScopeDir(s), csSession+".json"), `{"fetched_at":"`+past+`","issues":`+items+`}`)
}

// 受け入れ条件 3: 承認の段を待つ着手中のイシューがあれば Edit・Write を止める（deny）。同じ手順で、印の無い写しは通す（対照）。
// 止まらない形（Bash での書き込み・引き継ぎのファイル）も同じテストで固定する。
func TestGateApprovalGuard(t *testing.T) {
	stubCLIExe(t)
	setup := func(s *sandbox) {
		s.git("init", "-q", s.p("proj"))
		s.git("-C", s.p("proj"), "commit", "-q", "--allow-empty", "-m", "init")
	}
	mk := func(tool, rel string, rules ...stubRule) func(*sandbox) call {
		return func(s *sandbox) call {
			cli := stubCLI(s, "issue-cli", append(rules, stubRule{Exit: 9, Err: "想定外の呼び出し"})...)
			env := csVars(s)
			env["CLAUDE_PROJECT_DIR"] = s.p("proj")
			env["LOOPTRACK_LOOP_ISSUE_CLI"] = cli
			in := map[string]any{"session_id": csSession, "cwd": s.p("proj"), "hook_event_name": "PreToolUse", "tool_name": tool,
				"tool_input": map[string]any{"file_path": s.p("proj", rel), "old_string": "a", "new_string": "b", "content": "x"}}
			if tool == "Bash" {
				in["tool_input"] = map[string]any{"command": "echo x > " + rel}
			}
			return call{hook: "pre-tool-scope-guard", env: env, input: jsonInput(in)}
		}
	}
	summary := func(items string) stubRule {
		return stubRule{Args: "summary --limit 0 --json", Env: "LOOPTRACK_SESSION_ID=" + csSession,
			Out: `{"in_progress":` + items + `,"in_review":[],"ready":[],"ready_total":0,"counts":{}}`}
	}
	pending := csList(gateOwn("DEMO-0001", ""))
	scenario{name: "承認の前の編集", setup: setup, steps: []step{
		{name: "承認を待つ印があれば Edit を止める", do: func(s *sandbox) { csSave(s, pending) },
			mk: mk("Edit", "internal/server/web.go"), want: wantDenyHas("DEMO-0001", "design", "internal/server/web.go", "looptrack decision ask DEMO-0001")},
		{name: "Write も止める", mk: mk("Write", "internal/server/new.go"), want: wantDeny},
		{name: "変更範囲の触るの中でも止める", do: func(s *sandbox) {
			csSave(s, csList(gateOwn("DEMO-0001", `{"touch":["internal/**"],"avoid":[]}`)))
		}, mk: mk("Edit", "internal/server/web.go"), want: wantDeny},
		{name: "止まらない形: Bash での書き込みは見ない", mk: mk("Bash", "internal/server/web.go"), want: wantQuiet},
		{name: "止まらない形: 引き継ぎのファイルは外す", mk: mk("Edit", ".claude/memories/handoff.md"), want: wantQuiet},
		{name: "対照: 印の無い写しは通す", do: func(s *sandbox) { csSave(s, csList(csOwn("DEMO-0001", ""))) },
			mk: mk("Edit", "internal/server/web.go"), want: wantQuiet},
		{name: "古い印は取り直し、承認の後（印が消えた）なら通す", do: func(s *sandbox) {
			csAge(s, `[{"id":"DEMO-0001","gate_pending":{"flow":"feature","stage":"design"}}]`, time.Minute)
		},
			mk: mk("Edit", "internal/server/web.go", summary(csList(csOwn("DEMO-0001", "")))), want: wantQuiet},
		{name: "古い印を取り直してもまだ待っていれば止める", do: func(s *sandbox) {
			csAge(s, `[{"id":"DEMO-0001","gate_pending":{"flow":"feature","stage":"design"}}]`, time.Minute)
		},
			mk: mk("Edit", "internal/server/web.go", summary(pending)), want: wantDeny},
	}}.run(t)
}
