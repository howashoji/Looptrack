package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 着手時の赤（verify_red）と、規則 verify.require_red_first（DESIGN.md §9-3-4）。

const redBody = "説明\n\n## 検証コマンド\n\n```bash\nmake a\nmake b\n```\n"

// withRules はプロジェクトのルールを置き換えて、読み直したプロジェクトを返す。
func (e *attachEnv) withRules(p store.Project, raw string) store.Project {
	e.t.Helper()
	if err := store.SetRules(e.ctx, e.admin, p.ID, []byte(raw)); err != nil {
		e.t.Fatal(err)
	}
	np, err := store.ProjectByID(e.ctx, e.admin, p.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return np
}

func (e *attachEnv) redIssue(p store.Project, typ, body string) *Issue {
	e.t.Helper()
	it, err := e.s.Create(e.ctx, e.editor, p, CreateInput{Title: "赤 " + typ, Type: typ, Body: body}, i18n.JA)
	if err != nil {
		e.t.Fatal(err)
	}
	return it
}

// verifyIn は現在の本文に対する make a と make b の結果（status は順に a・b）。
func (e *attachEnv) verifyIn(p store.Project, it *Issue, a, b string) VerifyInput {
	e.t.Helper()
	cur, err := e.s.Detail(e.ctx, p, it.Row.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	code := func(st string) *int {
		n := 0
		if st == "fail" {
			n = 2
		}
		return &n
	}
	return VerifyInput{BodySHA256: domain.BodySHA256(cur.Row.Doc.BodyMain), Host: "h", Workspace: "w",
		Results: []store.VerifyResult{{Command: "make a", Status: a, ExitCode: code(a), DurationMS: 100}, {Command: "make b", Status: b, ExitCode: code(b), DurationMS: 200}}}
}

func (e *attachEnv) green(p store.Project, it *Issue) {
	e.t.Helper()
	if _, err := e.s.RecordVerify(e.ctx, e.editor, p, it.Row.ID, e.verifyIn(p, it, "ok", "ok"), i18n.JA); err != nil {
		e.t.Fatal(err)
	}
}

func (e *attachEnv) red(p store.Project, it *Issue, a, b string) {
	e.t.Helper()
	if _, err := e.s.RecordVerifyRed(e.ctx, e.editor, p, it.Row.ID, e.verifyIn(p, it, a, b), i18n.JA); err != nil {
		e.t.Fatal(err)
	}
}

func ruleOf(err error) string {
	var se *Error
	if errors.As(err, &se) {
		return se.Rule
	}
	return ""
}

func TestRecordVerifyRed(t *testing.T) {
	e := newAttachEnv(t)
	p := e.withRules(e.demo, `{"verify":{"require_on_close":true,"require_evidence":false}}`)
	it := e.redIssue(p, "bug", redBody)
	reds := func() int {
		return e.count("SELECT COUNT(*) FROM issue_events WHERE issue_id = ? AND kind = 'verify_red'", it.Row.ID)
	}

	// 起きない側: 全部成功なら記録しない（拒否してコメントも残さない）
	before := e.count("SELECT COUNT(*) FROM issue_events WHERE issue_id = ?", it.Row.ID)
	if _, err := e.s.RecordVerifyRed(e.ctx, e.editor, p, it.Row.ID, e.verifyIn(p, it, "ok", "ok"), i18n.JA); errCode(err) != "verify_red_none_failed" {
		t.Fatalf("全部成功の赤: %v", err)
	}
	if n := e.count("SELECT COUNT(*) FROM issue_events WHERE issue_id = ?", it.Row.ID); n != before || reds() != 0 {
		t.Fatalf("全部成功で記録が残った（%d → %d・赤 %d）", before, n, reds())
	}
	// 添付は受け取らない
	in := e.verifyIn(p, it, "ok", "fail")
	in.Attachments = []int64{1}
	if _, err := e.s.RecordVerifyRed(e.ctx, e.editor, p, it.Row.ID, in, i18n.JA); errCode(err) != "invalid_argument" || reds() != 0 {
		t.Fatalf("添付つきの赤: %v（赤 %d）", err, reds())
	}

	// 起きる側: 1 行が失敗すれば 1 件残り、失敗したコマンドの文字列を持つ
	rec, err := e.s.RecordVerifyRed(e.ctx, e.editor, p, it.Row.ID, e.verifyIn(p, it, "ok", "fail"), i18n.JA)
	if err != nil {
		t.Fatal(err)
	}
	if reds() != 1 {
		t.Fatalf("赤の記録 %d 件", reds())
	}
	d := e.lastEventDetail(it.Row.ID, "verify_red")
	rs, _ := d["results"].([]any)
	failed := ""
	for _, x := range rs {
		if m, _ := x.(map[string]any); m["status"] == "fail" {
			failed, _ = m["command"].(string)
		}
	}
	if failed != "make b" || d["body_sha256"] == "" || d["host"] != "h" {
		t.Errorf("detail = %v", d)
	}
	comment := rec.Issue.Row.Doc.Comments[len(rec.Issue.Row.Doc.Comments)-1].Content
	if !strings.HasPrefix(comment, "検証コマンド（着手時の赤）: 2 件中 1 件が失敗") || !strings.Contains(comment, "- fail `make b`") {
		t.Errorf("コメント = %q", comment)
	}

	// 赤は直近の verify に混ざらない: 赤だけでは「記録なし」のまま、require_on_close も拒否する
	plan, err := e.s.PlanVerify(e.ctx, e.s.DB, i18n.JA, it.Row.ID, it.Item.ID, rec.Issue.Row.Doc.BodyMain)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Last != nil {
		t.Errorf("赤が直近の verify になった: %+v", plan.Last)
	}
	if _, err := e.s.SetStatus(e.ctx, e.editor, p, it.Row.ID, "Done", "", ""); ruleOf(err) != "verify_required_on_close" {
		t.Fatalf("赤だけで Done: %v", err)
	}
	// 緑の後に赤を足しても、直近の verify は緑のまま（require_on_close も通る）
	e.green(p, it)
	e.red(p, it, "fail", "fail")
	cur, err := e.s.Detail(e.ctx, p, it.Row.ID)
	if err != nil {
		t.Fatal(err)
	}
	plan, err = e.s.PlanVerify(e.ctx, e.s.DB, i18n.JA, it.Row.ID, it.Item.ID, cur.Row.Doc.BodyMain)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Last == nil || !plan.Last.OK || plan.State() != domain.VerifyCurrent {
		t.Fatalf("直近の verify が変わった: %+v", plan.Last)
	}
	if _, err := e.s.SetStatus(e.ctx, e.editor, p, it.Row.ID, "Done", "", ""); err != nil {
		t.Fatalf("緑の後に赤を足したら Done が拒否された: %v", err)
	}
}

func TestRequireRedFirst(t *testing.T) {
	e := newAttachEnv(t)
	p := e.withRules(e.demo, `{"verify":{"require_red_first":true,"require_evidence":false}}`)
	done := func(p store.Project, it *Issue, override string) error {
		_, err := e.s.SetStatus(e.ctx, e.editor, p, it.Row.ID, "Done", "", override)
		return err
	}

	// 起きる側: 緑だけ → 422 相当（rule_violation・上書き可）
	greenOnly := e.redIssue(p, "bug", redBody)
	e.green(p, greenOnly)
	err := done(p, greenOnly, "")
	var se *Error
	if !errors.As(err, &se) || se.Code != "rule_violation" || se.Rule != "verify_red_first_required" || !se.Overridable || se.Kind != Rejected {
		t.Fatalf("緑だけの Done: %v", err)
	}
	// 赤が緑より後にしか無いものは数えない
	late := e.redIssue(p, "test", redBody)
	e.green(p, late)
	e.red(p, late, "fail", "ok")
	if err := done(p, late, ""); ruleOf(err) != "verify_red_first_required" {
		t.Fatalf("赤が緑の後だけの Done: %v", err)
	}
	// 理由付きの上書きで通り、rule_override が残る
	if err := done(p, greenOnly, "利用者の指示で赤なしに閉じる"); err != nil {
		t.Fatalf("上書き: %v", err)
	}
	if n := e.count("SELECT COUNT(*) FROM issue_events WHERE issue_id = ? AND kind = 'rule_override'", greenOnly.Row.ID); n != 1 {
		t.Errorf("rule_override %d 件", n)
	}
	// 起票で Done にするときも同じ判定（記録はありえないので拒否）
	if _, err := e.s.Create(e.ctx, e.editor, p, CreateInput{Title: "x", Type: "bug", Status: "Done", Body: redBody}, i18n.JA); ruleOf(err) != "verify_red_first_required" {
		t.Errorf("起票の Done: %v", err)
	}

	// 起きない側: 1 行でも「先に赤・後に緑」がそろえば通る（全行には求めない）
	ok := e.redIssue(p, "bug", redBody)
	e.red(p, ok, "ok", "fail")
	e.green(p, ok)
	if err := done(p, ok, ""); err != nil {
		t.Fatalf("赤の後に緑: %v", err)
	}
	// 対象外の型・節の無いイシューは拒否されない
	task := e.redIssue(p, "task", redBody)
	e.green(p, task)
	if err := done(p, task, ""); err != nil {
		t.Errorf("対象外の型: %v", err)
	}
	if err := done(p, e.redIssue(p, "bug", "説明だけ\n"), ""); err != nil {
		t.Errorf("節なし: %v", err)
	}
	// red_first_types で対象を替えられる
	p2 := e.withRules(e.other, `{"verify":{"require_red_first":true,"red_first_types":["task"],"require_evidence":false}}`)
	t2 := e.redIssue(p2, "task", redBody)
	e.green(p2, t2)
	if err := done(p2, t2, ""); ruleOf(err) != "verify_red_first_required" {
		t.Errorf("red_first_types の task: %v", err)
	}
	b2 := e.redIssue(p2, "bug", redBody)
	e.green(p2, b2)
	if err := done(p2, b2, ""); err != nil {
		t.Errorf("red_first_types の外の bug: %v", err)
	}
	// キーを設定していないプロジェクトでは判定が変わらない
	p3 := e.withRules(e.other, `{"verify":{"require_evidence":false}}`)
	b3 := e.redIssue(p3, "bug", redBody)
	e.green(p3, b3)
	if err := done(p3, b3, ""); err != nil {
		t.Errorf("キーなしのプロジェクト: %v", err)
	}
}
