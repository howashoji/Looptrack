package usagesnap

// 作業名（指示文の先頭 44 文字・segments[].label）を送るかの判定（以前の CLI（1.0.0 より前）と同じ規則）。
//
//   - 送るのは「利用者の LOOPTRACK_USAGE_SEND_PROMPTS が "0"（前後の空白を除く）でない」かつ「プロジェクトについて覚えた send_prompts が true」
//     のときだけ。1・未設定・その他の値はルールに従う。
//   - 覚える値は POST /projects/{slug}/usage の応答の send_prompts（bool でなければ何もしない＝古いサーバ）。
//     プロジェクト（API の URL（末尾の / と /api/v1 を除く）+ slug）ごとに 1 ファイル（中身は "1" / "0"）。
//     API の URL かプロジェクトが無ければ覚えず、送らない。
//
// 置き場（internal/client/cred と同じ）: $XDG_CONFIG_HOME（無ければ ~/.config）/looptrack/usage-send-prompts/<key>
// （Windows は %APPDATA%\looptrack\…）。以前の CLI（1.0.0 より前）の置き場は読まない。

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/howashoji/looptrack/internal/client/cred"
	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
)

const sendPromptsDir = "usage-send-prompts"

// ProjectKey はプロジェクト（API の URL（前後の空白・末尾の / と /api/v1 を除く）+ slug）ごとの鍵（16 進 32 桁）。
// 作業名を送るかの記録と、送れなかった payload の置き場（SpoolDir）がこの鍵でプロジェクトを分ける。
// API の URL かプロジェクトが無ければ ""。
func ProjectKey(apiURL, project string) string {
	base := serverBase(apiURL)
	project = trimSpace(project)
	if base == "" || project == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(base + "|" + project))
	return hex.EncodeToString(sum[:])[:32]
}

// ServerKey はサーバ（API の URL）ごとの鍵（16 進 32 桁）。API の URL が無ければ ""。
// 利用者ごとの設定をサーバで分けて手元に残す置き場（hook が読む表示の言語の写し）が使い、書く側と読む側がどちらもこれを通る。
// ProjectKey と同じく前後の空白・末尾の / と /api/v1 を除いたうえで、同じサーバを指す綴りをそろえる
// （serverCanonical。scheme とホストの大文字小文字・既定のポート）。パスの大文字小文字は区別したまま。
// ProjectKey にはこのそろえ方を入れない（鍵が変わると、既に書いた送信待ちの置き場などが読めなくなる）。
func ServerKey(apiURL string) string {
	base := serverCanonical(serverBase(apiURL))
	if base == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(base))
	return hex.EncodeToString(sum[:])[:32]
}

// serverCanonical は URL の scheme とホストを小文字にし、既定のポート（http の 80・https の 443）を落とす。
// URL として読めない・scheme かホストが無いときは、受け取った文字列のまま返す。
func serverCanonical(base string) string {
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return base
	}
	u.Scheme = strings.ToLower(u.Scheme)
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]" // IPv6 の literal
	}
	if port != "" {
		host += ":" + port
	}
	u.Host = host
	return u.String()
}

// serverBase は鍵を作る前の API の URL の正規化（ProjectKey と ServerKey で同じ規則にする）。
func serverBase(apiURL string) string {
	return strings.TrimSuffix(strings.TrimRight(trimSpace(apiURL), "/"), "/api/v1")
}

// sendPromptsFile は覚えた値のファイル。API の URL かプロジェクトが無ければ ""。
func sendPromptsFile(o Options) string {
	base, _ := o.Env.Setting(env.APIURL)
	project, _ := o.Env.Setting(env.Project)
	key := ProjectKey(base, project)
	if key == "" {
		return ""
	}
	return filepath.Join(o.configDir(), sendPromptsDir, key)
}

// configDir は覚えた値を置く looptrack の置き場（Windows は %APPDATA%\looptrack、他は $XDG_CONFIG_HOME（無ければ ~/.config）/looptrack）。
func (o Options) configDir() string {
	if runtime.GOOS == "windows" {
		appdata := o.Env.Get("APPDATA")
		if appdata == "" {
			appdata = filepath.Join(o.home(), "AppData", "Roaming")
		}
		return filepath.Join(appdata, cred.AppDir)
	}
	cfg := o.Env.Get("XDG_CONFIG_HOME")
	if cfg == "" {
		cfg = filepath.Join(o.home(), ".config")
	}
	return filepath.Join(cfg, cred.AppDir)
}

// SendPromptsAllowed は作業名を送ってよいか（send_prompts_allowed）。
func SendPromptsAllowed(o Options) bool {
	v, _ := o.Env.Setting("USAGE_SEND_PROMPTS")
	if trimSpace(v) == "0" {
		return false
	}
	p := sendPromptsFile(o)
	if p == "" {
		return false
	}
	b, err := os.ReadFile(p)
	return err == nil && trimSpace(string(b)) == "1"
}

// RememberSendPrompts は POST /usage の応答の send_prompts（プロジェクト別ルール usage.send_prompts）を覚える
// （remember_send_prompts）。応答が *jsonorder.Object か map[string]any で send_prompts が bool のときだけ。
// T4（usage attach）・T9（usage_hook の送信）が送信の成功のたびに呼ぶ。書けなくてもエラーにしない。
func RememberSendPrompts(res any, o Options) {
	var v any
	switch r := res.(type) {
	case *jsonorder.Object:
		v, _ = r.Get("send_prompts")
	case map[string]any:
		v = r["send_prompts"]
	default:
		return
	}
	b, ok := v.(bool)
	if !ok {
		return
	}
	content := "0"
	if b {
		content = "1"
	}
	p := sendPromptsFile(o)
	if p == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	_ = os.WriteFile(p, []byte(content), 0o644)
}
