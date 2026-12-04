package kitinit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/hook/loop"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/kit"
)

// TestInjectSectionsMatchHook は、AGENTS.md に写す節（loop.InjectedSections）と、hook（session-start-rules）が注入する節が
// 見出しも本文も一致することを確かめる。
//
// TestInitGolden は AGENTS.md の本文をマスクしているので、2 つがずれても golden は黙って通る。
// そこで kit の実際の rules（日英）と、境目になりやすい形を集めた本文を入力にして、hook の出力の全文と
// AGENTS.md に写す節から組み立てた全文を突き合わせる。
func TestInjectSectionsMatchHook(t *testing.T) {
	type file struct{ name, text string }
	kitRules := func(lang i18n.Lang) []file {
		var out []file
		for _, n := range kit.Names() {
			rest, ok := strings.CutPrefix(n, "kit/loop/rules/")
			if !ok || strings.Contains(rest, "/") || filepath.Ext(rest) != ".md" {
				continue
			}
			b, err := kit.ReadFileLang(n, string(lang))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, file{rest, string(b)})
		}
		if len(out) == 0 {
			t.Fatal("前提が崩れています: kit/loop/rules の md が 1 つも無い")
		}
		return out
	}
	// 境目の形: フェンスの中の見出しと印・下の階層の見出し・印の前の空行・CRLF・全角空白・AI の指定・`---`・印だけの行
	edge := []file{{"edge.md", strings.Join([]string{
		"# 題",
		"",
		"## 要点",
		"",
		"<!-- looptrack:inject session -->",
		"- 1 行目",
		"---",
		"```",
		"## フェンスの中",
		"<!-- looptrack:inject session -->",
		"```",
		"### 下の階層",
		"- 下の本文",
		"",
		"##　全角の見出し\r",
		"<!-- looptrack:inject　session　codex -->\r",
		"- codex だけ\r",
		"## 空の節",
		"<!-- looptrack:inject session -->",
		"",
		"## 次",
		"<!-- looptrack:inject session claude-code copilot -->",
		"  - 字下げ ",
		"<!-- looptrack:inject prompt -->",
		"# 終わり",
		"<!-- looptrack:inject session -->",
		"本文",
		"",
	}, "\n")}}

	cases := []struct {
		name  string
		lang  i18n.Lang
		files []file
	}{
		{"kit-ja", i18n.JA, kitRules(i18n.JA)},
		{"kit-en", i18n.EN, kitRules(i18n.EN)},
		{"edge", i18n.JA, edge},
	}
	for _, tc := range cases {
		for _, agent := range []string{"claude-code", "codex", "copilot"} { // other は hook を配線しないので注入が無い
			t.Run(tc.name+"/"+agent, func(t *testing.T) {
				dir := t.TempDir()
				var chunks []string
				for _, f := range tc.files {
					if err := os.WriteFile(filepath.Join(dir, f.name), []byte(f.text), 0o644); err != nil {
						t.Fatal(err)
					}
					for _, s := range loop.InjectedSections(f.text, "session", agent) {
						chunks = append(chunks, fmt.Sprintf("■ %s（%s）\n%s", s.Heading, f.name, strings.Join(s.Body, "\n")))
					}
				}
				vars := map[string]string{"LOOPTRACK_LOOP_RULES_DIR": dir, "LOOPTRACK_LANG": string(tc.lang), "HOME": t.TempDir()}
				input, _ := json.Marshal(map[string]string{"session_id": "parity", "hook_event_name": "SessionStart", "cwd": dir, "source": "startup"})
				var out, errb bytes.Buffer
				loop.Main(context.Background(), "session-start-rules", []string{"--agent", agent}, bytes.NewReader(input), &out, &errb,
					&loop.Env{Getenv: func(k string) string { return vars[k] }, Getwd: func() string { return dir }})
				got := collectStrings(out.Bytes())
				if len(chunks) == 0 {
					if strings.Contains(got, "■ ") {
						t.Fatalf("写す節は 0 なのに hook が注入した:\n%s\nstderr: %s", got, errb.String())
					}
					return
				}
				bar := strings.Repeat("=", 64)
				want := fmt.Sprintf("%s\n%s\n%s\n%s\n%s", bar, i18n.T(tc.lang, "loop.rules.header"), bar,
					strings.Join(chunks, "\n"+strings.Repeat("-", 64)+"\n"), bar)
				if !strings.Contains(got, want) {
					t.Fatalf("hook の注入と AGENTS.md に写す節が一致しない\n--- hook\n%s\n--- AGENTS.md に写す節\n%s\nstderr: %s", got, want, errb.String())
				}
				// copilot は同じ文を 2 つの欄に出すので、一致した全文を除いた残りに節が無いことを見る
				if rest := strings.ReplaceAll(got, want, ""); strings.Contains(rest, "■ ") {
					t.Fatalf("AGENTS.md に写さない節を hook が注入した:\n%s", rest)
				}
			})
		}
	}
}
