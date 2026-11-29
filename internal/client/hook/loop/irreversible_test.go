package loop

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
)

// irrAPI は写しの鍵を作る設定（届かない URL。hook はサーバに問い合わせず写しだけを読むので、届かなくても判定は変わらない）。
const irrAPI = "http://127.0.0.1:1/im"

// irrEnv は写しを読む hook の環境。状態の置き場を決める変数（HOME・USERPROFILE・APPDATA・LOCALAPPDATA・XDG_CONFIG_HOME）を
// すべて sandbox の中にする（Windows で USERPROFILE が空だと、実在のホームの下に写しを書く）。
func irrEnv(s *sandbox, project string, extra map[string]string) map[string]string {
	home := s.p("home")
	m := map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj"), "HOME": home, "USERPROFILE": home,
		"APPDATA": filepath.Join(home, "AppData", "Roaming"), "LOCALAPPDATA": filepath.Join(home, "AppData", "Local"),
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"), "LOOPTRACK_API_URL": irrAPI, "LOOPTRACK_PROJECT": project}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

// saveIrrCopy は summary の応答 body から写しを置く（CLI の summary と同じ共有部品を通す）。
func saveIrrCopy(s *sandbox, project, body string) {
	s.t.Helper()
	doc, err := jsonorder.DecodeObject([]byte(body))
	if err != nil {
		s.t.Fatal(err)
	}
	e := clientenv.FromMap(irrEnv(s, project, nil))
	hookstate.SaveFromSummary(e, "s1", doc)
	if _, known := hookstate.Rules(e); !known {
		s.t.Fatal("前提が崩れています（写しを置けていない）")
	}
	if dir := usagesnap.StateDir(e); !strings.HasPrefix(dir, s.root) {
		s.t.Fatalf("前提が崩れています（写しの置き場 %s が sandbox の外）", dir)
	}
}

func irrCall(cmd, project string, extra map[string]string) func(*sandbox) call {
	return func(s *sandbox) call {
		return call{hook: "pre-tool-git-guard", env: irrEnv(s, project, extra),
			input: jsonInput(map[string]any{"session_id": "s1", "cwd": s.p("proj"), "hook_event_name": "PreToolUse",
				"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})}
	}
}

// wantDenyHas / wantAskHas は deny / ask で、理由が words をすべて含むこと。
func wantDenyHas(words ...string) func(*testing.T, *sandbox, got) {
	return func(t *testing.T, s *sandbox, g got) {
		t.Helper()
		wantDeny(t, s, g)
		for _, w := range words {
			if !strings.Contains(g.res.Deny, w) {
				t.Errorf("deny の理由に %q がありません: %q", w, g.res.Deny)
			}
		}
	}
}

func wantAskHas(words ...string) func(*testing.T, *sandbox, got) {
	return func(t *testing.T, s *sandbox, g got) {
		t.Helper()
		wantAsk(t, s, g)
		for _, w := range words {
			if !strings.Contains(g.res.Ask, w) {
				t.Errorf("ask の理由に %q がありません: %q", w, g.res.Ask)
			}
		}
	}
}

const irrRules = `{"irreversible_commands":[{"pattern":"^deploy/deploy\\.sh\\b","decision":"deny","message":"本番への配置です。"},` +
	`{"pattern":"^gh release create\\b","decision":"ask","message":""}]}`

func TestPreToolIrreversible(t *testing.T) {
	const allow = "LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW"
	b := func(cmd string) func(*sandbox) call { return irrCall(cmd, "demo", nil) }
	denyDeploy := wantDenyHas(allow, "^deploy/deploy\\.sh\\b", "本番への配置です。")
	askRelease := wantAskHas(allow, "^gh release create\\b")
	quiet := wantQuiet
	gitAsk := wantAskHas("git add -A")
	gitDeny := wantDenyHas("git reset --hard", "LOOPTRACK_LOOP_GIT_GUARD_ALLOW")

	// 包み方（設計の受け入れ条件 2 の一覧）。%s に実行したいコマンドを入れる
	wraps := []struct{ name, form string }{
		{"そのまま", "%s"},
		{"sudo", "sudo %s"},
		{"env FOO=1", "env FOO=1 %s"},
		{"nohup", "nohup %s"},
		{"eval \"…\"", `eval "%s"`},
		{"bash -c '…'", `bash -c '%s'`},
		{"sh -c \"…\"", `sh -c "%s"`},
		{"引用符なしの bash -c", "bash -c %s"},
		{"FOO=1（先頭の変数の指定）", "FOO=1 %s"},
		{"&& の後ろ", "ls && %s"},
		{"パイプの後ろ", "true | %s"},
	}
	var steps []step
	for _, w := range wraps {
		form := func(c string) string { return strings.ReplaceAll(w.form, "%s", c) }
		if w.name == "引用符なしの bash -c" { // 引用符が無いと -c の後ろは 1 語だけがコマンドになる
			steps = append(steps,
				step{name: "deploy: " + w.name, mk: b(form("deploy/deploy.sh")), want: denyDeploy},
				step{name: "release: " + w.name, mk: b(form("gh")), want: quiet}) // 対照: 語が足りなければ当たらない
			continue
		}
		steps = append(steps,
			step{name: "deploy: " + w.name, mk: b(form("deploy/deploy.sh prod")), want: denyDeploy},
			step{name: "release: " + w.name, mk: b(form("gh release create v1")), want: askRelease})
	}
	steps = append(steps,
		// 対照: 実行されない形・引数の位置・錨の外は出力なし
		step{name: "ls deploy/", mk: b("ls deploy/"), want: quiet},
		step{name: "echo '…'（引用符の中）", mk: b("echo 'deploy/deploy.sh prod'"), want: quiet},
		step{name: "echo（引数の位置）", mk: b("echo deploy/deploy.sh prod"), want: quiet},
		step{name: "ヒアドキュメントの本文", mk: b("cat <<'EOF'\ndeploy/deploy.sh prod\ngh release create v1\nEOF"), want: quiet},
		step{name: "git log deploy/deploy.sh", mk: b("git log deploy/deploy.sh"), want: quiet},
		step{name: "gh release list", mk: b("gh release list"), want: quiet},
		step{name: "deploy/deploy.shx（語の境界）", mk: b("deploy/deploy.shx prod"), want: quiet},

		// 読み方の段が落とさない語の後ろ（複合コマンドの語・exec・`./`・`bash <スクリプト>`）
		step{name: "{ …; }", mk: b("{ deploy/deploy.sh prod; }"), want: denyDeploy},
		step{name: "if … then", mk: b("if true; then deploy/deploy.sh prod; fi"), want: denyDeploy},
		step{name: "for … do", mk: b("for i in 1; do deploy/deploy.sh prod; done"), want: denyDeploy},
		step{name: "!", mk: b("! deploy/deploy.sh prod"), want: denyDeploy},
		step{name: "exec", mk: b("exec deploy/deploy.sh prod"), want: denyDeploy},
		step{name: "./deploy/deploy.sh", mk: b("./deploy/deploy.sh prod"), want: denyDeploy},
		step{name: "bash <スクリプト>", mk: b("bash deploy/deploy.sh prod"), want: denyDeploy},
		step{name: "対照: if の条件の echo", mk: b("if echo deploy/deploy.sh; then :; fi"), want: quiet},
		step{name: "bash ./deploy/deploy.sh", mk: b("bash ./deploy/deploy.sh prod"), want: denyDeploy},
		step{name: "sh -e ./deploy/deploy.sh", mk: b("sh -e ./deploy/deploy.sh"), want: denyDeploy},
		step{name: "bash --norc deploy/deploy.sh", mk: b("bash --norc deploy/deploy.sh"), want: denyDeploy},
		step{name: "source deploy/deploy.sh", mk: b("source deploy/deploy.sh"), want: denyDeploy},
		step{name: ". deploy/deploy.sh は見ない（`.` は足さない）", mk: b(". deploy/deploy.sh"), want: quiet},
		step{name: "対照: cat deploy/deploy.sh", mk: b("cat deploy/deploy.sh"), want: quiet},
		step{name: "対照: git commit -m", mk: b(`git commit -m "deploy/deploy.sh を直す"`), want: quiet},
		step{name: "対照: echo の引数の bash ./deploy/deploy.sh", mk: b("echo bash ./deploy/deploy.sh"), want: quiet},
		step{name: "bash -O extglob ./deploy/deploy.sh", mk: b("bash -O extglob ./deploy/deploy.sh"), want: denyDeploy},
		step{name: "bash +O extglob deploy/deploy.sh", mk: b("bash +O extglob deploy/deploy.sh"), want: denyDeploy},
		step{name: "sh +o posix deploy/deploy.sh", mk: b("sh +o posix deploy/deploy.sh"), want: denyDeploy},
		step{name: "対照: -O の値が deploy/deploy.sh でも当てない", mk: b("bash -O deploy/deploy.sh x.sh"), want: quiet},
		step{name: "対照: echo の引数の bash -O", mk: b("echo bash -O extglob deploy/deploy.sh"), want: quiet},

		// 例外の変数（コマンドに含まれれば通す）。対照として含まれない語では止まる
		step{name: "例外の変数", mk: irrCall("deploy/deploy.sh prod", "demo", map[string]string{allow: "deploy.sh"}), want: quiet},
		step{name: "例外の変数（含まれない語）", mk: irrCall("deploy/deploy.sh prod", "demo", map[string]string{allow: "other"}), want: denyDeploy},

		// git の判定との組み合わせ（deny が ask より先。git の判定は最初に当たったもののまま）
		step{name: "git の ask の後ろの deploy は deny", mk: b("git add -A && deploy/deploy.sh prod"), want: denyDeploy},
		step{name: "release の後ろの git reset --hard は git の deny", mk: b("gh release create v1 && git reset --hard"), want: gitDeny},
		step{name: "git の ask と release の ask は git の ask", mk: b("git add -A && gh release create v1"), want: gitAsk},
		step{name: "git の判定はそのまま（ask）", mk: b("git add -A"), want: gitAsk},
		step{name: "git の判定はそのまま（deny）", mk: b("git reset --hard"), want: gitDeny},
		step{name: "git の例外は git の判定だけを外す", mk: irrCall("git reset --hard && deploy/deploy.sh prod", "demo",
			map[string]string{"LOOPTRACK_LOOP_GIT_GUARD_ALLOW": "reset"}), want: denyDeploy},
		step{name: "git の例外（対照: git だけなら通す）", mk: irrCall("git reset --hard", "demo",
			map[string]string{"LOOPTRACK_LOOP_GIT_GUARD_ALLOW": "reset"}), want: quiet},

		// 写しの無いプロジェクト（鍵が違う）では出力なし
		step{name: "写しの無いプロジェクト", mk: irrCall("deploy/deploy.sh prod", "other", nil), want: quiet},
	)
	scenario{
		name:  "取り消せないコマンドのルールの写しで止める",
		setup: func(s *sandbox) { s.mkdir("proj", ".git"); saveIrrCopy(s, "demo", irrRules) },
		steps: steps,
	}.run(t)

	scenario{
		name:  "写しが空の並びなら止めない",
		setup: func(s *sandbox) { s.mkdir("proj", ".git"); saveIrrCopy(s, "demo", `{"irreversible_commands":[]}`) },
		steps: []step{
			{name: "deploy", mk: b("deploy/deploy.sh prod"), want: quiet},
			{name: "release", mk: b("gh release create v1"), want: quiet},
			{name: "対照: git の判定は効く", mk: b("git reset --hard"), want: gitDeny},
		},
	}.run(t)

	scenario{
		name:  "写しが無ければ止めない",
		setup: func(s *sandbox) { s.mkdir("proj", ".git") },
		steps: []step{
			{name: "deploy", mk: b("deploy/deploy.sh prod"), want: quiet},
			{name: "対照: git の判定は効く", mk: b("git add -A"), want: gitAsk},
		},
	}.run(t)
}

// irreversibleTargets の候補（先頭の変数の指定を落とした形と、引用符の無い -c の後ろ）。
func TestIrreversibleTargets(t *testing.T) {
	for _, tc := range []struct {
		words []string
		want  []string
	}{
		{[]string{"deploy/deploy.sh", "prod"}, []string{"deploy/deploy.sh prod"}},
		{[]string{"FOO=1", "BAR=2", "x", "y"}, []string{"FOO=1 BAR=2 x y", "x y"}},
		{[]string{"bash", "-c", "x", "y"}, []string{"bash -c x y", "x y"}},
		{[]string{"/bin/sh", "-ec", "x"}, []string{"/bin/sh -ec x", "x"}},
		{[]string{"BASH.EXE", "-o", "pipefail", "-c", "x"}, []string{"BASH.EXE -o pipefail -c x", "x"}},
		{[]string{"FOO=1", "zsh", "-c", "x"}, []string{"FOO=1 zsh -c x", "zsh -c x", "x"}},
		{[]string{"bash", "-x", "x.sh", "a"}, []string{"bash -x x.sh a", "x.sh a"}},
		{[]string{"then", "exec", "x"}, []string{"then exec x", "x"}},
		{[]string{"!", "./x", "a"}, []string{"! ./x a", "./x a", "x a"}},
		// 対照: シェルでないコマンド・長い選択肢・シェル単体では足さない
		{[]string{"python", "-c", "x"}, []string{"python -c x"}},
		{[]string{"bash", "--norc", "-c", "x"}, []string{"bash --norc -c x", "x"}},
		{[]string{"bash", "./x", "a"}, []string{"bash ./x a", "./x a", "x a"}},
		{[]string{"sh", "-e", "./x"}, []string{"sh -e ./x", "./x", "x"}},
		{[]string{"bash", "--rcfile", "r", "x"}, []string{"bash --rcfile r x", "x"}},
		{[]string{"bash", "-O", "extglob", "./x"}, []string{"bash -O extglob ./x", "./x", "x"}},
		{[]string{"source", "x", "a"}, []string{"source x a", "x a"}},
		{[]string{".", "x"}, []string{". x"}}, // `.` は足さない
		{[]string{"bash"}, []string{"bash"}},
	} {
		got := irreversibleTargets(tc.words)
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%q: %q want %q", tc.words, got, tc.want)
		}
	}
}

// 写しの decision の読み方。既定（空・キーなし）は deny、"ask" は ask、"deny" は deny を同じテストで対に確かめる。
// 既定を ask で埋めていた CLI が書いた写し（"ask" と明示）は ask のまま読み、サーバの検査を通らない値は deny に倒す。
func TestPreToolIrreversibleDefaultDecision(t *testing.T) {
	const allow = "LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW"
	b := func(cmd string) func(*sandbox) call { return irrCall(cmd, "demo", nil) }
	body := `{"irreversible_commands":[{"pattern":"^empty\\b","decision":"","message":""},{"pattern":"^nokey\\b"},` +
		`{"pattern":"^asked\\b","decision":"ask","message":""},{"pattern":"^denied\\b","decision":"deny","message":""},` +
		`{"pattern":"^broken\\b","decision":"block","message":""}]}`
	scenario{
		name:  "decision の既定は deny",
		setup: func(s *sandbox) { s.mkdir("proj", ".git"); saveIrrCopy(s, "demo", body) },
		steps: []step{
			{name: "decision が空", mk: b("empty x"), want: wantDenyHas(allow, "利用者自身に実行してもらう")},
			{name: "decision のキーなし", mk: b("nokey x"), want: wantDenyHas(allow, "利用者自身に実行してもらう")},
			{name: "ask と明示", mk: b("asked x"), want: wantAskHas(allow)},
			{name: "deny と明示", mk: b("denied x"), want: wantDenyHas(allow)},
			{name: "検査を通らない値", mk: b("broken x"), want: wantDenyHas(allow)},
			{name: "対照: 当たらないコマンド", mk: b("ls empty"), want: wantQuiet},
		},
	}.run(t)
}

// 型が多く入力が大きくても、git の deny は型の判定より先に確定して失われない。判定の結果を主に見て、時間は打ち切りより
// 短いことだけを確かめる（遅い機械で揺れないよう緩い上限にする）。型の判定が持ち時間を越えたら、分かっている git の ask を残して返す。
func TestPreToolIrreversibleManyRulesLongCommand(t *testing.T) {
	var rules []string
	for i := 0; i < 50; i++ {
		rules = append(rules, fmt.Sprintf(`{"pattern":"(^|\\s)tool%02d\\b.*--prod","decision":"deny","message":""}`, i))
	}
	body := `{"irreversible_commands":[` + strings.Join(rules, ",") + `]}`
	big := strings.Repeat("echo tool01 a b c d e f g h i j\n", 27000)
	uniq := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "echo a%d b c\n", i)
		}
		return b.String()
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
	b := func(cmd string) func(*sandbox) call { return irrCall(cmd, "demo", nil) }
	scenario{
		name:  "型 50 件と大きな入力",
		setup: func(s *sandbox) { s.mkdir("proj", ".git"); saveIrrCopy(s, "demo", body) },
		steps: []step{
			{name: "末尾の sh に渡す本文の git reset --hard は deny", mk: b(big + "cat <<EOF | sh\ngit reset --hard\nEOF\n"), want: timed(wantDenyHas("git reset --hard"))},
			{name: "行がすべて違う入力でも deny", mk: b(uniq(27000) + "git reset --hard\n"), want: timed(wantDenyHas("git reset --hard"))},
			{name: "対照: git の ask だけ", mk: b("git add -A\n" + uniq(27000)), want: timed(wantAskHas("git add -A"))},
		},
	}.run(t)

	// git の ask の後ろの型の deny は型の判定を最後まで見ないと出ない。遅い機械や -race でも持ち時間に確実に収まるよう、
	// 入力を小さくする（持ち時間に届いたときの振る舞いは下の 0 の場面で見る）
	scenario{
		name:  "型 50 件と git の ask の後ろの型の deny",
		setup: func(s *sandbox) { s.mkdir("proj", ".git"); saveIrrCopy(s, "demo", body) },
		steps: []step{
			{name: "git の ask の後ろの型の deny", mk: b("git add -A\n" + uniq(2000) + "tool03 x --prod\n"), want: timed(wantDenyHas("tool03"))},
		},
	}.run(t)

	// 持ち時間を負にすると型の判定は何も見ずに返る。git の ask は残り、型の deny は出ない。
	// 0 にしないのは、越えたかを `time.Since(start) > budget` で見るから。時計の刻みが粗い機械（Windows は 15 ms 前後）では
	// 同じ刻みの中で経過が 0 のままになり、0 では「越えていない」と読んで型を最後まで見てしまう。
	old := irreversibleBudget
	t.Cleanup(func() { irreversibleBudget = old })
	irreversibleBudget = -time.Nanosecond
	scenario{
		name:  "型の判定の持ち時間を越えたとき",
		setup: func(s *sandbox) { s.mkdir("proj", ".git"); saveIrrCopy(s, "demo", body) },
		steps: []step{
			{name: "git の ask を残す", mk: b("git add -A && tool03 x --prod"), want: wantAskHas("git add -A")},
			{name: "型だけなら通す", mk: b("tool03 x --prod"), want: wantQuiet},
			{name: "git の deny は失われない", mk: b("tool03 x --prod && git reset --hard"), want: wantDenyHas("git reset --hard")},
		},
	}.run(t)
}
