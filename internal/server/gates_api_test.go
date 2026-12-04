package server

import (
	"context"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/store"
)

// 工程の型ごとのゲート: summary の in_progress の own_session の項目に gate_pending が載り（hook が承認の前の編集を止める材料）、
// REST の Done は 422 で拒まれて文面に次の行動が出る。ゲートの無いプロジェクトでは印も拒否も出ない（同じテストの対照）。
func TestGatesSummaryAndStatus(t *testing.T) {
	l := newLoopsEnv(t)
	l.ed.header["X-Looptrack-Session"] = "s-G"
	id := l.create("ゲートの作業", map[string]any{"type": "task"})
	l.status(id, "In Progress")
	pending := func() map[string]any {
		t.Helper()
		var res struct {
			InProgress []map[string]any `json:"in_progress"`
		}
		l.ed.json(200, "GET", "/projects/"+l.pr.Slug+"/summary", nil, &res)
		for _, it := range res.InProgress {
			if it["id"] == id {
				g, _ := it["gate_pending"].(map[string]any)
				return g
			}
		}
		t.Fatalf("summary に %s が無い: %v", id, res.InProgress)
		return nil
	}
	if g := pending(); g != nil {
		t.Errorf("ゲートの無いプロジェクトで gate_pending: %v", g)
	}
	if err := store.SetRules(context.Background(), l.e.db, l.pr.ID, []byte(`{"decision":{"requests":true},"gates":{"enforce":true}}`)); err != nil {
		t.Fatal(err)
	}
	if g := pending(); g == nil || g["flow"] != "feature" || g["stage"] != "design" {
		t.Errorf("ゲートの入ったプロジェクトの gate_pending: %v", g)
	}
	var rej struct {
		Error struct {
			Message string `json:"message"`
			Rule    string `json:"rule"`
		} `json:"error"`
	}
	l.ed.json(422, "POST", "/issues/"+id+"/status", map[string]any{"status": "Done"}, &rej)
	if rej.Error.Rule != "gate_stages_required" || !strings.Contains(rej.Error.Message, "looptrack decision ask "+id) {
		t.Errorf("拒否の文面に次の行動が無い: %+v", rej)
	}
	if err := store.SetRules(context.Background(), l.e.db, l.pr.ID, nil); err != nil {
		t.Fatal(err)
	}
	l.status(id, "Done")
}
