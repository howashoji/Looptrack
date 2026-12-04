package server

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/howashoji/looptrack/internal/store"
)

// 工程の段階の REST と MCP（stages_api.go）。段の判定は domain、材料と参加者・ルールの判定は service にあるので、ここでは
// 経路が service の結果をそのまま決めた欄で返すこと、stages.view が切のプロジェクトで拒むこと、MCP が読み取りの印を持ち
// REST と同じ欄を返すことを確かめる。文面を見る検査は日本語に固定する（timelinePostMember と mcpAs）。

const stagesRulesOn = `{"stages":{"view":true},"verify":{"require_evidence":false}}`

type stagesEnv struct {
	*env
	on, off store.Project
	ed      *apiClient
}

// newStagesEnv は stages.view を入れたプロジェクト stg と、入れていないプロジェクト stgoff を作り、両方の editor を 1 人置く。
func newStagesEnv(t *testing.T) *stagesEnv {
	t.Helper()
	e := newEnv(t)
	on := e.project("stg")
	if err := store.SetRules(context.Background(), e.db, on.ID, []byte(stagesRulesOn)); err != nil {
		t.Fatal(err)
	}
	off := e.project("stgoff")
	ed := timelinePostMember(t, e, on, "stg-ed", "editor", "s-stg")
	if err := store.SetMember(context.Background(), e.db, off.ID, mustUser(t, e, "stg-ed").ID, "editor"); err != nil {
		t.Fatal(err)
	}
	return &stagesEnv{env: e, on: on, off: off, ed: ed}
}

func (s *stagesEnv) create(slug, typ, body string) string {
	s.t.Helper()
	var created struct {
		Issue issueDetailJSON `json:"issue"`
	}
	s.ed.json(http.StatusCreated, "POST", "/projects/"+slug+"/issues", map[string]any{"title": "段階 " + typ, "type": typ, "body": body}, &created)
	return created.Issue.ID
}

// red は着手時の赤（verify_red）を 1 件残し、その出来事の ID を返す。
func (s *stagesEnv) red(id string) int64 {
	s.t.Helper()
	var p verifyPlanJSON
	s.ed.json(http.StatusOK, "GET", "/issues/"+id+"/verify", nil, &p)
	s.ed.json(http.StatusCreated, "POST", "/issues/"+id+"/verify/red", map[string]any{"body_sha256": p.BodySHA256, "results": results(p.Commands, "ok", "fail")}, nil)
	var ev int64
	if err := s.db.QueryRow("SELECT e.id FROM issue_events e JOIN issues i ON i.id = e.issue_id WHERE i.display_id = ? AND e.kind = 'verify_red'", id).Scan(&ev); err != nil {
		s.t.Fatal(err)
	}
	return ev
}

func (s *stagesEnv) start(id string) {
	s.t.Helper()
	s.ed.json(http.StatusOK, "POST", "/issues/"+id+"/status", map[string]any{"status": "In Progress"}, nil)
}

// getRaw は GET して 200 を求め、応答を素の map で返す（欄の名前を確かめるため）。
func getRaw(t *testing.T, c *apiClient, path string) map[string]any {
	t.Helper()
	code, _, b := c.do("GET", path, nil)
	if code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, code, b)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("GET %s: %v: %s", path, err, b)
	}
	return m
}

func stageOf(t *testing.T, m map[string]any, key string) map[string]any {
	t.Helper()
	for _, s := range m["stages"].([]any) {
		if st := s.(map[string]any); st["key"] == key {
			return st
		}
	}
	t.Fatalf("段 %s が無い: %v", key, m["stages"])
	return nil
}

// 受け入れ条件 1: stages.view を入れたプロジェクトで GET /issues/{id}/stages が 200 を返し、id・flow・flow_source・current・
// reached・stages が出て、根拠の要素が table と id を持つ。
func TestStagesRESTIssue(t *testing.T) {
	s := newStagesEnv(t)
	id := s.create("stg", "bug", verifyBody)
	redID := s.red(id)

	m := getRaw(t, s.ed, "/issues/"+id+"/stages")
	for _, k := range []string{"id", "flow", "flow_source", "current", "reached", "stages"} {
		if _, ok := m[k]; !ok {
			t.Errorf("欄 %s が無い: %v", k, m)
		}
	}
	if m["id"] != id || m["flow"] != "bug" || m["flow_source"] != "type" || m["reached"] != "red" || m["current"] != "fix" ||
		len(m["stages"].([]any)) != 5 {
		t.Fatalf("1 件の段階: %v", m)
	}
	red := stageOf(t, m, "red")
	evs := red["evidence"].([]any)
	if red["passed"] != true || red["available"] != true || len(evs) != 1 {
		t.Fatalf("赤の段: %v", red)
	}
	ev := evs[0].(map[string]any)
	if ev["table"] != "issue_events" || ev["id"] != float64(redID) || ev["via"] != "api" || ev["at"] == "" {
		t.Errorf("赤の根拠: %v（id %d）", ev, redID)
	}
	if _, ok := ev["self_reported"]; ok {
		t.Errorf("自己申告でない根拠に self_reported が出た: %v", ev)
	}
	// 根拠の無い段は空の配列で出す（null にしない）。証跡の源の無い段は available が false
	if fix := stageOf(t, m, "fix"); fix["passed"] != false || fix["evidence"] == nil || len(fix["evidence"].([]any)) != 0 {
		t.Errorf("修正の段: %v", fix)
	}
	if ci := stageOf(t, m, "ci"); ci["available"] != false || ci["passed"] != false {
		t.Errorf("CI の段: %v", ci)
	}
	// ?project= を付けても同じ（CLI の送り方）。参加していないイシューは 404
	if m2 := getRaw(t, s.ed, "/issues/"+strings.ToLower(id)+"/stages?project=stg"); !reflect.DeepEqual(m, m2) {
		t.Errorf("?project= の応答が違う:\n%v\n%v", m, m2)
	}
	if code, _, b := s.ed.do("GET", "/issues/STG-9999/stages", nil); code != http.StatusNotFound {
		t.Errorf("無いイシュー: %d %s", code, b)
	}
}

// 受け入れ条件 2: GET /projects/{slug}/stages が In Progress のイシューの段階を並べて返す（Todo のイシューは並べない）。
func TestStagesRESTProject(t *testing.T) {
	s := newStagesEnv(t)
	bug := s.create("stg", "bug", verifyBody)
	task := s.create("stg", "task", "説明")
	todo := s.create("stg", "task", "まだ着手しない")
	s.red(bug)
	s.start(task)
	s.start(bug)

	m := getRaw(t, s.ed, "/projects/stg/stages")
	items := m["items"].([]any)
	if m["count"] != float64(2) || len(items) != 2 || m["status"] != "In Progress" {
		t.Fatalf("一覧: %v", m)
	}
	first, second := items[0].(map[string]any), items[1].(map[string]any)
	if first["id"] != bug || second["id"] != task {
		t.Errorf("並び（ID の順）: %v, %v", first["id"], second["id"])
	}
	for _, it := range items {
		if it.(map[string]any)["id"] == todo {
			t.Errorf("Todo のイシューが並んだ: %v", it)
		}
	}
	if first["flow"] != "bug" || first["reached"] != "red" || second["flow"] != "feature" || second["current"] != "solution" {
		t.Errorf("要素の段階: %v / %v", first, second)
	}
	// 一覧の要素は 1 件の経路と同じ
	if one := getRaw(t, s.ed, "/issues/"+bug+"/stages"); !reflect.DeepEqual(one, first) {
		t.Errorf("一覧の要素と 1 件の応答が違う:\n%v\n%v", first, one)
	}
	// status は In Progress だけを受ける（書かなくてよい）
	if got := getRaw(t, s.ed, "/projects/stg/stages?status=In%20Progress"); got["count"] != float64(2) {
		t.Errorf("status=In Progress: %v", got)
	}
	if code, _, b := s.ed.do("GET", "/projects/stg/stages?status=Done", nil); code != http.StatusBadRequest || errCode(b) != "invalid_argument" {
		t.Errorf("status=Done: %d %s", code, b)
	}
}

// 受け入れ条件 3: stages.view が切のプロジェクトでは 2 つの経路が stages_off で拒む。同じテストの中で、入れたプロジェクトの
// 同じ経路が通ることを対照に置く。
func TestStagesRESTOff(t *testing.T) {
	s := newStagesEnv(t)
	onID := s.create("stg", "task", "説明")
	offID := s.create("stgoff", "task", "説明")
	s.start(onID)
	s.start(offID)

	// 対照: 入れたプロジェクトでは同じ 2 つの経路が 200
	if code, _, b := s.ed.do("GET", "/issues/"+onID+"/stages", nil); code != http.StatusOK {
		t.Fatalf("前提が崩れています: 入れたプロジェクトの 1 件が %d %s", code, b)
	}
	if code, _, b := s.ed.do("GET", "/projects/stg/stages", nil); code != http.StatusOK {
		t.Fatalf("前提が崩れています: 入れたプロジェクトの一覧が %d %s", code, b)
	}
	for _, path := range []string{"/issues/" + offID + "/stages", "/projects/stgoff/stages"} {
		code, _, b := s.ed.do("GET", path, nil)
		if code != http.StatusUnprocessableEntity || errCode(b) != "stages_off" || !strings.Contains(string(b), "stages.view") {
			t.Errorf("%s: %d %s", path, code, b)
		}
	}
}

// 受け入れ条件 4: MCP の issue_stages は読み取りの印（read-only）を持ち、REST と同じ欄を返す。切のプロジェクトは拒む。
func TestStagesMCP(t *testing.T) {
	s := newStagesEnv(t)
	id := s.create("stg", "bug", verifyBody)
	s.red(id)
	offID := s.create("stgoff", "task", "説明")
	m := s.mcpAs(s.ed.token, map[string]string{"X-Looptrack-Project": "stg", "X-Looptrack-Session": "s-stg"})

	tools, err := m.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var tool *mcp.Tool
	for _, tl := range tools.Tools {
		if tl.Name == "issue_stages" {
			tool = tl
		}
	}
	if tool == nil || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
		t.Fatalf("issue_stages の読み取りの印: %+v", tool)
	}

	text, data := m.call("issue_stages", map[string]any{"id": id}, false)
	rest := getRaw(t, s.ed, "/issues/"+id+"/stages")
	if !reflect.DeepEqual(data, rest) {
		t.Errorf("MCP と REST の欄が違う:\nMCP  %v\nREST %v", data, rest)
	}
	for _, want := range []string{id + " の工程: bug", "到達した段: red", "- red: 通過 issue_events#", "- ci: 証跡の源なし"} {
		if !strings.Contains(text, want) {
			t.Errorf("本文に %q が無い:\n%s", want, text)
		}
	}
	if text, _ := m.call("issue_stages", map[string]any{"id": offID}, true); !strings.Contains(text, "stages.view") {
		t.Errorf("切のプロジェクト: %s", text)
	}
}

// 参加していない利用者は REST の 2 経路と MCP の issue_stages で 404 not_found を受ける（ほかのイシューの経路と同じ）。
// 一覧の経路は参加者の判定を status の検査より先に置くので、status に読めない値を書いても 404 になる。参加者は同じ経路で 200（対照）。
func TestStagesNotMember(t *testing.T) {
	s := newStagesEnv(t)
	id := s.create("stg", "task", "説明")
	s.start(id)
	out := timelinePostMember(t, s.env, s.on, "stg-out", "", "s-out")

	// 対照: 参加者は同じ経路で 200
	for _, path := range []string{"/issues/" + id + "/stages", "/projects/stg/stages"} {
		if code, _, b := s.ed.do("GET", path, nil); code != http.StatusOK {
			t.Fatalf("前提が崩れています: 参加者の %s が %d %s", path, code, b)
		}
	}
	if code, _, b := s.ed.do("GET", "/projects/stg/stages?status=Todo", nil); code != http.StatusBadRequest {
		t.Fatalf("前提が崩れています: 参加者の status=Todo が %d %s", code, b)
	}
	for _, path := range []string{"/issues/" + id + "/stages", "/issues/" + id + "/stages?project=stg", "/projects/stg/stages", "/projects/stg/stages?status=Todo"} {
		if code, _, b := out.do("GET", path, nil); code != http.StatusNotFound || errCode(b) != "not_found" {
			t.Errorf("参加していない利用者の %s: %d %s", path, code, b)
		}
	}
	mOut := s.mcpAs(out.token, map[string]string{"X-Looptrack-Project": "stg", "X-Looptrack-Session": "s-out"})
	mOut.call("issue_stages", map[string]any{"id": id}, true)
	mIn := s.mcpAs(s.ed.token, map[string]string{"X-Looptrack-Project": "stg", "X-Looptrack-Session": "s-stg"})
	mIn.call("issue_stages", map[string]any{"id": id}, false)
}

// MCP の report_verify で残した着手時の赤（経路 mcp）を根拠に持つと、REST の根拠に self_reported: true が出て、
// MCP の issue_stages の応答とも一致する。CLI 相当の REST の赤には付かない（TestStagesRESTIssue）。
func TestStagesSelfReported(t *testing.T) {
	s := newStagesEnv(t)
	id := s.create("stg", "bug", verifyBody)
	m := s.mcpAs(s.ed.token, map[string]string{"X-Looptrack-Project": "stg", "X-Looptrack-Session": "s-stg"})
	var p verifyPlanJSON
	s.ed.json(http.StatusOK, "GET", "/issues/"+id+"/verify", nil, &p)
	m.call("report_verify", map[string]any{"id": id, "body_sha256": p.BodySHA256, "results": results(p.Commands, "ok", "fail"), "expect_fail": true}, false)

	rest := getRaw(t, s.ed, "/issues/"+id+"/stages")
	red := stageOf(t, rest, "red")
	evs := red["evidence"].([]any)
	if red["passed"] != true || len(evs) != 1 {
		t.Fatalf("前提が崩れています: MCP の赤で赤の段を通っていない: %v", red)
	}
	if ev := evs[0].(map[string]any); ev["via"] != "mcp" || ev["self_reported"] != true || ev["table"] != "issue_events" {
		t.Errorf("MCP の赤の根拠: %v", ev)
	}
	text, data := m.call("issue_stages", map[string]any{"id": id}, false)
	if !reflect.DeepEqual(data, rest) {
		t.Errorf("MCP と REST の欄が違う:\nMCP  %v\nREST %v", data, rest)
	}
	if !strings.Contains(text, "MCP の自己申告") {
		t.Errorf("本文に自己申告の印が無い:\n%s", text)
	}
}
