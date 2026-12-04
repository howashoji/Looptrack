package loop

// PR・CI・マージの事実の取り込みの契機。既にある 2 つの hook から、切り離した子プロセスで `looptrack vcs sync` を起こす
// （hook の名前・本数・配線は増やさない）。
//
//   - post-work-complete-handoff-mark: `gh pr create`・`gh pr merge`・`gh pr checks`・`git push` の成功を見たとき
//     （コマンドの読み方は `git commit` と同じ commandSegments・normalizeHandoffCmd。成否の読み方は vcsTriggerSucceeded）
//   - session-start-remote-sync: 今回の fetch が成功したとき（間隔の内側で fetch しなかったときと、失敗・時間切れでは起こさない）
//
// 起こすのは次の 3 つがそろうときだけ。どれかが欠ければ子も知らせも出さない。
//   - プロジェクト別ルール vcs.facts が入（summary の応答の vcs_facts の写し。hookstate.VCSFacts。サーバに問い合わせない）
//   - ブランチの上にいる（detached HEAD では sync が何も読めない）
//   - remote が gh で読むホスト（github.com か GH_HOST）を指す（cli.VCSRemoteIsGitHub。sync と同じ読み方）。ssh の別名のような
//     サーバの書式に合わない remote もここで外れる。切り離した子の誤りの文面は誰にも届かないので、送っても拒まれる形は起こさない
//
// 子の出力は捨てる（detach.Start）。上限は子の中の待ちが持つ（gh は 30 秒、API は LOOPTRACK_TIMEOUT・既定 30 秒）。子は繰り返しを持たない。
// hook は子の終わりを待たず、起こせなくても何も変えない（looptrack でない実行ファイルからは起こさない。spawnSelf）。
//
// 子の出力は AI に届かないので、gh が無いことだけは hook の側で 1 行知らせる（exec.LookPath で有無だけを見る。gh は起動しない）。
// 同じ知らせは 1 セッションに 10 分に 1 回まで（タイムラインの「届かない」の知らせと同じ間隔）。子は gh が無くても起こす
// （git で分かるマージの SHA は送れる）。

import (
	"context"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/cli"
	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

const (
	// vcsNoticeEvery は gh が無い知らせの間隔（1 セッションあたり）。
	vcsNoticeEvery = 10 * time.Minute
	// vcsKickTimeout は子を起こす前の git の問い合わせ（ブランチ・remote）の待ちの上限。
	vcsKickTimeout = 2 * time.Second
)

// vcsSyncArgs は切り離した子プロセスの引数（実行ファイルの後ろ）。
var vcsSyncArgs = []string{"vcs", "sync"}

// lookPath は Env.LookPath を呼ぶ（nil なら exec.LookPath）。
func (e *Env) lookPath(name string) (string, error) {
	if e.LookPath == nil {
		return exec.LookPath(name)
	}
	return e.LookPath(name)
}

// vcsTrigger は PostToolUse のコマンドの区間が取り込みの契機か（`gh pr create|merge|checks`・`git push`）と、その成否の読み方。
// dry-run（`git push --dry-run` / `-n`・`gh pr create --dry-run`）と使い方の表示（--help / -h）は契機にしない。
// 返す ok・fail は成否の正規表現（outputSucceeded に渡す）。契機でなければ ok が nil。
func vcsTrigger(seg []string) (ok, fail *regexp.Regexp) {
	if len(seg) == 0 {
		return nil, nil
	}
	switch baseName(seg[0]) {
	case "git", "git.exe":
		sub, rest := gitSub(seg)
		if sub != "push" || contains(rest, "--dry-run") || hasShortFlag(rest, 'n') || contains(rest, "--help") || contains(rest, "-h") {
			return nil, nil
		}
		return vcsPushOK, vcsPushFail
	case "gh", "gh.exe":
		args := seg[1:]
		if len(args) < 2 || args[0] != "pr" || contains(args, "--help") || contains(args, "-h") {
			return nil, nil
		}
		switch args[1] {
		case "create":
			if contains(args, "--dry-run") {
				return nil, nil
			}
			return vcsPRCreateOK, vcsPRCreateFail
		case "merge":
			return vcsPRMergeOK, vcsGHFail
		case "checks":
			return vcsPRChecksOK, vcsGHFail
		}
	}
	return nil, nil
}

var (
	// git push の成功は送り先の行（To <URL>）か「Everything up-to-date」。拒否も To の行を出すので、拒否の行を失敗に数える
	// 更新の行（`   1234567..89abcde  feat -> feat`・`[new branch]`）も成功に数える（`git push 2>&1 | tail -1` は To の行を落とす）
	vcsPushOK   = regexp.MustCompile(`(?m)^To \S|Everything up-to-date|[0-9a-f]{7,}\.\.\.?[0-9a-f]{7,}\s+\S+ -> \S|\[new (?:branch|tag)\]`)
	vcsPushFail = regexp.MustCompile(`(?m)^\s*! \[(?:rejected|remote rejected)\]|^error: |^fatal: `)
	// gh pr create の成功は PR の URL。既にある PR の URL を添えた失敗（already exists）は失敗に数える
	vcsPRCreateOK   = regexp.MustCompile(`https?://\S+/pull/[0-9]+`)
	vcsPRCreateFail = regexp.MustCompile(`(?im)already exists|^GraphQL: |^(?:failed|could not|error)\b`)
	vcsPRMergeOK    = regexp.MustCompile(`(?i)merged pull request|squashed and merged|rebased and merged|automatically merged|merge queue`)
	// gh pr checks は全部が通ったときだけ 0 で終わる（落ちた・待ちのチェックは終了コード 1・8 で、ここでは成功に数えない）
	vcsPRChecksOK = regexp.MustCompile(`(?i)\bpass\b|successful|✓`)
	vcsGHFail     = regexp.MustCompile(`(?im)^GraphQL: |^(?:failed|could not|error|no pull requests found|no checks reported)\b|not mergeable`)
)

// vcsTriggerSucceeded は、契機のコマンドの出力を成功と読むか。出力の読み方（本文の取り出しと、出力が無ければ成功に倒すこと）は
// git commit と同じ outputSucceeded を通す。そのうえで、ツールの結果が構造で失敗を示すとき（isError・result_type）と、
// シェルの非 0 の終了（Claude Code の「Exit code N」）を失敗に数える（statusApplied と同じ見方）。
func vcsTriggerSucceeded(ev hookio.Event, resp string, ok, fail *regexp.Regexp) bool {
	if ev.Tool != nil && ev.Tool.Response != nil && ev.Tool.Response.Failed {
		return false
	}
	text := resp
	if ev.Tool != nil && ev.Tool.Response != nil && ev.Tool.Response.Text != "" {
		text = ev.Tool.Response.Text
	}
	if exitCodeFailure.MatchString(text) {
		return false
	}
	return outputSucceeded(ev, resp, ok, fail)
}

// exitCodeFailure はシェルの非 0 の終了（cliFailure のうち、言語に依らない側）。
var exitCodeFailure = regexp.MustCompile(`(?m)^Exit code [1-9]`)

// vcsKick は dir（コマンドを打った場所）の作業ツリーで `looptrack vcs sync` の子を起こし、gh が無ければ知らせの 1 行を返す
// （出さないときは ""）。起こさない条件はファイルの冒頭の 3 つ。
func vcsKick(ctx context.Context, ev hookio.Event, e *Env, dir string) string {
	if dir == "" {
		return ""
	}
	vars := clientenv.FromFunc(func(k string) string { return e.env(k) })
	if !hookstate.VCSFacts(vars) {
		return ""
	}
	c, cancel := context.WithTimeout(ctx, vcsKickTimeout)
	defer cancel()
	git := func(args ...string) (string, bool) {
		out, code, err := e.run(c, e.Getwd(), nil, "git", append([]string{"-C", dir}, args...)...)
		return trimSpace(string(out)), err == nil && code == 0
	}
	top, ok := git("rev-parse", "--show-toplevel")
	if !ok || top == "" {
		return ""
	}
	branch, ok := git("rev-parse", "--abbrev-ref", "HEAD")
	if !ok || branch == "" || branch == "HEAD" {
		return ""
	}
	// remote の選び方は sync と同じ（ブランチの上流の remote。無いか手元（.）なら origin）
	remote, ok := git("config", "--get", "branch."+branch+".remote")
	if !ok || remote == "" || remote == "." {
		remote = "origin"
	}
	url, ok := git("remote", "get-url", remote)
	if !ok || !cli.VCSRemoteIsGitHub(url, vars) {
		return ""
	}
	// 子は作業ツリーのルートで動かす（sync は CLAUDE_PROJECT_DIR を先に読むので、本体を指したままだと別の作業ツリーを読む）
	extra := []string{"CLAUDE_PROJECT_DIR=" + top}
	if sid := rawSessionID(ev); sid != "" { // 分からないときは親の環境の値を空で上書きしない
		extra = append(extra, "LOOPTRACK_SESSION_ID="+sid)
	}
	_ = e.spawn(vcsSyncArgs, top, extra)
	if _, err := e.lookPath("gh"); err == nil {
		return ""
	}
	return vcsGHNotice(ev, e)
}

// vcsGHNotice は gh が無い知らせ。同じセッションで前の知らせから 10 分たっていなければ "" を返す。
// 時刻を書けないときも知らせは出す（黙って消える側に倒さない）。
func vcsGHNotice(ev hookio.Event, e *Env) string {
	sid := sessionFile(ev)
	if sid == "" {
		sid = "_nosession"
	}
	p := filepath.Join(stateDir(ev, e), ".looptrack-freshness", "vcs-gh-notice", sid)
	now := e.Now()
	if v := readLine(p); v != "" {
		if sec, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			if age := now.Sub(time.Unix(sec, 0)); age >= 0 && age < vcsNoticeEvery {
				return ""
			}
		}
	}
	writeAtomic(p, []byte(strconv.FormatInt(now.Unix(), 10)+"\n"))
	return i18n.T(e.lang(), "loop.vcs.gh_missing")
}
