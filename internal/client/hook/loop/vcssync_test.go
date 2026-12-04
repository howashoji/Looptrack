package loop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
	"github.com/howashoji/looptrack/internal/hookio"
)

// vcsBox は取り込みの契機の試験の環境。git・子の起動・gh の有無を差し替える（実物の gh も GitHub も呼ばない）。
type vcsBox struct {
	t       *testing.T
	dir     string // 作業ツリー（コマンドを打った場所）
	vars    map[string]string
	gitOut  map[string]string // git の引数（-C <dir> の後ろ）→ 標準出力。無ければ終了コード 1
	spawned [][]string        // 起こした子の引数（先頭に dir と足した環境を付ける）
	hasGH   bool
	now     time.Time
	// lastSpawned は直前の sessionStart で起こした子の数
	lastSpawned int
}

func newVCSBox(t *testing.T, lang string) *vcsBox {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	b := &vcsBox{t: t, dir: filepath.Join(root, "wt"), now: time.Unix(2_000_000_000, 0), hasGH: true}
	if err := os.MkdirAll(b.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b.vars = map[string]string{"LOOPTRACK_LANG": lang, "HOME": home, "USERPROFILE": home,
		"APPDATA": filepath.Join(home, "AppData", "Roaming"), "LOCALAPPDATA": filepath.Join(home, "AppData", "Local"),
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"), "LOOPTRACK_API_URL": "http://127.0.0.1:1/im", "LOOPTRACK_PROJECT": "demo",
		"LOOPTRACK_LOOP_STATE_DIR": filepath.Join(root, "state"), "LOOPTRACK_LOOP_REMOTE_SYNC_INTERVAL": "1ns"}
	b.gitOut = map[string]string{
		"rev-parse --show-toplevel":       b.dir + "\n",
		"rev-parse --abbrev-ref HEAD":     "feat\n",
		"config --get branch.feat.remote": "origin\n",
		"remote get-url origin":           "git@github.com:o/r.git\n",
	}
	b.setRule(true)
	return b
}

// setRule は summary の応答から vcs.facts の写しを置く（CLI の summary と同じ共有部品を通す）。on が false なら欄の無い応答。
func (b *vcsBox) setRule(on bool) {
	b.t.Helper()
	body := `{"in_progress":[]}`
	if on {
		body = `{"in_progress":[],"vcs_facts":true}`
	}
	doc, err := jsonorder.DecodeObject([]byte(body))
	if err != nil {
		b.t.Fatal(err)
	}
	e := clientenv.FromMap(b.vars)
	hookstate.SaveFromSummary(e, "S1", doc)
	if hookstate.VCSFacts(e) != on {
		b.t.Fatal("前提が崩れています: vcs.facts の写しを置けていない")
	}
	if dir := usagesnap.StateDir(e); !strings.HasPrefix(dir, filepath.Dir(b.dir)) {
		b.t.Fatalf("前提が崩れています: 写しの置き場 %s が試験の外", dir)
	}
}

func (b *vcsBox) env() *Env {
	return &Env{
		Getenv:  func(k string) string { return b.vars[k] },
		Environ: func() []string { return nil },
		Getwd:   func() string { return b.dir },
		Now:     func() time.Time { return b.now },
		Run: func(_ context.Context, c Command) ([]byte, int, error) {
			if c.Name != "git" {
				return nil, 1, errors.New("git のほかは起動しない")
			}
			args := c.Args
			if len(args) >= 2 && args[0] == "-C" {
				if filepath.Clean(args[1]) != filepath.Clean(b.dir) { // Windows ではコマンドの文字列の / 区切りと比べる
					return nil, 1, nil
				}
				args = args[2:]
			}
			if v, ok := b.gitOut[strings.Join(args, " ")]; ok {
				return []byte(v), 0, nil
			}
			return nil, 1, nil
		},
		Spawn: func(args []string, dir string, extra []string) error {
			b.spawned = append(b.spawned, append(append([]string{dir}, extra...), args...))
			return nil
		},
		LookPath: func(name string) (string, error) {
			if name == "gh" && b.hasGH {
				return "/usr/bin/gh", nil
			}
			return "", errors.New("not found")
		},
	}
}

// post は Bash の PostToolUse を 1 回流し、結果と、その回に起こした子の数を返す。
func (b *vcsBox) post(cmd, out string) (hookio.Result, int) {
	b.t.Helper()
	before := len(b.spawned)
	ev := hookio.Event{
		Name: hookio.PostToolUse, ProjectDir: b.dir, CWD: b.dir, Raw: map[string]any{"session_id": "S1"},
		Tool: &hookio.Tool{Kind: hookio.KindBash, RawName: "Bash", Name: "Bash",
			Input: map[string]any{"command": cmd}, Response: &hookio.Response{Raw: out, Text: out}},
	}
	res, err := PostWorkCompleteHandoffMark(WithEnv(context.Background(), b.env()), ev)
	if err != nil {
		b.t.Fatal(err)
	}
	if res.Block != "" || res.Deny != "" || res.Ask != "" {
		b.t.Fatalf("作業を止める判定を返した: %+v", res)
	}
	return res, len(b.spawned) - before
}

const (
	vcsPROut      = "https://github.com/o/r/pull/12\n"
	vcsPushOut    = "To github.com:o/r.git\n   1234567..89abcde  feat -> feat\n"
	vcsPushReject = "To github.com:o/r.git\n ! [rejected]        feat -> feat (fetch first)\nerror: failed to push some refs to 'github.com:o/r.git'\n"
)

// TestVCSKickOnGHPRCreate は gh pr create の成功で子が 1 本だけ起こされ、失敗では起こされないこと（同じテストの中の対照）。
// 子の引数・動かす場所・足す環境も確かめる。
func TestVCSKickOnGHPRCreate(t *testing.T) {
	b := newVCSBox(t, "ja")
	if _, n := b.post("gh pr create --fill", vcsPROut); n != 1 {
		t.Fatalf("成功の出力で子が 1 本にならない: %d", n)
	}
	got := strings.Join(b.spawned[0], " ")
	want := b.dir + " CLAUDE_PROJECT_DIR=" + b.dir + " LOOPTRACK_SESSION_ID=S1 vcs sync"
	if got != want {
		t.Fatalf("子の起こし方が違う:\n got %q\nwant %q", got, want)
	}
	for _, tc := range []struct{ name, out string }{
		{"既にある PR", "a pull request for branch \"feat\" into branch \"main\" already exists:\nhttps://github.com/o/r/pull/12\n"},
		{"非 0 の終了", "Exit code 1\nGraphQL: Head sha can't be blank (createPullRequest)\n"},
		{"gh の誤り", "could not compute title or body defaults: failed to run git\n"},
		{"URL の無い出力", "Opening github.com/o/r/compare/main...feat in your browser.\n"},
	} {
		if _, n := b.post("gh pr create --fill", tc.out); n != 0 {
			t.Errorf("%s: 失敗の出力で子が起こされた（%d 本）", tc.name, n)
		}
	}
	// 構造で失敗を示す結果（Codex・Copilot の isError・result_type）
	ev := hookio.Event{Name: hookio.PostToolUse, ProjectDir: b.dir, CWD: b.dir, Raw: map[string]any{"session_id": "S1"},
		Tool: &hookio.Tool{Kind: hookio.KindBash, RawName: "Bash", Name: "Bash", Input: map[string]any{"command": "gh pr create --fill"},
			Response: &hookio.Response{Raw: vcsPROut, Text: vcsPROut, Failed: true}}}
	before := len(b.spawned)
	if _, err := PostWorkCompleteHandoffMark(WithEnv(context.Background(), b.env()), ev); err != nil {
		t.Fatal(err)
	}
	if len(b.spawned) != before {
		t.Error("構造で失敗を示す結果で子が起こされた")
	}
}

// TestVCSKickForms は起こす形と起こさない形の一覧（包み方・前置の語・引用・dry-run・使い方の表示・ほかの gh のコマンド）。
// 起こさない形の行は、同じ一覧の起こす形の行が対照になる（どちらも同じ出力・同じ環境で流す）。
func TestVCSKickForms(t *testing.T) {
	for _, tc := range []struct {
		cmd, out string
		want     int
	}{
		// 起こす形
		{"git push", vcsPushOut, 1},
		{"git push -u origin feat", vcsPushOut, 1},
		{"git push -q", "", 1}, // 出力が無ければ成功に倒す（git commit と同じ）
		{"git push -fu origin feat", vcsPushOut, 1},
		{"git push 2>&1 | tail -1", "   1234567..89abcde  feat -> feat\n", 1},
		{"git push -u origin feat 2>&1 | tail -1", " * [new branch]      feat -> feat\n", 1},
		{"git push origin feat", "Everything up-to-date\n", 1},
		{"sudo git push", vcsPushOut, 1},
		{"env GIT_TRACE=0 git push", vcsPushOut, 1},
		{"nohup git push", vcsPushOut, 1},
		{`eval "git push"`, vcsPushOut, 1},
		{`bash -c 'git push origin feat'`, vcsPushOut, 1},
		{`sh -c "git push"`, vcsPushOut, 1},
		{"FOO=1 git push", vcsPushOut, 1},
		{"cd . && git push", vcsPushOut, 1},
		{"git add a && git commit -m x && git push", vcsPushOut, 1},
		{"gh pr create --fill && git push", vcsPROut + vcsPushOut, 1}, // 1 回の呼び出しで子は 1 本まで
		{"gh pr merge 12 --squash", "✓ Squashed and merged pull request #12 (x)\n", 1},
		{"gh pr merge --auto --merge", "! Pull request #12 will be automatically merged when all requirements are met\n", 1},
		{"gh pr checks", "build\tpass\t1m\thttps://github.com/o/r/actions/runs/1\n", 1},
		{"sudo gh pr create --fill", vcsPROut, 1},
		{`bash -c 'gh pr create --fill'`, vcsPROut, 1},
		{"if true; then git push; fi", vcsPushOut, 1},
		// 起こさない形
		{"git push --dry-run", vcsPushOut, 0},
		{"git push -n", vcsPushOut, 0},
		{"git push -fn", vcsPushOut, 0},
		{"git push -nu origin feat", vcsPushOut, 0},
		{"git push --help", vcsPushOut, 0},
		{"gh pr create --dry-run --fill", vcsPROut, 0},
		{"gh pr create --help", vcsPROut, 0},
		{"git push", vcsPushReject, 0},
		{"git push", "fatal: 'origin' does not appear to be a git repository\n", 0},
		{"git push", "Exit code 128\nfatal: unable to access\n", 0},
		{"git push", "Exit code 1\n" + vcsPushOut, 0}, // 出力の形は成功でも、非 0 の終了は失敗
		{"gh pr checks", "Exit code 8\nbuild\tpending\t0\thttps://github.com/o/r/actions/runs/1\n", 0},
		{"gh pr checks", "Exit code 1\nbuild\tfail\t1m\thttps://github.com/o/r/actions/runs/1\n", 0},
		{"gh pr merge 12", "X Pull request #12 is not mergeable: the merge commit cannot be cleanly created.\n", 0},
		{"gh pr view 12", vcsPROut, 0},
		{"gh pr list", vcsPROut, 0},
		{"gh issue create", vcsPROut, 0},
		{"git commit -m push", "[feat 89abcde] push\n 1 file changed\n", 0},
		{"git fetch", vcsPushOut, 0},
		{"echo git push", vcsPushOut, 0},
		{`echo "gh pr create"`, vcsPROut, 0},
		{`echo bash -c 'git push'`, vcsPushOut, 0},
		{"cat <<'EOF'\ngit push\nEOF", vcsPushOut, 0},
		{"# git push", vcsPushOut, 0},
	} {
		b := newVCSBox(t, "ja")
		if _, n := b.post(tc.cmd, tc.out); n != tc.want {
			t.Errorf("%q（出力 %q）: 子が %d 本（期待 %d）", tc.cmd, tc.out, n, tc.want)
		}
	}
}

// TestVCSKickGitCDir は git -C の先と cd の先の作業ツリーで子を起こすこと（打った場所の作業ツリーを読む）。
func TestVCSKickGitCDir(t *testing.T) {
	b := newVCSBox(t, "ja")
	other := filepath.Join(filepath.Dir(b.dir), "other")
	cmd := "git -C " + filepath.ToSlash(other) + " push"
	// 前提: 別の場所の git は表に無い（-C を追わずに b.dir を問うと、ここで 1 本起きてしまう）
	if _, n := b.post(cmd, vcsPushOut); n != 0 {
		t.Fatalf("-C の先が git の表に無いのに子が起こされた（-C を追っていない）: %d", n)
	}
	// 対照: -C の先が b.dir なら起こす
	if _, n := b.post("git -C "+filepath.ToSlash(b.dir)+" push", vcsPushOut); n != 1 {
		t.Fatalf("-C の先が作業ツリーなのに子が起こされない: %d", n)
	}
}

// TestVCSKickPushAndCommitOutput は、コミットの完了の出力（handoff: detected）に知らせの 1 行が足されるだけで、
// 既存の出力が変わらないこと（gh があれば足さない対照つき）。
func TestVCSKickPushAndCommitOutput(t *testing.T) {
	cmd := "git commit -m x && git push"
	out := "[feat 89abcde] x\n 1 file changed\n" + vcsPushOut
	with := newVCSBox(t, "ja")
	resWith, n := with.post(cmd, out)
	if n != 1 || resWith.Kind != "handoff: detected" || strings.Contains(resWith.Context, "gh が見つからない") {
		t.Fatalf("gh があるとき: 子 %d 本・%s・%q", n, resWith.Kind, resWith.Context)
	}
	with.hasGH = false // 同じ箱（同じ作業ツリーのパス）で gh だけを外す
	resWithout, n := with.post(cmd, out)
	if n != 1 || resWithout.Kind != "handoff: detected" {
		t.Fatalf("gh が無いとき: 子 %d 本・%s", n, resWithout.Kind)
	}
	if !strings.HasPrefix(resWithout.Context, resWith.Context+"\n\n") || !strings.Contains(resWithout.Context, "gh が見つからない") {
		t.Fatalf("既存の出力の後ろに 1 行を足す形になっていない:\n%q\n%q", resWith.Context, resWithout.Context)
	}
}

// TestVCSGHMissingNoticeThrottle は PATH に gh が無いとき 1 行が出て、10 分以内の 2 回目は出ず、10 分たてば出ること。
// 子は gh が無くても起こす（git で分かるマージの SHA は送れる）。作業は止めない（post が止める判定を拒む）。
func TestVCSGHMissingNoticeThrottle(t *testing.T) {
	for _, tc := range []struct{ lang, want string }{{"ja", "gh が見つからない"}, {"en", "gh was not found"}} {
		b := newVCSBox(t, tc.lang)
		b.hasGH = false
		res, n := b.post("git push", vcsPushOut)
		if n != 1 || !strings.Contains(res.Context, tc.want) || strings.Count(res.Context, "\n") != 0 {
			t.Fatalf("%s: 1 回目: 子 %d 本・%q", tc.lang, n, res.Context)
		}
		b.now = b.now.Add(9 * time.Minute)
		if res, n := b.post("gh pr create --fill", vcsPROut); n != 1 || res.Context != "" {
			t.Fatalf("%s: 10 分以内の 2 回目: 子 %d 本・%q", tc.lang, n, res.Context)
		}
		b.now = b.now.Add(2 * time.Minute)
		if res, n := b.post("git push", vcsPushOut); n != 1 || !strings.Contains(res.Context, tc.want) {
			t.Fatalf("%s: 10 分を過ぎた 3 回目: 子 %d 本・%q", tc.lang, n, res.Context)
		}
		// 対照: gh があれば出さない
		b.hasGH = true
		b.now = b.now.Add(time.Hour)
		if res, n := b.post("git push", vcsPushOut); n != 1 || res.Context != "" {
			t.Fatalf("%s: gh があるのに出た: 子 %d 本・%q", tc.lang, n, res.Context)
		}
	}
}

// TestVCSKickSilentWhenOffOrNotGitHub は vcs.facts が切のプロジェクト・GitHub 以外の remote・読めない remote・
// detached HEAD で、子も 1 行も出ないこと。同じ箱で条件を戻すと子と 1 行が出る（対照）。
func TestVCSKickSilentWhenOffOrNotGitHub(t *testing.T) {
	for _, tc := range []struct {
		name   string
		break_ func(b *vcsBox)
	}{
		{"vcs.facts が切", func(b *vcsBox) { b.setRule(false) }},
		{"写しが無い", func(b *vcsBox) { os.RemoveAll(filepath.Join(b.vars["HOME"])) }},
		{"GitLab の remote", func(b *vcsBox) { b.gitOut["remote get-url origin"] = "https://gitlab.com/o/r.git\n" }},
		{"GH_HOST と違うホスト", func(b *vcsBox) {
			b.gitOut["remote get-url origin"] = "https://ghe.example.com/o/r.git\n"
			b.vars["GH_HOST"] = "other.example.com"
		}},
		{"ssh の別名", func(b *vcsBox) { b.gitOut["remote get-url origin"] = "github_work:o/r.git\n" }},
		{"remote が無い", func(b *vcsBox) { delete(b.gitOut, "remote get-url origin") }},
		{"detached HEAD", func(b *vcsBox) { b.gitOut["rev-parse --abbrev-ref HEAD"] = "HEAD\n" }},
		{"git のリポジトリでない", func(b *vcsBox) { delete(b.gitOut, "rev-parse --show-toplevel") }},
	} {
		b := newVCSBox(t, "ja")
		b.hasGH = false
		// 対照: 壊す前は子と 1 行が出る
		if res, n := b.post("git push", vcsPushOut); n != 1 || res.Context == "" {
			t.Fatalf("%s: 前提が崩れています: 対照で子 %d 本・%q", tc.name, n, res.Context)
		}
		b.now = b.now.Add(time.Hour)
		tc.break_(b)
		if res, n := b.post("git push", vcsPushOut); n != 0 || res.Context != "" {
			t.Errorf("%s: 子 %d 本・%q", tc.name, n, res.Context)
		}
	}
	// GH_HOST と一致するホストは起こす（GitHub Enterprise）
	b := newVCSBox(t, "ja")
	b.gitOut["remote get-url origin"] = "https://ghe.example.com/o/r.git\n"
	b.vars["GH_HOST"] = "ghe.example.com"
	if _, n := b.post("git push", vcsPushOut); n != 1 {
		t.Errorf("GH_HOST と一致するホストで子が起こされない: %d", n)
	}
	// 上流の remote が origin でなければその remote を読む
	b = newVCSBox(t, "ja")
	b.gitOut["config --get branch.feat.remote"] = "up\n"
	b.gitOut["remote get-url origin"] = "https://gitlab.com/o/r.git\n"
	b.gitOut["remote get-url up"] = "https://github.com/o/r.git\n"
	if _, n := b.post("git push", vcsPushOut); n != 1 {
		t.Errorf("上流の remote（up）を読んでいない: %d", n)
	}
}

// remoteSyncOut は SessionStart の試験の git の答え（同期している上流と、取り込みの判定に使う問い合わせ）。
func (b *vcsBox) remoteSyncOut() {
	for k, v := range remoteSyncGitOut("0\t0") {
		b.gitOut[k] = v
	}
	if err := os.MkdirAll(filepath.Join(b.dir, ".git"), 0o755); err != nil {
		b.t.Fatal(err)
	}
}

func (b *vcsBox) sessionStart() hookio.Result {
	b.t.Helper()
	before := len(b.spawned)
	res, err := SessionStartRemoteSync(WithEnv(context.Background(), b.env()),
		hookio.Event{Name: hookio.SessionStart, CWD: b.dir, Raw: map[string]any{"session_id": "S1"}})
	if err != nil {
		b.t.Fatal(err)
	}
	if res.Block != "" || res.Deny != "" || res.Ask != "" {
		b.t.Fatalf("作業を止める判定を返した: %+v", res)
	}
	b.lastSpawned = len(b.spawned) - before
	return res
}

// TestVCSKickOnSessionStartFetch は SessionStart で fetch が成功したときだけ子が起こされること
// （失敗・時間切れ・間隔の内側で fetch しなかったときは起こさない。成功の段が対照）。
func TestVCSKickOnSessionStartFetch(t *testing.T) {
	// 成功
	b := newVCSBox(t, "ja")
	b.remoteSyncOut()
	if res := b.sessionStart(); b.lastSpawned != 1 || res.Context != "" {
		t.Fatalf("fetch の成功で子が 1 本にならない: %d・%q", b.lastSpawned, res.Context)
	}
	if got := strings.Join(b.spawned[0], " "); !strings.HasSuffix(got, " vcs sync") || !strings.HasPrefix(got, b.dir+" ") {
		t.Fatalf("子の起こし方が違う: %q", got)
	}
	// 失敗
	b = newVCSBox(t, "ja")
	b.remoteSyncOut()
	delete(b.gitOut, remoteSyncFetchCall)
	if b.sessionStart(); b.lastSpawned != 0 {
		t.Fatalf("fetch の失敗で子が起こされた: %d", b.lastSpawned)
	}
	// 時間切れ（fetch の待ちの上限を越える）
	b = newVCSBox(t, "ja")
	b.remoteSyncOut()
	b.vars["LOOPTRACK_LOOP_REMOTE_SYNC_FETCH_TIMEOUT"] = "50ms"
	e := b.env()
	run := e.Run
	e.Run = func(ctx context.Context, c Command) ([]byte, int, error) {
		if strings.Join(c.Args, " ") == remoteSyncFetchCall {
			<-ctx.Done()
			return nil, -1, ctx.Err()
		}
		return run(ctx, c)
	}
	before := len(b.spawned)
	if _, err := SessionStartRemoteSync(WithEnv(context.Background(), e), hookio.Event{Name: hookio.SessionStart, CWD: b.dir}); err != nil {
		t.Fatal(err)
	}
	if n := len(b.spawned) - before; n != 0 {
		t.Fatalf("fetch の時間切れで子が起こされた: %d", n)
	}
	// 間隔の内側（前回の成功の印だけで比べ、fetch しない）
	b = newVCSBox(t, "ja")
	b.remoteSyncOut()
	b.vars["LOOPTRACK_LOOP_REMOTE_SYNC_INTERVAL"] = "1h"
	if b.sessionStart(); b.lastSpawned != 1 {
		t.Fatalf("前提が崩れています: 1 回目の fetch で子が起こされない: %d", b.lastSpawned)
	}
	if b.sessionStart(); b.lastSpawned != 0 {
		t.Fatalf("間隔の内側（fetch していない）で子が起こされた: %d", b.lastSpawned)
	}
}

// TestVCSKickSessionStartNote は SessionStart の知らせの組み立て: 差の 1 行の後ろに gh が無い 1 行を足す。
// vcs.facts が切なら fetch が成功しても子も 1 行も出さない（入の段が対照）。
func TestVCSKickSessionStartNote(t *testing.T) {
	b := newVCSBox(t, "ja")
	b.remoteSyncOut()
	b.gitOut["rev-list --left-right --count HEAD...origin/main"] = "0\t2\n"
	b.hasGH = false
	res := b.sessionStart()
	lines := strings.Split(res.Context, "\n")
	if b.lastSpawned != 1 || len(lines) != 2 || !strings.Contains(lines[0], "2 コミット遅れて") || !strings.Contains(lines[1], "gh が見つからない") {
		t.Fatalf("差と gh の 2 行にならない: 子 %d 本・%q", b.lastSpawned, res.Context)
	}
	b = newVCSBox(t, "ja")
	b.remoteSyncOut()
	b.hasGH = false
	b.setRule(false)
	if res := b.sessionStart(); b.lastSpawned != 0 || res.Context != "" {
		t.Fatalf("vcs.facts が切なのに出た: 子 %d 本・%q", b.lastSpawned, res.Context)
	}
}

// TestVCSKickWithoutSessionID は、入力にセッション ID が無いとき子の環境に LOOPTRACK_SESSION_ID を足さないこと
// （親の環境の値を空で上書きしない）。ID があれば足す（対照）。
func TestVCSKickWithoutSessionID(t *testing.T) {
	b := newVCSBox(t, "ja")
	for _, tc := range []struct {
		raw  map[string]any
		want string
	}{
		{map[string]any{"session_id": "S1"}, b.dir + " CLAUDE_PROJECT_DIR=" + b.dir + " LOOPTRACK_SESSION_ID=S1 vcs sync"},
		{map[string]any{}, b.dir + " CLAUDE_PROJECT_DIR=" + b.dir + " vcs sync"},
	} {
		before := len(b.spawned)
		ev := hookio.Event{Name: hookio.PostToolUse, ProjectDir: b.dir, CWD: b.dir, Raw: tc.raw,
			Tool: &hookio.Tool{Kind: hookio.KindBash, RawName: "Bash", Name: "Bash", Input: map[string]any{"command": "git push"},
				Response: &hookio.Response{Raw: vcsPushOut, Text: vcsPushOut}}}
		if _, err := PostWorkCompleteHandoffMark(WithEnv(context.Background(), b.env()), ev); err != nil {
			t.Fatal(err)
		}
		if len(b.spawned) != before+1 {
			t.Fatalf("%v: 子が 1 本にならない: %d", tc.raw, len(b.spawned)-before)
		}
		if got := strings.Join(b.spawned[before], " "); got != tc.want {
			t.Errorf("%v: 子の起こし方が違う:\n got %q\nwant %q", tc.raw, got, tc.want)
		}
	}
}
