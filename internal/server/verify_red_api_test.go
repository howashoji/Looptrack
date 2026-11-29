package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/store"
)

// 着手時の赤（POST /issues/{id}/verify/red・MCP report_verify の expect_fail）と verify.require_red_first（DESIGN.md §9-3-4）。

func (v *verifyEnv) createTyped(title, typ, body string) string {
	v.t.Helper()
	var created struct {
		Issue issueDetailJSON `json:"issue"`
	}
	v.ed.json(201, "POST", "/projects/"+v.pr.Slug+"/issues", map[string]any{"title": title, "type": typ, "body": body}, &created)
	return created.Issue.ID
}

func (v *verifyEnv) eventsOf(id, kind string) int {
	var n int
	v.db.QueryRow("SELECT COUNT(*) FROM issue_events e JOIN issues i ON i.id = e.issue_id WHERE i.display_id = ? AND e.kind = ?", id, kind).Scan(&n)
	return n
}

func TestVerifyRedAPI(t *testing.T) {
	v := newVerifyEnv(t, "vr", `{"verify": {"require_on_close": true, "require_red_first": true, "require_evidence": false}}`)
	id := v.createTyped("赤あり", "bug", verifyBody)
	p := v.plan(id)
	red := func(statuses ...string) map[string]any {
		return map[string]any{"body_sha256": p.BodySHA256, "results": results(p.Commands, statuses...), "host": "mac.local", "workspace": "/Users/x/im-wt"}
	}

	// 起きない側: 全部成功の赤は 400 で、何も残さない
	if e := v.ed.fail(400, "POST", "/issues/"+id+"/verify/red", red()); e.Error.Code != "verify_red_none_failed" {
		t.Errorf("全部成功: %+v", e)
	}
	// 赤の鍵を通常の verify の経路に足すと、知らない欄として拒まれる（古いサーバでも同じ。赤が通常の記録として残ることは無い）
	withKey := red("ok", "fail")
	withKey["expect_fail"] = true
	if e := v.ed.fail(400, "POST", "/issues/"+id+"/verify", withKey); e.Error.Code != "invalid_json" {
		t.Errorf("通常の経路に expect_fail: %+v", e)
	}
	// 経路を知らないサーバの応答（既定の 404 unknown_api）。古いサーバは /verify/red にこれを返す
	if e := v.ed.fail(404, "POST", "/issues/"+id+"/verify/blue", red("ok", "fail")); e.Error.Code != "unknown_api" {
		t.Errorf("知らない経路: %+v", e)
	}
	// viewer は記録できない（403）
	if e := v.viewer.fail(403, "POST", "/issues/"+id+"/verify/red", red("ok", "fail")); !strings.Contains(e.Error.Message, "閲覧のみ") {
		t.Errorf("viewer: %+v", e)
	}
	if v.eventsOf(id, "verify_red") != 0 || v.eventsOf(id, "verify") != 0 {
		t.Fatal("拒否した要求が記録を残した")
	}

	// 起きる側: 1 行の失敗で赤が 1 件残り、直近の verify（GET の last）には混ざらない
	var out map[string]any
	v.ed.json(201, "POST", "/issues/"+id+"/verify/red", red("ok", "fail"), &out)
	if c, _ := out["comment"].(string); !strings.HasPrefix(c, "検証コマンド（着手時の赤）: 2 件中 1 件が失敗") || out["message"] != "着手時の赤を記録: "+id {
		t.Errorf("応答: %v", out)
	}
	if v.eventsOf(id, "verify_red") != 1 || v.eventsOf(id, "verify") != 0 {
		t.Fatalf("記録の件数（赤 %d・通常 %d）", v.eventsOf(id, "verify_red"), v.eventsOf(id, "verify"))
	}
	if got := v.plan(id); got.Last != nil {
		t.Errorf("赤が last に混ざった: %+v", got.Last)
	}

	// 規則: 赤の後に緑の verify が無いうちは verify_required_on_close、緑の後は通る（赤の後に緑なので red_first も満たす）
	v.ed.rule("verify_required_on_close", "POST", "/issues/"+id+"/status", map[string]any{"status": "Done"})
	v.record(id)
	v.ed.json(200, "POST", "/issues/"+id+"/status", map[string]any{"status": "Done"}, nil)

	// 緑だけのイシューは 422 rule_violation・上書きで通る
	g := v.createTyped("緑だけ", "test", verifyBody)
	v.record(g)
	if e := v.ed.rule("verify_red_first_required", "POST", "/issues/"+g+"/status", map[string]any{"status": "Done"}); !e.Error.Overridable {
		t.Errorf("上書きできない: %+v", e)
	}
	v.ed.json(200, "POST", "/issues/"+g+"/status", map[string]any{"status": "Done", "override_reason": "利用者の指示"}, nil)
	if v.eventsOf(g, "rule_override") != 1 {
		t.Errorf("rule_override %d 件", v.eventsOf(g, "rule_override"))
	}
	// 対象外の型は緑だけで通る
	task := v.createTyped("作業", "task", verifyBody)
	v.record(task)
	v.ed.json(200, "POST", "/issues/"+task+"/status", map[string]any{"status": "Done"}, nil)
}

func TestReportVerifyMCPExpectFail(t *testing.T) {
	v := newVerifyEnv(t, "vx", `{"verify": {"require_evidence": false}}`)
	id := v.create("検証あり", verifyBody)
	p := v.plan(id)
	m := v.mcpAs(v.ed.token, map[string]string{"X-Looptrack-Project": "vx"})
	send := func(args map[string]any, wantErr bool) (string, map[string]any) {
		t.Helper()
		base := map[string]any{"id": id, "body_sha256": p.BodySHA256, "host": "mac.local", "workspace": "/Users/x/im-wt"}
		for k, x := range args {
			base[k] = x
		}
		return m.call("report_verify", base, wantErr)
	}

	// 起きない側: 全部成功の赤は拒否・添付つきの赤も拒否。何も残さない
	send(map[string]any{"results": results(p.Commands), "expect_fail": true}, true)
	send(map[string]any{"results": results(p.Commands, "fail"), "expect_fail": true, "attachments": []int64{1}}, true)
	if v.eventsOf(id, "verify_red") != 0 {
		t.Fatal("拒否した赤が残った")
	}
	// 対照: expect_fail なしは通常の記録（kind verify）
	send(map[string]any{"results": results(p.Commands, "ok", "fail")}, false)
	if v.eventsOf(id, "verify") != 1 || v.eventsOf(id, "verify_red") != 0 {
		t.Fatal("expect_fail なしが通常の記録にならない")
	}

	// 起きる側: 赤が記録され、自己申告の印が付く
	text, data := send(map[string]any{"results": results(p.Commands, "fail", "timeout"), "expect_fail": true}, false)
	if !strings.Contains(text, "検証コマンド（着手時の赤・MCP の自己申告）: 2 件中 2 件が失敗") || data["self_reported"] != true || data["expect_fail"] != true {
		t.Errorf("report_verify:\n%s\n%v", text, data)
	}
	var raw []byte
	var via string
	v.db.QueryRow("SELECT e.detail, e.via FROM issue_events e JOIN issues i ON i.id = e.issue_id WHERE i.display_id = ? AND e.kind = 'verify_red'", id).Scan(&raw, &via)
	var det store.VerifyDetail
	if err := json.Unmarshal(raw, &det); err != nil {
		t.Fatal(err)
	}
	if via != "mcp" || !det.SelfReported || len(det.Results) != 2 || det.Results[1].Status != "timeout" || strings.Contains(det.Results[0].OutputTail, "s3cr3t") {
		t.Errorf("detail: %+v via=%s", det, via)
	}
	// 直近の verify は expect_fail なしの記録のまま
	if got := v.plan(id); got.Last == nil || got.Last.Failed != 1 || got.Last.Passed != 1 {
		t.Errorf("last: %+v", got.Last)
	}
}
