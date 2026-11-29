package hookio

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// TestRunFailureRecordsError は、本体が内部の失敗を控えた回（Result.Failure）の記録が error と控えの語になり、
// 出力と終了コードが控えの無い同じ Result と 1 バイトも変わらないこと。
// 止める判定（deny）が出た回は役割を果たしたので、判定の語と kind をそのまま残す。
// 対照: 控えの無い pass は既定で記録しない（置き場も作らない）。context は既定で記録しない。
func TestRunFailureRecordsError(t *testing.T) {
	cases := []struct {
		name         string
		r            Result
		wantDecision string // "" なら記録しない
		wantKind     string
	}{
		{"控えの無い pass は記録しない（対照）", Result{}, "", ""},
		{"控えの無い context は記録しない（対照）", Result{Context: "文脈", Kind: "x: ctx"}, "", ""},
		{"pass で控えたら error", Result{Failure: "x: read_failed"}, DecisionError, "x: read_failed"},
		{"context で控えたら error（出力は文脈のまま）", Result{Context: "文脈", Kind: "x: ctx", Failure: "x: read_failed"}, DecisionError, "x: read_failed"},
		{"systemMessage で控えたら error", Result{SystemMessage: "知らせ", Kind: "x: notice", Failure: "x: record_failed"}, DecisionError, "x: record_failed"},
		{"deny が出たら判定のまま", Result{Deny: "止める", Kind: "git-guard: reset_hard", Failure: "x: read_failed"}, DecisionDeny, "git-guard: reset_hard"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		path := filepath.Join(dir, "s", "hook-log.jsonl")
		var out, errb bytes.Buffer
		code := Run(strings.NewReader(logPreToolInput), &out, &errb, logRunOpts(t, "", path), func(Event) (Result, error) { return c.r, nil })
		// 控えを外した同じ Result の出力と比べる（記録の外は変わらない）
		plain := c.r
		plain.Failure = ""
		var pout, perr bytes.Buffer
		pcode := Run(strings.NewReader(logPreToolInput), &pout, &perr, logRunOpts(t, "0", filepath.Join(dir, "off", "hook-log.jsonl")),
			func(Event) (Result, error) { return plain, nil })
		if out.String() != pout.String() || errb.String() != perr.String() || code != pcode {
			t.Errorf("%s: 出力か終了コードが変わった: %q %q %d / %q %q %d", c.name, out.String(), errb.String(), code, pout.String(), perr.String(), pcode)
		}
		if c.wantDecision == "" {
			if _, err := os.Stat(filepath.Dir(path)); err == nil {
				t.Errorf("%s: 既定で記録しない判定なのに置き場ができた", c.name)
			}
			continue
		}
		lines := readLogLines(t, path)
		if len(lines) != 1 || lines[0]["decision"] != c.wantDecision || lines[0]["kind"] != c.wantKind {
			t.Errorf("%s: 記録 %v, want decision %q kind %q", c.name, lines, c.wantDecision, c.wantKind)
		}
	}
}

// TestNoteFailureKeepsFirst は、控えは最初の語だけを残し、並行に控えても壊れないこと（-race で見る）。
// 控えの無い ctx では何もしない（panic しない）。Failed は既に語があれば上書きしない。
func TestNoteFailureKeepsFirst(t *testing.T) {
	NoteFailure(context.Background(), "x: ignored") // 控えの無い ctx
	var none context.Context
	NoteFailure(none, "x: ignored") // nil の ctx も落ちない
	ctx, got := WithFailureNote(context.Background())
	if got() != "" {
		t.Fatal("前提が崩れています（控える前から語がある）")
	}
	NoteFailure(ctx, "")
	if got() != "" {
		t.Error("空の語を控えた")
	}
	child, cancel := context.WithCancel(ctx) // 本体は枠の ctx から作った ctx で控える
	defer cancel()
	NoteFailure(child, "a: first")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); NoteFailure(ctx, "b: later") }()
	}
	wg.Wait()
	if got() != "a: first" {
		t.Errorf("控え %q, want 最初の a: first", got())
	}
	if r := (Result{Failure: "a: x"}).Failed("b: y"); r.Failure != "a: x" {
		t.Errorf("Failed が既にある語を上書きした: %q", r.Failure)
	}
	if r := (Result{}).Failed(""); r.Failure != "" || !r.IsZero() {
		t.Errorf("空の語で Failed した Result が何もしない Result でない: %+v", r)
	}
	if !(Result{Failure: "a: x"}).IsZero() {
		t.Error("Failure だけの Result が何もしない Result でない（出力に出ない欄を見ている）")
	}
}
