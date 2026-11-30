package core

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/i18n"
)

// core の hook も、言語の環境変数（LOOPTRACK_LANG）が無ければ CLI の残したサーバの表示の言語で文面を決めること。
// 見るのは looptrack issue-freshness の使い方の文面（Env.lang() で描く）。LANG=C.UTF-8 は写しより弱い。
// 対照として、写しを残していないサーバに向けたときと LOOPTRACK_LANG=en のときは英語になる。
func TestCoreLangFromStoredServerLang(t *testing.T) {
	const serverA, serverB = "https://a.example.invalid/lt", "https://b.example.invalid/lt"
	home := t.TempDir()
	base := map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": home + "/xdg", "APPDATA": home + "/appdata", "LANG": "C.UTF-8"}
	hookstate.SaveLang(env.FromMap(base), serverA, i18n.JA)
	usage := func(extra map[string]string) string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		vars := env.FromMap(m)
		var out, errb bytes.Buffer
		FreshnessMain(context.Background(), nil, strings.NewReader(""), &out, &errb, &Env{Vars: &vars, Getwd: func() string { return home }})
		return errb.String()
	}
	for _, c := range []struct {
		name  string
		extra map[string]string
		want  string
	}{
		{name: "写しの ja で日本語", extra: map[string]string{"LOOPTRACK_API_URL": serverA}, want: "使い方:"},
		{name: "写しの無いサーバは英語", extra: map[string]string{"LOOPTRACK_API_URL": serverB}, want: "Usage:"},
		{name: "LOOPTRACK_LANG=en は写しより強い", extra: map[string]string{"LOOPTRACK_API_URL": serverA, "LOOPTRACK_LANG": "en"}, want: "Usage:"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := usage(c.extra); !strings.HasPrefix(got, c.want) {
				t.Errorf("文面 %q（%q で始まるはず）", got, c.want)
			}
		})
	}
}
