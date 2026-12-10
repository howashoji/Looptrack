package loop

// pre-tool-scope-guard の判定の対象を、編集するファイルの作業ツリーのブランチ名で絞る（pretool_changescope.go の scopeCandidates）。
// サブエージェントの hook はセッション ID が親と同じなので、写しには親の着手中のイシューが並ぶ。
// worktree の担当がブランチ（fix/DEMO-0002-…）のイシューの作業をしているのに、親の着手中の別のイシューの
// 承認待ちで止めないことを固定する。止める側（絞った後のイシューの承認待ち・範囲の外、全件が承認待ち）も同じテストで見る。

import (
	"testing"
)

func TestScopeGuardBranchCandidates(t *testing.T) {
	setup := func(s *sandbox) {
		s.git("init", "-q", s.p("proj"))
		s.git("-C", s.p("proj"), "commit", "-q", "--allow-empty", "-m", "init")
		for name, branch := range map[string]string{
			"wt2":    "fix/DEMO-0002-hook-gaps", // 着手中の承認を待たないイシュー
			"wt1":    "fix/demo-0001-design",    // 着手中の承認待ちのイシュー（小文字のブランチ名）
			"wtx":    "fix/DEMO-00021-other",    // ID の続きに数字がある: DEMO-0002 とは読まない
			"wtz":    "fix/XDEMO-0002",          // ID の前に英字がある: DEMO-0002 とは読まない
			"wtoff":  "fix/DEMO-0009-off",       // 着手中でないイシュー
			"wtboth": "fix/DEMO-0001-DEMO-0002", // 着手中の 2 件の ID を両方持つ
		} {
			s.git("-C", s.p("proj"), "worktree", "add", "-q", "-b", branch, s.p("proj", ".claude", "worktrees", name))
		}
		s.git("init", "-q", s.p("other"))
		// プロジェクトの下に置いた別の clone（共通の git ディレクトリが違う）。ブランチ名に DEMO-0002 があっても絞らない
		s.git("init", "-q", "-b", "fix/DEMO-0002-nested", s.p("proj", "vendor", "nested"))
	}
	mk := func(tool string, parts ...string) func(*sandbox) call {
		return func(s *sandbox) call {
			env := csVars(s)
			env["CLAUDE_PROJECT_DIR"] = s.p("proj")
			in := map[string]any{"session_id": csSession, "cwd": s.p("proj"), "hook_event_name": "PreToolUse", "tool_name": tool,
				"agent_id": "a1", "agent_type": "general-purpose",
				"tool_input": map[string]any{"file_path": s.p(parts...), "old_string": "a", "new_string": "b", "content": "x"}}
			if tool == "Bash" {
				in["tool_input"] = map[string]any{"command": "echo x > internal/server/web.go"}
			}
			return call{hook: "pre-tool-scope-guard", env: env, input: jsonInput(in)}
		}
	}
	wt := func(name string, rest ...string) []string {
		return append([]string{"proj", ".claude", "worktrees", name}, rest...)
	}
	two := csList(gateOwn("DEMO-0001", ""), csOwn("DEMO-0002", ""))
	scenario{name: "ブランチで絞る", setup: setup, steps: []step{
		// 修正前はここで DEMO-0001 の承認待ちとして deny になる（COM-3679 で起きた形）
		{name: "ブランチのイシューは承認を待たないので通す", do: func(s *sandbox) { csSave(s, two) },
			mk: mk("Write", wt("wt2", "internal", "server", "web.go")...), want: wantQuiet},
		{name: "Edit も通す", mk: mk("Edit", wt("wt2", "internal", "server", "web.go")...), want: wantQuiet},
		{name: "対照: ブランチのイシューが承認待ちなら止める（大小を問わない）",
			mk: mk("Write", wt("wt1", "internal", "server", "web.go")...), want: wantDenyHas("DEMO-0001", "design")},
		{name: "ID の続きに数字があるブランチでは絞らない（2 件の一部が承認待ちなので確認）",
			mk: mk("Write", wt("wtx", "internal", "server", "web.go")...), want: all(wantNoDeny, wantAskHas("DEMO-0001", "DEMO-0002"))},
		{name: "ID の前に英字があるブランチでも絞らない",
			mk: mk("Write", wt("wtz", "internal", "server", "web.go")...), want: all(wantNoDeny, wantAskHas("DEMO-0001"))},
		{name: "ルート（ブランチに ID が無い）で 2 件の一部が承認待ちなら確認に下げる",
			mk: mk("Write", "proj", "internal", "server", "web.go"), want: all(wantNoDeny, wantAskHas("DEMO-0001"))},
		{name: "ブランチ名で 2 件とも絞ったら、一部だけの承認待ちでも止める",
			mk: mk("Write", wt("wtboth", "internal", "server", "web.go")...), want: wantDenyHas("DEMO-0001")},
		{name: "プロジェクトの下の別の clone は別のリポジトリとして確認する", mk: mk("Write", "proj", "vendor", "nested", "web.go"),
			want: all(wantNoDeny, wantAskHas("nested"))},
		// 別のリポジトリの確認を外した（LOOPTRACK_LOOP_SCOPE_ALLOW_REPOS）ときも、その clone のブランチ名では絞らない
		{name: "別の clone のブランチ名では絞らない（確認に下げる）", mk: func(s *sandbox) call {
			c := mk("Write", "proj", "vendor", "nested", "web.go")(s)
			c.env["LOOPTRACK_LOOP_SCOPE_ALLOW_REPOS"] = s.p("proj", "vendor", "nested")
			return c
		}, want: all(wantNoDeny, wantAskHas("DEMO-0001", "DEMO-0002"))},
		{name: "止まらない形は変わらない: Bash での書き込みは見ない", mk: mk("Bash"), want: wantQuiet},
		{name: "絞っても別の git リポジトリのファイルは確認する", mk: mk("Write", "other", "web.go"), want: all(wantNoDeny, wantAskHas("other"))},

		{name: "2 件とも承認待ちなら、絞れなくても止める", do: func(s *sandbox) {
			csSave(s, csList(gateOwn("DEMO-0001", ""), gateOwn("DEMO-0002", "")))
		}, mk: mk("Write", "proj", "internal", "server", "web.go"), want: wantDeny},
		{name: "絞ったイシューが承認待ちなら止める", mk: mk("Write", wt("wt2", "internal", "server", "web.go")...), want: wantDenyHas("DEMO-0002")},

		{name: "着手中が 1 件で、ブランチの ID が着手中に無ければこれまでどおり止める", do: func(s *sandbox) {
			csSave(s, csList(gateOwn("DEMO-0001", "")))
		}, mk: mk("Write", wt("wtoff", "internal", "server", "web.go")...), want: wantDenyHas("DEMO-0001")},
		{name: "着手中が 1 件で、ブランチに ID が無いルートでも止める", mk: mk("Write", "proj", "internal", "server", "web.go"), want: wantDeny},

		// 変更範囲も絞ったイシューだけで見る
		{name: "絞ったイシューの範囲の外は確認する", do: func(s *sandbox) {
			csSave(s, csList(csOwn("DEMO-0001", `{"touch":["internal/server/**"],"avoid":[]}`), csOwn("DEMO-0002", `{"touch":["internal/domain/**"],"avoid":[]}`)))
		}, mk: mk("Write", wt("wt2", "internal", "server", "web.go")...), want: all(wantNoDeny, wantAskHas("DEMO-0002"))},
		{name: "対照: 絞らないルートでは別のイシューの触るに当たれば通す", mk: mk("Write", "proj", "internal", "server", "web.go"), want: wantQuiet},
		{name: "絞ったイシューの範囲の中は通す", mk: mk("Write", wt("wt2", "internal", "domain", "date.go")...), want: wantQuiet},
		{name: "別のイシューの触らないは、絞った作業ツリーには当てない", do: func(s *sandbox) {
			csSave(s, csList(csOwn("DEMO-0001", `{"touch":["internal/server/**"],"avoid":["internal/domain/**"]}`), csOwn("DEMO-0002", `{"touch":["internal/domain/**"],"avoid":[]}`)))
		}, mk: mk("Write", wt("wt2", "internal", "domain", "date.go")...), want: wantQuiet},
		{name: "対照: 絞らないルートでは別のイシューの触らないで確認する", mk: mk("Write", "proj", "internal", "domain", "date.go"),
			want: all(wantNoDeny, wantAskHas("DEMO-0001"))},
		{name: "絞ったイシューの触らないは確認する", do: func(s *sandbox) {
			csSave(s, csList(csOwn("DEMO-0001", ""), csOwn("DEMO-0002", `{"touch":["internal/**"],"avoid":["internal/domain/**"]}`)))
		}, mk: mk("Write", wt("wt2", "internal", "domain", "date.go")...), want: all(wantNoDeny, wantAskHas("DEMO-0002"))},
	}}.run(t)
}
