package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/i18n"
)

// TestDecisionExpiresAtFromTTL は --ttl をいまからの長さとして RFC 3339（UTC）の期限にし、--expires-at はそのまま送ることを確かめる。
// --ttl は実行の時刻で値が変わるので golden には記録できず、ここで幅を持たせて比べる。
func TestDecisionExpiresAtFromTTL(t *testing.T) {
	parse := func(extra ...string) *Values {
		t.Helper()
		args := append([]string{"ask", "DEMO-0001", "q", "--recommended", "1", "--on-timeout", "wait"}, extra...)
		v, _, err := Parse(DecisionCommand(i18n.JA), "looptrack decision", args)
		if err != nil {
			t.Fatalf("引数を読めません: %v", err)
		}
		return v
	}
	c := &Ctx{Lang: i18n.JA}

	before := time.Now().UTC().Truncate(time.Second)
	got, err := c.decisionExpiresAt(parse("--ttl", "2h"))
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, got)
	if err != nil {
		t.Fatalf("RFC 3339 で読めません: %q", got)
	}
	if lo, hi := before.Add(2*time.Hour), time.Now().UTC().Add(2*time.Hour+time.Second); at.Before(lo) || at.After(hi) {
		t.Fatalf("--ttl 2h の期限 %s が %s〜%s の外です", at, lo, hi)
	}
	if _, z := at.Zone(); z != 0 {
		t.Fatalf("期限が UTC ではありません: %q", got)
	}

	if got, err := c.decisionExpiresAt(parse("--expires-at", "2026-12-24T18:00:00+09:00")); err != nil || got != "2026-12-24T18:00:00+09:00" {
		t.Fatalf("--expires-at をそのまま送っていません: %q %v", got, err)
	}
	if got, err := c.decisionExpiresAt(parse()); err != nil || got != "" {
		t.Fatalf("期限を省いたのに値があります: %q %v", got, err)
	}
	for _, bad := range [][]string{{"--ttl", "soon"}, {"--ttl", "500ms"}, {"--ttl", "1h", "--expires-at", "2026-12-24T18:00:00Z"}} {
		if got, err := c.decisionExpiresAt(parse(bad...)); err == nil {
			t.Fatalf("%v を拒んでいません: %q", bad, got)
		}
	}
}

// TestDecisionAskSendsStageAndApproveChoice は、ask が --stage と --approve-choice を要求の stage と approve_choice に入れ、
// 省いたときは項目ごと送らないことを確かめる（項目を知らないサーバでも既定の依頼が通るように）。送る側の呼び出しが、送らない側の確認の対照になる。
// サーバが承認の番号の欠けを拒んだときは、その文面が CLI のエラーに出ることも見る。
func TestDecisionAskSendsStageAndApproveChoice(t *testing.T) {
	var got map[string]json.RawMessage
	reject := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = nil
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/projects/demo/decisions") {
			t.Errorf("想定外の要求: %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("要求の本文を読めません: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		if reject {
			w.WriteHeader(http.StatusBadRequest)
			msg, _ := json.Marshal(i18n.T(i18n.JA, "domain.decision.err.approve_choice_required"))
			io.WriteString(w, `{"error":{"code":"invalid_argument","message":`+string(msg)+`}}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"decision":{"id":3,"issue":"DEMO-0001","kind":"approval","stage":"design","question":"q","options":["はい","いいえ"],`+
			`"recommended":1,"approve_choice":1,"on_timeout":"wait","answerer":"alice","requester":"bob","created_at":"2026-12-02T01:00:00Z","state":"pending"}}`)
	}))
	t.Cleanup(srv.Close)
	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errb bytes.Buffer
		m := map[string]string{"LOOPTRACK_API_URL": srv.URL, "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "t", "LOOPTRACK_MACHINE_LABEL": "desk-a",
			"LOOPTRACK_LANG": "ja", "HOME": t.TempDir(), "CLAUDE_PROJECT_DIR": t.TempDir()}
		m["USERPROFILE"] = m["HOME"]
		code := DecisionMain(args, IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, env.FromMap(m))
		return code, out.String(), errb.String()
	}
	base := []string{"ask", "DEMO-0001", "q", "--option", "はい", "--option", "いいえ", "--recommended", "1", "--on-timeout", "wait", "--kind", "approval"}

	// 送る側（対照）: 2 つの項目が書いた値で届き、表示にも出る
	code, out, errOut := run(append(append([]string(nil), base...), "--stage", "design", "--approve-choice", "1")...)
	if code != 0 {
		t.Fatalf("approval の依頼が通りません: %d %q", code, errOut)
	}
	if string(got["stage"]) != `"design"` || string(got["approve_choice"]) != "1" {
		t.Fatalf("前提が崩れています: 指定した項目が送られていません: stage=%s approve_choice=%s", got["stage"], got["approve_choice"])
	}
	if !strings.Contains(out, i18n.T(i18n.JA, "cli.decision.approve_choice", "n", 1)) || !strings.Contains(out, i18n.T(i18n.JA, "cli.decision.stage", "stage", "design")) {
		t.Errorf("承認の番号と段が表示に出ていません:\n%s", out)
	}

	// 0 を明示した側: 省いたのと同じに扱わず、0 のまま送る（範囲の検査はサーバが行う）
	code, _, errOut = run(append(append([]string(nil), base...), "--approve-choice", "0")...)
	if code != 0 {
		t.Fatalf("0 を明示した依頼が通りません: %d %q", code, errOut)
	}
	if v, ok := got["approve_choice"]; !ok || string(v) != "0" {
		t.Errorf("明示した --approve-choice 0 が 0 で送られていません: %s（有無 %v）", v, ok)
	}

	// 省いた側: 項目ごと送らない（サーバの拒否を返させ、文面が CLI に出ることも見る）
	reject = true
	code, _, errOut = run(base...)
	if got == nil {
		t.Fatal("前提が崩れています: 要求が届いていません")
	}
	for _, k := range []string{"stage", "approve_choice"} {
		if v, ok := got[k]; ok {
			t.Errorf("省いた %s を送っています: %s", k, v)
		}
	}
	if code != 1 || !strings.Contains(errOut, i18n.T(i18n.JA, "domain.decision.err.approve_choice_required")) {
		t.Errorf("サーバの拒否が読める文面で出ていません: %d %q", code, errOut)
	}
}

// TestDecisionAskPromptHookWiring は、ask が 1 行目の直後に出す案内を、作業場所（git のルート）の .claude/settings.json か
// .claude/settings.local.json に答えを記録する hook（post-ask-decision-answer）の配線があるかで分けることを確かめる。
//   - 配線がある（shell form の settings.json・exec form の settings.local.json）: サーバの手順（prompt_howto）をそのまま出す
//   - 配線が無い: サーバの手順の代わりに、質問のツールでは尋ねず Web の受信箱から答えてもらう案内を出す
//   - 配線が無くても、サーバが受信箱の案内（prompt_howto_inbox）を返したらそれを優先する
//
// 作業場所は git のルートで見るので、CLAUDE_PROJECT_DIR はルートの下のディレクトリにする。
func TestDecisionAskPromptHookWiring(t *testing.T) {
	const serverHowto = "次に利用者へプロンプトで尋ねます。Claude Code では質問のツール AskUserQuestion を使います（サーバの手順）"
	howto := serverHowto
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		h, _ := json.Marshal(howto)
		io.WriteString(w, `{"decision":{"id":5,"issue":"DEMO-0001","kind":"decision","question":"q","options":["A","B"],"recommended":1,`+
			`"on_timeout":"wait","answerer":"alice","requester":"bob","created_at":"2026-12-02T01:00:00Z","state":"pending"},"prompt_howto":`+string(h)+`}`)
	}))
	t.Cleanup(srv.Close)
	newRepo := func(t *testing.T) (repo, sub string) {
		t.Helper()
		repo = t.TempDir()
		sub = filepath.Join(repo, "app", "src")
		for _, d := range []string{filepath.Join(repo, ".git"), filepath.Join(repo, ".claude"), sub} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		return repo, sub
	}
	run := func(t *testing.T, dir string) string {
		t.Helper()
		var out, errb bytes.Buffer
		home := t.TempDir()
		m := map[string]string{"LOOPTRACK_API_URL": srv.URL, "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "t", "LOOPTRACK_MACHINE_LABEL": "desk-a",
			"LOOPTRACK_LANG": "ja", "HOME": home, "USERPROFILE": home, "CLAUDE_PROJECT_DIR": dir}
		args := []string{"ask", "DEMO-0001", "q", "--option", "A", "--option", "B", "--recommended", "1", "--on-timeout", "wait"}
		if code := DecisionMain(args, IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, env.FromMap(m)); code != 0 {
			t.Fatalf("ask が失敗しました: %d %q", code, errb.String())
		}
		return out.String()
	}
	noHook := i18n.T(i18n.JA, "cli.decision.no_prompt_hook", "id", 5)
	if strings.Contains(noHook, "cli.decision.no_prompt_hook") || !strings.Contains(noHook, "受信箱") {
		t.Fatalf("配線が無いときの案内の文面がありません: %q", noHook)
	}

	t.Run("配線あり（settings.json の shell form）", func(t *testing.T) {
		repo, sub := newRepo(t)
		os.WriteFile(filepath.Join(repo, ".claude", "settings.json"), []byte(`{"hooks":{"PostToolUse":[{"matcher":"AskUserQuestion","hooks":[`+
			`{"type":"command","command":"looptrack hook post-ask-decision-answer --agent claude-code","timeout":5}]}]}}`), 0o644)
		out := run(t, sub)
		if !strings.Contains(out, serverHowto) || strings.Contains(out, noHook) {
			t.Errorf("配線があるのにサーバの手順が出ていません:\n%s", out)
		}
		// 手順は 1 行目（依頼を出した行）の直後に置く。出力を head -2 で絞っても書き出しが切れない
		if lines := strings.Split(out, "\n"); len(lines) < 2 || lines[1] != serverHowto {
			t.Errorf("サーバの手順が 2 行目にありません:\n%s", out)
		}
	})
	t.Run("配線あり（settings.local.json の exec form）", func(t *testing.T) {
		repo, sub := newRepo(t)
		os.WriteFile(filepath.Join(repo, ".claude", "settings.json"), []byte(`{"hooks":{}}`), 0o644)
		os.WriteFile(filepath.Join(repo, ".claude", "settings.local.json"), []byte(`{"hooks":{"PostToolUse":[{"matcher":"AskUserQuestion","hooks":[`+
			`{"type":"command","command":"/opt/lt/looptrack","args":["hook","post-ask-decision-answer","--agent","claude-code"],"timeout":5}]}]}}`), 0o644)
		out := run(t, sub)
		if !strings.Contains(out, serverHowto) || strings.Contains(out, noHook) {
			t.Errorf("手元の設定に配線があるのにサーバの手順が出ていません:\n%s", out)
		}
	})
	t.Run("配線なし", func(t *testing.T) {
		repo, sub := newRepo(t)
		// ほかの hook だけがある設定（core の配線）。答えを記録する hook は無い
		os.WriteFile(filepath.Join(repo, ".claude", "settings.json"), []byte(`{"hooks":{"SessionStart":[{"hooks":[`+
			`{"type":"command","command":"looptrack hook summary --agent claude-code","timeout":10}]}]}}`), 0o644)
		out := run(t, sub)
		if !strings.Contains(out, noHook) || strings.Contains(out, serverHowto) {
			t.Errorf("配線が無いのに質問のツールの手順を出しています:\n%s", out)
		}
	})
	t.Run("配線あり（git のルートの下のディレクトリに導入した）", func(t *testing.T) {
		repo, _ := newRepo(t)
		app := filepath.Join(repo, "app")
		os.MkdirAll(filepath.Join(app, ".claude"), 0o755)
		os.WriteFile(filepath.Join(app, ".claude", "settings.json"), []byte(`{"hooks":{"PostToolUse":[{"matcher":"AskUserQuestion","hooks":[`+
			`{"type":"command","command":"looptrack hook post-ask-decision-answer --agent claude-code","timeout":5}]}]}}`), 0o644)
		out := run(t, app)
		if !strings.Contains(out, serverHowto) || strings.Contains(out, noHook) {
			t.Errorf("導入したディレクトリに配線があるのにサーバの手順が出ていません:\n%s", out)
		}
	})
	// git worktree add で切った作業ツリーの中から尋ねる。設定を未コミットのまま本体に置くと、作業ツリーには配線が無い。
	// Claude Code は本体の設定を読んで hook を動かすので、本体の配線も数える。対照は本体にも配線が無い形で、受信箱の案内のまま。
	worktreeCase := func(t *testing.T, mainSettings string) string {
		t.Helper()
		if _, err := exec.LookPath("git"); err != nil {
			t.Skip("git が無い")
		}
		repo := t.TempDir()
		git := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir = repo
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_SYSTEM="+os.DevNull, "GIT_AUTHOR_NAME=t",
				"GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		git("init", "-q", "-b", "main")
		git("commit", "-q", "--allow-empty", "-m", "c1")
		os.MkdirAll(filepath.Join(repo, ".claude"), 0o755)
		os.WriteFile(filepath.Join(repo, ".claude", "settings.json"), []byte(mainSettings), 0o644)
		wt := filepath.Join(repo, ".claude", "worktrees", "w1")
		git("worktree", "add", "-q", "--detach", wt)
		if _, err := os.Stat(filepath.Join(wt, ".claude", "settings.json")); err == nil {
			t.Fatalf("前提が崩れています: 作業ツリーに設定があります")
		}
		return run(t, wt)
	}
	t.Run("配線あり（作業ツリーの中から尋ね、配線は本体の作業ツリーにだけある）", func(t *testing.T) {
		out := worktreeCase(t, `{"hooks":{"PostToolUse":[{"matcher":"AskUserQuestion","hooks":[`+
			`{"type":"command","command":"looptrack hook post-ask-decision-answer --agent claude-code","timeout":5}]}]}}`)
		if !strings.Contains(out, serverHowto) || strings.Contains(out, noHook) {
			t.Errorf("本体の作業ツリーに配線があるのにサーバの手順が出ていません:\n%s", out)
		}
	})
	t.Run("配線なし（作業ツリーの中から尋ね、本体の作業ツリーにも配線が無い）", func(t *testing.T) {
		out := worktreeCase(t, `{"hooks":{"SessionStart":[{"hooks":[`+
			`{"type":"command","command":"looptrack hook summary --agent claude-code","timeout":10}]}]}}`)
		if !strings.Contains(out, noHook) || strings.Contains(out, serverHowto) {
			t.Errorf("本体にも配線が無いのに質問のツールの手順を出しています:\n%s", out)
		}
	})
	// 対照: 配線に見えても答えを受け取らない置き方は配線なしとして扱う
	for name, settings := range map[string]string{
		"Stop に置いた配線": `{"hooks":{"Stop":[{"hooks":[` +
			`{"type":"command","command":"looptrack hook post-ask-decision-answer --agent claude-code","timeout":5}]}]}}`,
		"PostToolUse の echo": `{"hooks":{"PostToolUse":[{"matcher":"AskUserQuestion","hooks":[` +
			`{"type":"command","command":"echo hook post-ask-decision-answer","timeout":5}]}]}}`,
		"matcher が AskUserQuestion でない": `{"hooks":{"PostToolUse":[{"matcher":"Bash","hooks":[` +
			`{"type":"command","command":"looptrack hook post-ask-decision-answer --agent claude-code","timeout":5}]}]}}`,
	} {
		t.Run("配線なし（"+name+"）", func(t *testing.T) {
			repo, sub := newRepo(t)
			os.WriteFile(filepath.Join(repo, ".claude", "settings.json"), []byte(settings), 0o644)
			out := run(t, sub)
			if !strings.Contains(out, noHook) || strings.Contains(out, serverHowto) {
				t.Errorf("%s を配線ありとみなしています:\n%s", name, out)
			}
		})
	}
	t.Run("配線なしでもサーバの受信箱の案内を優先する", func(t *testing.T) {
		howto = i18n.T(i18n.JA, "server.decision.prompt_howto_inbox", "id", 5)
		t.Cleanup(func() { howto = serverHowto })
		_, sub := newRepo(t)
		out := run(t, sub)
		if !strings.Contains(out, howto) || strings.Contains(out, noHook) {
			t.Errorf("サーバの受信箱の案内がそのまま出ていません:\n%s", out)
		}
	})
}
