package kitinit

import (
	"path/filepath"
	"testing"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/kit"
)

// init が置く rules と skill の言語は、hook が文面の言語を決めるのと同じ順（hookstate.Lang）で、この導入の接続先について決まる:
// LOOPTRACK_LANG → そのサーバについて CLI が残した表示の言語 → LC_ALL・LC_MESSAGES・LANG → 英語。
// 言語の環境変数の無い端末（デスクトップアプリから起動したセッション）で、hook の文面と置いた rules の言語が割れないようにする。
func TestInstallLanguageFollowsStoredServerLang(t *testing.T) {
	for _, tc := range []struct {
		name     string
		lang     string // LOOPTRACK_LANG（"" は指定なし）
		storedAt string // 写しを残すサーバ（"" は残さない）
		want     i18n.Lang
	}{
		{name: "言語の環境変数なし・接続先の写しが ja なら日本語", storedAt: fakeURL, want: i18n.JA},
		{name: "写しが無ければ英語（対照）", want: i18n.EN},
		{name: "LOOPTRACK_LANG=en は写しの ja より強い", lang: "en", storedAt: fakeURL, want: i18n.EN},
		{name: "別のサーバの写しの ja は効かない", storedAt: "https://other.example.invalid/lt", want: i18n.EN},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubs(t, true)
			root := newRoot(t)
			home := filepath.Join(root, "home")
			if tc.storedAt != "" {
				// runInitIn と同じ置き場（一時の HOME・XDG_CONFIG_HOME）に、CLI が残すのと同じ関数で写しを残す
				e := env.FromMap(map[string]string{"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"), "APPDATA": home, "USERPROFILE": home})
				hookstate.SaveLang(e, tc.storedAt, i18n.JA)
				if got, ok := hookstate.StoredLang(e, tc.storedAt); !ok || got != i18n.JA {
					t.Fatalf("前提が崩れています: 写しが残らない（%q, %v）", got, ok)
				}
			}
			r := runInitIn(t, root, "", map[string]string{"LOOPTRACK_LANG": tc.lang},
				"--url", fakeURL, "--project", "demo", "--agent", "claude-code", "--loop")
			if r.code != 0 {
				t.Fatalf("init が失敗: %d\n%s%s", r.code, r.stdout, r.stderr)
			}
			for _, n := range loopRuleNames {
				src := "kit/loop/rules/" + n
				want := kitBody(t, src)
				if tc.want == i18n.EN {
					want = kitBody(t, kit.TranslatedName(src))
				}
				if got := read(t, ruleDest(root, n)); got != want {
					t.Errorf("%s: 置かれた rules が %s の本文でない", n, tc.want)
				}
			}
			src := "kit/core/skills/issue/SKILL.md"
			want := kitBody(t, src)
			if tc.want == i18n.EN {
				want = kitBody(t, kit.TranslatedName(src))
			}
			if got := read(t, skillDest(root, "issue")); got != want {
				t.Errorf("skill issue が %s の本文でない", tc.want)
			}
		})
	}
}
