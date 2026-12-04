package main

import (
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/cli"
	"github.com/howashoji/looptrack/internal/client/env"
)

// TestRunDispatchesVCS は、main の振り分け（run）が `looptrack vcs` を PR・CI・マージの事実のサブコマンドへ渡し、
// 使い方の一覧にも載せていることを確かめる（対照: 本当に知らない名前は「知らないサブコマンド」で止まる）。言語は日英の両方で固定する。
func TestRunDispatchesVCS(t *testing.T) {
	runIt := func(lang string, args ...string) (int, string) {
		var out, errb strings.Builder
		code := run(args, cli.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, env.FromMap(map[string]string{"LOOPTRACK_LANG": lang}))
		return code, out.String() + errb.String()
	}
	if code, text := runIt("ja", "no-such-subcommand-xyz"); code == 0 || !strings.Contains(text, "知らないサブコマンドです") {
		t.Fatalf("前提が崩れています（知らない名前の扱い）: %d %q", code, text)
	}
	code, text := runIt("ja", "vcs", "-h")
	if code != 0 || strings.Contains(text, "知らないサブコマンドです") || !strings.Contains(text, "looptrack vcs") || !strings.Contains(text, "CI の結果を手で入れる経路はありません") {
		t.Fatalf("vcs が振り分けられていません: %d %q", code, text)
	}
	if code, text := runIt("en", "vcs", "-h"); code != 0 || !strings.Contains(text, "there is no way to enter a CI result by hand") {
		t.Fatalf("英語の説明が出ていません: %d %q", code, text)
	}
	if code, text := runIt("ja", "help"); code != 0 || !strings.Contains(text, "vcs sync|record|show") {
		t.Fatalf("使い方に vcs がありません: %d %q", code, text)
	}
	if code, text := runIt("en", "help"); code != 0 || !strings.Contains(text, "vcs sync|record|show ...") {
		t.Fatalf("英語の使い方に vcs がありません: %d %q", code, text)
	}
}
