package hookstate

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
	"github.com/howashoji/looptrack/internal/i18n"
)

// langDir は、CLI がサーバの応答（Content-Language）から受け取った表示の言語の写しの置き場。
// 写しは display-lang/<usagesnap.ServerKey> の 1 ファイルで、中身は ja か en の 1 語だけ。
//
// 置き場は利用者ごとの looptrack の置き場（usagesnap.StateDir）で、作業ツリーでは分けない。
// 表示の言語はサーバの利用者ごとの設定なので、作業ツリーごとの鮮度ガードの器に置くと、
// git worktree add で作った作業ツリーのセッションが本体と別の言語になる（まだ CLI を 1 回も実行していない作業ツリーは英語のまま）。
// サーバ（API の URL）では分ける。別の言語のサーバに CLI を実行したとき、その言語がほかのサーバのプロジェクトの hook に効かないようにするため。
const langDir = "display-lang"

// maxLangFile は写しとして読む大きさの上限（言語の 1 語と改行で足りる）。
const maxLangFile = 16

func langPath(e env.Env, apiURL string) string {
	dir, key := usagesnap.StateDir(e), usagesnap.ServerKey(apiURL)
	if dir == "" || key == "" {
		return ""
	}
	return filepath.Join(dir, langDir, key)
}

// StoredLang はサーバ apiURL について残した表示の言語。
// ファイルが無い・通常のファイルでない（FIFO・ディレクトリ）・上限より大きい・ja と en のどちらでもないときは ok が false。
// 通常のファイルかを開く前に確かめる（FIFO を開くと書き手が来るまで戻らず、hook の持ち時間を越える）。
func StoredLang(e env.Env, apiURL string) (i18n.Lang, bool) {
	p := langPath(e, apiURL)
	if p == "" {
		return i18n.EN, false
	}
	st, err := os.Stat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxLangFile {
		return i18n.EN, false
	}
	f, err := os.Open(p)
	if err != nil {
		return i18n.EN, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxLangFile+1))
	if err != nil || len(b) > maxLangFile {
		return i18n.EN, false
	}
	switch strings.TrimSpace(string(b)) {
	case string(i18n.JA):
		return i18n.JA, true
	case string(i18n.EN):
		return i18n.EN, true
	}
	return i18n.EN, false
}

// SaveLang はサーバ apiURL から受け取った表示の言語を残す。同じ値が残っていれば書かない。
// 書けなくてもエラーにしない（CLI の動作を変えない）。
func SaveLang(e env.Env, apiURL string, lang i18n.Lang) {
	if lang != i18n.JA && lang != i18n.EN {
		return
	}
	if cur, ok := StoredLang(e, apiURL); ok && cur == lang {
		return
	}
	writeAtomic(langPath(e, apiURL), []byte(string(lang)+"\n"))
}

// Lang は hook が利用者に見せる文面の言語。CLI と同じ優先順にする:
// LOOPTRACK_LANG（利用者の明示）→ 環境の LOOPTRACK_API_URL のサーバについて残した表示の言語 →
// LC_ALL → LC_MESSAGES → LANG（i18n.FromEnv）→ EN。
// CLI もサーバの宣言を LOOPTRACK_LANG より弱く、端末の設定より強く扱う（cli の useServerLang）。
// 環境に LOOPTRACK_API_URL が無ければ写しを引かない（CLI もそのときは要求を出さず、端末の設定で決める）。
// core と loop の hook の両方がこれを呼ぶ（決め方を 1 か所に置く）。
func Lang(e env.Env) i18n.Lang {
	if lang, ok := i18n.Parse(e.Get("LOOPTRACK_LANG")); ok {
		return lang
	}
	if lang, ok := StoredLang(e, e.Value(env.APIURL)); ok {
		return lang
	}
	return i18n.FromEnv(e.Get)
}
