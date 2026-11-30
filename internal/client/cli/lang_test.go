package cli

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/i18n"
)

// サーバが宣言した言語（Content-Language）を手元の描画に使うこと。
//
// 手元で組み立てる文面で見る（「エラー: 」/ 「Error: 」の接頭辞と「サーバエラー（HTTP 500）」の枠は
// CLI が対訳表から作る。サーバが返した本文はそのまま出るので、言語の証拠にならない）。

// langServer は、応答に Content-Language を付ける（contentLang が空なら付けない）サーバ。
// 本文は 500 のエラーにして、CLI が手元で組み立てる文面を出させる。
func langServer(t *testing.T, contentLang string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contentLang != "" {
			w.Header().Set("Content-Language", contentLang)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, `{"error":{"code":"boom","message":"body"}}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// runWithEnv は、与えた環境だけで looptrack issue を動かす（cli_test.go の run と違い、言語を勝手に足さない）。
func runWithEnv(t *testing.T, m map[string]string, args ...string) (int, string) {
	t.Helper()
	var out, errb bytes.Buffer
	m["HOME"] = t.TempDir()
	m["USERPROFILE"] = m["HOME"]
	m["CLAUDE_PROJECT_DIR"] = t.TempDir()
	code := Main(args, IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, env.FromMap(m))
	return code, errb.String()
}

func TestServerLangDrivesLocalOutput(t *testing.T) {
	for _, c := range []struct {
		name         string
		contentLang  string // サーバの宣言（空ならヘッダを返さない＝古いサーバ）
		looptrackEnv string // LOOPTRACK_LANG（空なら明示なし）
		osLang       string // LANG（端末の設定）
		wantPrefix   string
	}{
		{name: "明示なしならサーバの宣言が勝つ", contentLang: "ja", wantPrefix: "エラー: "},
		{name: "明示なしならサーバの宣言（英語）も勝つ", contentLang: "en", osLang: "ja_JP.UTF-8", wantPrefix: "Error: "},
		{name: "LOOPTRACK_LANG の明示は宣言より強い（en）", contentLang: "ja", looptrackEnv: "en", wantPrefix: "Error: "},
		{name: "LOOPTRACK_LANG の明示は宣言より強い（ja）", contentLang: "en", looptrackEnv: "ja", wantPrefix: "エラー: "},
		// 古いサーバ（ヘッダなし）。i18n.Parse の ok を捨てると、ここが英語に化ける
		{name: "宣言が無ければ端末の設定に倒れる", contentLang: "", osLang: "ja_JP.UTF-8", wantPrefix: "エラー: "},
		{name: "宣言が無く端末も英語なら英語", contentLang: "", osLang: "en_US.UTF-8", wantPrefix: "Error: "},
		// 読めない宣言も「宣言なし」と同じ扱い
		{name: "読めない宣言は無視して端末の設定へ", contentLang: "fr", osLang: "ja_JP.UTF-8", wantPrefix: "エラー: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := langServer(t, c.contentLang)
			m := map[string]string{"LOOPTRACK_API_URL": srv.URL + "/im", "LOOPTRACK_TOKEN": "imp_t", "LOOPTRACK_PROJECT": "demo"}
			if c.looptrackEnv != "" {
				m["LOOPTRACK_LANG"] = c.looptrackEnv
			}
			if c.osLang != "" {
				m["LANG"] = c.osLang
			}
			code, stderr := runWithEnv(t, m, "list")
			if code != 1 {
				t.Fatalf("終了コード %d（1 のはず）: %q", code, stderr)
			}
			if !strings.HasPrefix(stderr, c.wantPrefix) {
				t.Errorf("標準エラー %q（%q で始まるはず）", stderr, c.wantPrefix)
			}
		})
	}
}

// サーバが宣言した言語を、hook が読む写し（hookstate.StoredLang。接続先のサーバごと）に残すこと。LOOPTRACK_LANG の明示があれば残さない
// （useServerLang が配線しないので、環境が勝つ CLI の動作と同じ）。
func TestServerLangIsStoredForHooks(t *testing.T) {
	for _, c := range []struct {
		name         string
		contentLang  string
		looptrackEnv string
		want         i18n.Lang
		wantStored   bool
	}{
		{name: "宣言 ja を残す", contentLang: "ja", want: i18n.JA, wantStored: true},
		{name: "宣言 en を残す", contentLang: "en", want: i18n.EN, wantStored: true},
		{name: "宣言が無ければ残さない", contentLang: ""},
		{name: "LOOPTRACK_LANG の明示があれば残さない", contentLang: "ja", looptrackEnv: "en"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := langServer(t, c.contentLang)
			home := t.TempDir()
			m := map[string]string{"LOOPTRACK_API_URL": srv.URL + "/im", "LOOPTRACK_TOKEN": "imp_t", "LOOPTRACK_PROJECT": "demo",
				"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, "cfg"), "APPDATA": filepath.Join(home, "appdata")}
			if c.looptrackEnv != "" {
				m["LOOPTRACK_LANG"] = c.looptrackEnv
			}
			var out, errb bytes.Buffer
			e := env.FromMap(m)
			m["CLAUDE_PROJECT_DIR"] = t.TempDir()
			if code := Main([]string{"list"}, IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, env.FromMap(m)); code != 1 {
				t.Fatalf("終了コード %d（1 のはず）: %q", code, errb.String())
			}
			got, ok := hookstate.StoredLang(e, srv.URL+"/im")
			if ok != c.wantStored || (ok && got != c.want) {
				t.Errorf("StoredLang = %q, %v（%q, %v のはず）", got, ok, c.want, c.wantStored)
			}
			// 書いたのは接続先のサーバの写しだけ（別のサーバの hook には効かない）
			if _, other := hookstate.StoredLang(e, "https://other.example.invalid/im"); other {
				t.Error("接続先でないサーバの写しが書かれた")
			}
		})
	}
}

// login --url で接続先（LOOPTRACK_API_URL）と別のサーバへ要求を出したとき、そのサーバの宣言を接続先の写しに入れないこと。
// 対照として、同じ環境で接続先へ要求を出せば接続先の写しに入る。
func TestServerLangOfOtherServerIsNotStoredUnderBase(t *testing.T) {
	declA := langServer(t, "en") // 接続先
	declB := langServer(t, "ja") // login --url の先
	home := t.TempDir()
	m := map[string]string{"LOOPTRACK_API_URL": declA.URL + "/im", "LOOPTRACK_PROJECT": "demo",
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, "cfg"), "APPDATA": filepath.Join(home, "appdata"),
		"CLAUDE_PROJECT_DIR": t.TempDir()}
	e := env.FromMap(m)
	var out, errb bytes.Buffer
	code := Main([]string{"login", "--url", declB.URL + "/im"}, IO{Stdin: strings.NewReader("tok\n"), Stdout: &out, Stderr: &errb}, e)
	if code != 1 {
		t.Fatalf("終了コード %d（1 のはず）: %q", code, errb.String())
	}
	if !strings.HasPrefix(errb.String(), "エラー: ") {
		t.Fatalf("前提が崩れています: login の要求が --url のサーバ（ja を宣言）に届いていない: %q", errb.String())
	}
	if got, ok := hookstate.StoredLang(e, declA.URL+"/im"); ok {
		t.Errorf("--url のサーバの宣言が接続先の写しに入った（%q）", got)
	}
	m["LOOPTRACK_TOKEN"] = "imp_t"
	errb.Reset()
	if code := Main([]string{"list"}, IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, env.FromMap(m)); code != 1 {
		t.Fatalf("終了コード %d（1 のはず）: %q", code, errb.String())
	}
	if got, ok := hookstate.StoredLang(e, declA.URL+"/im"); !ok || got != i18n.EN {
		t.Errorf("前提が崩れています: 接続先への要求の宣言が接続先の写しに入らない（%q, %v）", got, ok)
	}
}
