package service

import (
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
)

// 工程の型ごとのゲート（gates.go）のテスト。土台は decisionEnv（時計は固定）。

const gatesOn = `{"decision":{"requests":true},"gates":{"enforce":true}}`

// 受け入れ条件 1・2: ゲートを入れたプロジェクトでは、証跡の欠けた Done を拒み、文面に段ごとの次の行動が出る。
// 同じテストでルールを入れていないプロジェクトに戻すと、同じイシューの同じ遷移が通る（対照）。
func TestGateRejectsDoneWithoutEvidence(t *testing.T) {
	e := newDecisionEnv(t, gatesOn)
	task := e.newIssue(CreateInput{Type: "task", Title: "ゲート 機能"})
	_, err := e.s.SetStatus(e.ctx, e.editor, e.demo, task.Row.ID, "Done", "", "")
	if ruleOf(err) != domain.GateRule {
		t.Fatalf("証跡の無い機能の Done が拒まれない: %v", err)
	}
	msg := err.Error()
	for _, want := range []string{task.Item.ID, "design", "green", "looptrack decision ask " + task.Item.ID, "--stage design",
		"looptrack issue verify " + task.Item.ID + " --attach-output", "--override"} {
		if !strings.Contains(msg, want) {
			t.Errorf("拒否の文面に %q が無い: %s", want, msg)
		}
	}
	if cur, _ := e.s.Detail(e.ctx, e.demo, task.Row.ID); cur.Item.Status == "Done" {
		t.Fatal("拒んだのに Done になっています")
	}

	// 対照: ルールを入れていないプロジェクトでは同じ遷移が通る
	e.setRules("")
	if _, err := e.s.SetStatus(e.ctx, e.editor, e.demo, task.Row.ID, "Done", "", ""); err != nil {
		t.Fatalf("ルールの無いプロジェクトで Done が拒まれた: %v", err)
	}
	// 対照: enforce を切にしたゲートも状態の遷移を変えない
	e.setRules(`{"gates":{"enforce":false}}`)
	other := e.newIssue(CreateInput{Type: "task", Title: "ゲート 切"})
	if _, err := e.s.SetStatus(e.ctx, e.editor, e.demo, other.Row.ID, "Done", "", ""); err != nil {
		t.Fatalf("enforce が切で Done が拒まれた: %v", err)
	}
}

// 受け入れ条件 1: 証跡がそろえば通る。bug は赤と緑、機能は設計の承認と緑（既定の段）。Canceled は見ない。
func TestGatePassesWithEvidence(t *testing.T) {
	e := newDecisionEnv(t, gatesOn)
	p := e.demo

	bug := e.redIssue(p, "bug", redBody)
	if _, err := e.s.SetStatus(e.ctx, e.editor, p, bug.Row.ID, "Done", "", ""); ruleOf(err) != domain.GateRule {
		t.Fatalf("赤も緑も無い bug: %v", err)
	}
	e.red(p, bug, "fail", "ok")
	e.greenWithEvidence(bug)
	if _, err := e.s.SetStatus(e.ctx, e.editor, p, bug.Row.ID, "Done", "", ""); err != nil {
		t.Fatalf("赤と緑のそろった bug: %v", err)
	}

	task := e.redIssue(p, "task", redBody)
	e.greenWithEvidence(task)
	_, err := e.s.SetStatus(e.ctx, e.editor, p, task.Row.ID, "Done", "", "")
	if ruleOf(err) != domain.GateRule || !strings.Contains(err.Error(), "design") || strings.Contains(err.Error(), "green:") {
		t.Fatalf("緑だけの機能は設計の段だけが欠ける: %v", err)
	}
	in := e.askInput(task.Item.ID)
	in.Kind, in.Stage, in.ApproveChoice = domain.DecisionKindApproval, domain.DecisionStageDesign, intPtr(1)
	d := e.ask(e.editor, in)
	if _, err := e.answer(web(e.editor), d.Request.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetStatus(e.ctx, e.editor, p, task.Row.ID, "Done", "", ""); err != nil {
		t.Fatalf("承認と緑のそろった機能: %v", err)
	}

	canceled := e.newIssue(CreateInput{Type: "task", Title: "ゲート 取り消し"})
	if _, err := e.s.SetStatus(e.ctx, e.editor, p, canceled.Row.ID, "Canceled", "", ""); err != nil {
		t.Errorf("Canceled はゲートを見ない: %v", err)
	}
	epic := e.newIssue(CreateInput{Type: "epic", Title: "ゲート 束ね"})
	if _, err := e.s.SetStatus(e.ctx, e.editor, p, epic.Row.ID, "Done", "", ""); err != nil {
		t.Errorf("段を持たない epic: %v", err)
	}
}

// 経路 prompt の承認（質問のツールの答えを hook が送ったもの）でも設計の段が通り、Done にできる。
// 同じテストで、承認でない選択肢の prompt の回答では段が通らないことを確かめる（対照）。
func TestGatePassesWithPromptApproval(t *testing.T) {
	e := newDecisionEnv(t, gatesOn)
	p := e.demo
	approve := func(it *Issue, option string) {
		t.Helper()
		in := e.askInput(it.Item.ID)
		in.Options = []string{"承認する", "差し戻す"}
		in.Kind, in.Stage, in.ApproveChoice = domain.DecisionKindApproval, domain.DecisionStageDesign, intPtr(1)
		d := e.ask(inSession(e.editor, "sess-g"), in)
		if _, err := e.answerPrompt(prompt(e.editor, "sess-g"), d.Request.ID, option); err != nil {
			t.Fatalf("経路 prompt の回答（%s）: %v", option, err)
		}
	}

	rejected := e.redIssue(p, "task", redBody)
	e.greenWithEvidence(rejected)
	approve(rejected, "差し戻す")
	if _, err := e.s.SetStatus(e.ctx, e.editor, p, rejected.Row.ID, "Done", "", ""); ruleOf(err) != domain.GateRule || !strings.Contains(err.Error(), "design") {
		t.Fatalf("前提が崩れています: 差し戻しの回答で設計の段が通りました: %v", err)
	}

	task := e.redIssue(p, "task", redBody)
	e.greenWithEvidence(task)
	approve(task, "承認する")
	if _, err := e.s.SetStatus(e.ctx, e.editor, p, task.Row.ID, "Done", "", ""); err != nil {
		t.Fatalf("経路 prompt の承認と緑のそろった機能: %v", err)
	}
	if cur, _ := e.s.Detail(e.ctx, p, task.Row.ID); cur.Item.Status != "Done" {
		t.Fatalf("Done になっていません: %s", cur.Item.Status)
	}
}

// 受け入れ条件 4: 理由付きの上書きで通り、rule_override に規則 gate_stages_required として残り、基準値の集計に出る。
// 起票を Done で行うときも同じ規則で拒み、上書きは同じく残る。
func TestGateOverrideCountedInBaseline(t *testing.T) {
	e := newDecisionEnv(t, gatesOn)
	task := e.newIssue(CreateInput{Type: "task", Title: "ゲート 上書き"})
	if _, err := e.s.SetStatus(e.ctx, e.editor, e.demo, task.Row.ID, "Done", "", "利用者の指示で証跡なしに閉じる"); err != nil {
		t.Fatalf("上書き: %v", err)
	}
	if _, err := e.s.Create(e.ctx, e.editor, e.demo, CreateInput{Title: "ゲート 起票", Type: "task", Status: "Done"}, i18n.JA); ruleOf(err) != domain.GateRule {
		t.Fatalf("Done の起票が拒まれない: %v", err)
	}
	if _, err := e.s.Create(e.ctx, e.editor, e.demo, CreateInput{Title: "ゲート 起票", Type: "task", Status: "Done",
		OverrideReason: "移行した記録"}, i18n.JA); err != nil {
		t.Fatalf("Done の起票の上書き: %v", err)
	}
	rep, err := e.s.BaselineReport(e.ctx, e.app, e.demo, e.clock.Add(-24*time.Hour), e.clock.Add(24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, c := range rep.Judgment.RuleOverrideByKey {
		if c.Name == domain.GateRule {
			n = c.Count
		}
	}
	if n != 2 {
		t.Errorf("基準値の上書きの規則に %s が 2 件出ない: %+v", domain.GateRule, rep.Judgment.RuleOverrideByKey)
	}
}

// 承認の前の編集を止める材料（GatePendings）: 承認の段を求める型で未承認なら印が付き、承認の後と、承認を課さない bug と、
// ゲートが切のプロジェクトでは付かない。
func TestGatePendings(t *testing.T) {
	e := newDecisionEnv(t, gatesOn)
	task := e.newIssue(CreateInput{Type: "task", Title: "ゲート 待ち"})
	bug := e.newIssue(CreateInput{Type: "bug", Title: "ゲート bug"})
	ids := []string{task.Item.ID, bug.Item.ID}
	got, err := e.s.GatePendings(e.ctx, e.demo, ids)
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := got[task.Item.ID]; !ok || g.Flow != domain.FlowFeature || g.Stage != domain.StageDesign {
		t.Errorf("未承認の機能に印が無い: %+v", got)
	}
	if _, ok := got[bug.Item.ID]; ok {
		t.Errorf("承認を課さない bug に印: %+v", got)
	}
	in := e.askInput(task.Item.ID)
	in.Kind, in.Stage, in.ApproveChoice = domain.DecisionKindApproval, domain.DecisionStageDesign, intPtr(1)
	d := e.ask(e.editor, in)
	if _, err := e.answer(web(e.editor), d.Request.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := e.s.GatePendings(e.ctx, e.demo, ids); err != nil || len(got) != 0 {
		t.Errorf("承認の後も印が残る: %+v %v", got, err)
	}
	other := e.newIssue(CreateInput{Type: "task", Title: "ゲート 切"})
	e.setRules(decisionOn)
	if got, err := e.s.GatePendings(e.ctx, e.demo, []string{other.Item.ID}); err != nil || len(got) != 0 {
		t.Errorf("ゲートが切で印: %+v %v", got, err)
	}
}

func (e *decisionEnv) greenWithEvidence(it *Issue) {
	e.t.Helper()
	at := e.mustAttach(e.editor, it, "out.txt", "PASS")
	in := e.verifyIn(e.demo, it, "ok", "ok")
	in.Attachments = []int64{at.ID}
	if _, err := e.s.RecordVerify(e.ctx, e.editor, e.demo, it.Row.ID, in, i18n.JA); err != nil {
		e.t.Fatal(err)
	}
}
