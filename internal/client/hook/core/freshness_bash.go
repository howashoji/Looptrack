package core

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/howashoji/looptrack/internal/client/hook/hookcmd"
)

// normalizeBash は、実作業と参照の判定に掛ける前のコマンド文字列を作る（git ガード・秘密のガードと同じ hookcmd の段）。
//
// 判定は「引用符の中はデータ」という前提で組んであるので、`bash -c 'git commit …'`・`eval "git push …"` のように
// **実際に実行されるコマンドが引用符の中にある形**は、そのままでは判定の対象から消える（実作業も参照も 1 件も
// 記録されず、Stop の検査は len(events) == 0 で黙って通る）。行末の継続（`git \` + 改行 + `commit`）も、
// つながないと `git` と `commit` が別の行に分かれて同じく消える。
//
//   - 行末の継続をつなぐ（hookcmd.JoinContinuations）
//   - 入れ子のシェルを 1 段ほどき、前置の語を落とす（hookcmd.Normalize）
//
// ほどく位置は**コマンドの位置だけ**（hookcmd.HeadOnly。git ガードと同じ）。この hook は記録する側で、
// 積んだ記録は Stop の差し戻しになる。差し戻しは ask と違ってその場で人が通せないので、`echo bash -c 'git commit …'`
// のように**何も実行されない形**まで実作業に数えると、していない作業について更新を求めてしまう。
// AnyPos（秘密のガード）のように広く取る理由はここには無い。
func normalizeBash(cmd string) string {
	return hookcmd.Normalize(hookcmd.JoinContinuations(cmd), hookcmd.HeadOnly)
}

// escapeSubcmds は逃げ道のサブコマンド。
var escapeSubcmds = map[string]bool{"ack": true, "reset": true}

func isLooptrack(w string) bool {
	b := basename(w)
	return b == "looptrack" || b == "looptrack.exe"
}

// isEscapeCmd は `looptrack issue-freshness ack|reset` を実行するコマンドか
// （引用符の中に書いただけのものは数えない）。
//
// 単純コマンドに分けられないときは実行される語の文字列で見る。引用符の組の取り方は posix と Windows の
// 読み方（hookcmd.CommandTexts）の**両方で当たったときだけ**抜け道とみなす。抜け道は参照の記録を止める側なので、
// ほかの判定（どちらかで当たれば記録する）と向きを合わせると、読み方を足したことで記録が減らない。
func isEscapeCmd(cmd string) bool {
	cmds, ok := hookcmd.SimpleCommands(cmd)
	if !ok {
		for _, text := range hookcmd.CommandTexts(cmd) {
			if !strings.Contains(text, "looptrack issue-freshness ack") && !strings.Contains(text, "looptrack issue-freshness reset") {
				return false
			}
		}
		return true
	}
	for _, words := range cmds {
		for i := 0; i+1 < len(words); i++ {
			if isLooptrack(words[i]) && words[i+1] == "issue-freshness" && i+2 < len(words) && escapeSubcmds[words[i+2]] {
				return true
			}
		}
	}
	return false
}

// CLI の本文（自由記述）のオプション・ID のオプション・位置引数のうち本文のもの。
var (
	textOpts       = map[string]bool{"--comment": true, "--body": true, "--override": true, "--note": true, "--title": true, "-m": true, "--message": true}
	idOpts         = map[string]bool{"--parent": true, "--blocked-by": true, "--traces": true}
	textPositional = map[string]int{"comment": 1, "new": 0}
)

// bashEngagedIDs は Bash のコマンドから「参照した」イシューの ID を取り出す（bash_engaged_ids）。
func bashEngagedIDs(cmd string, pat *idMatcher) []string {
	cmds, ok := hookcmd.SimpleCommands(cmd)
	if !ok {
		// 引用符の組の取り方は Windows と posix の読み方の両方で読み、どちらかで当たった ID を合わせる。
		// Windows の読み方（以前の hook と同じ組の取り方）の結果はそのまま並べ、posix の読み方でだけ当たった ID を後ろに足す。
		var ids []string
		seen := map[string]bool{}
		for k, text := range []string{hookcmd.CommandTextWin(cmd), hookcmd.CommandText(cmd, true)} {
			if !strings.Contains(text, ".claude/issues") && !strings.Contains(text, "looptrack issue") {
				continue
			}
			for _, id := range pat.findAll(text) {
				if k == 0 || !seen[id] {
					ids = append(ids, id)
				}
				seen[id] = true
			}
		}
		return ids
	}
	var ids []string
	for _, words := range cmds {
		direct := false
		for _, w := range words {
			if strings.Contains(w, ".claude/issues") {
				direct = true
				break
			}
		}
		if direct {
			for _, w := range words {
				ids = append(ids, pat.findAll(w)...)
			}
			continue
		}
		start := -1
		for i, w := range words {
			if isLooptrack(w) && i+1 < len(words) && words[i+1] == "issue" {
				start = i + 1
				break
			}
		}
		if start < 0 {
			continue
		}
		skip, idValue, sub, pos := false, false, "", 0
		hasSub := false
		for _, w := range words[start+1:] {
			if skip {
				skip = false
				continue
			}
			if idValue {
				idValue = false
				ids = append(ids, fullIDs(w, pat)...)
				continue
			}
			if textOpts[w] {
				skip = true
				continue
			}
			if idOpts[w] {
				idValue = true
				continue
			}
			if strings.HasPrefix(w, "-") {
				continue // `--x=値` の形の値は数えない
			}
			if !hasSub {
				sub, hasSub = w, true
				continue
			}
			pos++
			limit, ok := textPositional[sub]
			if ok && pos > limit {
				continue // `comment <ID> <本文>` の本文・`new <タイトル>` のタイトル
			}
			ids = append(ids, fullIDs(w, pat)...)
		}
	}
	return ids
}

func fullIDs(w string, pat *idMatcher) []string {
	var out []string
	for _, p := range strings.Split(w, ",") {
		if pat.fullMatch(p) {
			out = append(out, p)
		}
	}
	return out
}

var msgHeredocOpen = regexp.MustCompile(`^["']?\$\(` + spaceClass + `*cat` + spaceClass + `+<<-?` + spaceClass + `*["']?[A-Za-z_][A-Za-z0-9_]*["']?` + spaceClass + `*\)?\r?\n`)

// spaceClass は空白文字の類（正規表現の \s。Unicode）。
const spaceClass = "[" + hookcmd.SpaceClass + "]"

// bashWork は Bash のコマンドが実作業（git の commit・merge・push）かを「実際に実行される語」だけで見て、
// 記録の引数（workLabel）を返す。引用符の組の取り方は posix と Windows の読み方（hookcmd.CommandTexts）の
// 両方で読み、どちらかで当たれば実作業とする（hook にはどのシェルが実行するかが分からないため）。
func bashWork(cmd string) (string, bool) {
	for _, run := range hookcmd.CommandTexts(cmd) {
		if s, _ := gitWork(run, "commit", "merge", "push"); s >= 0 {
			return workLabel(run, s), true
		}
	}
	return "", false
}

// anyGitWork は、posix と Windows のどちらかの読み方で、実行される語に git のサブコマンド subs があるか。
func anyGitWork(cmd string, subs ...string) bool {
	for _, run := range hookcmd.CommandTexts(cmd) {
		if s, _ := gitWork(run, subs...); s >= 0 {
			return true
		}
	}
	return false
}

// commitMessageHead は `git commit` のコミットメッセージの先頭行（無ければ ""。commit_message_head）。
func commitMessageHead(cmd string) string {
	if !anyGitWork(cmd, "commit") {
		return ""
	}
	_, end := gitWork(cmd, "commit")
	if end < 0 {
		return ""
	}
	o := msgOpt(cmd, end)
	if o < 0 {
		return ""
	}
	rest := cmd[o:]
	if loc := msgHeredocOpen.FindStringIndex(rest); loc != nil {
		rest = rest[loc[1]:]
	}
	rest = strings.TrimLeft(rest, `"'`)
	lines := hookcmd.SplitLines(rest)
	if len(lines) == 0 {
		return ""
	}
	return hookcmd.TrimSpace(strings.TrimRight(lines[0], `"'`))
}

// workLabel は記録に残す実作業のラベル（実際に実行された git コマンド。work_label）。
func workLabel(text string, start int) string {
	seg := text[start:]
	if i := strings.IndexAny(seg, "\n;&|"); i >= 0 {
		seg = seg[:i]
	}
	for _, cut := range []string{`"`, "'", "$("} {
		seg, _, _ = strings.Cut(seg, cut)
	}
	// `eval "git commit -m \"x\""` をほどくと、引用を落とした後に打ち消しのバックスラッシュだけが語として残る。
	// 素の形（`git commit -m "x"`）のラベルとそろえるため、その語は外す。
	var words []string
	for _, w := range hookcmd.Fields(seg) {
		if w != `\` {
			words = append(words, w)
		}
	}
	rs := []rune(strings.Join(words, " "))
	if len(rs) > 120 {
		rs = rs[:120]
	}
	return string(rs)
}

// isWorkEdit はイシュー本体・記録用マーカー・引き継ぎメモ（.claude の下）の編集を実作業に数えない。
func isWorkEdit(fp, cwd string) bool {
	if fp == "" {
		return false
	}
	sep := string(filepath.Separator)
	return !strings.Contains(abspath(fp, cwd)+sep, sep+".claude"+sep)
}
