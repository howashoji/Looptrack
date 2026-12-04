package server

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/howashoji/looptrack/internal/store"
)

// PR・CI・マージの事実の REST と MCP（vcs_api.go）。検査と結び付けの規則は service のテストが確かめるので、ここでは経路が
// service の結果を決めた欄で返すこと、vcs.facts が切のプロジェクトで拒むこと、viewer のトークンの送信を拒むこと、
// MCP の issue_vcs が読み取りの印を持ち REST と同じ欄を返すことを確かめる。文面を見る検査は日本語に固定する（timelinePostMember と mcpAs）。

type vcsEnv struct {
	*env
	on, off store.Project
	ed, vi  *apiClient
}

// newVCSEnv は vcs.facts を入れたプロジェクト vcs と入れていないプロジェクト vcsoff を作り、両方の editor と、vcs の viewer を置く。
func newVCSEnv(t *testing.T) *vcsEnv {
	t.Helper()
	e := newEnv(t)
	on := e.project("vcs")
	if err := store.SetRules(context.Background(), e.db, on.ID, []byte(`{"vcs":{"facts":true}}`)); err != nil {
		t.Fatal(err)
	}
	off := e.project("vcsoff")
	ed := timelinePostMember(t, e, on, "vcs-ed", "editor", "s-vcs")
	if err := store.SetMember(context.Background(), e.db, off.ID, mustUser(t, e, "vcs-ed").ID, "editor"); err != nil {
		t.Fatal(err)
	}
	vi := timelinePostMember(t, e, on, "vcs-vi", "viewer", "s-vi")
	return &vcsEnv{env: e, on: on, off: off, ed: ed, vi: vi}
}

func (v *vcsEnv) create(slug string) string {
	v.t.Helper()
	var created struct {
		Issue issueDetailJSON `json:"issue"`
	}
	v.ed.json(http.StatusCreated, "POST", "/projects/"+slug+"/issues", map[string]any{"title": "事実", "type": "task", "body": "説明"}, &created)
	return created.Issue.ID
}

func vcsPRFact(id string, number int) map[string]any {
	return map[string]any{"kind": "pr_open", "host": "github.com", "repo": "acme/app", "pr_number": number,
		"url": "https://github.com/acme/app/pull/1", "source": "gh", "branch": "claude/" + strings.ToLower(id) + "-x"}
}

// 受け入れ条件 5: vcs.facts が切のプロジェクトでは POST /projects/{slug}/vcs/facts と GET /issues/{id}/vcs が vcs_off で拒む。
// 入れたプロジェクトの同じ経路が通ることを対照に置く。
func TestVCSRESTOff(t *testing.T) {
	v := newVCSEnv(t)
	onID := v.create("vcs")
	offID := v.create("vcsoff")

	var res map[string]any
	v.ed.json(http.StatusOK, "POST", "/projects/vcs/vcs/facts", map[string]any{"facts": []any{vcsPRFact(onID, 1)}}, &res)
	if res["recorded"] != float64(1) {
		t.Fatalf("前提が崩れています: 入れたプロジェクトの送信 %v", res)
	}
	if code, _, b := v.ed.do("GET", "/issues/"+onID+"/vcs", nil); code != http.StatusOK {
		t.Fatalf("前提が崩れています: 入れたプロジェクトの読み取りが %d %s", code, b)
	}
	for _, c := range []struct{ method, path string }{{"POST", "/projects/vcsoff/vcs/facts"}, {"GET", "/issues/" + offID + "/vcs"}} {
		var body any
		if c.method == "POST" {
			body = map[string]any{"facts": []any{vcsPRFact(offID, 1)}}
		}
		code, _, b := v.ed.do(c.method, c.path, body)
		if code != http.StatusUnprocessableEntity || errCode(b) != "vcs_off" || !strings.Contains(string(b), "vcs.facts") {
			t.Errorf("%s %s: %d %s", c.method, c.path, code, b)
		}
	}
}

// 受け入れ条件 6: viewer のトークンからの送信は 403 で拒まれ、行は増えない。editor の同じ送信は通る（対照）。
// 受け入れ条件 4: 同じ事実の 2 回目も 200 で、duplicates に数えて行は増えない。どれにも当たらない事実は unlinked に出る。
func TestVCSRESTPostViewerAndDuplicate(t *testing.T) {
	v := newVCSEnv(t)
	id := v.create("vcs")
	body := map[string]any{"facts": []any{vcsPRFact(id, 3), map[string]any{"kind": "pr_open", "host": "github.com", "repo": "acme/app",
		"pr_number": 4, "source": "gh", "branch": "work/none"}}}
	if code, _, b := v.vi.do("POST", "/projects/vcs/vcs/facts", body); code != http.StatusForbidden || errCode(b) != "forbidden" {
		t.Errorf("viewer: %d %s", code, b)
	}
	var n int
	if err := v.db.QueryRow("SELECT COUNT(*) FROM issue_vcs_events").Scan(&n); err != nil || n != 0 {
		t.Fatalf("viewer の送信で行: %d %v", n, err)
	}
	var first, second struct {
		Recorded   int `json:"recorded"`
		Duplicates int `json:"duplicates"`
		Unlinked   int `json:"unlinked"`
		Facts      []struct {
			Issues []string `json:"issues"`
			LinkBy string   `json:"link_by"`
		} `json:"facts"`
	}
	v.ed.json(http.StatusOK, "POST", "/projects/vcs/vcs/facts", body, &first)
	if first.Recorded != 1 || first.Unlinked != 1 || len(first.Facts) != 2 || first.Facts[0].LinkBy != "branch" || first.Facts[0].Issues[0] != id ||
		first.Facts[1].Issues == nil || len(first.Facts[1].Issues) != 0 {
		t.Errorf("editor の 1 回目: %+v", first)
	}
	v.ed.json(http.StatusOK, "POST", "/projects/vcs/vcs/facts", body, &second)
	if second.Recorded != 0 || second.Duplicates != 1 || second.Unlinked != 1 {
		t.Errorf("2 回目: %+v", second)
	}
	if err := v.db.QueryRow("SELECT COUNT(*) FROM issue_vcs_events").Scan(&n); err != nil || n != 1 {
		t.Errorf("行の数: %d %v", n, err)
	}
	// ci_detail が null の PR の事実は受ける（Go の CLI が nil の RawMessage を送る形）
	nullDetail := vcsPRFact(id, 9)
	nullDetail["ci_detail"] = nil
	var res3 struct {
		Recorded int `json:"recorded"`
	}
	v.ed.json(http.StatusOK, "POST", "/projects/vcs/vcs/facts", map[string]any{"facts": []any{nullDetail}}, &res3)
	if res3.Recorded != 1 {
		t.Errorf("null の ci_detail: %+v", res3)
	}
	if err := v.db.QueryRow("SELECT COUNT(*) FROM issue_vcs_events").Scan(&n); err != nil || n != 2 {
		t.Errorf("null の ci_detail の後の行の数: %d %v", n, err)
	}
	// manual の CI は 400 で拒む
	ci := map[string]any{"kind": "ci", "host": "github.com", "repo": "acme/app", "head_sha": "abcdef1", "ci_state": "success", "source": "manual",
		"branch": "claude/" + strings.ToLower(id)}
	if code, _, b := v.ed.do("POST", "/projects/vcs/vcs/facts", map[string]any{"facts": []any{ci}}); code != http.StatusBadRequest || errCode(b) != "invalid_argument" {
		t.Errorf("manual の CI: %d %s", code, b)
	}
}

// 受け入れ条件 7: GET /issues/{id}/vcs が行の一覧と要約（PR ごとの最新の状態・最後の head_sha の最新の CI・マージの SHA）を返し、
// 行に id・source・link_by が出る。viewer も読める。
func TestVCSRESTGet(t *testing.T) {
	v := newVCSEnv(t)
	id := v.create("vcs")
	branch := "claude/" + strings.ToLower(id)
	facts := []any{
		map[string]any{"kind": "pr_open", "host": "github.com", "repo": "acme/app", "pr_number": 5, "source": "gh", "branch": branch, "observed_at": "2026-12-01T00:00:00Z"},
		map[string]any{"kind": "ci", "host": "github.com", "repo": "acme/app", "head_sha": "1111111", "ci_state": "failure", "source": "gh", "branch": branch,
			"ci_detail": []any{map[string]any{"name": "test", "conclusion": "failure"}}, "observed_at": "2026-12-01T00:01:00Z"},
		map[string]any{"kind": "ci", "host": "github.com", "repo": "acme/app", "head_sha": "2222222", "ci_state": "success", "source": "gh", "branch": branch, "observed_at": "2026-12-01T00:02:00Z"},
		map[string]any{"kind": "pr_merged", "host": "github.com", "repo": "acme/app", "pr_number": 5, "merge_sha": "3333333", "source": "gh", "branch": branch, "observed_at": "2026-12-01T00:03:00Z"},
		map[string]any{"kind": "merge", "host": "github.com", "repo": "acme/app", "merge_sha": "4444444", "source": "git", "issue": id, "observed_at": "2026-12-01T00:00:30Z"},
	}
	v.ed.json(http.StatusOK, "POST", "/projects/vcs/vcs/facts", map[string]any{"facts": facts}, nil)
	m := getRaw(t, v.vi, "/issues/"+id+"/vcs")
	if m["id"] != id || m["project"] != "vcs" {
		t.Errorf("id・project: %v", m)
	}
	events := m["events"].([]any)
	if len(events) != 5 {
		t.Fatalf("行: %v", events)
	}
	for _, ev := range events {
		row := ev.(map[string]any)
		for _, k := range []string{"id", "source", "link_by", "kind", "observed_at"} {
			if _, ok := row[k]; !ok {
				t.Errorf("行に %s が無い: %v", k, row)
			}
		}
	}
	if row := events[4].(map[string]any); row["link_by"] != "explicit" || row["source"] != "git" {
		t.Errorf("明示した行: %v", row)
	}
	if row := events[0].(map[string]any); row["link_by"] != "branch" || row["source"] != "gh" {
		t.Errorf("ブランチで結んだ行: %v", row)
	}
	sum := m["summary"].(map[string]any)
	prs := sum["prs"].([]any)
	if len(prs) != 1 || prs[0].(map[string]any)["state"] != "merged" || prs[0].(map[string]any)["number"] != float64(5) {
		t.Errorf("PR の要約: %v", prs)
	}
	if ci := sum["ci"].(map[string]any); ci["head_sha"] != "2222222" || ci["state"] != "success" {
		t.Errorf("CI の要約: %v", ci)
	}
	if sum["merge_sha"] != "3333333" || sum["merge"].(map[string]any)["sha"] != "3333333" {
		t.Errorf("マージの要約: %v", sum)
	}
}

// 受け入れ条件 8: MCP の issue_vcs は読み取りの印（read-only）を持ち、REST と同じ欄を返す。切のプロジェクトは拒む。
func TestVCSMCP(t *testing.T) {
	v := newVCSEnv(t)
	id := v.create("vcs")
	offID := v.create("vcsoff")
	v.ed.json(http.StatusOK, "POST", "/projects/vcs/vcs/facts", map[string]any{"facts": []any{vcsPRFact(id, 6)}}, nil)
	m := v.mcpAs(v.ed.token, map[string]string{"X-Looptrack-Project": "vcs", "X-Looptrack-Session": "s-vcs"})

	tools, err := m.cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var tool *mcp.Tool
	for _, tl := range tools.Tools {
		if tl.Name == "issue_vcs" {
			tool = tl
		}
	}
	if tool == nil || tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
		t.Fatalf("issue_vcs の読み取りの印: %+v", tool)
	}
	text, data := m.call("issue_vcs", map[string]any{"id": id}, false)
	rest := getRaw(t, v.ed, "/issues/"+id+"/vcs")
	if !reflect.DeepEqual(data, rest) {
		t.Errorf("MCP と REST の欄が違う:\nMCP  %v\nREST %v", data, rest)
	}
	for _, want := range []string{id + " に結んだ PR・CI・マージの事実: 1 件", "- PR acme/app#6: open"} {
		if !strings.Contains(text, want) {
			t.Errorf("本文に %q が無い:\n%s", want, text)
		}
	}
	if text, _ := m.call("issue_vcs", map[string]any{"id": offID}, true); !strings.Contains(text, "vcs.facts") {
		t.Errorf("切のプロジェクト: %s", text)
	}
}
