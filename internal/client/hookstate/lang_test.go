package hookstate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/i18n"
)

const (
	serverA = "https://a.example.invalid/lt"
	serverB = "https://b.example.invalid/lt"
)

// langEnv は一時ディレクトリだけを置き場にし、言語の環境変数を vars だけにした環境（実際の利用者の置き場に書かない）。
func langEnv(t *testing.T, vars map[string]string) env.Env {
	t.Helper()
	base := testEnv(t, "demo")
	m := map[string]string{}
	for _, k := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "APPDATA"} {
		m[k] = base.Get(k)
	}
	for k, v := range vars {
		m[k] = v
	}
	return env.FromMap(m)
}

// putLang はサーバ apiURL の写しに content を置く。
func putLang(t *testing.T, e env.Env, apiURL, content string) string {
	t.Helper()
	p := langPath(e, apiURL)
	if p == "" {
		t.Fatal("前提が崩れています: 置き場が決まらない")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLangOrder(t *testing.T) {
	for _, c := range []struct {
		name   string
		stored string // サーバ A の写しの中身（"-" なら写しを置かない）
		vars   map[string]string
		want   i18n.Lang
	}{
		{name: "写しも環境も無ければ EN", stored: "-", want: i18n.EN},
		{name: "環境が無ければ写しの ja", stored: "ja\n", want: i18n.JA},
		{name: "環境が無ければ写しの en", stored: "en", want: i18n.EN},
		{name: "LOOPTRACK_LANG=en は写しの ja より強い", stored: "ja", vars: map[string]string{"LOOPTRACK_LANG": "en"}, want: i18n.EN},
		{name: "LOOPTRACK_LANG=ja は写しの en より強い", stored: "en", vars: map[string]string{"LOOPTRACK_LANG": "ja"}, want: i18n.JA},
		{name: "写しの ja は LANG=en_US.UTF-8 より強い", stored: "ja", vars: map[string]string{"LANG": "en_US.UTF-8"}, want: i18n.JA},
		{name: "写しの ja は LANG=C.UTF-8 より強い", stored: "ja", vars: map[string]string{"LANG": "C.UTF-8"}, want: i18n.JA},
		{name: "写しの ja は LC_ALL=en_US.UTF-8 より強い", stored: "ja", vars: map[string]string{"LC_ALL": "en_US.UTF-8"}, want: i18n.JA},
		{name: "写しの en は LANG=ja_JP.UTF-8 より強い", stored: "en", vars: map[string]string{"LANG": "ja_JP.UTF-8"}, want: i18n.EN},
		{name: "写しが無ければ LANG=ja_JP.UTF-8 で JA", stored: "-", vars: map[string]string{"LANG": "ja_JP.UTF-8"}, want: i18n.JA},
		{name: "写しが無ければ LC_MESSAGES=ja_JP.UTF-8 で JA", stored: "-", vars: map[string]string{"LC_MESSAGES": "ja_JP.UTF-8"}, want: i18n.JA},
		{name: "壊れた写しは LANG=ja_JP.UTF-8 へ進む", stored: "japanese", vars: map[string]string{"LANG": "ja_JP.UTF-8"}, want: i18n.JA},
		{name: "壊れた写しは EN", stored: "japanese", want: i18n.EN},
		{name: "空の写しは EN", stored: "", want: i18n.EN},
		{name: "LOOPTRACK_API_URL が無ければ写しを引かない", stored: "ja", vars: map[string]string{"LOOPTRACK_API_URL": ""}, want: i18n.EN},
	} {
		t.Run(c.name, func(t *testing.T) {
			vars := map[string]string{"LOOPTRACK_API_URL": serverA}
			for k, v := range c.vars {
				vars[k] = v
			}
			e := langEnv(t, vars)
			if c.stored != "-" {
				putLang(t, e, serverA, c.stored)
			}
			if got := Lang(e); got != c.want {
				t.Errorf("Lang = %q（%q のはず）", got, c.want)
			}
		})
	}
}

// サーバ A に残した言語がサーバ B の hook に効かないこと。対照として、同じサーバ（末尾の / と /api/v1・
// scheme とホストの大文字小文字・既定のポートの違いを含む）なら効く。
func TestLangIsPerServer(t *testing.T) {
	home := langEnv(t, nil)
	at := func(url string) env.Env {
		return env.Overlay(home, map[string]string{"LOOPTRACK_API_URL": url})
	}
	SaveLang(home, serverA, i18n.JA)
	for _, url := range []string{serverA, serverA + "/", serverA + "/api/v1", "HTTPS://A.Example.Invalid:443/lt"} {
		if got := Lang(at(url)); got != i18n.JA {
			t.Fatalf("前提が崩れています: 同じサーバ %q で写しの ja が効かない（%q）", url, got)
		}
	}
	if got := Lang(at("https://a.example.invalid/LT")); got != i18n.EN {
		t.Errorf("パスの大文字小文字が違うサーバにサーバ A の ja が効いた（%q）", got)
	}
	if got := Lang(at(serverB)); got != i18n.EN {
		t.Errorf("サーバ B の hook にサーバ A の ja が効いた（%q）", got)
	}
	SaveLang(home, serverB, i18n.EN)
	if got := Lang(at(serverA)); got != i18n.JA {
		t.Errorf("サーバ B に en を残したらサーバ A の写しが変わった（%q）", got)
	}
}

func TestSaveLangWritesOnlyOnChange(t *testing.T) {
	e := langEnv(t, nil)
	if _, ok := StoredLang(e, serverA); ok {
		t.Fatal("前提が崩れています: 書く前から写しがある")
	}
	SaveLang(e, serverA, i18n.JA)
	if got, ok := StoredLang(e, serverA); !ok || got != i18n.JA {
		t.Fatalf("StoredLang = %q, %v（ja, true のはず）", got, ok)
	}
	p := langPath(e, serverA)
	if strings.Contains(p, "example") {
		t.Errorf("URL がそのままファイル名に入った: %s", p)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	SaveLang(e, serverA, i18n.JA) // 同じ値なら書かない
	if st, err := os.Stat(p); err != nil || !st.ModTime().Equal(old) {
		t.Fatalf("同じ値で書き直した（更新時刻 %v・%v のはず）: %v", st.ModTime(), old, err)
	}
	SaveLang(e, serverA, i18n.EN) // 変わったら書く
	if got, _ := StoredLang(e, serverA); got != i18n.EN {
		t.Fatalf("StoredLang = %q（en のはず）", got)
	}
	SaveLang(e, serverA, i18n.Lang("fr")) // 知らない語は書かない
	if b, _ := os.ReadFile(p); string(b) != "en\n" {
		t.Fatalf("中身 %q（en のまま・言語の語だけのはず）", b)
	}
	SaveLang(e, "", i18n.JA) // 接続先が無ければ書かない
	if _, ok := StoredLang(e, ""); ok {
		t.Fatal("接続先が無いのに写しが読めた")
	}
}

// quickLang は Lang を 2 秒の締切つきで呼ぶ（読み取りで止まったら失敗にする）。
func quickLang(t *testing.T, e env.Env) i18n.Lang {
	t.Helper()
	done := make(chan i18n.Lang, 1)
	go func() { done <- Lang(e) }()
	select {
	case got := <-done:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("Lang が 2 秒たっても戻らない（写しの読み取りで止まっている）")
	}
	return ""
}

// 通常のファイルでない写しと大きい写しは読まずに EN に落ちる。対照として、同じ置き場の通常の小さいファイルは読む。
func TestStoredLangRejectsNonRegular(t *testing.T) {
	e := langEnv(t, map[string]string{"LOOPTRACK_API_URL": serverA})
	p := putLang(t, e, serverA, "ja\n")
	if got := quickLang(t, e); got != i18n.JA {
		t.Fatalf("前提が崩れています: 通常の写しの ja が効かない（%q）", got)
	}
	if err := os.WriteFile(p, []byte("ja\n"+strings.Repeat(" ", 4096)), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := quickLang(t, e); got != i18n.EN {
		t.Errorf("大きい写しを読んだ（%q）", got)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := quickLang(t, e); got != i18n.EN {
		t.Errorf("ディレクトリの写しで EN にならない（%q）", got)
	}
}
