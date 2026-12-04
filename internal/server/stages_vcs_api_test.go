package server

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/store"
)

// 工程の段階の CI・PR・マージの段を REST と MCP から: vcs.facts を入れたプロジェクトでは事実の行が根拠になり、要素は
// table（issue_vcs_events）・id・at・via・source を持つ。ほかの表の根拠には source が出ない。vcs.facts を切ると同じ行があっても
// available が false に戻る（対照）。文面を見る検査は日本語に固定する（timelinePostMember と mcpAs）。
func TestStagesRESTFromVCSFacts(t *testing.T) {
	s := newStagesEnv(t)
	if err := store.SetRules(context.Background(), s.db, s.on.ID, []byte(`{"stages":{"view":true},"vcs":{"facts":true},"verify":{"require_evidence":false}}`)); err != nil {
		t.Fatal(err)
	}
	id := s.create("stg", "task", "説明")
	var res struct {
		Facts []struct {
			EventIDs []int64 `json:"event_ids"`
		} `json:"facts"`
	}
	merge := map[string]any{"kind": "merge", "host": "github.com", "repo": "acme/app", "merge_sha": "abcdef1", "source": "git", "issue": id}
	s.ed.json(http.StatusOK, "POST", "/projects/stg/vcs/facts", map[string]any{"facts": []any{merge}}, &res)
	if len(res.Facts) != 1 || len(res.Facts[0].EventIDs) != 1 {
		t.Fatalf("送信の結果: %+v", res)
	}
	rowID := res.Facts[0].EventIDs[0]

	m := getRaw(t, s.ed, "/issues/"+id+"/stages")
	st := stageOf(t, m, "merge")
	evs, _ := st["evidence"].([]any)
	if st["available"] != true || st["passed"] != true || len(evs) != 1 {
		t.Fatalf("マージの段: %v", st)
	}
	ev := evs[0].(map[string]any)
	if ev["table"] != "issue_vcs_events" || ev["id"] != float64(rowID) || ev["source"] != "git" || ev["via"] != "api" || ev["at"] == "" {
		t.Errorf("マージの根拠: %v（行の id %d）", ev, rowID)
	}
	if ci := stageOf(t, m, "ci"); ci["available"] != true || ci["passed"] != false {
		t.Errorf("CI の行の無い CI の段: %v", ci)
	}

	mc := s.mcpAs(s.ed.token, map[string]string{"X-Looptrack-Project": "stg", "X-Looptrack-Session": "s-stg"})
	text, data := mc.call("issue_stages", map[string]any{"id": id}, false)
	if !reflect.DeepEqual(data, m) {
		t.Errorf("MCP と REST の欄が違う:\nMCP  %v\nREST %v", data, m)
	}
	if want := "- merge: 通過 issue_vcs_events#"; !strings.Contains(text, want) || !strings.Contains(text, "source git") {
		t.Errorf("本文に %q と source が無い:\n%s", want, text)
	}

	// 赤の根拠（issue_events）には source が出ない
	bug := s.create("stg", "bug", verifyBody)
	s.red(bug)
	red := stageOf(t, getRaw(t, s.ed, "/issues/"+bug+"/stages"), "red")
	if revs, _ := red["evidence"].([]any); len(revs) != 1 {
		t.Fatalf("赤の段: %v", red)
	} else if _, ok := revs[0].(map[string]any)["source"]; ok {
		t.Errorf("issue_events の根拠に source が出た: %v", revs[0])
	}

	// 対照: vcs.facts を切ると同じ行があっても available が false で根拠が空
	if err := store.SetRules(context.Background(), s.db, s.on.ID, []byte(stagesRulesOn)); err != nil {
		t.Fatal(err)
	}
	off := stageOf(t, getRaw(t, s.ed, "/issues/"+id+"/stages"), "merge")
	if offEvs, _ := off["evidence"].([]any); off["available"] != false || off["passed"] != false || offEvs == nil || len(offEvs) != 0 {
		t.Errorf("切のマージの段: %v", off)
	}
}
