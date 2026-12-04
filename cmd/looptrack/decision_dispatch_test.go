package main

import (
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/cli"
	"github.com/howashoji/looptrack/internal/client/env"
)

// TestRunDispatchesDecision は、main の振り分け（run）が `looptrack decision` を判断の依頼のサブコマンドへ渡し、
// 回答のサブコマンドを持たないことを確かめる（回答は Web の画面で回答者の本人だけが行う）。
// 振り分けの名前を取り違えると「知らないサブコマンド」で止まる（対照: 本当に知らない名前はそう出る）。
func TestRunDispatchesDecision(t *testing.T) {
	vars := map[string]string{"LOOPTRACK_LANG": "ja"}
	runIt := func(args ...string) (int, string) {
		var out, errb strings.Builder
		code := run(args, cli.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, env.FromMap(vars))
		return code, out.String() + errb.String()
	}
	if code, text := runIt("no-such-subcommand-xyz"); code == 0 || !strings.Contains(text, "知らないサブコマンドです") {
		t.Fatalf("前提が崩れています（知らない名前の扱い）: %d %q", code, text)
	}
	code, text := runIt("decision", "-h")
	if code != 0 || strings.Contains(text, "知らないサブコマンドです") || !strings.Contains(text, "{ask,list,show,withdraw}") {
		t.Fatalf("decision が振り分けられていません: %d %q", code, text)
	}
	if code, text := runIt("decision", "answer", "1"); code != 2 || !strings.Contains(text, "invalid choice") {
		t.Fatalf("decision answer が拒まれていません: %d %q", code, text)
	}
	if code, text := runIt("help"); code != 0 || !strings.Contains(text, "decision ask|list|show|withdraw") {
		t.Fatalf("使い方に decision がありません: %d %q", code, text)
	}
}
