package loop

// 取り消せないコマンド（プロジェクト別ルール irreversible）の判定。pre-tool-git-guard に載せる。
//
// ルールはサーバが summary の応答 irreversible_commands で返し、CLI の summary が hookstate に写しを置く
// （SessionStart の要約と、hook の取り直しの両方）。ここは写しだけを読み、サーバには問い合わせない。
// 写しが無ければ通す（SessionStart の要約が、取れなかったことを 1 行で知らせる）。
//
// 照合の対象は git ガードと同じ読み方（commandReadings）で分けた単純コマンドで、語を空白 1 つでつないだ文字列に
// 錨なしで当てる（位置は登録者が ^ で決める）。前置の語（sudo・env・nohup）と入れ子のシェル（bash -c '…'・eval）は
// 読み方の段でほどかれる。ほかに irreversibleTargets が作る候補（先頭の変数の指定・複合コマンドの語・exec・`./` を
// 落とした形と、引用符の無い `bash -c <語>` や `bash <スクリプト>` の後ろだけの形）にも当てる。
//
// 例外は LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW（空白区切り。コマンドの文字列に含まれれば通す。git ガードの例外と同じ含み方）。
// decision の既定は deny で、"ask" と明示したものだけを確認にする（domain.IrreversibleDecisionOf。bypass permissions では
// ask が素通りするため）。

import (
	"regexp"
	"strconv"
	"strings"

	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// irreversibleRule はコンパイル済みのルール（idx は写しの中の位置）。
type irreversibleRule struct {
	idx  int
	re   *regexp.Regexp
	rule hookstate.Rule
}

// irreversibleRules は cmd に効くルール。写しが無い・例外の変数に当たる・0 件なら nil。
// コンパイルできない pattern は飛ばす（サーバの検査を通ったものしか届かない前提。壊れた写しで hook を止めない）。
func irreversibleRules(e *Env, cmd string) []irreversibleRule {
	for _, w := range strings.Fields(e.env("LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW")) {
		if strings.Contains(cmd, w) {
			return nil
		}
	}
	rules, known := hookstate.Rules(clientenv.FromFunc(func(k string) string { return e.env(k) }))
	if !known {
		return nil
	}
	var out []irreversibleRule
	for i, r := range rules {
		if strings.TrimSpace(r.Pattern) == "" {
			continue
		}
		re, err := regexp.Compile(r.Pattern)
		if err != nil || re.MatchString("") {
			continue
		}
		out = append(out, irreversibleRule{idx: i, re: re, rule: r})
	}
	return out
}

var assignWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// leadWords は単純コマンドの先頭にあって、後ろの語をコマンドとして実行させる語（複合コマンドの語・exec・source）。
// `.`（ドット）は 1 文字で引数の位置にも多く出るので入れない（秘密のガードが `.` を扱わないのと同じ理由）。
// git ガードの読み方はこれらを落とさないので、ここで落とした形も候補にする。
var leadWords = map[string]bool{"if": true, "then": true, "else": true, "elif": true, "do": true, "while": true,
	"until": true, "!": true, "{": true, "exec": true, "source": true}

// irreversibleTargets は単純コマンドの語から、照合に掛ける文字列の候補を作る。
//   - 語をそのままつないだもの
//   - 先頭の変数の指定（FOO=1）と、複合コマンドの語・exec・source を落としたもの
//   - 引用符の無い `bash -c <語>` の -c より後ろと、`bash <スクリプト>` のスクリプトから後ろ
//   - それぞれの先頭の `./` を落としたもの
func irreversibleTargets(words []string) []string {
	i := 0
	for i < len(words) && (assignWord.MatchString(words[i]) || leadWords[words[i]]) {
		i++
	}
	out := []string{strings.Join(words, " ")}
	add := func(ws []string) {
		if len(ws) == 0 {
			return
		}
		s := strings.Join(ws, " ")
		for _, o := range out {
			if o == s {
				return
			}
		}
		out = append(out, s)
	}
	// addBoth は ws と、その先頭の `./` を落とした形を足す
	addBoth := func(ws []string) {
		add(ws)
		if len(ws) > 0 && strings.HasPrefix(ws[0], "./") {
			add(append([]string{strings.TrimPrefix(ws[0], "./")}, ws[1:]...))
		}
	}
	rest := words[i:]
	addBoth(rest)
	if sh, ok := shellCArgs(rest); ok {
		addBoth(sh)
	}
	return out
}

// shellCArgs は `bash|sh|zsh|dash [-…c] <語>…` の -c より後ろの語（引用符の無い形。引用符のある形は読み方の段でほどかれる）と、
// `bash <スクリプト> …` のスクリプトから後ろの語。長い選択肢（--norc・--rcfile <ファイル> など）は飛ばして読む。
func shellCArgs(words []string) ([]string, bool) {
	if len(words) < 2 {
		return nil, false
	}
	name := strings.ToLower(words[0])
	if j := strings.LastIndexAny(name, `/\`); j >= 0 {
		name = name[j+1:]
	}
	name = strings.TrimSuffix(name, ".exe")
	switch name {
	case "bash", "sh", "zsh", "dash":
	default:
		return nil, false
	}
	for i := 1; i < len(words); i++ {
		w := words[i]
		if w == "-o" || w == "+o" || w == "-O" || w == "+O" { // 値を次の語で取る短い選択肢（set -o・shopt の -O）
			i++
			continue
		}
		if !strings.HasPrefix(w, "-") { // `bash <スクリプト> …`: スクリプトから後ろ
			return words[i:], true
		}
		if w == "--rcfile" || w == "--init-file" { // 値を次の語で取る長い選択肢
			i++
			continue
		}
		if strings.HasPrefix(w, "--") { // --norc・--login などの値を取らない長い選択肢
			continue
		}
		if len(w) < 2 {
			return nil, false
		}
		if strings.HasSuffix(w, "c") && strings.Trim(w[1:], "abcdefhiklmnprstuvxBCEHPT") == "" {
			if i+1 < len(words) {
				return words[i+1:], true
			}
			return nil, false
		}
	}
	return nil, false
}

// irreversibleMatch は words が当たる最初のルールの結果。deny のルール（decision が空のものを含む）に当たれば deny を、
// 無ければ最初の ask を返す。
func irreversibleMatch(lang i18n.Lang, rules []irreversibleRule, words []string) (res hookio.Result, deny, ok bool) {
	targets := irreversibleTargets(words)
	var ask *hookio.Result
	for _, r := range rules {
		hit := false
		for _, s := range targets {
			if r.re.MatchString(s) {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		msg := ""
		if m := strings.TrimSpace(r.rule.Message); m != "" {
			msg = i18n.T(lang, "loop.irreversible.message", "message", m)
		}
		if domain.IrreversibleDecisionOf(r.rule.Decision) == "deny" {
			return hookio.Result{Deny: i18n.T(lang, "loop.irreversible.deny", "pattern", r.rule.Pattern, "message", msg),
				Kind: "irreversible: deny #" + strconv.Itoa(r.idx)}, true, true
		}
		if ask == nil {
			a := hookio.Result{Ask: i18n.T(lang, "loop.irreversible.ask", "pattern", r.rule.Pattern, "message", msg),
				Kind: "irreversible: ask #" + strconv.Itoa(r.idx)}
			ask = &a
		}
	}
	if ask != nil {
		return *ask, false, true
	}
	return hookio.Result{}, false, false
}
