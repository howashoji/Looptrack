package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/store"
)

// プロジェクト別ルール irreversible: summary の応答の irreversible_commands で hook に届き（ルールなしでも空の並びで載る。読めないルールは別のテスト）、
// CLI の summary --json にも素通しで載り、guide の「このプロジェクトのルール」に文で出る。decision の既定は deny で返す。
func TestIrreversibleCommandsRule(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pr := e.project("ir")
	u := e.user("ir-ed", "editor-password-1", "member")
	store.SetMember(ctx, e.db, pr.ID, u.ID, "editor")
	h := e.apiAs(u)
	run := issueCLI(t, e, "ir", h.token, "LOOPTRACK_USAGE=0")

	commands := func(label string) []any {
		t.Helper()
		var res map[string]any
		h.json(200, "GET", "/projects/ir/summary", nil, &res)
		v, ok := res["irreversible_commands"].([]any)
		if !ok {
			t.Fatalf("%s: summary に irreversible_commands の並びが無い: %v", label, res["irreversible_commands"])
		}
		out := run("summary", "--limit", "0", "--json")
		var js map[string]any
		if out.code != 0 || json.Unmarshal([]byte(out.stdout), &js) != nil {
			t.Fatalf("%s: summary --json: %d %s %s", label, out.code, out.stdout, out.stderr)
		}
		a, _ := json.Marshal(v)
		b, _ := json.Marshal(js["irreversible_commands"])
		if string(a) != string(b) {
			t.Errorf("%s: summary --json の irreversible_commands が REST と違う: %s / %s", label, b, a)
		}
		return v
	}
	if got := commands("ルールなし"); len(got) != 0 {
		t.Errorf("ルールなしは空の並びのはず: %v", got)
	}
	if out := run("guide"); out.code != 0 || strings.Contains(out.stdout, "LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW") {
		t.Errorf("ルールなしの guide にルールの文が出た: %d\n%s", out.code, out.stdout)
	}

	if err := store.SetRules(ctx, e.db, pr.ID, []byte(`{"irreversible":[{"pattern":"^deploy/deploy\\.sh\\b","message":"m"},{"pattern":"^gh release create\\b","decision":"ask"},{"pattern":"^x\\b","decision":"deny"}]}`)); err != nil {
		t.Fatal(err)
	}
	got := commands("入")
	b, _ := json.Marshal(got)
	if want := `[{"decision":"deny","message":"m","pattern":"^deploy/deploy\\.sh\\b"},{"decision":"ask","message":"","pattern":"^gh release create\\b"},{"decision":"deny","message":"","pattern":"^x\\b"}]`; string(b) != want {
		t.Errorf("irreversible_commands:\n got %s\nwant %s", b, want)
	}
	if out := run("guide"); out.code != 0 || !strings.Contains(out.stdout, "LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW") || !strings.Contains(out.stdout, "（`irreversible`）") {
		t.Errorf("guide にルールの文が無い: %d %s\n%s", out.code, out.stderr, out.stdout)
	}
}

// ルールを読めないとき、summary は落ちずに irreversible_commands の欄そのものを返さない（空の並びは「ルールが無い」で、
// 手元の有効な写しを 0 件で上書きしてしまう）。CLI の summary --json にも欄が出ない。対照として、ルールが無いときは
// 空の並びが載ることを同じテストで見る。
func TestIrreversibleCommandsUnreadableRules(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pr := e.project("iu")
	u := e.user("iu-ed", "editor-password-1", "member")
	store.SetMember(ctx, e.db, pr.ID, u.ID, "editor")
	h := e.apiAs(u)
	run := issueCLI(t, e, "iu", h.token, "LOOPTRACK_USAGE=0")
	field := func() (any, bool, string) {
		t.Helper()
		var res map[string]any
		h.json(200, "GET", "/projects/iu/summary", nil, &res)
		v, ok := res["irreversible_commands"]
		out := run("summary", "--limit", "0", "--json")
		if out.code != 0 {
			t.Fatalf("summary --json: %d %s %s", out.code, out.stdout, out.stderr)
		}
		return v, ok, out.stdout
	}
	if v, ok, js := field(); !ok || !strings.Contains(js, `"irreversible_commands"`) {
		t.Fatalf("前提が崩れています（ルールが無いときに空の並びが無い）: %v %v %s", v, ok, js)
	} else if arr, _ := v.([]any); arr == nil || len(arr) != 0 {
		t.Fatalf("ルールが無いときは空の並び: %v", v)
	}
	if err := store.SetRules(ctx, e.db, pr.ID, []byte(`{"irreversible":[{"pattern":"("}]}`)); err != nil {
		t.Fatal(err)
	}
	if v, ok, js := field(); ok || strings.Contains(js, "irreversible_commands") {
		t.Errorf("読めないルールで欄が返りました: %v %s", v, js)
	}
}
