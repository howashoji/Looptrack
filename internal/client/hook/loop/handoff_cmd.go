package loop

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/hook/hookcmd"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

var (
	envAssignRe   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	mcpSetStatus  = regexp.MustCompile(`^(mcp__.+__|mcp_.+_|[A-Za-z0-9_.]+-)set_status$`)
	notCommitted  = regexp.MustCompile(`nothing to commit|no changes added to commit|nothing added to commit`)
	commitSuccess = regexp.MustCompile(`\[[^\]]+ [0-9a-f]{7,}\]|files? changed`)
	shellTools    = map[string]bool{"Bash": true, "bash": true, "run_in_terminal": true}
)

// mcpScopeChange は着手中のものか本文（変更範囲の節）を変える MCP のツール（綴りは mcpSetStatus と同じ 3 通り）。
var mcpScopeChange = regexp.MustCompile(`^(mcp__.+__|mcp_.+_|[A-Za-z0-9_.]+-)(next|set_status|update_issue)$`)

// shellKeywords は「直後がコマンドの位置になる」シェルの予約語。
//
// commandSegments は区切り（; & | ( )）でしか区間を切らないので、
// `for i in ABC-0123 ABC-0124; do looptrack issue status $i Done; done` の区間は
// [for i in …] [do looptrack issue status $i Done] [done] になり、真ん中の先頭の語は `do` になる。
// 剥がさないと「looptrack でも git でもない」として区間ごと捨てられ、ループの中の完了が 1 件も残らない
// （同じ理由で `for d in a b; do git commit -m x; done` のコミットも数えられていなかった）。
//
// 入れるのは直後がコマンドの位置になる語だけ。`for` / `select` / `case` は直後が変数名・被検査語なので入れない
// （その中の本体は `do` / `)` で切れた次の区間に出るので、この表だけで届く）。同じ理由で
// `done` / `fi` / `esac` / `}` / `in` のような閉じ・つなぎの語も入れない。
//
// `function` は直後に関数名が挟まる（`function f { looptrack …`）ので、剥がすときは名前の 1 語も一緒に外す
// （PostWorkCompleteHandoffMark の剥がしのループ）。
//
// 前置きの語（sudo・env・xargs のような、後ろにコマンドを取る**コマンド**）と入れ子のシェル（bash -c・eval）は
// ここでは扱わない。git ガード・秘密のガードと同じ hookcmd の共通の段で先にほどく（normalizeHandoffCmd）。
var shellKeywords = map[string]bool{
	"do": true, "then": true, "else": true, "elif": true,
	"if": true, "while": true, "until": true, "{": true,
	"!": true, "time": true, "coproc": true, "function": true,
}

// normalizeHandoffCmd は、完了のコマンドを探す前のコマンド文字列を作る（git ガード・秘密のガード・鮮度ガードと同じ hookcmd の段）。
//
// 区間の先頭の語がコマンドの位置という前提で探すので、`sudo looptrack issue close …`・`env X=1 looptrack …`・
// `bash -c "looptrack issue close …"`・`eval "…"` のように包んだ形は、先頭の語が sudo・bash になって 1 件も積まれない。
// 行末の継続（`looptrack issue \` + 改行 + `close …`）は、つながないと改行で区間が分かれて同じく消える。
//
//   - 行末の継続をつなぐ（hookcmd.JoinContinuations）
//   - 入れ子のシェルを 1 段ほどき、前置の語を落とす（hookcmd.Normalize）
//
// ほどく位置は**コマンドの位置だけ**（hookcmd.HeadOnly。git ガードと同じ）。この hook は積んだら Stop で差し戻す側で、
// 差し戻しはその場で人が通せない。`echo bash -c 'looptrack issue close …'` のように何も実行されない形まで積むと、
// していない完了について引き継ぎを求めてしまう。
//
// **限界**: 前置の語が落とせるのは選択肢の形（`-x`・`VAR=v`・数）までで、値を別の語で取る選択肢
// （`sudo -u me looptrack …`）は読み切れず、残った値の語が先頭になって積まれない（git ガードと同じ限界。取りこぼす側）。
// `xargs -I{} looptrack issue close {}` は雛形で、入力が空なら 1 回も実行されないが、積む側に倒す
// （ID は展開できないので literalID が ? にする。xargs の後ろのコマンドは実行されるのが通常の使い方のため）。
func normalizeHandoffCmd(cmd string) string {
	return hookcmd.Normalize(hookcmd.JoinContinuations(cmd), hookcmd.HeadOnly)
}

// commandSegments はコマンドを区切り（; & | ( ) 改行）で分けた語の並び（引用符の中の区切りは分けない）。読めなければ nil。
//
// ヒアドキュメントの本文は、ガードと同じ hookcmd の字句解析（StripHeredocsStrict）で落とす。行の中で最初の `<<名前` を
// 開きと読む読み方では、引用符・コメント・算術（`$((1<<y))`）の中の `<<` でも次の行からを本文として落とし、
// そこにある本物の close を見落とす。本文をシェルに渡す形（`cat <<EOF | sh`・`bash <<EOF`）の本文も、
// 実行されるのに落としてしまう。どちらも引き継ぎが黙って求められない側の穴なので、シェルと同じ読み方にそろえる。
// 行末の CRLF は先に LF にそろえる（字句解析は終端の名前を 1 語として読むので、`<<EOF` + CRLF の終端を `EOF\r` と読み、
// 後ろの行を全部本文として落としてしまう）。
//
// コメントと $'…' は shlex が知らない書き方なので、先に hookcmd.ShlexFriendly で直す（コメントを落とし、$'…' を
// ふつうの引用に替える）。直さないと `git add a.txt  # stage` + 改行 + close の close がコメントの続きとして消え、
// `echo $'it\'s'` の後ろでは引用符が閉じないと読んで全体を分解できず、1 件も積まなくなる。
// 改行は区切りとして残す（`"\n ; "`）。shlexSplit は語の中の `#`（`echo a#b`・`${x#y}`）からも行末までを捨てるので、
// 改行を空白でつないで 1 行にすると、そこから文字列の終わりまでが全部消える。
func commandSegments(cmd string) [][]string {
	s := hookcmd.StripHeredocsStrict(strings.ReplaceAll(cmd, "\r\n", "\n"))
	toks, err := shlexSplit(strings.ReplaceAll(winAbsPathsToSlash(hookcmd.ShlexFriendly(s)), "\n", "\n ; "))
	if err != nil {
		return nil
	}
	var segs [][]string
	var seg []string
	for _, t := range toks {
		if t != "" && strings.Trim(t, ";&|()") == "" {
			if len(seg) > 0 {
				segs = append(segs, seg)
			}
			seg = nil
		} else {
			seg = append(seg, t)
		}
	}
	if len(seg) > 0 {
		segs = append(segs, seg)
	}
	return segs
}

// winAbsPathsToSlash は、引用符の外でドライブ文字から始まる語（`D:\a\b`・`D:/a\b`）の `\` を `/` に替える。
// posix の規則で読むと `\` が次の 1 文字を打ち消して `D:ab` になり、cd・-C の行き先（コミットした作業ツリー）を
// 見失う。PowerShell・cmd では `\` はただの文字で、Git Bash も含め Windows は `/` 区切りでも同じ場所を指す。
// ドライブ文字で始まる語に `\` の打ち消しを意図して書くことはまず無いので、この形だけ Windows の読み方にそろえる
// （git ガードが posix と Windows の両方の規則で読むのと同じ考え。引用符の中と、ほかの語の `\` は変えない）。
// 直後が空白・区切り・引用符の `\` は Git Bash で書く打ち消し（`D:/My\ Docs`）なので残す。コメントと $'…'・ヒアドキュメントの
// 本文の `'` で引用符の読みがずれないよう、呼ぶ側は ShlexFriendly と StripHeredocsStrict の後に渡す。
func winAbsPathsToSlash(cmd string) string {
	if !strings.Contains(cmd, `\`) {
		return cmd
	}
	b := []byte(cmd)
	var q byte // 開いている引用符（0 は外）
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case q == '\'':
			if c == '\'' {
				q = 0
			}
		case q == '"':
			if c == '\\' {
				i++
			} else if c == '"' {
				q = 0
			}
		case c == '\'' || c == '"':
			q = c
		case c == '\\':
			i++
		case i+2 < len(b) && isDriveLetter(c) && b[i+1] == ':' && (b[i+2] == '\\' || b[i+2] == '/') && (i == 0 || strings.IndexByte(" \t\n;&|()<>=", b[i-1]) >= 0):
			for j := i + 2; j < len(b) && strings.IndexByte(" \t\n;&|()<>'\"", b[j]) < 0; j++ {
				i = j
				if b[j] != '\\' {
					continue
				}
				if j+1 < len(b) && strings.IndexByte(" \t\n;&|()<>'\"", b[j+1]) >= 0 {
					j++ // 空白・区切り・引用符の打ち消し（`D:/My\ Docs`）は語の続きとしてそのまま残す
					i = j
					continue
				}
				b[j] = '/'
			}
		}
	}
	return string(b)
}

// gitSub は git の語の並びからサブコマンドとその後ろを返す（-C・-c などの引数付きの前置きを飛ばす）。
func gitSub(seg []string) (string, []string) {
	i := 1
	for i < len(seg) {
		t := seg[i]
		switch t {
		case "-C", "-c", "--git-dir", "--work-tree", "--namespace":
			i += 2
			continue
		}
		if strings.HasPrefix(t, "-") {
			i++
			continue
		}
		return t, seg[i+1:]
	}
	return "", nil
}

// toolResponseText は bash 版と同じ形のツールの結果の文字列（文字列ならそのまま・tool_result の text_result_for_llm・
// それ以外は JSON）。Copilot CLI の camelCase の toolResult（textResultForLlm）も読む。
func toolResponseText(ev hookio.Event) string {
	var raw any
	if ev.Tool != nil && ev.Tool.Response != nil {
		raw = ev.Tool.Response.Raw
	}
	if v, ok := ev.Raw["tool_response"]; ok && v != nil {
		raw = v
	} else if m, ok := ev.Raw["tool_result"].(map[string]any); ok {
		raw = m["text_result_for_llm"]
	} else if m, ok := ev.Raw["toolResult"].(map[string]any); ok {
		raw = m["textResultForLlm"]
	}
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return v
	}
	return toJSON(raw)
}

// toJSON は ASCII 以外をそのまま出す JSON の文字列（区切りは ", " と ": "）。
func toJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	// 区切りの形は判定（正規表現）に影響しない。読みやすさのため以前の CLI の出力に寄せる
	var sb strings.Builder
	inStr, esc := false, false
	for _, c := range string(b) {
		sb.WriteRune(c)
		switch {
		case esc:
			esc = false
		case c == '\\' && inStr:
			esc = true
		case c == '"':
			inStr = !inStr
		case !inStr && (c == ',' || c == ':'):
			sb.WriteByte(' ')
		}
	}
	return sb.String()
}

// literalID は、展開されていないシェルの変数・コマンド置換を含む ID を「不明」（"?"）に倒す。
//
// この hook が読むのは Bash ツールに渡された**コマンドの文字列**であって、シェルを実行した結果ではない。
// `for i in A B C; do looptrack issue status $i Done; done` のソーステキストに現れる ID は `$i` そのものなので、
// そのまま書くと「`$i` を Done にした」という、次のセッションには読めない記録が残る。**展開後の値は原理的に
// 追えない**ので、分からないことが分かる形にする（`?` は ID の無い close と同じ表し方）。
//
// `xargs -I{} looptrack issue close {}` の `{}`（xargs の置き換えの印）も同じく展開前の文字列なので ? にする。
func literalID(id string) string {
	if strings.ContainsAny(id, "$`") || strings.Contains(id, "{}") {
		return "?"
	}
	return id
}

// cliFailure は、シェルの出力に CLI の失敗の行があること（looptrack のエラーの接頭辞 cli.err.prefix を、
// 対訳表から両方の言語で作る。CLI の言語は hook の言語と同じとは限らないため。Claude Code がシェルの非 0 の終了を
// 文字列で渡すときの「Exit code N」も数える）。
var cliFailure = regexp.MustCompile(`(?m)^(?:` +
	regexp.QuoteMeta(i18n.T(i18n.JA, "cli.err.prefix", "message", "")) + `|` +
	regexp.QuoteMeta(i18n.T(i18n.EN, "cli.err.prefix", "message", "")) + `)|^Exit code [1-9]`)

// statusApplied は、見つけたイシューの完了（close・status Done / Canceled）を「実際に状態が変わった」と見るかを返す。
//
// 打ったコマンド（ツールへの入力）だけで積むと、サーバに拒否された close（受け入れ条件が雛形のまま等）まで完了として
// 積まれ、していない作業について引き継ぎを要求してしまう。そこで commitCounts と同じく応答を見る。判定の順:
//
//  1. 応答に成功の行（サーバの状態変更のメッセージ「<ID>: <前> → <後>」。言語に依らない）があれば積む。
//     1 回の呼び出しに複数のコマンドが並ぶとき、ほかのコマンドの失敗に巻き込まれないよう、先に ID ごとに見る。
//  2. 応答が構造で失敗を示す（isError・result_type が success 以外。Codex・Copilot）なら積まない。
//  3. 出力に CLI の失敗の行があれば積まない。
//  4. MCP で、応答に成否の欄が無い（Claude Code は content の配列だけを渡す）のに本文があって成功の行が無いなら積まない。
//     MCP の応答はサーバの文面そのもので、成功なら必ず 1. の行を含むため。
//  5. それ以外（出力が空・知らない形・出力を捨てた `> /dev/null` など）は積む。判定できないときに記録を落とすと
//     本当の完了の引き継ぎが要求されなくなるので、commitCounts の「出力が無ければ積む」と同じ側に倒す。
//     シェルの出力は加工されうる（パイプ・リダイレクト）ので、CLI では成功の行が無いことだけでは失敗と見ない。
func statusApplied(ev hookio.Event, id, status string, mcp bool) bool {
	text := toolResponseText(ev)
	var r *hookio.Response
	if ev.Tool != nil {
		r = ev.Tool.Response
	}
	if r != nil && r.Text != "" {
		text = r.Text // JSON に包まれていない本文（改行で行頭を見られる）
	}
	idPat := `[A-Za-z][A-Za-z0-9]*-[0-9]+`
	if id != "?" {
		idPat = regexp.QuoteMeta(id)
	}
	applied := regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_-])` + idPat + `: [^\n]*?→ ` + regexp.QuoteMeta(status) + `\b`)
	switch {
	case applied.MatchString(text):
		return true
	case r != nil && r.Failed:
		return false
	case cliFailure.MatchString(text):
		return false
	case mcp && trimSpace(text) != "" && !hasOutcome(r):
		return false
	}
	return true
}

// hasOutcome は、ツールの結果が成否の欄（isError / is_error / resultType / result_type）を持つか。
func hasOutcome(r *hookio.Response) bool {
	if r == nil {
		return false
	}
	m, ok := r.Raw.(map[string]any)
	if !ok {
		return false
	}
	for _, k := range []string{"isError", "is_error", "resultType", "result_type"} {
		if _, ok := m[k]; ok {
			return true
		}
	}
	return false
}

// commitCounts は、見つけた git commit を「積む価値のある完了」と見るかを返す。
//
// 出力から失敗が分かるとき（nothing to commit・成功の形が無い）と、引き継ぎのファイルだけのコミットのときは false。
// 出力が無いとき・コミットした場所（dir。cd・-C を追った commitDir）が分からないときは判定できないので積む側に倒す。
//
// git へは commitDir（実際にコミットした場所）を問う。本体のルートを問うと、別の作業ツリーでのコミットのときに
// 本体側の HEAD（そのコミットとは無関係）の diff を見てしまい、除外の判定を誤る。
// 引き継ぎのファイルの相対パス（relHandoff）は本体のルートから見た形のままでよい。引き継ぎのファイルは
// 全セッションで同じ 1 つ（本体のルートの下）で、別の作業ツリーにも同じリポジトリ相対パスの実体があるため、
// git の diff-tree の出力（コミットした場所の git top-level から見た相対パス）とそのまま比べられる。
func commitCounts(ctx context.Context, ev hookio.Event, e *Env, dir, resp string) bool {
	if !outputSucceeded(ev, resp, commitSuccess, notCommitted) {
		return false
	}
	if dir == "" {
		return true
	}
	relHandoff := relpath(realpath(handoffFile(ev, e)), realpath(root(ev, e)))
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	out, _, err := e.run(c, e.Getwd(), nil, "git", "-C", dir, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD")
	cancel()
	var files []string
	if err == nil {
		files = strings.Fields(string(out))
	}
	for _, f := range files {
		if f != relHandoff { // どちらも / 区切り（git の出力と relpath）
			return true
		}
	}
	return len(files) == 0
}

// outputSucceeded は、シェルのコマンドの出力を成功と読むか（git commit と、PR・CI・マージの取り込みの契機で共通の読み方）。
// 出力があれば、失敗の形（fail）に当たらず成功の形（ok）に当たるときだけ成功。出力が無いときは判定できないので成功に倒す。
// Bash の結果がオブジェクト（stdout・stderr）のときは本文（hookio.Response.Text）で見る。JSON の文字列のままでは、
// `git commit -q` の空の出力も「出力がある」に見える。
func outputSucceeded(ev hookio.Event, resp string, ok, fail *regexp.Regexp) bool {
	if ev.Tool != nil && ev.Tool.Response != nil {
		if _, obj := ev.Tool.Response.Raw.(map[string]any); obj {
			resp = ev.Tool.Response.Text
		}
	}
	if trimSpace(resp) == "" {
		return true
	}
	return !fail.MatchString(resp) && ok.MatchString(resp)
}

// commitHead はコミットの成功の行（`[<ブランチ> <短い SHA>] <件名>`。初回は `[main (root-commit) …]`、
// detached HEAD では `[detached HEAD …]`）。
var commitHead = regexp.MustCompile(`(?m)^\[([^\]\n]+?) ([0-9a-f]{7,})\]`)

// joinDir は cd・-C の引数を今の場所に継ぐ。`~` や変数で始まるなど読めないものは空（場所は分からない）にする。
func joinDir(base, d string) string {
	switch {
	case d == "" || strings.HasPrefix(d, "~") || strings.ContainsAny(d, "$`"):
		return ""
	case filepath.IsAbs(d):
		return d
	case base == "":
		return ""
	}
	return filepath.Join(base, d)
}

// gitDir は git の語の並びの -C（重ねて書けば順に継ぐ）を dir に当てた場所。
func gitDir(dir string, seg []string) string {
	for i := 1; i+1 < len(seg); i++ {
		switch seg[i] {
		case "-C":
			dir = joinDir(dir, seg[i+1])
			i++
		case "-c", "--git-dir", "--work-tree", "--namespace":
			i++
		default:
			if !strings.HasPrefix(seg[i], "-") {
				return dir
			}
		}
	}
	return dir
}

// commitFields は、積むコミットの短い SHA・ブランチ・作業ツリーのパス（記録の追加の欄）。
//
// 記録は本体の <状態> に集まるので、別の作業ツリーの（main に未マージの）コミットは本体の履歴に出ない。
// 欄が無いと、正当な記録が「無いはずのコミット」に見える。受け取った人が `git -C <作業ツリー> show <SHA>` に
// その場で当たれるよう、どこの・どのブランチの・どのコミットかを残す。
//
// SHA とブランチは、まずコミットの出力の `[<ブランチ> <SHA>]` から取る（そのコミットそのもの。後で HEAD が動いても変わらない）。
// 出力に無ければ、コミットした場所に問う。detached HEAD のブランチは git の表し方に合わせて `HEAD` にする。
// 取れなかった欄は `?` で埋め、**記録そのものは落とさない**（git が無い・場所が分からない・時間切れのときも積む）。
func commitFields(ctx context.Context, e *Env, dir, resp string) []string {
	sha, branch, worktree := "?", "?", "?"
	if ms := commitHead.FindAllStringSubmatch(resp, -1); len(ms) > 0 {
		m := ms[len(ms)-1] // 1 回の呼び出しに複数あれば最後のコミット
		sha, branch = m[2], strings.TrimSuffix(m[1], " (root-commit)")
		if branch == "detached HEAD" {
			branch = "HEAD"
		}
	}
	if dir != "" {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		ask := func(args ...string) string {
			out, code, err := e.run(c, e.Getwd(), nil, "git", append([]string{"-C", dir}, args...)...)
			if err != nil || code != 0 {
				return "?"
			}
			return trimSpace(string(out))
		}
		worktree = ask("rev-parse", "--show-toplevel")
		if sha == "?" {
			sha = ask("rev-parse", "--short", "HEAD")
		}
		if branch == "?" {
			branch = ask("rev-parse", "--abbrev-ref", "HEAD")
		}
	}
	fields := []string{sha, branch, worktree}
	for i, f := range fields {
		// 記録はタブ区切り・1 行 1 件なので、欄の中の空白の並び（タブ・改行）を 1 つの空白に潰す
		if f = strings.Join(strings.Fields(f), " "); f == "" {
			f = "?"
		}
		fields[i] = f
	}
	return fields
}

// handoffEvent は積んだイベント（キーと引数）を利用者の言語の 1 行にする。
//
// 知らないキーはそのまま出す。以前の版は文面そのもの（「コミット」「イシュー Done: TST-0009」）を
// 書いていたので、その行が残っていても読めるようにしておく。
func handoffEvent(lang i18n.Lang, fields []string) string {
	switch {
	case len(fields) == 1 && fields[0] == "commit":
		// 以前の版の記録（SHA・ブランチ・作業ツリーの欄が無い）
		return i18n.T(lang, "loop.handoff.event.commit")
	case len(fields) == 4 && fields[0] == "commit" && fields[2] == "HEAD":
		return i18n.T(lang, "loop.handoff.event.commit_detached", "sha", fields[1], "worktree", fields[3])
	case len(fields) == 4 && fields[0] == "commit":
		return i18n.T(lang, "loop.handoff.event.commit_at", "sha", fields[1], "branch", fields[2], "worktree", fields[3])
	case len(fields) == 2 && fields[0] == "issue.close":
		return i18n.T(lang, "loop.handoff.event.issue_close", "id", fields[1])
	case len(fields) == 3 && fields[0] == "issue.status":
		return i18n.T(lang, "loop.handoff.event.issue_status", "status", fields[1], "id", fields[2])
	}
	return strings.Join(fields, " ")
}
