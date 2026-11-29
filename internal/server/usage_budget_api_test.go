package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/usage"
)

// イシューごとのトークンの上限（usage.budget）の知らせが、各経路の応答に出る・出ないことの結合テスト。
// 換算の重みは既定（入力 1・出力 5・キャッシュ作成 1.25・キャッシュ読取 0.1）。

const budgetRules = `{"usage": {"budget": {"default": 2000, "epic": 0}}}`

var (
	// 入力換算 = 800 + 100×5 + 400×1.25 + 1000×0.1 + サブ（100 + 20×5）= 800+500+500+100+200 = 2100（上限 2000 を 100 超える）
	budgetOver = usage.Counters{
		Main: usage.Tokens{Input: 800, CacheCreate: 400, CacheRead: 1000, Output: 100},
		Sub:  usage.Tokens{Input: 100, Output: 20},
	}
	// 入力換算 1500（上限に届かない）
	budgetUnder = usage.Counters{Main: usage.Tokens{Input: 1500}}
	// 入力換算 2000（上限ちょうど。超えたことにならない）
	budgetExact = usage.Counters{Main: usage.Tokens{Input: 2000}}
)

// budgetNoticeWant は上限 2000 のイシューが換算 used のときの知らせの文面（日本語）。
func budgetNoticeWant(id string, used, over int64) string {
	return i18n.T(i18n.JA, "domain.rules.usage_budget_exceeded", "id", id, "used", domain.Comma(used), "budget", "2,000",
		"over", domain.Comma(over), "command", domain.InReviewCommand(id))
}

// addUsage はイシューに消費を直接付ける（会話ごとに累計 1 件。その全量がこのイシューの消費になる）。
func (v *verifyEnv) addUsage(id, conv string, c usage.Counters) {
	v.t.Helper()
	var issueID, userID int64
	if err := v.db.QueryRow("SELECT id FROM issues WHERE display_id = ?", id).Scan(&issueID); err != nil {
		v.t.Fatal(err)
	}
	if err := v.db.QueryRow("SELECT id FROM users WHERE login = ?", v.pr.Slug+"-ed").Scan(&userID); err != nil {
		v.t.Fatal(err)
	}
	if _, dup, err := store.InsertUsageSnapshot(context.Background(), v.db, store.UsageSnapshot{
		ProjectID: v.pr.ID, UserID: userID, Client: "claude-code", SessionID: "s-" + conv, ConversationID: conv,
		Trigger: usage.TriggerManual, IssueID: issueID, Op: "", Via: "cli", At: time.Now(), Counters: c, DedupeKey: "budget-" + conv,
	}); err != nil || dup {
		v.t.Fatalf("消費の挿入: dup=%v err=%v", dup, err)
	}
}

func (v *verifyEnv) createWithParent(title, typ, parent string) string {
	v.t.Helper()
	var created struct {
		Issue issueDetailJSON `json:"issue"`
	}
	body := map[string]any{"title": title, "type": typ, "body": "説明"}
	if parent != "" {
		body["parent"] = parent
	}
	v.ed.json(201, "POST", "/projects/"+v.pr.Slug+"/issues", body, &created)
	return created.Issue.ID
}

func hasKey(m map[string]any, k string) bool { _, ok := m[k]; return ok }

func TestUsageBudgetNoticeREST(t *testing.T) {
	v := newVerifyEnv(t, "ubr", budgetRules)
	over := v.create("超過", "説明")
	under := v.create("未満", "説明")
	exact := v.create("ちょうど", "説明")
	v.addUsage(over, "c-over", budgetOver)
	v.addUsage(under, "c-under", budgetUnder)
	v.addUsage(exact, "c-exact", budgetExact)
	want := budgetNoticeWant(over, 2100, 100)

	var res map[string]any
	var msgs struct {
		Messages []string `json:"messages"`
	}
	v.ed.json(200, "POST", "/issues/"+over+"/status", map[string]any{"status": "In Progress"}, &res)
	v.ed.json(200, "POST", "/issues/"+over+"/status", map[string]any{"status": "In Progress"}, &msgs)
	if res["budget_notice"] != want {
		t.Fatalf("状態の変更の budget_notice:\n got %v\nwant %s", res["budget_notice"], want)
	}
	if !slicesContains(msgs.Messages, want) {
		t.Errorf("messages に知らせが無い（CLI が表示しない）: %q", msgs.Messages)
	}
	for _, s := range []string{"2,100", "2,000", "100", `looptrack issue status ` + over + ` "In Review"`} {
		if !strings.Contains(want, s) {
			t.Errorf("知らせの文面に %q が無い: %s", s, want)
		}
	}

	// 対照: 上限に届かない・ちょうど・In Review・Canceled への変更では出ない
	for _, c := range []struct{ name, id, to string }{
		{"未満", under, "In Progress"}, {"ちょうど", exact, "In Progress"},
		{"超過でも In Review", over, "In Review"}, {"超過でも Canceled", over, "Canceled"},
	} {
		var r map[string]any
		var m struct {
			Messages []string `json:"messages"`
		}
		v.ed.json(200, "POST", "/issues/"+c.id+"/status", map[string]any{"status": c.to}, &r)
		v.ed.json(200, "POST", "/issues/"+c.id+"/status", map[string]any{"status": c.to}, &m)
		if hasKey(r, "budget_notice") || strings.Contains(strings.Join(m.Messages, "\n"), "In Review\"") {
			t.Errorf("%s: 知らせが出た: %v %q", c.name, r["budget_notice"], m.Messages)
		}
	}
}

func TestUsageBudgetNoticeNext(t *testing.T) {
	// 出る側: 着手（started）と続きの着手（resumed）の両方
	v := newVerifyEnv(t, "ubn", budgetRules)
	over := v.create("超過", "説明")
	v.addUsage(over, "c-over", budgetOver)
	want := budgetNoticeWant(over, 2100, 100)
	for i, action := range []string{"started", "resumed"} {
		var n map[string]any
		v.ed.json(200, "POST", "/projects/ubn/next", map[string]any{}, &n)
		if n["action"] != action || n["budget_notice"] != want {
			t.Fatalf("%d 回目: action=%v budget_notice=%v\nwant %s %s", i+1, n["action"], n["budget_notice"], action, want)
		}
		if text, _ := n["text"].(string); !strings.Contains(text, want) {
			t.Errorf("%d 回目: text に知らせが無い: %s", i+1, text)
		}
	}

	// 対照: 同じ消費で上限に届かない・上限ちょうど・上限の無いプロジェクト
	for _, c := range []struct {
		slug, rules string
		use         usage.Counters
	}{{"ubn2", budgetRules, budgetUnder}, {"ubn3", budgetRules, budgetExact}, {"ubn4", "", budgetOver}} {
		w := newVerifyEnv(t, c.slug, c.rules)
		id := w.create("対照", "説明")
		w.addUsage(id, "c-"+c.slug, c.use)
		for _, action := range []string{"started", "resumed"} {
			var n map[string]any
			w.ed.json(200, "POST", "/projects/"+c.slug+"/next", map[string]any{}, &n)
			if n["action"] != action || hasKey(n, "budget_notice") || strings.Contains(n["text"].(string), "In Review\"") {
				t.Errorf("%s %s: 知らせが出た: %v", c.slug, action, n)
			}
		}
	}
}

func TestUsageBudgetNoticeMCP(t *testing.T) {
	v := newVerifyEnv(t, "ubm", budgetRules)
	m := v.mcpAs(v.ed.token, map[string]string{"X-Looptrack-Project": "ubm"})
	over := v.create("超過", "説明")
	under := v.create("未満", "説明")
	v.addUsage(over, "c-over", budgetOver)
	v.addUsage(under, "c-under", budgetUnder)
	want := budgetNoticeWant(over, 2100, 100)

	text, data := m.call("set_status", map[string]any{"id": over, "status": "In Progress"}, false)
	if data["budget_notice"] != want || !strings.Contains(text, want) {
		t.Errorf("set_status: budget_notice=%v\ntext=%s", data["budget_notice"], text)
	}
	// next は自分の In Progress（over）を続きとして返す
	text, data = m.call("next", map[string]any{}, false)
	if data["budget_notice"] != want || !strings.Contains(text, want) {
		t.Errorf("next（resumed）: budget_notice=%v\ntext=%s", data["budget_notice"], text)
	}

	// 対照: In Review への変更・上限に届かないイシューの着手
	text, data = m.call("set_status", map[string]any{"id": over, "status": "In Review"}, false)
	if hasKey(data, "budget_notice") || strings.Contains(text, domain.InReviewCommand(over)) {
		t.Errorf("In Review で知らせが出た: %v\n%s", data, text)
	}
	text, data = m.call("set_status", map[string]any{"id": under, "status": "In Progress"}, false)
	if hasKey(data, "budget_notice") || strings.Contains(text, domain.InReviewCommand(under)) {
		t.Errorf("上限未満で知らせが出た: %v\n%s", data, text)
	}
}

func TestUsageBudgetNoticeNextStartedMCP(t *testing.T) {
	v := newVerifyEnv(t, "ubs", budgetRules)
	m := v.mcpAs(v.ed.token, map[string]string{"X-Looptrack-Project": "ubs"})
	over := v.create("超過", "説明")
	v.addUsage(over, "c-over", budgetOver)
	want := budgetNoticeWant(over, 2100, 100)
	text, data := m.call("next", map[string]any{}, false)
	if data["budget_notice"] != want || !strings.Contains(text, want) {
		t.Errorf("next（started）: budget_notice=%v\ntext=%s", data["budget_notice"], text)
	}
}

func TestUsageBudgetNoticeVerify(t *testing.T) {
	v := newVerifyEnv(t, "ubv", `{"usage": {"budget": {"default": 2000, "epic": 0}}, "verify": {"require_evidence": false}}`)
	over := v.create("超過", verifyBody)
	under := v.create("未満", verifyBody)
	review := v.create("審査中", verifyBody)
	v.addUsage(over, "c-over", budgetOver)
	v.addUsage(under, "c-under", budgetUnder)
	v.addUsage(review, "c-review", budgetOver)
	want := budgetNoticeWant(over, 2100, 100)

	if res := v.record(over); res["budget_notice"] != want {
		t.Errorf("REST verify の budget_notice:\n got %v\nwant %s", res["budget_notice"], want)
	}
	// 対照: 上限に届かない・In Review のイシュー
	if res := v.record(under); hasKey(res, "budget_notice") {
		t.Errorf("上限未満の verify で知らせが出た: %v", res["budget_notice"])
	}
	v.ed.json(200, "POST", "/issues/"+review+"/status", map[string]any{"status": "In Review"}, nil)
	if res := v.record(review); hasKey(res, "budget_notice") {
		t.Errorf("In Review の verify で知らせが出た: %v", res["budget_notice"])
	}

	// MCP report_verify
	m := v.mcpAs(v.ed.token, map[string]string{"X-Looptrack-Project": "ubv"})
	report := func(id string) (string, map[string]any) {
		p := v.plan(id)
		return m.call("report_verify", map[string]any{"id": id, "body_sha256": p.BodySHA256, "results": results(p.Commands), "host": "mac.local", "workspace": "/w"}, false)
	}
	text, data := report(over)
	if data["budget_notice"] != want || !strings.Contains(text, want) {
		t.Errorf("MCP report_verify: budget_notice=%v\ntext=%s", data["budget_notice"], text)
	}
	text, data = report(under)
	if hasKey(data, "budget_notice") || strings.Contains(text, "In Review\"") {
		t.Errorf("MCP report_verify（上限未満）で知らせが出た: %v", data)
	}
}

func TestUsageBudgetNoticeNoBudget(t *testing.T) {
	// 上限を設定していないプロジェクト・上限 0 の型（epic）では、どの経路でも出ない
	t.Run("上限なしのプロジェクト", func(t *testing.T) {
		v := newVerifyEnv(t, "ubz", "")
		id := v.create("超過", "説明")
		v.addUsage(id, "c-z", budgetOver)
		var r map[string]any
		v.ed.json(200, "POST", "/issues/"+id+"/status", map[string]any{"status": "In Progress"}, &r)
		if hasKey(r, "budget_notice") {
			t.Errorf("上限の無いプロジェクトで知らせが出た: %v", r)
		}
	})
	t.Run("上限 0 の型", func(t *testing.T) {
		v := newVerifyEnv(t, "ube", budgetRules)
		epic := v.createWithParent("束ね", "epic", "")
		task := v.createWithParent("作業", "task", "")
		v.addUsage(epic, "c-epic", budgetOver)
		v.addUsage(task, "c-task", budgetOver)
		// 対照（同じテストの中の出る側）: 同じ消費の task では出る
		var r map[string]any
		v.ed.json(200, "POST", "/issues/"+task+"/status", map[string]any{"status": "In Progress"}, &r)
		if r["budget_notice"] != budgetNoticeWant(task, 2100, 100) {
			t.Fatalf("対照の task で知らせが出ない: %v", r)
		}
		r = nil
		v.ed.json(200, "POST", "/issues/"+epic+"/status", map[string]any{"status": "In Progress"}, &r)
		if hasKey(r, "budget_notice") {
			t.Errorf("上限 0 の epic で知らせが出た: %v", r["budget_notice"])
		}
	})
}

func TestUsageBudgetParentDoesNotSumChildren(t *testing.T) {
	// 親（epic）の上限は 1。子に上限を超える消費、親には 1 だけ置く
	v := newVerifyEnv(t, "ubp", `{"usage": {"budget": {"default": 2000, "epic": 1}}}`)
	parent := v.createWithParent("親", "epic", "")
	child := v.createWithParent("子", "task", parent)
	v.addUsage(child, "c-child", budgetOver)
	v.addUsage(parent, "c-parent", usage.Counters{Main: usage.Tokens{Input: 1}}) // 上限ちょうど

	var r map[string]any
	// 対照: 子は自分の消費が超えているので出る
	v.ed.json(200, "POST", "/issues/"+child+"/status", map[string]any{"status": "In Progress"}, &r)
	if r["budget_notice"] != budgetNoticeWant(child, 2100, 100) {
		t.Fatalf("対照の子で知らせが出ない: %v", r)
	}
	r = nil
	v.ed.json(200, "POST", "/issues/"+parent+"/status", map[string]any{"status": "In Progress"}, &r)
	if hasKey(r, "budget_notice") {
		t.Errorf("子の消費が親に足されて知らせが出た: %v", r["budget_notice"])
	}
	// 親自身の消費が上限を超えれば出る（対照）
	v.addUsage(parent, "c-parent2", usage.Counters{Main: usage.Tokens{Input: 1}}) // 親は合計 2 > 1
	r = nil
	v.ed.json(200, "POST", "/issues/"+parent+"/status", map[string]any{"status": "In Progress"}, &r)
	notice, _ := r["budget_notice"].(string)
	if !strings.Contains(notice, parent) || !strings.Contains(notice, domain.InReviewCommand(parent)) {
		t.Errorf("親自身の消費が超えているのに知らせが出ない: %v", r)
	}
}

func TestUsageBudgetIssueUsageReport(t *testing.T) {
	v := newVerifyEnv(t, "ubu", `{"usage": {"budget": {"default": 2000, "bug": 3000}}}`)
	task := v.create("作業", "説明")
	bug := v.createWithParent("不具合", "bug", "")
	v.addUsage(task, "c-task", budgetOver)
	v.addUsage(bug, "c-bug", budgetOver)
	m := v.mcpAs(v.ed.token, map[string]string{"X-Looptrack-Project": "ubu"})

	check := func(name string, got map[string]any, budget float64, key string) {
		t.Helper()
		if got["weighted_total"] != float64(2100) {
			t.Errorf("%s: weighted_total=%v, want 2100", name, got["weighted_total"])
		}
		w, _ := got["weights"].(map[string]any)
		if w["input"] != float64(1) || w["output"] != float64(5) || w["cache_create"] != 1.25 || w["cache_read"] != 0.1 {
			t.Errorf("%s: weights=%v", name, got["weights"])
		}
		if got["budget"] != budget || got["budget_key"] != key {
			t.Errorf("%s: budget=%v budget_key=%v, want %v %q", name, got["budget"], got["budget_key"], budget, key)
		}
	}
	var r map[string]any
	v.ed.json(200, "GET", "/issues/"+task+"/usage", nil, &r)
	check("REST task", r, 2000, "default")
	r = nil
	v.ed.json(200, "GET", "/issues/"+bug+"/usage", nil, &r)
	check("REST bug", r, 3000, "bug")
	_, data := m.call("issue_usage", map[string]any{"id": task}, false)
	check("MCP task", data, 2000, "default")

	// 対照: 上限の無いプロジェクトも weighted_total・weights は返し、budget は返さない
	w := newVerifyEnv(t, "ubw", "")
	id := w.create("作業", "説明")
	w.addUsage(id, "c-w", budgetOver)
	r = nil
	w.ed.json(200, "GET", "/issues/"+id+"/usage", nil, &r)
	if r["weighted_total"] != float64(2100) || r["weights"] == nil || hasKey(r, "budget") || hasKey(r, "budget_key") {
		t.Errorf("上限なし: %v", r)
	}
}

// ルールの設定（looptrack project rules set）は domain.ParseRules で検査してから保存する。
// サーバに PUT の経路は無いので、同じ検査を通す。
func TestUsageBudgetRulesRejectInvalid(t *testing.T) {
	for _, raw := range []string{
		`{"usage": {"budget": {"default": "abc"}}}`,
		`{"usage": {"budget": {"default": -1}}}`,
		`{"usage": {"budget": {"task": -100}}}`,
		`{"usage": {"weights": {"output": -5}}}`,
	} {
		if _, err := domain.ParseRules([]byte(raw)); err == nil {
			t.Errorf("拒否されない: %s", raw)
		}
	}
	// 対照: 正しい設定は通る
	if _, err := domain.ParseRules([]byte(budgetRules)); err != nil {
		t.Errorf("正しい設定が拒否された: %v", err)
	}
}

// ルールが壊れて読めないプロジェクトでも、消費の一覧と続きの着手は止めない（既定の重み・上限なしに落とす）。
// 知らせは添え物で、着手と消費の表示を止める理由にならない。
func TestUsageBudgetBrokenRulesFallBack(t *testing.T) {
	v := newVerifyEnv(t, "ubk", budgetRules)
	id := v.create("超過", "説明")
	v.addUsage(id, "c-ubk", budgetOver)
	var n map[string]any
	v.ed.json(200, "POST", "/projects/ubk/next", map[string]any{}, &n) // 着手（started）
	// 対照: ルールが読めるうちは、続きの着手に知らせが出る
	n = nil
	v.ed.json(200, "POST", "/projects/ubk/next", map[string]any{}, &n)
	if n["action"] != "resumed" || n["budget_notice"] != budgetNoticeWant(id, 2100, 100) {
		t.Fatalf("前提が崩れています（ルールが読めるときの知らせ）: %v", n)
	}

	// 未知のキーを持つルールは domain.ParseRules が拒む（壊れた設定）
	if err := store.SetRules(context.Background(), v.db, v.pr.ID, []byte(`{"no_such_rule": true}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := domain.ParseRules([]byte(`{"no_such_rule": true}`)); err == nil {
		t.Fatal("前提が崩れています（壊れたルールが解釈できてしまう）")
	}

	n = nil
	v.ed.json(200, "POST", "/projects/ubk/next", map[string]any{}, &n)
	if n["action"] != "resumed" || hasKey(n, "budget_notice") {
		t.Errorf("壊れたルールで続きの着手が変わった: %v", n)
	}
	var r map[string]any
	v.ed.json(200, "GET", "/issues/"+id+"/usage", nil, &r)
	if r["weighted_total"] != float64(2100) || hasKey(r, "budget") {
		t.Errorf("壊れたルールで既定の重み・上限なしに落ちていない: %v", r)
	}
}

// 着手時の赤の記録（POST /issues/{id}/verify/red・MCP report_verify の expect_fail）にも、通常の記録と同じ知らせが出る
// （判定は service の recordVerify の 1 か所で、REST は postVerify を共有する）。
func TestUsageBudgetNoticeVerifyRed(t *testing.T) {
	v := newVerifyEnv(t, "ubrd", budgetRules)
	over := v.create("超過", verifyBody)
	under := v.create("未満", verifyBody)
	v.addUsage(over, "c-over", budgetOver)
	v.addUsage(under, "c-under", budgetUnder)
	want := budgetNoticeWant(over, 2100, 100)
	red := func(id string) map[string]any {
		p := v.plan(id)
		return map[string]any{"body_sha256": p.BodySHA256, "results": results(p.Commands, "ok", "fail"), "host": "mac.local", "workspace": "/w"}
	}

	var out map[string]any
	v.ed.json(201, "POST", "/issues/"+over+"/verify/red", red(over), &out)
	if out["budget_notice"] != want {
		t.Errorf("REST の赤の記録の budget_notice:\n got %v\nwant %s", out["budget_notice"], want)
	}
	// 対照: 上限に届かないイシューの赤の記録には出ない
	out = nil
	v.ed.json(201, "POST", "/issues/"+under+"/verify/red", red(under), &out)
	if hasKey(out, "budget_notice") {
		t.Errorf("上限未満の赤の記録で知らせが出た: %v", out["budget_notice"])
	}

	m := v.mcpAs(v.ed.token, map[string]string{"X-Looptrack-Project": "ubrd"})
	send := func(id string) (string, map[string]any) {
		args := red(id)
		args["id"], args["expect_fail"] = id, true
		return m.call("report_verify", args, false)
	}
	text, data := send(over)
	if data["budget_notice"] != want || data["expect_fail"] != true || !strings.Contains(text, want) {
		t.Errorf("MCP の赤の記録: budget_notice=%v expect_fail=%v\ntext=%s", data["budget_notice"], data["expect_fail"], text)
	}
	text, data = send(under)
	if hasKey(data, "budget_notice") || strings.Contains(text, "In Review\"") {
		t.Errorf("MCP の赤の記録（上限未満）で知らせが出た: %v", data)
	}
}
