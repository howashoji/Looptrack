package kitinit

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/hook/loop"
	"github.com/howashoji/looptrack/kit"
)

// Claude Code は .claude/rules/ の下の md を階層ごと読むので、init は kit/loop の rules を導入時の言語の
// 本文 1 本だけ .claude/rules/looptrack-loop/<名前>.md に置き、en/ には置かない（両方を置くと両方が毎セッション文脈に入る）。

var loopRuleNames = []string{"background-process.md", "iteration-discipline.md", "output-discipline.md", "secrets-discipline.md", "working-discipline.md"}

func ruleDest(root, name string) string {
	return filepath.Join(root, "ws", ".claude", "rules", "looptrack-loop", name)
}

func ruleTrDest(root, name string) string {
	return filepath.Join(root, "ws", ".claude", "rules", "looptrack-loop", kit.LangDir, name)
}

// placedUnderRules は .claude/rules/ の下にあるファイルの一覧（.claude/rules/ からの相対パス・名前順）。
func placedUnderRules(t *testing.T, root string) []string {
	t.Helper()
	base := filepath.Join(root, "ws", ".claude", "rules")
	var out []string
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(base, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf(".claude/rules/ を読めない: %v", err)
	}
	sort.Strings(out)
	return out
}

// 日本語でも英語でも、.claude/rules/ の下に置かれるのは正本の位置の 5 本だけで、本文は導入時の言語のもの。
// 「en/ が置かれない」の対照として、置かれる側（正本の位置の 5 本）が言語ごとに違う本文で実在することを同じテストで確かめる。
func TestRulesPlacedInInstallLanguageOnly(t *testing.T) {
	var want []string
	for _, n := range loopRuleNames {
		want = append(want, "looptrack-loop/"+n)
	}
	for _, lang := range []string{"ja", "en"} {
		t.Run(lang, func(t *testing.T) {
			root := newRoot(t)
			initLang(t, root, lang, "--loop")
			got := placedUnderRules(t, root)
			if strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf(".claude/rules/ の下のファイルが違う:\n got %q\nwant %q", got, want)
			}
			for _, n := range loopRuleNames {
				src := "kit/loop/rules/" + n
				ja, en := kitBody(t, src), kitBody(t, kit.TranslatedName(src))
				if ja == en {
					t.Fatalf("%s: kit の日英の本文が同じ（前提が崩れています）", n)
				}
				body := ja
				if lang == "en" {
					body = en
				}
				if got := read(t, ruleDest(root, n)); got != body {
					t.Errorf("%s: 置かれた本文が %s の本文と違う", n, lang)
				}
			}
			if _, err := os.Lstat(filepath.Dir(ruleTrDest(root, loopRuleNames[0]))); !os.IsNotExist(err) {
				t.Errorf("en/ が置かれている（%v）", err)
			}
		})
	}
}

// 以前の init が置いた en/（kit の訳そのまま）は打ち直しで片付き、手で変えた訳は残して注意を出す。
func TestRulesTranslationCleanedOnReinit(t *testing.T) {
	root := newRoot(t)
	initLang(t, root, "ja", "--loop")
	// 以前の init の形を再現する: kit の en/ をそのまま置く
	for _, n := range loopRuleNames {
		write(t, ruleTrDest(root, n), kitBody(t, kit.TranslatedName("kit/loop/rules/"+n)))
	}
	// 手で変えたもの（残る側の対照）
	hand := kitBody(t, "kit/loop/rules/en/output-discipline.md") + "\nlocal note\n"
	write(t, ruleTrDest(root, "output-discipline.md"), hand)

	r := initLang(t, root, "ja", "--loop")
	for _, n := range loopRuleNames {
		if n == "output-discipline.md" {
			continue
		}
		if _, err := os.Lstat(ruleTrDest(root, n)); !os.IsNotExist(err) {
			t.Errorf("%s: 以前の init の en/ の訳が残っている（%v）", n, err)
		}
	}
	if got := read(t, ruleTrDest(root, "output-discipline.md")); got != hand {
		t.Errorf("手で変えた en/ の訳が変わった")
	}
	if !strings.Contains(r.stdout, ".claude/rules/looptrack-loop/en/output-discipline.md") {
		t.Errorf("手で変えた訳を残した注意が出ない:\n%s", r.stdout)
	}
	// 正本の位置の日本語は置かれたまま（片付けの対照）
	for _, n := range loopRuleNames {
		if got := read(t, ruleDest(root, n)); got != kitBody(t, "kit/loop/rules/"+n) {
			t.Errorf("%s: 正本の位置の日本語が変わった", n)
		}
	}
}

// 言語を切り替えて打ち直すと、正本の位置の本文が入れ替わる（前の言語の本文を「手で変えたもの」と取り違えない）。
func TestRulesLanguageSwitchOnReinit(t *testing.T) {
	root := newRoot(t)
	initLang(t, root, "ja", "--loop")
	initLang(t, root, "en", "--loop")
	for _, n := range loopRuleNames {
		if got := read(t, ruleDest(root, n)); got != kitBody(t, "kit/loop/rules/en/"+n) {
			t.Errorf("%s: ja → en の打ち直しで英語に入れ替わらない", n)
		}
	}
	initLang(t, root, "ja", "--loop")
	for _, n := range loopRuleNames {
		if got := read(t, ruleDest(root, n)); got != kitBody(t, "kit/loop/rules/"+n) {
			t.Errorf("%s: en → ja の打ち直しで日本語に戻らない", n)
		}
	}
}

// 片方の言語だけが置かれた導入先では、hook は求められた言語にかかわらず置かれている本文を注入する。
// 対照として、置かれた言語と同じ言語を求めたときも同じ本文が入ることを確かめる。
// Claude Code は .claude/rules/ の rules を自分で全文読むので hook が注入しない。注入する Codex で確かめる。
func TestRulesHookInjectsPlacedLanguage(t *testing.T) {
	for _, tc := range []struct{ install, ask, want, notWant string }{
		{"en", "ja", "Discipline for all work", "全作業共通の規律"},
		{"en", "en", "Discipline for all work", "全作業共通の規律"},
		{"ja", "en", "全作業共通の規律", "Discipline for all work"},
		{"ja", "ja", "全作業共通の規律", "Discipline for all work"},
	} {
		t.Run(tc.install+"-"+tc.ask, func(t *testing.T) {
			root := newRoot(t)
			initLang(t, root, tc.install, "--loop")
			ws := filepath.Join(root, "ws")
			vars := map[string]string{"CLAUDE_PROJECT_DIR": ws, "LOOPTRACK_LANG": tc.ask}
			input, _ := json.Marshal(map[string]string{"session_id": "t", "hook_event_name": "SessionStart", "cwd": ws, "source": "startup"})
			var out, errb bytes.Buffer
			code := loop.Main(context.Background(), "session-start-rules", []string{"--agent", "codex"}, bytes.NewReader(input), &out, &errb,
				&loop.Env{Getenv: func(k string) string { return vars[k] }, Getwd: func() string { return ws }})
			text := collectStrings(out.Bytes())
			if code != 0 || !strings.Contains(text, tc.want) {
				t.Errorf("注入に %q が無い（code %d）:\n%s%s", tc.want, code, text, errb.String())
			}
			if strings.Contains(text, tc.notWant) {
				t.Errorf("置かれていない言語の %q が注入された", tc.notWant)
			}
		})
	}
}

// --remove-loop は、英語で置いた rules（正本の位置）も、以前の init が置いた en/ の訳も消す。
func TestRemoveLoopClearsRulesInEitherLanguage(t *testing.T) {
	for _, lang := range []string{"en", "ja"} {
		t.Run(lang, func(t *testing.T) {
			root := newRoot(t)
			initLang(t, root, lang, "--loop")
			if _, err := os.Lstat(ruleDest(root, "working-discipline.md")); err != nil {
				t.Fatalf("導入の後に rules が無い（前提が崩れています）: %v", err)
			}
			write(t, ruleTrDest(root, "working-discipline.md"), kitBody(t, "kit/loop/rules/en/working-discipline.md"))
			stubs(t, true)
			r := runInitIn(t, root, "", map[string]string{"LOOPTRACK_LANG": lang}, "--url", fakeURL, "--remove-loop")
			if r.code != 0 {
				t.Fatalf("--remove-loop が失敗: %d\n%s%s", r.code, r.stdout, r.stderr)
			}
			for _, n := range loopRuleNames {
				if _, err := os.Lstat(ruleDest(root, n)); !os.IsNotExist(err) {
					t.Errorf("%s: --remove-loop の後に残っている（%v）\n%s", n, err, r.stdout)
				}
			}
			if _, err := os.Lstat(ruleTrDest(root, "working-discipline.md")); !os.IsNotExist(err) {
				t.Errorf("--remove-loop の後に en/ の訳が残っている（%v）", err)
			}
		})
	}
}
