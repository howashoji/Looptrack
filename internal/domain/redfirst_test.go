package domain

import (
	"slices"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

func TestParseRulesRedFirstTypes(t *testing.T) {
	// 起きる側: 存在しない型は拒否する（綴り間違いで規則が黙って効かなくなるのを防ぐ）
	if _, err := ParseRules([]byte(`{"verify":{"require_red_first":true,"red_first_types":["bug","defect"]}}`)); err == nil ||
		!strings.Contains(i18n.Text(i18n.JA, err), "verify.red_first_types") {
		t.Fatalf("存在しない型が通った: %v", err)
	}
	// 起きない側: 実在の型・省略は通り、省略時は bug と test
	r, err := ParseRules([]byte(`{"verify":{"require_red_first":true,"red_first_types":["task"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.RedFirstTypes(); !slices.Equal(got, []string{"task"}) {
		t.Errorf("RedFirstTypes = %v", got)
	}
	r, err = ParseRules([]byte(`{"verify":{"require_red_first":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.RedFirstTypes(); !slices.Equal(got, []string{"bug", "test"}) {
		t.Errorf("省略時の RedFirstTypes = %v", got)
	}
	if !r.RequiresRedFirst("Done", "bug") || r.RequiresRedFirst("Done", "task") || r.RequiresRedFirst("Canceled", "bug") {
		t.Error("対象の型・状態の判定が違う")
	}
	// キーを設定していないルールでは効かない
	r, err = ParseRules([]byte(`{"verify":{"require_on_close":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	if r.RequiresRedFirst("Done", "bug") {
		t.Error("require_red_first を設定していないのに効いた")
	}
}

func TestRedFirstCommands(t *testing.T) {
	run := func(red bool, rs ...string) VerifyRun {
		v := VerifyRun{Red: red}
		for i := 0; i < len(rs); i += 2 {
			v.Results = append(v.Results, VerifyRunResult{Command: rs[i], Status: rs[i+1]})
		}
		return v
	}
	cmds := []string{"a", "b", "c"}
	for _, c := range []struct {
		name string
		runs []VerifyRun
		want []string
	}{
		{"先に赤・後に緑は数える", []VerifyRun{run(true, "a", "fail", "b", "ok", "c", "ok"), run(false, "a", "ok", "b", "ok", "c", "ok")}, []string{"a"}},
		{"timeout も赤", []VerifyRun{run(true, "a", "ok", "b", "timeout", "c", "ok"), run(false, "a", "ok", "b", "ok", "c", "ok")}, []string{"b"}},
		{"赤が緑より後にしか無いものは数えない", []VerifyRun{run(false, "a", "ok", "b", "ok", "c", "ok"), run(true, "a", "fail", "b", "ok", "c", "ok")}, nil},
		{"赤の記録の中の ok は赤ではない", []VerifyRun{run(true, "a", "fail", "b", "ok", "c", "ok"), run(false, "a", "fail", "b", "ok", "c", "ok")}, nil},
		{"skipped は赤ではない", []VerifyRun{run(true, "a", "skipped", "b", "ok", "c", "fail"), run(false, "a", "ok", "b", "ok", "c", "ok")}, []string{"c"}},
		{"赤の後の失敗の verify を挟んでも、後の成功で数える", []VerifyRun{run(true, "a", "fail"), run(false, "a", "fail"), run(false, "a", "ok")}, []string{"a"}},
		{"いまの節に無いコマンドの赤と緑は数えない", []VerifyRun{run(true, "old", "fail"), run(false, "old", "ok")}, nil},
		{"記録なし", nil, nil},
		{"赤の記録が無く、通常の記録で fail の後に ok", []VerifyRun{run(false, "a", "fail"), run(false, "a", "ok")}, nil},
		{"赤の記録で fail の後に、別の赤の記録で ok", []VerifyRun{run(true, "a", "fail"), run(true, "a", "ok")}, nil},
	} {
		if got := RedFirstCommands(cmds, c.runs); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCheckRedFirst(t *testing.T) {
	r, err := ParseRules([]byte(`{"verify":{"require_red_first":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	base := RedFirstCheck{ID: "ABC-0001", To: "Done", Type: "bug", HasCommands: true}
	// 起きる側: 対象の型で 1 行もそろっていなければ、上書きできる違反
	_, v := r.CheckRedFirst(i18n.JA, base)
	if v == nil || v.Rule != "verify_red_first_required" || !v.Overridable || !strings.Contains(v.Message, "looptrack issue verify ABC-0001 --expect-fail") {
		t.Fatalf("違反にならない・形が違う: %+v", v)
	}
	if _, v := r.CheckRedFirst(i18n.JA, RedFirstCheck{To: "Done", Type: "test", HasCommands: true, Creating: true}); v == nil || !v.Overridable {
		t.Errorf("起票の Done が通った: %+v", v)
	}
	// 理由付きの上書きで通り、Override を返す
	c := base
	c.OverrideReason = "利用者の指示"
	if o, v := r.CheckRedFirst(i18n.JA, c); v != nil || o == nil || o.Rule != "verify_red_first_required" || o.Reason != "利用者の指示" {
		t.Errorf("上書き: %+v %+v", o, v)
	}
	// 起きない側: そろっている・対象外の型・節なし・対象外の状態・ルールなし
	for name, c := range map[string]RedFirstCheck{
		"そろっている": {ID: "ABC-0001", To: "Done", Type: "bug", HasCommands: true, Satisfied: true},
		"対象外の型":  {ID: "ABC-0001", To: "Done", Type: "task", HasCommands: true},
		"節なし":    {ID: "ABC-0001", To: "Done", Type: "bug"},
		"対象外の状態": {ID: "ABC-0001", To: "Canceled", Type: "bug", HasCommands: true},
	} {
		if o, v := r.CheckRedFirst(i18n.JA, c); o != nil || v != nil {
			t.Errorf("%s: 判定された %+v %+v", name, o, v)
		}
	}
	var none *Rules
	if o, v := none.CheckRedFirst(i18n.JA, base); o != nil || v != nil {
		t.Errorf("ルールなしで判定された: %+v %+v", o, v)
	}
}
