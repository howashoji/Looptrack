package loop

import (
	"strings"
	"testing"
	"time"
)

// git の ask の後ろに git の deny があれば deny にする（bypass permissions では ask が確認されずに通るので、
// ask で返すと後ろの取り返しのつかない操作が確認なしで走る）。対照として、ask だけの形は ask のまま、
// deny が先の形は以前と同じ deny、引数の位置の語は数えないことを同じテストで見る。
func TestPreToolGitGuardAskThenDeny(t *testing.T) {
	b := func(cmd string) func(*sandbox) call {
		return func(s *sandbox) call {
			return call{hook: "pre-tool-git-guard", env: map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj")},
				input: jsonInput(map[string]any{"session_id": "s1", "cwd": s.p("proj"), "hook_event_name": "PreToolUse",
					"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})}
		}
	}
	scenario{
		name:  "ask と deny を並べた形",
		setup: func(s *sandbox) { s.mkdir("proj", ".git"); s.write(s.p("proj", "x.go"), "package x\n") },
		steps: []step{
			{name: "add -A && reset --hard", mk: b("git add -A && git reset --hard"), want: wantDenyHas("git reset --hard")},
			{name: "commit -a; push --force", mk: b("git commit -a -m x; git push --force origin main"), want: wantDenyHas("git push --force")},
			{name: "add . && clean -fd", mk: b("git add . && git clean -fd"), want: wantDenyHas("git clean -f")},
			{name: "改行で分けた形", mk: b("git add -A\ngit reset --hard"), want: wantDenyHas("git reset --hard")},
			{name: "bash -c の中", mk: b("bash -c 'git add -A; git reset --hard'"), want: wantDenyHas("git reset --hard")},
			{name: "sh に渡すヒアドキュメント", mk: b("cat <<EOF | sh\ngit add -A\ngit reset --hard\nEOF"), want: wantDenyHas("git reset --hard")},
			{name: "ask は前の行・deny はヒアドキュメントの本文", mk: b("git add -A\ncat <<EOF | sh\ngit reset --hard\nEOF"), want: wantDenyHas("git reset --hard")},
			{name: "add -A; checkout -- <パス>", mk: b("git add -A; git checkout -- x.go"), want: wantDenyHas("x.go")},
			{name: "逆の順（deny が先）", mk: b("git reset --hard && git add -A"), want: wantDenyHas("git reset --hard")},
			{name: "対照: ask だけ", mk: b("git add -A && git commit -m x"), want: wantAskHas("git add -A")},
			{name: "対照: 後ろの deny の語が引数の位置", mk: b("git add -A && echo git reset --hard"), want: wantAskHas("git add -A")},
			{name: "対照: 後ろの deny の語がヒアドキュメントの本文（シェルに渡さない）", mk: b("git add -A\ncat <<'EOF'\ngit reset --hard\nEOF"), want: wantAskHas("git add -A")},
		},
	}.run(t)
}

// 大きな入力でも、ask の後ろの deny は deny になり、deny の無い ask は消えない（打ち切りで何も出さずに通らない）。
// 時間は打ち切りより短いことだけを緩く見る。deny を探す持ち時間を 0 にしても ask は残ることを対照に置く。
func TestPreToolGitGuardAskThenDenyLongCommand(t *testing.T) {
	b := func(cmd string) func(*sandbox) call {
		return func(s *sandbox) call {
			return call{hook: "pre-tool-git-guard", env: map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj")},
				input: jsonInput(map[string]any{"session_id": "s1", "cwd": s.p("proj"), "hook_event_name": "PreToolUse",
					"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})}
		}
	}
	timed := func(want func(*testing.T, *sandbox, got)) func(*testing.T, *sandbox, got) {
		return func(t *testing.T, s *sandbox, g got) {
			t.Helper()
			t.Logf("所要 %v（打ち切り %v）", g.elapsed, g.limit)
			want(t, s, g)
			if g.limit > 0 && g.elapsed >= g.limit {
				t.Errorf("打ち切り（%v）に届きました: %v", g.limit, g.elapsed)
			}
		}
	}
	quoted := strings.Repeat("echo x # it's\n", 80000) // 約 1.1 MB。重い読み方まで計算させる形
	// sh に渡す本文は重い読み方でしか見えないので、-race や並列の全体実行でも持ち時間に収まる大きさにする
	// （持ち時間に届いたときに ask に落ちることは下の持ち時間 0 の場面で見る）
	plain := strings.Repeat("echo tool01 a b c d e f g h i j\n", 4000)
	setup := func(s *sandbox) { s.mkdir("proj", ".git") }
	scenario{name: "1 MB 以上と sh に渡す本文", setup: setup, steps: []step{
		{name: "ask・大きな本文・deny", mk: b("git add -A\n" + quoted + "git reset --hard\n"), want: timed(wantDenyHas("git reset --hard"))},
		{name: "ask・本文・sh に渡す deny", mk: b("git add -A\n" + plain + "cat <<EOF | sh\ngit reset --hard\nEOF\n"), want: timed(wantDenyHas("git reset --hard"))},
		{name: "ask・大きな本文（deny なし）", mk: b("git add -A\n" + quoted), want: timed(wantAskHas("git add -A"))},
		{name: "ask・本文（deny なし・別の形）", mk: b("git add -A\n" + plain), want: timed(wantAskHas("git add -A"))},
	}}.run(t)

	// 負にする（0 では時計の刻みが粗い機械で経過が 0 のままになり、越えていないと読む。irreversible_test.go と同じ）
	old := irreversibleBudget
	t.Cleanup(func() { irreversibleBudget = old })
	irreversibleBudget = -time.Nanosecond
	scenario{name: "deny を探す持ち時間が 0", setup: setup, steps: []step{
		{name: "ask は残る", mk: b("git add -A\n" + quoted + "git reset --hard\n"), want: wantAskHas("git add -A")},
		{name: "deny が先なら deny", mk: b("git reset --hard\n" + quoted + "git add -A\n"), want: wantDenyHas("git reset --hard")},
		{name: "sh に渡す本文の deny は探さず ask", mk: b("git add -A\n" + plain + "cat <<EOF | sh\ngit reset --hard\nEOF\n"), want: wantAskHas("git add -A")},
	}}.run(t)
}

// ask の後ろの判定（別の goroutine）で panic しても、プロセスを落とさず控えの ask を返す（fail-open）。
// 対照として、差し込みを外すと同じ入力が deny になることを同じテストで見る。
func TestPreToolGitGuardRestPanicReturnsAsk(t *testing.T) {
	b := func(cmd string) func(*sandbox) call {
		return func(s *sandbox) call {
			return call{hook: "pre-tool-git-guard", env: map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj")},
				input: jsonInput(map[string]any{"session_id": "s1", "cwd": s.p("proj"), "hook_event_name": "PreToolUse",
					"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})}
		}
	}
	code0 := func(want func(*testing.T, *sandbox, got)) func(*testing.T, *sandbox, got) {
		return func(t *testing.T, s *sandbox, g got) {
			t.Helper()
			want(t, s, g)
			if g.code != 0 {
				t.Errorf("終了コード %d（0 のはず）: %q", g.code, g.out.Stderr)
			}
		}
	}
	setup := func(s *sandbox) { s.mkdir("proj", ".git") }
	cmd := "git add -A && git reset --hard"
	scenario{name: "対照: 差し込みなし", setup: setup, steps: []step{
		{name: "deny", mk: b(cmd), want: code0(wantDenyHas("git reset --hard"))},
	}}.run(t)
	gitGuardRestHook = func() { panic("テストの panic") }
	t.Cleanup(func() { gitGuardRestHook = nil })
	scenario{name: "残りの判定で panic", setup: setup, steps: []step{
		{name: "控えの ask を返す", mk: b(cmd), want: code0(wantAskHas("git add -A"))},
		{name: "ask の無い形は以前どおり（本体の goroutine の判定）", mk: b("git reset --hard"), want: code0(wantDenyHas("git reset --hard"))},
	}}.run(t)
}
