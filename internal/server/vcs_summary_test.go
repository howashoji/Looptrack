package server

import (
	"context"
	"testing"

	"github.com/howashoji/looptrack/internal/store"
)

// summary の応答の vcs_facts は、プロジェクト別ルール vcs.facts が入のときだけ true で載る（既定の切と、切に戻したときは欄が無い）。
// kit/loop の hook はこの欄の写しで、PR・CI・マージの事実を読み直す子プロセスを起こすかを決める。
func TestSummaryVCSFactsOnlyWhenOn(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pr := e.project("vf")
	u := e.user("vf-ed", "editor-password-1", "member")
	store.SetMember(ctx, e.db, pr.ID, u.ID, "editor")
	h := e.apiAs(u)
	get := func() map[string]any {
		t.Helper()
		var res map[string]any
		h.json(200, "GET", "/projects/vf/summary", nil, &res)
		if _, ok := res["in_progress"]; !ok {
			t.Fatalf("前提が崩れています: summary の応答ではない: %v", res)
		}
		return res
	}
	if v, ok := get()["vcs_facts"]; ok {
		t.Errorf("既定（切）で vcs_facts が載った: %v", v)
	}
	if err := store.SetRules(ctx, e.db, pr.ID, []byte(`{"vcs":{"facts":true}}`)); err != nil {
		t.Fatal(err)
	}
	if v, ok := get()["vcs_facts"]; !ok || v != true {
		t.Errorf("入なのに vcs_facts が true で載らない: %v %v", v, ok)
	}
	if err := store.SetRules(ctx, e.db, pr.ID, []byte(`{"vcs":{"facts":false}}`)); err != nil {
		t.Fatal(err)
	}
	if v, ok := get()["vcs_facts"]; ok {
		t.Errorf("切に戻したのに vcs_facts が載った: %v", v)
	}
}
