package kitinit

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/cli"
	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hook/core"
	"github.com/howashoji/looptrack/internal/client/hook/loop"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/selfupdate"
	"github.com/howashoji/looptrack/internal/client/verify"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/relver"
	"github.com/howashoji/looptrack/internal/setuppath"
)

// looptrack doctor（DESIGN.md §5-1 の Q2「解決できなければ手元専用の設定に絶対パス（looptrack doctor で確かめる）」）。
//
//	looptrack doctor [--dir <プロジェクト>] [--offline]
//
// 確かめること（読むだけ。何も書かない・サーバに何も送らない。版の確認だけ GET /api/v1/dist を読む）:
//  1. 実行中の looptrack の版・場所
//  2. PATH で looptrack が解決できるか・解決したものが実行中のものと同じか・その版（looptrack version）
//  3. プロジェクトの配線（.claude/settings.json・settings.local.json・.codex/hooks.json・.github/hooks/looptrack.json（旧名 im.json も））:
//     looptrack hook の実行ファイル（PATH の名前なら PATH に・絶対パスならそのファイルがあるか）・hook の名前・--agent
//  4. .claude/.looptrack-kit.json（置き方・loop）と API の設定（URL・トークンの有無）
//  5. 配布の最新の版（--offline でなく、URL とトークンがあるとき）と、サーバ自身の新しい版（admin のトークンのときだけサーバが返す server_update）
//
// 問題（NG）が 1 つでもあれば終了コード 1。注意だけなら 0。

// DoctorOptions は doctor の実行の設定。
type DoctorOptions struct {
	Env     env.Env
	Stdout  io.Writer
	Stderr  io.Writer
	Version string
	Lang    i18n.Lang // 画面に出す文面の言語（cmd/looptrack が環境から決めて渡す）
}

type doctorReport struct {
	w       io.Writer
	lang    i18n.Lang
	ng, att int
}

// ok・note・bad は 1 行の判定。行頭の見出しは 6 文字ぶんにそろえる（対訳表の値に余白を含める）。
func (r *doctorReport) ok(text string) {
	fmt.Fprintf(r.w, "%s%s\n", i18n.T(r.lang, "kitinit.doctor.label.ok"), text)
}
func (r *doctorReport) note(text string) {
	r.att++
	fmt.Fprintf(r.w, "%s%s\n", i18n.T(r.lang, "kitinit.doctor.label.note"), text)
}
func (r *doctorReport) bad(text string) {
	r.ng++
	fmt.Fprintf(r.w, "%s%s\n", i18n.T(r.lang, "kitinit.doctor.label.ng"), text)
}

// Doctor は looptrack doctor の本体（終了コードを返す）。
func Doctor(args []string, o DoctorOptions) int {
	dir, offline := "", false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--dir" && i+1 < len(args):
			i++
			dir = args[i]
		case strings.HasPrefix(a, "--dir="):
			dir = strings.TrimPrefix(a, "--dir=")
		case a == "--offline":
			offline = true
		case a == "-h" || a == "--help":
			fmt.Fprint(o.Stdout, i18n.T(o.Lang, "kitinit.doctor.usage"))
			return 0
		default:
			fmt.Fprint(o.Stderr, i18n.T(o.Lang, "kitinit.doctor.err.unknown_arg", "arg", a, "usage", i18n.T(o.Lang, "kitinit.doctor.usage")))
			return 2
		}
	}
	if dir == "" {
		dir = o.Env.Get("CLAUDE_PROJECT_DIR")
	}
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			fmt.Fprintln(o.Stderr, i18n.T(o.Lang, "kitinit.doctor.err.no_wd", "reason", err))
			return 1
		}
		dir = gitRoot(wd)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d := &doctorRun{o: o, r: &doctorReport{w: o.Stdout, lang: o.Lang}, ctx: ctx, dir: dir}
	d.running()
	d.path()
	d.verifyShell()
	d.wiring()
	d.kitFile()
	cl, ok := d.apiConfig()
	if ok && !offline {
		d.dist(cl)
	}
	return d.r.finish(o.Stdout)
}

// doctorRun は doctor の 1 回の実行（段の間で受け渡す値）。
type doctorRun struct {
	o   DoctorOptions
	r   *doctorReport
	ctx context.Context
	dir string

	exe      string // 実行中の looptrack（シンボリックリンクを解いたもの）
	bin      string // 案内のコマンドに書く looptrack の呼び方
	source   string // 控えの置き方
	selfRepo bool
	redo     string
	update   string
	desktop  bool // デスクトップ版に同梱の CLI から動いている
	inPath   bool // PATH で looptrack が解決できる
	wired    int  // init の配線の数
}

// running は 1. 実行中の looptrack の版・場所。
func (d *doctorRun) running() {
	o := d.o
	exe, _ := executable()
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	d.exe = exe
	d.r.ok(i18n.T(o.Lang, "kitinit.doctor.running", "version", o.Version, "os", runtime.GOOS, "arch", runtime.GOARCH, "path", orDash(exe)))
	// 案内のコマンドの呼び方とやり直し方。サーバ版の導入（控えの置き方が server）では、PATH の looptrack・--url の無い init・
	// self-update に頼らず、MCP の setup ツールの手順（置き場の looptrack の取得と --url 付きの init）に寄せる
	d.bin = runningBin(exe)
	d.source = kitSourceOf(d.dir)
	d.selfRepo = cli.IsSelfRepo(d.dir)
	d.redo, d.update = doctorRedo(o.Lang, d.source, d.selfRepo)
	d.desktop = desktopBundled(runtime.GOOS, exe, fileExists)
}

// path は 2. PATH で looptrack が解決できるか・解決したものが実行中のものと同じか・その版。
func (d *doctorRun) path() {
	o, r := d.o, d.r
	p, err := lookPath("looptrack")
	if err != nil || p == "" {
		r.note(pathMissingText(o.Lang, runtime.GOOS, d.source, d.redo, d.desktop))
		return
	}
	d.inPath = true
	real := p
	if x, err := filepath.EvalSymlinks(p); err == nil {
		real = x
	}
	out, code, err := runCmd(d.ctx, d.dir, cleanEnv(o.Lang), p, "version")
	ver := strings.TrimSpace(strings.SplitN(out, "\n", 2)[0])
	switch {
	case err != nil || code != 0:
		r.bad(i18n.T(o.Lang, "kitinit.doctor.path.err.run", "path", p, "reason", err, "code", code))
	case d.exe != "" && !sameFile(real, d.exe):
		r.note(i18n.T(o.Lang, "kitinit.doctor.path.other_file", "path", p, "version", ver, "running", d.exe))
	default:
		r.ok(i18n.T(o.Lang, "kitinit.doctor.path.ok", "path", p, "version", ver))
	}
}

// verifyShell は 2-2. 検証コマンドのシェル（Windows だけ）。
func (d *doctorRun) verifyShell() {
	if show, good, msg := verifyShellCheck(d.o.Lang, runtime.GOOS, lookPath, d.o.Env.Get, fileExists); show {
		if good {
			d.r.ok(msg)
		} else {
			d.r.note(msg)
		}
	}
}

// wiring は 3. プロジェクトの配線（hook の実行ファイル・hook の名前・--agent）。
func (d *doctorRun) wiring() {
	o, r, dir, redo := d.o, d.r, d.dir, d.redo
	r.ok(i18n.T(o.Lang, "kitinit.doctor.project", "dir", dir))
	for _, f := range []struct{ rel, agent string }{
		{".claude/settings.json", "claude-code"}, {".claude/settings.local.json", "claude-code"},
		{".codex/hooks.json", "codex"}, {copilotHooks, "copilot"}, {legacyCopilotHooks, "copilot"},
	} {
		fp := filepath.Join(dir, filepath.FromSlash(f.rel))
		if !isFile(fp) {
			continue
		}
		entries, err := readEntries(fp, f.agent == "copilot")
		if err != nil {
			r.bad(i18n.T(o.Lang, "kitinit.doctor.err.read_file", "file", f.rel, "reason", err))
			continue
		}
		n := 0
		for _, e := range entries {
			if c := classify(e.cmd); c.kind == kindOther {
				continue
			}
			n++
			m := newCmd.FindStringSubmatch(strings.TrimSpace(e.cmd))
			if m == nil {
				continue
			}
			bin, name, agent := m[1], m[2], m[3]
			if !knownHook(name) {
				r.bad(i18n.T(o.Lang, "kitinit.doctor.wire.unknown_hook", "file", f.rel, "cmd", e.cmd))
			}
			if agent != f.agent && !(f.agent == "claude-code" && agent == "copilot") {
				r.note(i18n.T(o.Lang, "kitinit.doctor.wire.agent_mismatch", "file", f.rel, "agent", f.agent, "cmd", e.cmd))
			}
			switch {
			case bin == "looptrack" && !d.inPath && d.selfRepo:
				// 正本では init をしないので、init が配線し直す旨を添えない（直し方は redo だけ）
				r.bad(i18n.T(o.Lang, "kitinit.doctor.wire.not_in_path.self_repo", "file", f.rel, "hook", name, "redo", redo))
			case bin == "looptrack" && !d.inPath:
				r.bad(i18n.T(o.Lang, "kitinit.doctor.wire.not_in_path", "file", f.rel, "hook", name, "redo", redo))
			case bin != "looptrack":
				p := strings.Trim(bin, `"'`)
				if !isFile(p) {
					r.bad(i18n.T(o.Lang, "kitinit.doctor.wire.missing_bin", "file", f.rel, "hook", name, "path", p, "redo", redo))
				}
			}
		}
		d.wired += n
		if n > 0 {
			r.ok(i18n.T(o.Lang, "kitinit.doctor.wire.count", "file", f.rel, "count", n))
		}
	}
	switch {
	case d.wired == 0 && d.selfRepo:
		r.note(i18n.T(o.Lang, "kitinit.doctor.wire.none.self_repo"))
	case d.wired == 0:
		r.note(i18n.T(o.Lang, "kitinit.doctor.wire.none"))
	}
}

// kitFile は 4. の前半。.claude/.looptrack-kit.json（置き方・loop）。
func (d *doctorRun) kitFile() {
	o, r := d.o, d.r
	b, err := os.ReadFile(filepath.Join(d.dir, filepath.FromSlash(kitJSON)))
	if err != nil {
		if d.selfRepo {
			r.ok(i18n.T(o.Lang, "kitinit.doctor.kit.self_repo", "file", kitJSON))
		} else if d.wired > 0 {
			r.note(i18n.T(o.Lang, "kitinit.doctor.kit.missing", "file", kitJSON))
		}
		return
	}
	data, err := jsonorder.DecodeObject(b)
	if err != nil {
		r.bad(i18n.T(o.Lang, "kitinit.doctor.err.read_file", "file", kitJSON, "reason", err))
		return
	}
	lo := data.Object("loop")
	installed, _ := func() (any, bool) {
		if lo == nil {
			return nil, false
		}
		return lo.Get("installed")
	}()
	ls := i18n.T(o.Lang, "kitinit.doctor.kit.loop_unset")
	if installed == true {
		ls = i18n.T(o.Lang, "kitinit.doctor.kit.loop_on", "version", orDash(lo.String("version")))
	} else if lo != nil && lo.String("declined_at") != "" {
		ls = i18n.T(o.Lang, "kitinit.doctor.kit.loop_declined")
	}
	r.ok(i18n.T(o.Lang, "kitinit.doctor.kit.ok", "file", kitJSON, "project", orDash(data.String("project")),
		"source", orDash(data.String("source")), "loop", ls))
	if which := staleEmbeddedKit(data, embedded(), d.selfRepo); which != "" {
		r.note(i18n.T(o.Lang, "kitinit.doctor.kit.stale", "file", kitJSON, "which", which, "command", d.bin+" issue init"))
	}
}

// apiConfig は 4. の後半。API の設定（URL・トークンの有無）。ok = false なら 5. へ進まない。
func (d *doctorRun) apiConfig() (*api.Client, bool) {
	o, r := d.o, d.r
	cl, err := api.New(o.Env)
	if err != nil {
		r.bad(i18n.T(o.Lang, "kitinit.doctor.api.err.config", "reason", err))
		return nil, false
	}
	if cl.BaseURL == "" {
		r.note(i18n.T(o.Lang, "kitinit.doctor.api.no_url", "env", env.Name(env.APIURL)))
		return nil, false
	}
	tok, from, _ := cl.TokenSource(cl.BaseURL)
	switch {
	case tok != "":
		r.ok(i18n.T(o.Lang, "kitinit.doctor.api.token", "url", cl.BaseURL, "from", from))
	case cl.LocalMode(cl.BaseURL): // ローカルモードのサーバは認証を省くのでトークンは要らない
		r.ok(i18n.T(o.Lang, "kitinit.doctor.api.local", "url", cl.BaseURL))
	default:
		r.note(i18n.T(o.Lang, "kitinit.doctor.api.no_token", "url", cl.BaseURL, "bin", d.bin))
		return nil, false
	}
	return cl, true
}

// dist は 5. 配布の最新の版と、サーバ自身の新しい版。
func (d *doctorRun) dist(cl *api.Client) {
	o, r := d.o, d.r
	l, err := selfupdate.FetchListing(cl)
	if err != nil {
		r.note(i18n.T(o.Lang, "kitinit.doctor.dist.err.listing", "reason", err))
		return
	}
	b := l.For(runtime.GOOS, runtime.GOARCH)
	switch {
	case b == nil && d.desktop:
		// デスクトップ版は配布ディレクトリに looptrack を置かないのが普通（CLI はアプリと一緒に更新される）。注意にしない
		r.ok(i18n.T(o.Lang, "kitinit.doctor.dist.desktop"))
	case b == nil:
		r.note(i18n.T(o.Lang, "kitinit.doctor.dist.none", "os", runtime.GOOS, "arch", runtime.GOARCH))
	case relver.Older(o.Version, b.Version):
		r.note(i18n.T(o.Lang, "kitinit.doctor.dist.outdated", "latest", b.Version, "local", o.Version, "update", d.update))
	default:
		r.ok(i18n.T(o.Lang, "kitinit.doctor.dist.latest", "latest", b.Version, "local", o.Version))
	}
	if msg := serverUpdateNote(o.Lang, l.ServerUpdate); msg != "" {
		r.note(msg)
	}
}

// runningBin は案内のコマンドに書く looptrack の呼び方（実行中の実行ファイルの絶対パス。分からなければ PATH の名前）。
func runningBin(exe string) string {
	switch {
	case exe == "":
		return "looptrack"
	case runtime.GOOS == "windows":
		return "& '" + strings.ReplaceAll(exe, "'", "''") + "'"
	}
	return `"` + exe + `"`
}

// staleEmbeddedKit は、埋め込みの kit で入れた導入（控えの source が copy）の控えの core / loop の bundle_sha256 が、実行中の
// looptrack に埋め込まれた kit（files）と違えば、違う層の名前（"core"・"loop"・"core・loop"）を返す。同じ・比べられないときは ""。
// デスクトップ版や looptrack の更新で埋め込みの kit が変わっても、init をやり直すまで配線と kit は古いまま残るので、doctor が促す。
// サーバから入れた導入（server）はサーバの配布物と比べる（MCP の setup の stale）ので見ない。looptrack 自身のリポジトリ（kit の正本）は
// init をしないので見ない。loop は入れているときだけ比べる。
func staleEmbeddedKit(data *jsonorder.Object, files map[string]string, selfRepo bool) string {
	if selfRepo || data.String("source") != "copy" {
		return ""
	}
	coreSums, loopSums := map[string]string{}, map[string]string{}
	for n, b := range files {
		switch {
		case strings.HasPrefix(n, "kit/core/"):
			coreSums[n] = sha(b)
		case strings.HasPrefix(n, "kit/loop/"):
			loopSums[n] = sha(b)
		}
	}
	var out []string
	if c := data.Object("core").String("bundle_sha256"); c != "" && len(coreSums) > 0 && c != bundleSHA(coreSums) {
		out = append(out, "core")
	}
	if lo := data.Object("loop"); truthy(lo, "installed") {
		if l := lo.String("bundle_sha256"); l != "" && len(loopSums) > 0 && l != bundleSHA(loopSums) {
			out = append(out, "loop")
		}
	}
	return strings.Join(out, "・")
}

// kitSourceOf は控え（.claude/.looptrack-kit.json）の置き方（link / copy / server。読めなければ空）。
func kitSourceOf(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(kitJSON)))
	if err != nil {
		return ""
	}
	data, err := jsonorder.DecodeObject(b)
	if err != nil {
		return ""
	}
	return data.String("source")
}

// doctorRedo は配線のやり直し方と、実行ファイルの更新の仕方の文（置き方が server ならサーバ版の手順）。
// selfRepo は looptrack 自身のリポジトリ（kit の正本。cli.IsSelfRepo）か。正本では init をしないので、
// サーバ版の手順も取得と PATH だけを案内する。控えが server でない正本では、やり直しは PATH に置くか
// 手で書いた配線を直すこと（redo は PATH に無い名前の配線と、実在しない実行ファイルの配線で出る）。
func doctorRedo(lang i18n.Lang, source string, selfRepo bool) (redo, update string) {
	if source == "server" {
		if selfRepo {
			return i18n.T(lang, "kitinit.doctor.redo.server.self_repo"), i18n.T(lang, "kitinit.doctor.update.server.self_repo")
		}
		return i18n.T(lang, "kitinit.doctor.redo.server"), i18n.T(lang, "kitinit.doctor.update.server")
	}
	if selfRepo {
		return i18n.T(lang, "kitinit.doctor.redo.local.self_repo"), i18n.T(lang, "kitinit.doctor.update.local")
	}
	return i18n.T(lang, "kitinit.doctor.redo.local"), i18n.T(lang, "kitinit.doctor.update.local")
}

// pathMissingText は PATH で looptrack を解決できないときの注意。サーバ版の導入（控えの置き方が server）では、kit・規律・
// hook の案内が looptrack を名前で呼ぶので AI がそのままでは打てないことと、直し方（setup の手順の再実行。その手順が置き場を
// PATH に足す）を示す。導入済みだと setup は手順を返さないので、PATH を足すだけのコマンド（setup の手順と同じ断片。
// internal/setuppath）も添える。
//
// デスクトップ版に同梱の CLI から動いているとき（desktop）は、置き方に関わらずトレイメニューの「CLI を使えるようにする」と
// その写し先を示す（同梱の場所は PATH に入らず、写し先は利用者が PATH に足す）。
func pathMissingText(lang i18n.Lang, goos, source, redo string, desktop bool) string {
	if desktop {
		return i18n.T(lang, "kitinit.doctor.path.missing_desktop", "bindir", winBinDir, "menu", desktopMenu(lang))
	}
	if source != "server" {
		return i18n.T(lang, "kitinit.doctor.path.missing")
	}
	cmd := setuppath.PosixCommand(lang)
	if goos == "windows" {
		cmd = setuppath.WinCommand(lang)
	}
	return i18n.T(lang, "kitinit.doctor.path.missing_server", "redo", redo, "command", cmd)
}

// serverUpdateNote はサーバ自身の新しい版の注意（GET /api/v1/dist の server_update。admin のトークンのときだけサーバが付ける）。
// 無ければ空。更新の 1 行（install.sh で入れたサーバ）があれば添える。
func serverUpdateNote(lang i18n.Lang, su *selfupdate.ServerUpdate) string {
	if su == nil || su.Version == "" {
		return ""
	}
	if su.Command != "" {
		return i18n.T(lang, "kitinit.doctor.server_update.command", "version", su.Version, "current", orDash(su.Current), "command", su.Command)
	}
	return i18n.T(lang, "kitinit.doctor.server_update", "version", su.Version, "current", orDash(su.Current))
}

func (r *doctorReport) finish(w io.Writer) int {
	switch {
	case r.ng > 0:
		fmt.Fprintf(w, "\n%s\n", i18n.T(r.lang, "kitinit.doctor.result.bad", "ng", r.ng, "note", r.att))
		return 1
	case r.att > 0:
		fmt.Fprintf(w, "\n%s\n", i18n.T(r.lang, "kitinit.doctor.result.note", "note", r.att))
	default:
		fmt.Fprintf(w, "\n%s\n", i18n.T(r.lang, "kitinit.doctor.result.ok"))
	}
	return 0
}

// verifyShellCheck は「検証コマンドを渡すシェルがあるか」の検査（Windows だけ）。
// Windows の looptrack issue verify は bash でしか動かない（cmd.exe・PowerShell には落とさない。
// POSIX の書き方のコマンドを別の意味で動かさないため。internal/client/verify の WindowsShell）。
// 無いと「## 検証コマンド」節のあるイシューを閉じられないプロジェクトがあるので、閉じようとする前に知らせる。
// NG ではなく注意にする（verify を使わない運用もある）。OS と探し方を引数で渡し、どの OS でも単体テストできるようにする。
func verifyShellCheck(lang i18n.Lang, goos string, lookPath func(string) (string, error), getenv func(string) string,
	exists func(string) bool) (show, good bool, msg string) {
	if goos != "windows" {
		return false, true, "" // macOS・Linux は bash か sh が必ず見つかる（verify/run_unix.go）
	}
	if p, err := verify.WindowsShell(lookPath, getenv, exists); err == nil {
		return true, true, i18n.T(lang, "kitinit.doctor.verify_shell.ok", "path", p)
	}
	return true, false, i18n.T(lang, "kitinit.doctor.verify_shell.missing")
}

// fileExists はファイル（ディレクトリでない）があるか。
func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func knownHook(name string) bool {
	if _, ok := core.Lookup(name); ok {
		return true
	}
	_, ok := loop.Lookup(name)
	return ok
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// gitRoot は dir から上へ .git を探す（無ければ dir）。
func gitRoot(dir string) string {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}
		d = parent
	}
}
