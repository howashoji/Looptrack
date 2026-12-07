package loop

// session-start-rules・user-prompt-rules（kit/loop/hooks/session-start-rules.sh・user-prompt-rules.sh の Go 版）。
//
// rules の *.md（名前順）から、見出しの直後に `<!-- looptrack:inject session -->`（UserPromptSubmit では `prompt`）の印がある節を
// 次の同じか上の階層の見出しまで抜き出して文脈に入れる。印の後ろに AI の名前を並べるとその AI のときだけ入れる。
// rules のディレクトリ: 引数（--prompt 以外）か LOOPTRACK_LOOP_RULES_DIR → <プロジェクト>/.claude/rules/looptrack-loop → kit に埋め込んだ
// kit/loop/rules（bash 版の「hook の隣の ../rules」に当たる）。
//
// 言語: 日本語が正本で、英語は同じディレクトリの en/ に同じファイル名で置く。i18n.FromEnv が EN と決めたときだけ
// en/ の本文を使い、訳が無いファイルは正本の位置のものに戻す。導入（looptrack issue init）は導入時の言語の本文
// 1 本だけを正本の位置に置き、en/ は置かない（Claude Code は .claude/rules/ の下の md を階層ごと読むので、両方を
// 置くと両方が毎セッション文脈に入る）。そのため導入先では、求めた言語にかかわらず置かれている本文を注入する。
// 言語を切り替えたら init を打ち直す。kit に埋め込んだ rules（導入先に置き場が無いとき）は日英の両方を持つ。
//
// 重ねない: Claude Code と Copilot は <ルート>/.claude/rules/ の下の md を起動時に全文読むので、そこから読んだ rules の session の節は
// その AI（配線の --agent で明示したとき）には入れない（同じ文が 2 回入るだけになる）。Codex は rules を読まないので入れる。
// 判定は ReadByAgentItself の 1 か所。
// 毎ターンの要点（prompt）は短く、毎ターン思い出させるのが目的なので重ねて入れる。
//
// bash 版との違い: 今の AI は配線の --agent（Event.Agent）で決める（bash 版は LOOPTRACK_LOOP_AGENT・CODEX_THREAD_ID から推した）。
// 節の抜き出し（InjectedSections）は internal/client/kitinit が AGENTS.md に写す節にも使う。

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/kit"
)

// SessionStartRules は印の付いた節をセッション冒頭の文脈に入れる（引数に --prompt があれば UserPromptRules と同じ）。
func SessionStartRules(ctx context.Context, ev hookio.Event) (hookio.Result, error) {
	return rules(ctx, ev, "session")
}

// UserPromptRules は `<!-- looptrack:inject prompt -->` の節（毎ターンの要点）を毎ターン文脈に入れる。
func UserPromptRules(ctx context.Context, ev hookio.Event) (hookio.Result, error) {
	return rules(ctx, ev, "prompt")
}

var (
	rulesHeading = compatRe(`^(#{1,6})\s+(.*)$`)
	injectAny    = compatRe(`^\s*<!--\s*looptrack:inject\b`)
	injectMarker = map[string]*regexp.Regexp{
		"session": compatRe(`^\s*<!--\s*looptrack:inject\s+session((?:\s+[a-z][a-z0-9-]*)*)\s*-->\s*$`),
		"prompt":  compatRe(`^\s*<!--\s*looptrack:inject\s+prompt((?:\s+[a-z][a-z0-9-]*)*)\s*-->\s*$`),
	}
)

// ruleFile は rules の 1 ファイル（名前・本文・読んだパス。kit に埋め込んだものはパスが ""）。
type ruleFile struct{ name, text, path string }

func rules(ctx context.Context, ev hookio.Event, mode string) (hookio.Result, error) {
	e := envFrom(ctx)
	dirArg := ""
	for _, a := range e.Args {
		if a == "--prompt" {
			mode = "prompt"
		} else {
			dirArg = a
		}
	}
	lang := e.lang()
	files, ok, failed := ruleFiles(ev, e, dirArg, lang)
	if failed != "" {
		hookio.NoteFailure(ctx, failed) // 指定の置き場が無い・読めないファイルがある（入れられた分の注入は続ける）
	}
	if !ok {
		return hookio.Result{}, nil
	}
	if mode == "session" {
		r := root(ev, e)
		kept := files[:0:0]
		for _, f := range files {
			if !ReadByAgentItself(ev.Agent, ev.AgentGuessed, r, f.path, f.text) {
				kept = append(kept, f)
			}
		}
		files = kept
	}
	text := injectSections(lang, files, mode, string(ev.Agent))
	if text == "" {
		return hookio.Result{}, nil
	}
	return hookio.Result{Context: text}, nil
}

// ruleFiles は rules のディレクトリの *.md を読む（ディレクトリが無ければ ok = false）。
// lang が EN なら、同じ名前が <ディレクトリ>/en/ にあればそちらを読む（無ければ正本の日本語）。
// failed は内部の失敗の語（指定したディレクトリが無い・一覧に出たファイルを読めない。無ければ ""）。
func ruleFiles(ev hookio.Event, e *Env, dirArg string, lang i18n.Lang) (out []ruleFile, ok bool, failed string) {
	dir := dirArg
	if dir == "" {
		dir = e.env("LOOPTRACK_LOOP_RULES_DIR")
	}
	if dir == "" {
		if d := filepath.Join(root(ev, e), ".claude", "rules", "looptrack-loop"); isDir(d) {
			dir = d
		}
	}
	if dir == "" {
		return embeddedRules(lang), true, ""
	}
	dir = e.abs(dir)
	if !isDir(dir) {
		return nil, false, "rules: dir_missing" // 引数か LOOPTRACK_LOOP_RULES_DIR で指した置き場が無い
	}
	for _, p := range globMD(dir) {
		name := filepath.Base(p)
		read := false
		for _, c := range RuleFilePaths(dir, name, lang) {
			t, err := readText(c)
			if err != nil {
				continue
			}
			out = append(out, ruleFile{name, t, c})
			read = true
			break
		}
		if !read {
			failed = "rules: read_failed" // 一覧に出た正本も訳も読めない
		}
	}
	return out, true, failed
}

// RuleFilePaths は rules のディレクトリ dir の name を読む順のパス（EN なら en/ の訳を先に、無ければ正本）。
// 導入の verify（internal/client/kitinit の verifyRules）が「hook がどの言語の本文を注入するか」を
// 同じ規則で知るために公開している（規則を 2 か所に書くと、片方だけが言語に追随せず誤判定になる）。
func RuleFilePaths(dir, name string, lang i18n.Lang) []string {
	if lang != i18n.JA {
		return []string{filepath.Join(dir, kit.LangDir, name), filepath.Join(dir, name)}
	}
	return []string{filepath.Join(dir, name)}
}

// ReadByAgentItself は、agent が rules のファイル（パス p・本文 text）を起動時に自分で全文読むか。読むなら session の節を注入しない。
// 読むのは Claude Code と Copilot で、配線の --agent で明示したとき（guessed でない）に限る。推しただけなら注入する側に倒す
// （読まない AI なら rules は届かない）。Codex は rules を読まない（AGENTS.md も既定の上限で切るので、注入でしか届かない節がある）。
// 起動時に読むのは <root>/.claude/rules/ の下の md で、frontmatter に paths: を持つファイルは対象のファイルを扱うときだけ読むので含めない。
// Copilot は frontmatter に applyTo: を持つファイルを本文として読まないことがあるので、それも含めない。kit に埋め込んだ rules（p が ""）も読まない。
// 導入の verify（internal/client/kitinit の verifyRules）が同じ規則で「注入されるはずの節」を数えるので公開している。
func ReadByAgentItself(agent hookio.Agent, guessed bool, root, p, text string) bool {
	var conditional []string
	switch agent {
	case hookio.ClaudeCode:
		conditional = []string{"paths:"}
	case hookio.Copilot:
		conditional = []string{"paths:", "applyTo:"}
	default:
		return false
	}
	if guessed || root == "" || p == "" {
		return false
	}
	if !underResolved(filepath.Join(root, ".claude", "rules"), p) {
		return false
	}
	return !conditionalRule(text, conditional)
}

// underResolved は p が base かその下か（そのままのパスで比べ、外なら symlink を解いて比べ直す）。
func underResolved(base, p string) bool {
	if under(filepath.Clean(p), base) {
		return true
	}
	rb, err1 := filepath.EvalSymlinks(base)
	rp, err2 := filepath.EvalSymlinks(p)
	return err1 == nil && err2 == nil && under(rp, rb)
}

// conditionalRule は rules の本文が frontmatter に keys のどれか（paths: など）を持つか（AI が起動時には全文を読まない形）。
func conditionalRule(text string, keys []string) bool {
	lines := splitlines(text)
	if len(lines) == 0 || trimSpace(lines[0]) != "---" {
		return false
	}
	for _, l := range lines[1:] {
		t := trimSpace(l)
		if t == "---" {
			return false
		}
		for _, k := range keys {
			if strings.HasPrefix(t, k) {
				return true
			}
		}
	}
	return false
}

// embeddedRules は kit に埋め込んだ kit/loop/rules/*.md（名前順。lang が EN なら en/ の訳を優先する）。
func embeddedRules(lang i18n.Lang) []ruleFile {
	var out []ruleFile
	for _, n := range kit.Names() { // 名前順
		rest, ok := strings.CutPrefix(n, "kit/loop/rules/")
		if !ok || strings.Contains(rest, "/") || strings.HasPrefix(rest, ".") || path.Ext(rest) != ".md" {
			continue // 訳（rules/en/…）は正本を見たときに ReadFileLang が拾う
		}
		b, err := kit.ReadFileLang(n, string(lang))
		if err != nil {
			continue
		}
		out = append(out, ruleFile{rest, decodeReplace(b), ""})
	}
	return out
}

// injectSections は rules の本文から mode（session / prompt）の印の付いた節を抜き出して、注入する文にする（無ければ ""）。
func injectSections(lang i18n.Lang, files []ruleFile, mode, agent string) string {
	var chunks []string
	for _, f := range files {
		for _, s := range InjectedSections(f.text, mode, agent) {
			if mode == "session" {
				chunks = append(chunks, fmt.Sprintf("■ %s（%s）\n%s", s.Heading, f.name, strings.Join(s.Body, "\n")))
				continue
			}
			var ne []string
			for _, l := range s.Body {
				if trimSpace(l) != "" {
					ne = append(ne, l)
				}
			}
			chunks = append(chunks, strings.Join(ne, "\n"))
		}
	}
	if len(chunks) == 0 {
		return ""
	}
	if mode == "session" {
		bar := strings.Repeat("=", 64)
		return fmt.Sprintf("%s\n%s\n%s\n%s\n%s", bar, i18n.T(lang, "loop.rules.header"), bar,
			strings.Join(chunks, "\n"+strings.Repeat("-", 64)+"\n"), bar)
	}
	return strings.Join(chunks, "\n")
}

// InjectedSection は印の付いた 1 節（見出しの階層・前後の空白を除いた見出し・本文の行）。
type InjectedSection struct {
	Level   int
	Heading string
	Body    []string
}

// InjectedSections は rules の本文 text から、見出しの直後（空行は飛ばす）に `<!-- looptrack:inject <mode> [AI…] -->` の
// 印がある節を、次の同じか上の階層の見出しまで抜き出す（mode は session / prompt。それ以外なら nil）。
// 印に AI の名前が並ぶ節は agent が含まれるときだけ返す。本文からは印の行と `---` の行を除き、前後の空行を落とす。
// 本文が空の節は返さない。hook の注入と、導入（internal/client/kitinit）が AGENTS.md に写す節が同じ規則で抜き出すよう公開している。
func InjectedSections(text, mode, agent string) []InjectedSection {
	marker := injectMarker[mode]
	if marker == nil {
		return nil
	}
	var out []InjectedSection
	lines := splitlines(text)
	fence := false
	i := 0
	for i < len(lines) {
		line := lines[i]
		if strings.HasPrefix(trimSpaceLeft(line), "```") {
			fence = !fence
		}
		var m []string
		if !fence {
			m = rulesHeading.FindStringSubmatch(line)
		}
		j := i + 1
		for m != nil && j < len(lines) && trimSpace(lines[j]) == "" {
			j++
		}
		var mk []string
		if m != nil && j < len(lines) {
			mk = marker.FindStringSubmatch(lines[j])
		}
		if mk != nil {
			if names := strings.Fields(mk[1]); len(names) > 0 && !contains(names, agent) {
				mk = nil // 印に AI の指定があり、今の AI が含まれない節は入れない（中身は読み飛ばさずに次を探す）
			}
		}
		if mk == nil {
			i++
			continue
		}
		level := len(m[1])
		var body []string
		k, inner := j+1, false
		for k < len(lines) {
			l := lines[k]
			if strings.HasPrefix(trimSpaceLeft(l), "```") {
				inner = !inner
			}
			if !inner {
				if h := rulesHeading.FindStringSubmatch(l); h != nil && len(h[1]) <= level {
					break
				}
			}
			if !injectAny.MatchString(l) && trimSpace(l) != "---" {
				body = append(body, l)
			}
			k++
		}
		for len(body) > 0 && trimSpace(body[0]) == "" {
			body = body[1:]
		}
		for len(body) > 0 && trimSpace(body[len(body)-1]) == "" {
			body = body[:len(body)-1]
		}
		if len(body) > 0 {
			out = append(out, InjectedSection{level, trimSpace(m[2]), body})
		}
		i = k
	}
	return out
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
