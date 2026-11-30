package loop

import (
	"os"
	"path/filepath"
	"testing"

	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/i18n"
)

// hook が、CLI の残したサーバの表示の言語（looptrack の置き場の display-lang/<サーバの鍵>）で文面を決めること。
// hook を mainWith で実際に起動し、注入の本文の言語で見る。優先順は LOOPTRACK_LANG → 写し → LC_ALL・LC_MESSAGES・LANG → 英語。
//
// harness の既定（LOOPTRACK_LANG=ja）と親の LANG・LC_ALL を空で潰し、HOME と XDG_CONFIG_HOME を sandbox に向ける
// （実際の利用者の置き場の写しを読まない）。
func TestHookLangFromStoredServerLang(t *testing.T) {
	const serverA, serverB = "https://a.example.invalid/lt", "https://b.example.invalid/lt"
	homeVars := func(s *sandbox) map[string]string {
		return map[string]string{"HOME": s.p("home"), "USERPROFILE": s.p("home"), "XDG_CONFIG_HOME": s.p("xdg"), "APPDATA": s.p("appdata")}
	}
	prompt := func(extra map[string]string) func(s *sandbox) call {
		return func(s *sandbox) call {
			m := homeVars(s)
			for k, v := range map[string]string{"CLAUDE_PROJECT_DIR": s.p("none"), "LOOPTRACK_API_URL": serverA,
				"LOOPTRACK_LANG": "", "LC_ALL": "", "LC_MESSAGES": "", "LANG": ""} {
				m[k] = v
			}
			for k, v := range extra {
				m[k] = v
			}
			return call{hook: "user-prompt-rules", env: m, input: "{}"}
		}
	}
	store := func(lang i18n.Lang) func(s *sandbox) {
		return func(s *sandbox) { hookstate.SaveLang(clientenv.FromMap(homeVars(s)), serverA, lang) }
	}
	ja := []string{"[出力規律]", "[作業規律]"}
	en := []string{"[Output discipline]", "[Working discipline]"}
	scenario{name: "残した言語が無ければ端末の設定（対照）", steps: []step{
		{name: "写しなしは英語", mk: prompt(nil), want: wantContext("UserPromptSubmit", en, ja)},
		{name: "写しなしで LANG=ja_JP.UTF-8 は日本語", mk: prompt(map[string]string{"LANG": "ja_JP.UTF-8"}), want: wantContext("UserPromptSubmit", ja, en)},
	}}.run(t)
	scenario{name: "サーバ A に残した ja", setup: store(i18n.JA), steps: []step{
		{name: "環境変数なしは日本語", mk: prompt(nil), want: wantContext("UserPromptSubmit", ja, en)},
		{name: "LANG=en_US.UTF-8 より写しが強い", mk: prompt(map[string]string{"LANG": "en_US.UTF-8"}), want: wantContext("UserPromptSubmit", ja, en)},
		{name: "LOOPTRACK_LANG=en は写しより強い", mk: prompt(map[string]string{"LOOPTRACK_LANG": "en"}), want: wantContext("UserPromptSubmit", en, ja)},
		{name: "サーバ B の hook には効かない", mk: prompt(map[string]string{"LOOPTRACK_API_URL": serverB}), want: wantContext("UserPromptSubmit", en, ja)},
	}}.run(t)
	scenario{name: "壊れた写しは英語", setup: func(s *sandbox) {
		store(i18n.JA)(s)
		hits, _ := filepath.Glob(filepath.Join(s.p("xdg"), "looptrack", "display-lang", "*"))
		hits2, _ := filepath.Glob(filepath.Join(s.p("appdata"), "looptrack", "display-lang", "*"))
		hits = append(hits, hits2...)
		if len(hits) != 1 {
			s.t.Fatalf("前提が崩れています: 写しが 1 本でない: %v", hits)
		}
		if err := os.WriteFile(hits[0], []byte("fr\n"), 0o600); err != nil {
			s.t.Fatal(err)
		}
	}, steps: []step{
		{name: "読めない値", mk: prompt(nil), want: wantContext("UserPromptSubmit", en, ja)},
	}}.run(t)
}
