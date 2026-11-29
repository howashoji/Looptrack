package hookio

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/domain"
)

// TestHookLogKeepsNoSecrets は、資格情報らしい文字列を含むコマンドを判定しても、記録に秘密が残らないこと。
// 秘密らしさの判定は、出力のマスク（domain.FindSecret・MaskSecretsCount）と同じ規則で見る。
// 対照として、入力そのものは同じ規則で秘密と判定されることを同じテストで確かめる（判定が死んでいたら意味が無い）。
func TestHookLogKeepsNoSecrets(t *testing.T) {
	// 合成の値（実在の資格情報ではない）
	secrets := []string{
		"Bearer abcdefghijklmnop0123456789",
		"token=tok_0123456789abcdef",
		"ghp_" + strings.Repeat("A1b2C3", 6),
		"sk-" + strings.Repeat("x9", 12),
		"AKIA" + "ABCDEFGHIJKLMNOP",
		"MYSQL_PWD=hunter2hunter2",
	}
	for _, s := range secrets {
		if _, ok := domain.FindSecret(s); !ok {
			t.Fatalf("前提が崩れています（%q が秘密と判定されない）", s)
		}
	}
	command := "curl -H 'Authorization: " + secrets[0] + "' https://example.invalid/?" + strings.Join(secrets[1:], " ")
	input := `{"hook_event_name":"PreToolUse","session_id":"sess-1","tool_name":"Bash","tool_input":{"command":` + quoteJSON(command) + `}}`
	if _, counts := domain.MaskSecretsCount(input); len(counts) < len(secrets) {
		t.Fatalf("前提が崩れています（入力の秘密の数え上げ %v）", counts)
	}
	path := filepath.Join(t.TempDir(), "hook-log.jsonl")
	h := func(Event) (Result, error) {
		return Result{Ask: "確かめる理由 " + command, Kind: "secrets: show .env"}, nil
	}
	if code := Run(strings.NewReader(input), &bytes.Buffer{}, &bytes.Buffer{}, logRunOpts(t, "1", path), h); code != 0 {
		t.Fatalf("exit %d", code)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(readLogLines(t, path)) != 1 {
		t.Fatalf("前提が崩れています（記録が 1 行でない）: %s", b)
	}
	if f, ok := domain.FindSecret(string(b)); ok {
		t.Errorf("記録に秘密らしい文字列が残った（%s）: %s", f.Label, b)
	}
	for _, s := range secrets {
		if strings.Contains(string(b), s) {
			t.Errorf("記録に %q が入った: %s", s, b)
		}
	}
	if strings.Contains(string(b), "curl") || strings.Contains(string(b), "確かめる理由") {
		t.Errorf("記録にコマンドか理由の文面が入った: %s", b)
	}
}

func quoteJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
