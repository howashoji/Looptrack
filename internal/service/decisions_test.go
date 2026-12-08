package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 判断の依頼の service（decisions.go）のテスト。土台は attachEnv（demo の参加者は editor の ed と viewer の vi。
// root は利用者の admin で demo に参加していない）。ここでは demo に editor の ed2 を足し、時計を固定する。

type decisionEnv struct {
	*attachEnv
	editor2 Actor
	clock   time.Time
}

func newDecisionEnv(t *testing.T, rules string) *decisionEnv {
	t.Helper()
	e := &decisionEnv{attachEnv: newAttachEnv(t)}
	id, err := store.CreateUser(e.ctx, e.admin, "ed2", "ed2", "x", "member")
	if err != nil {
		t.Fatal(err)
	}
	e.editor2 = Actor{UserID: id, Via: "cli", Lang: i18n.JA}
	if err := store.SetMember(e.ctx, e.admin, e.demo.ID, id, "editor"); err != nil {
		t.Fatal(err)
	}
	e.setRules(rules)
	e.clock = time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	e.s.Now = func() time.Time { return e.clock }
	return e
}

func (e *decisionEnv) setRules(rules string) {
	e.t.Helper()
	var raw []byte
	if rules != "" {
		raw = []byte(rules)
	}
	if err := store.SetRules(e.ctx, e.admin, e.demo.ID, raw); err != nil {
		e.t.Fatal(err)
	}
	p, err := store.ProjectByID(e.ctx, e.admin, e.demo.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	e.demo = p
}

const decisionOn = `{"decision":{"requests":true}}`

func (e *decisionEnv) askInput(issue string) DecisionAskInput {
	return DecisionAskInput{Project: e.demo.Slug, Issue: issue, Question: "どちらの案で進めますか", Options: []string{"案 A", "案 B"},
		Recommended: 1, Rationale: "A は表を変えずに済むためです", OnTimeout: domain.DecisionOnTimeoutWait}
}

func (e *decisionEnv) ask(a Actor, in DecisionAskInput) *Decision {
	e.t.Helper()
	d, err := e.s.AskDecision(e.ctx, a, in)
	if err != nil {
		e.t.Fatalf("依頼: %v", err)
	}
	return d
}

func web(a Actor) Actor {
	a.Via = "web"
	return a
}

func (e *decisionEnv) answer(a Actor, id int64, choice int, note string) (*Decision, error) {
	return e.s.AnswerDecision(e.ctx, a, DecisionAnswerInput{Project: e.demo.Slug, ID: id, Choice: choice, Note: note})
}

func (e *decisionEnv) withdraw(a Actor, id int64) (*Decision, error) {
	return e.s.WithdrawDecision(e.ctx, a, DecisionWithdrawInput{Project: e.demo.Slug, ID: id})
}

// 出す: ルールが切なら decision_requests_off で拒む（入れると同じ入力が通る対照）。viewer は Forbidden。
// 回答者を省くと依頼者本人。回答者が editor 以上の参加者でなければ Invalid。Done・Canceled のイシューには出せない。
// 止めているセッションと届け先は Actor のセッション、経路は Actor の経路。
func TestDecisionAsk(t *testing.T) {
	e := newDecisionEnv(t, "")
	me := inSession(e.editor, "sess-a")
	me.Via = "mcp"
	in := e.askInput(e.issue.Item.ID)
	if _, err := e.s.AskDecision(e.ctx, me, in); memErrCode(err) != "decision_requests_off" || errKind(err) != Rejected {
		t.Fatalf("ルールが切: %v", err)
	}
	e.setRules(`{"decision":{"requests":false}}`)
	if _, err := e.s.AskDecision(e.ctx, me, in); memErrCode(err) != "decision_requests_off" {
		t.Fatalf("ルールが false: %v", err)
	}
	e.setRules(decisionOn)

	if _, err := e.s.AskDecision(e.ctx, e.viewer, in); errKind(err) != Forbidden {
		t.Errorf("viewer: %v", err)
	}
	d := e.ask(me, in)
	r := d.Request
	if r.AnswererUserID != e.editor.UserID || r.RequesterUserID != e.editor.UserID {
		t.Errorf("回答者を省いた: answerer=%d requester=%d（%d のはず）", r.AnswererUserID, r.RequesterUserID, e.editor.UserID)
	}
	if r.BlockingSession != "sess-a" || r.RequesterSession != "sess-a" || r.Via != "mcp" || d.State != domain.DecisionStatePending {
		t.Errorf("セッションと経路: %+v state=%s", r, d.State)
	}
	got, err := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, r.ID)
	if err != nil || got.Request.BlockingSession != "sess-a" || got.Request.Via != "mcp" || got.Request.IssueDisplay != e.issue.Item.ID ||
		len(got.Request.Options) != 2 || got.Request.Kind != domain.DecisionKindDecision {
		t.Errorf("読み直し: %+v %v", got, err)
	}

	// 回答者: editor 以上の参加者だけ（ed2 は通る対照）
	for _, login := range []string{e.login(e.viewer), "root", "nobody"} {
		in := e.askInput(e.issue.Item.ID)
		in.Answerer = login
		if _, err := e.s.AskDecision(e.ctx, me, in); errKind(err) != Invalid || memErrCode(err) != "decision_answerer" {
			t.Errorf("回答者 %s: %v", login, err)
		}
	}
	in2 := e.askInput(e.issue.Item.ID)
	in2.Answerer = "ed2"
	if d := e.ask(me, in2); d.Request.AnswererUserID != e.editor2.UserID {
		t.Errorf("回答者 ed2: %d", d.Request.AnswererUserID)
	}

	// 項目の誤りは domain の検査で拒む（秘密は Rejected）
	bad := e.askInput(e.issue.Item.ID)
	bad.Options = []string{"A"}
	if _, err := e.s.AskDecision(e.ctx, me, bad); errKind(err) != Invalid {
		t.Errorf("選択肢 1 個: %v", err)
	}
	bad = e.askInput(e.issue.Item.ID)
	bad.Rationale = "token=abcdef0123456789abcdef"
	if _, err := e.s.AskDecision(e.ctx, me, bad); memErrCode(err) != "decision_secret" {
		t.Errorf("根拠に秘密: %v", err)
	}

	// Done と Canceled のイシューには出せない（In Progress のイシューは通る対照は上の issue）
	for _, st := range []string{"Done", "Canceled"} {
		it, err := e.s.Create(e.ctx, e.editor, e.demo, CreateInput{Title: "閉じる " + st}, i18n.JA)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.SetStatus(e.ctx, e.editor, e.demo, it.Row.ID, st, "", ""); err != nil {
			t.Fatalf("%s にする: %v", st, err)
		}
		if _, err := e.s.AskDecision(e.ctx, me, e.askInput(it.Item.ID)); memErrCode(err) != "decision_issue_closed" {
			t.Errorf("%s のイシュー: %v", st, err)
		}
	}
}

// 取り下げ: 依頼者本人だけが通り、ほかの利用者は Forbidden。出来事が既にあれば Conflict。取り下げ後の回答も Conflict。
func TestDecisionWithdraw(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	d := e.ask(e.editor, e.askInput(e.issue.Item.ID))
	if _, err := e.withdraw(e.editor2, d.Request.ID); errKind(err) != Forbidden {
		t.Errorf("ほかの利用者の取り下げ: %v", err)
	}
	w, err := e.withdraw(e.editor, d.Request.ID)
	if err != nil || w.State != domain.DecisionStateWithdrawn {
		t.Fatalf("依頼者の取り下げ: %+v %v", w, err)
	}
	if _, err := e.withdraw(e.editor, d.Request.ID); errKind(err) != Conflict {
		t.Errorf("2 回目の取り下げ: %v", err)
	}
	if _, err := e.answer(web(e.editor), d.Request.ID, 1, ""); errKind(err) != Conflict {
		t.Errorf("取り下げ後の回答: %v", err)
	}
	// 回答済みの依頼の取り下げも Conflict
	d2 := e.ask(e.editor, e.askInput(e.issue.Item.ID))
	if _, err := e.answer(web(e.editor), d2.Request.ID, 2, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.withdraw(e.editor, d2.Request.ID); errKind(err) != Conflict {
		t.Errorf("回答後の取り下げ: %v", err)
	}
	if n := e.count("SELECT COUNT(*) FROM decision_request_events"); n != 2 {
		t.Errorf("出来事の行: %d（2 のはず）", n)
	}
}

// 回答: Web 以外の経路と、指定された回答者以外は Forbidden。範囲外の番号は Invalid。2 回目は Conflict。期限を過ぎても答えられる。
// 回答の出来事と「判断:」のコメントが同じ取引で入り、記録（issue_events）は kind comment・detail の kind decision と依頼の ID を持つ。
// 回答の後は IssueActivity がそのイシューの最後の出来事をこのコメントとして返す（鮮度ガードに更新として数えられる）。
func TestDecisionAnswer(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	in := e.askInput(e.issue.Item.ID)
	in.Answerer = "ed2"
	in.OnTimeout, in.ExpiresAt = domain.DecisionOnTimeoutRecommended, e.clock.Add(time.Minute)
	d := e.ask(inSession(e.editor, "sess-a"), in)
	id := d.Request.ID

	for _, via := range []string{"cli", "mcp", "api", ""} {
		a := e.editor2
		a.Via = via
		if _, err := e.answer(a, id, 1, ""); errKind(err) != Forbidden || memErrCode(err) != "decision_answer_web_only" {
			t.Errorf("経路 %q の回答: %v", via, err)
		}
	}
	if _, err := e.answer(web(e.editor), id, 1, ""); errKind(err) != Forbidden {
		t.Errorf("回答者でない依頼者の回答: %v", err)
	}
	for _, c := range []int{3, -1} {
		if _, err := e.answer(web(e.editor2), id, c, ""); errKind(err) != Invalid {
			t.Errorf("番号 %d: %v", c, err)
		}
	}

	// 期限を過ぎてから答える
	e.clock = e.clock.Add(time.Hour)
	if g, _ := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, id); g.State != domain.DecisionStateExpired {
		t.Fatalf("前提が崩れています: 期限を過ぎても %s", g.State)
	}
	since := e.clock.Add(-time.Second)
	before, err := store.IssueActivity(e.ctx, e.admin, []string{e.issue.Item.ID}, since)
	if err != nil || len(before) != 1 || before[0].Since != 0 {
		t.Fatalf("回答の前の活動: %+v %v", before, err)
	}
	ans, err := e.answer(web(inSession(e.editor2, "web-sess")), id, 2, "B で進めてください")
	if err != nil || ans.State != domain.DecisionStateAnswered || ans.Request.Event == nil || ans.Request.Event.Choice != 2 {
		t.Fatalf("期限後の回答: %+v %v", ans, err)
	}
	if _, err := e.answer(web(e.editor2), id, 1, ""); errKind(err) != Conflict {
		t.Errorf("2 回目の回答: %v", err)
	}

	// コメントと記録
	it, err := e.s.Detail(e.ctx, e.demo, e.issue.Row.ID)
	if err != nil || len(it.Row.Doc.Comments) == 0 {
		t.Fatalf("イシュー: %v", err)
	}
	last := it.Row.Doc.Comments[len(it.Row.Doc.Comments)-1].Content
	if domain.LeadWord(last) != domain.LeadDecision || !strings.HasPrefix(last, "判断: ") || !strings.Contains(last, "案 B") ||
		!strings.Contains(last, "#"+strconv.FormatInt(id, 10)) || !strings.Contains(last, "B で進めてください") {
		t.Errorf("回答のコメント: %q", last)
	}
	var kind, via, session, detail string
	if err := e.admin.QueryRowContext(e.ctx, "SELECT kind, via, COALESCE(session_id, ''), detail FROM issue_events WHERE issue_id = ? ORDER BY id DESC LIMIT 1",
		e.issue.Row.ID).Scan(&kind, &via, &session, &detail); err != nil {
		t.Fatal(err)
	}
	var dm map[string]any
	if err := json.Unmarshal([]byte(detail), &dm); err != nil {
		t.Fatal(err)
	}
	if kind != "comment" || via != "web" || session != "web-sess" || dm["kind"] != domain.LeadDecision || dm["decision_request"] != float64(id) {
		t.Errorf("記録: kind=%s via=%s session=%s detail=%s", kind, via, session, detail)
	}
	after, err := store.IssueActivity(e.ctx, e.admin, []string{e.issue.Item.ID}, since)
	if err != nil || len(after) != 1 || after[0].LastKind != "comment" || after[0].LastVia != "web" || after[0].Since != 1 {
		t.Errorf("回答の後の活動: %+v %v", after, err)
	}

	// 英語の利用者の回答は Decision: で始まり、同じく判断と読む
	d2 := e.ask(e.editor, e.askInput(e.issue.Item.ID))
	en := web(e.editor)
	en.Lang = i18n.EN
	if _, err := e.answer(en, d2.Request.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	it, _ = e.s.Detail(e.ctx, e.demo, e.issue.Row.ID)
	last = it.Row.Doc.Comments[len(it.Row.Doc.Comments)-1].Content
	if !strings.HasPrefix(last, "Decision: ") || domain.LeadWord(last) != domain.LeadDecision || !strings.Contains(last, "案 A") {
		t.Errorf("英語の回答のコメント: %q", last)
	}

	// 選択肢に無い答えは添える文だけで返せる（番号も文も無ければ Invalid）
	d3 := e.ask(e.editor, e.askInput(e.issue.Item.ID))
	if _, err := e.answer(web(e.editor), d3.Request.ID, 0, ""); errKind(err) != Invalid {
		t.Errorf("番号も文も無い回答: %v", err)
	}
	if a, err := e.answer(web(e.editor), d3.Request.ID, 0, "どちらでもなく C にします"); err != nil || a.Request.Event.HasChoice {
		t.Errorf("文だけの回答: %+v %v", a, err)
	}
}

func prompt(a Actor, session string) Actor {
	a.Via, a.SessionID = DecisionViaPrompt, session
	return a
}

// answerPrompt は依頼から作った書き出しの問い（hook が送るのと同じ形）への単一の選択の答えを送る。
func (e *decisionEnv) answerPrompt(a Actor, id int64, option string) (*Decision, error) {
	return e.answerPromptQ(a, id, option, e.promptHead(id), false)
}

func (e *decisionEnv) answerPromptQ(a Actor, id int64, option, question string, multi bool) (*Decision, error) {
	return e.s.AnswerDecision(e.ctx, a, DecisionAnswerInput{Project: e.demo.Slug, ID: id, Option: option, Question: question, MultiSelect: multi})
}

// promptHead は依頼 id の問いの文の書き出し（domain.DecisionPromptHead）。依頼の問いは読み直して使う。
func (e *decisionEnv) promptHead(id int64) string {
	e.t.Helper()
	d, err := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, id)
	if err != nil {
		e.t.Fatalf("依頼 #%d を読めません: %v", id, err)
	}
	return domain.DecisionPromptHead(i18n.JA, id, d.Request.Question)
}

// 経路 prompt: 依頼を出したセッション・回答者本人・選択肢の文字列の一致がそろったときだけ記録し、「判断:」のコメントに経路の行が付く。
// 拒む側（別のセッション・セッション無し・回答者でない・選択肢に無い文字列・複数の選択・空）は出来事を残さず、
// 同じ依頼に同じテストの最後で正しく答えると記録される（対照）。
func TestDecisionAnswerPrompt(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	d := e.ask(inSession(e.editor, "sess-p"), e.askInput(e.issue.Item.ID))
	id := d.Request.ID

	for name, c := range map[string]struct {
		a      Actor
		option string
		kind   Kind
		code   string
	}{
		"別のセッション":   {prompt(e.editor, "sess-other"), "案 B", Forbidden, "decision_prompt_session"},
		"セッション無し":   {prompt(e.editor, ""), "案 B", Forbidden, "decision_prompt_session"},
		"回答者でない":    {prompt(e.editor2, "sess-p"), "案 B", Forbidden, "forbidden"},
		"選択肢に無い文字列": {prompt(e.editor, "sess-p"), "案 C", Invalid, "decision_prompt_option"},
		"複数の選択":     {prompt(e.editor, "sess-p"), "案 A, 案 B", Invalid, "decision_prompt_option"},
		"前後の空白":     {prompt(e.editor, "sess-p"), " 案 B", Invalid, "decision_prompt_option"},
		"空の答え":      {prompt(e.editor, "sess-p"), "", Invalid, "decision_prompt_option"},
	} {
		if _, err := e.answerPrompt(c.a, id, c.option); errKind(err) != c.kind || memErrCode(err) != c.code {
			t.Errorf("%s: %v（code %s）", name, err, memErrCode(err))
		}
	}
	// 問いの文が依頼から作った形でなければ、選択肢と同じ文字列でも記録しない。複数選択の問いの答えも記録しない
	mark := domain.DecisionPromptMark(i18n.JA, id)
	for name, c := range map[string]struct {
		question string
		multi    bool
		code     string
	}{
		"印を含むだけの問い":   {mark + " を取り下げますか", false, "decision_prompt_question"},
		"印が後ろにある問い":   {"どちらの案で進めますか（" + mark + "）", false, "decision_prompt_question"},
		"別の依頼の印":      {domain.DecisionPromptHead(i18n.JA, id+1000, "どちらの案で進めますか"), false, "decision_prompt_question"},
		"問いの文が無い":     {"", false, "decision_prompt_question"},
		"複数選択の問い":     {e.promptHead(id), true, "decision_prompt_multi"},
		"複数選択で形も違う問い": {mark + " を取り下げますか", true, "decision_prompt_multi"},
	} {
		if _, err := e.answerPromptQ(prompt(e.editor, "sess-p"), id, "案 B", c.question, c.multi); errKind(err) != Invalid || memErrCode(err) != c.code {
			t.Errorf("%s: %v（code %s）", name, err, memErrCode(err))
		}
	}
	if g, _ := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, id); g.State != domain.DecisionStatePending {
		t.Fatalf("拒んだ回答で状態が変わりました: %s", g.State)
	}

	// 対照: 同じ依頼に、依頼を出したセッションから回答者本人が選択肢の文字列で答えると記録される（Choice は渡しても使わない）
	ans, err := e.s.AnswerDecision(e.ctx, prompt(e.editor, "sess-p"), DecisionAnswerInput{Project: e.demo.Slug, ID: id, Option: "案 B", Choice: 1,
		Question: e.promptHead(id) + "\n設計は docs/design/04.md です"})
	if err != nil || ans.State != domain.DecisionStateAnswered || ans.Request.Event == nil || ans.Request.Event.Choice != 2 ||
		ans.Request.Event.Via != DecisionViaPrompt || ans.Request.Event.ActorSession != "sess-p" {
		t.Fatalf("経路 prompt の回答: %+v %v", ans, err)
	}
	var via string
	if err := e.admin.QueryRowContext(e.ctx, "SELECT via FROM decision_request_events WHERE request_id = ?", id).Scan(&via); err != nil || via != "prompt" {
		t.Errorf("出来事の経路: %q %v", via, err)
	}
	it, err := e.s.Detail(e.ctx, e.demo, e.issue.Row.ID)
	if err != nil || len(it.Row.Doc.Comments) == 0 {
		t.Fatalf("イシュー: %v", err)
	}
	last := it.Row.Doc.Comments[len(it.Row.Doc.Comments)-1].Content
	if domain.LeadWord(last) != domain.LeadDecision || !strings.HasPrefix(last, "判断: 2. 案 B") ||
		!strings.Contains(last, i18n.T(i18n.JA, "service.decision.comment.via_prompt")) {
		t.Errorf("回答のコメント: %q", last)
	}
	var evVia, detail string
	if err := e.admin.QueryRowContext(e.ctx, "SELECT via, detail FROM issue_events WHERE issue_id = ? ORDER BY id DESC LIMIT 1",
		e.issue.Row.ID).Scan(&evVia, &detail); err != nil {
		t.Fatal(err)
	}
	var dm map[string]any
	if err := json.Unmarshal([]byte(detail), &dm); err != nil {
		t.Fatal(err)
	}
	if evVia != "api" || dm["decision_via"] != "prompt" || dm["decision_request"] != float64(id) {
		t.Errorf("イシューの出来事: via=%s detail=%s", evVia, detail)
	}
	if _, err := e.answerPrompt(prompt(e.editor, "sess-p"), id, "案 A"); errKind(err) != Conflict {
		t.Errorf("2 回目の回答: %v", err)
	}
}

// 経路 prompt: 質問のツールが推奨の選択肢に付ける末尾の「 (Recommended)」は 1 つだけ外して照合する。印の形が違うもの
// （大小・空白・全角の括弧・2 つ重ね）と、外しても選択肢に無いもの・複数の選択は拒む。対照として、印そのものを含む選択肢は
// そのままの一致が先に当たる。
func TestDecisionAnswerPromptRecommendedMark(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	d := e.ask(inSession(e.editor, "sess-r"), e.askInput(e.issue.Item.ID))
	for _, option := range []string{"案 B (recommended)", "案 B(Recommended)", "案 B  (Recommended)", "案 B（Recommended）",
		"案 B (Recommended) (Recommended)", "案 C (Recommended)", "案 A, 案 B (Recommended)", " (Recommended)"} {
		if _, err := e.answerPrompt(prompt(e.editor, "sess-r"), d.Request.ID, option); errKind(err) != Invalid || memErrCode(err) != "decision_prompt_option" {
			t.Errorf("%q: %v（code %s）", option, err, memErrCode(err))
		}
	}
	if a, err := e.answerPrompt(prompt(e.editor, "sess-r"), d.Request.ID, "案 B (Recommended)"); err != nil || a.Request.Event.Choice != 2 {
		t.Fatalf("推奨の印の付いた答え: %+v %v", a, err)
	}
	// 答えの済んだ依頼には、問いの形が崩れていても尋ね直しの案内（decision_prompt_question）ではなく閉じていると返す
	for _, q := range []string{domain.DecisionPromptMark(i18n.JA, d.Request.ID) + "（p.1）: どちらの案で進めますか", e.promptHead(d.Request.ID)} {
		if _, err := e.answerPromptQ(prompt(e.editor, "sess-r"), d.Request.ID, "案 A", q, false); memErrCode(err) != "decision_closed" {
			t.Errorf("答えの済んだ依頼への %q: %v（code %s）", q, err, memErrCode(err))
		}
	}

	in := e.askInput(e.issue.Item.ID)
	in.Options = []string{"Ship (Recommended)", "Ship"}
	dm := e.ask(inSession(e.editor, "sess-r2"), in)
	if a, err := e.answerPrompt(prompt(e.editor, "sess-r2"), dm.Request.ID, "Ship (Recommended)"); err != nil || a.Request.Event.Choice != 1 {
		t.Fatalf("印を含む選択肢はそのままの一致が先: %+v %v", a, err)
	}
}

// 経路 prompt の拒否の追加: ASCII の大小だけが違う答え・取り下げ済みの依頼への答え・viewer に下げられた回答者の答えは記録しない。
// どれも同じテストの中で、同じ形の通る答え（大小の一致・取り下げていない依頼・下げる前の回答者）を対照に置く。
func TestDecisionAnswerPromptMoreRejections(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)

	// ASCII の大小違い（approve と Approve）は別の文字列として拒み、大小の一致した答えは通る
	in := e.askInput(e.issue.Item.ID)
	in.Options = []string{"Approve", "Reject"}
	dc := e.ask(inSession(e.editor, "sess-c"), in)
	for _, option := range []string{"approve", "APPROVE"} {
		if _, err := e.answerPrompt(prompt(e.editor, "sess-c"), dc.Request.ID, option); errKind(err) != Invalid || memErrCode(err) != "decision_prompt_option" {
			t.Errorf("大小の違う答え %q: %v", option, err)
		}
	}
	if a, err := e.answerPrompt(prompt(e.editor, "sess-c"), dc.Request.ID, "Approve"); err != nil || a.Request.Event.Choice != 1 {
		t.Fatalf("対照（大小の一致した答え）: %+v %v", a, err)
	}

	// 取り下げ済みの依頼への答えは decision_closed で拒み、取り下げていない依頼への同じ答えは通る
	dw := e.ask(inSession(e.editor, "sess-w"), e.askInput(e.issue.Item.ID))
	do := e.ask(inSession(e.editor, "sess-w"), e.askInput(e.issue.Item.ID))
	if _, err := e.withdraw(e.editor, dw.Request.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.answerPrompt(prompt(e.editor, "sess-w"), dw.Request.ID, "案 A"); errKind(err) != Conflict || memErrCode(err) != "decision_closed" {
		t.Errorf("取り下げ済みの依頼への答え: %v", err)
	}
	if g, _ := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, dw.Request.ID); g.State != domain.DecisionStateWithdrawn {
		t.Errorf("取り下げ済みの依頼の状態が変わりました: %s", g.State)
	}
	if _, err := e.answerPrompt(prompt(e.editor, "sess-w"), do.Request.ID, "案 A"); err != nil {
		t.Fatalf("対照（取り下げていない依頼への答え）: %v", err)
	}

	// viewer に下げられた回答者の答えは forbidden で拒む。下げる前の同じ回答者の答えは通る
	ask2 := e.askInput(e.issue.Item.ID)
	ask2.Answerer = "ed2"
	d1 := e.ask(inSession(e.editor, "sess-v"), ask2)
	d2 := e.ask(inSession(e.editor, "sess-v"), ask2)
	if _, err := e.answerPrompt(prompt(e.editor2, "sess-v"), d1.Request.ID, "案 B"); err != nil {
		t.Fatalf("対照（editor の回答者の答え）: %v", err)
	}
	if err := store.SetMember(e.ctx, e.admin, e.demo.ID, e.editor2.UserID, "viewer"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.answerPrompt(prompt(e.editor2, "sess-v"), d2.Request.ID, "案 B"); errKind(err) != Forbidden || memErrCode(err) != "forbidden" {
		t.Errorf("viewer に下げられた回答者の答え: %v", err)
	}
	if g, _ := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, d2.Request.ID); g.State != domain.DecisionStatePending {
		t.Errorf("拒んだ答えで状態が変わりました: %s", g.State)
	}
}

// 経路 api・mcp・cli（と空）からの回答は、選択肢の文字列を付けても decision_answer_web_only で拒む。
// 同じ依頼に経路 web で答えると記録される（対照）。
func TestDecisionAnswerOtherRoutesStillRejected(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	d := e.ask(inSession(e.editor, "sess-p"), e.askInput(e.issue.Item.ID))
	for _, via := range []string{"api", "mcp", "cli", ""} {
		a := inSession(e.editor, "sess-p")
		a.Via = via
		_, err := e.s.AnswerDecision(e.ctx, a, DecisionAnswerInput{Project: e.demo.Slug, ID: d.Request.ID, Choice: 1, Option: "案 A"})
		if errKind(err) != Forbidden || memErrCode(err) != "decision_answer_web_only" {
			t.Errorf("経路 %q の回答: %v", via, err)
		}
	}
	if _, err := e.answer(web(e.editor), d.Request.ID, 1, ""); err != nil {
		t.Fatalf("対照の Web の回答: %v", err)
	}
}

// コメントが拒まれたら、回答の出来事の行も残らない（同じ取引）。拒まれない回答は出来事とコメントが両方入る（対照）。
func TestDecisionAnswerRollsBackWithComment(t *testing.T) {
	e := newDecisionEnv(t, `{"decision":{"requests":true},"forbid_checkbox_pattern":{"env":"本番","action":"反映","ask":"依頼"}}`)
	d := e.ask(e.editor, e.askInput(e.issue.Item.ID))
	comments := func() int {
		it, err := e.s.Detail(e.ctx, e.demo, e.issue.Row.ID)
		if err != nil {
			t.Fatal(err)
		}
		return len(it.Row.Doc.Comments)
	}
	n0 := comments()
	_, err := e.answer(web(e.editor), d.Request.ID, 1, "- [ ] 本番への反映を依頼する")
	if memErrCode(err) != "rule_violation" {
		t.Fatalf("前提が崩れています: コメントが拒まれない: %v", err)
	}
	if n := e.count("SELECT COUNT(*) FROM decision_request_events"); n != 0 {
		t.Errorf("コメントが拒まれたのに出来事の行が %d 件残った", n)
	}
	if comments() != n0 {
		t.Error("コメントが拒まれたのにコメントが増えた")
	}
	if g, _ := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, d.Request.ID); g.State != domain.DecisionStatePending {
		t.Errorf("拒まれた後の状態: %s", g.State)
	}
	// 添える文の秘密は、comment.reject_secret に関わらず拒む
	e.setRules(`{"decision":{"requests":true},"comment":{"reject_secret":false}}`)
	if _, err := e.answer(web(e.editor), d.Request.ID, 1, "token=abcdef0123456789abcdef"); memErrCode(err) != "decision_secret" {
		t.Errorf("添える文の秘密: %v", err)
	}
	// 対照: 拒まれない回答は両方入る
	if _, err := e.answer(web(e.editor), d.Request.ID, 1, "本番は別の手順で入れます"); err != nil {
		t.Fatal(err)
	}
	if n := e.count("SELECT COUNT(*) FROM decision_request_events"); n != 1 || comments() != n0+1 {
		t.Errorf("通った回答: 出来事 %d 件・コメント %d 件", n, comments()-n0)
	}
}

// 一覧と 1 件の状態は出来事と読む時点の時刻から引く。期限切れの判定は表の行を書き換えない。
func TestDecisionStates(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	waiting := e.ask(e.editor, e.askInput(e.issue.Item.ID))
	answered := e.ask(e.editor, e.askInput(e.issue.Item.ID))
	withdrawn := e.ask(e.editor, e.askInput(e.issue.Item.ID))
	exp := e.askInput(e.issue.Item.ID)
	exp.ExpiresAt = e.clock.Add(time.Minute)
	expiring := e.ask(e.editor, exp)
	if _, err := e.answer(web(e.editor), answered.Request.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.withdraw(e.editor, withdrawn.Request.ID); err != nil {
		t.Fatal(err)
	}
	states := func() map[int64]string {
		list, err := e.s.ListDecisions(e.ctx, e.viewer, e.demo.Slug, 0)
		if err != nil {
			t.Fatal(err)
		}
		m := map[int64]string{}
		for _, d := range list {
			m[d.Request.ID] = d.State
		}
		return m
	}
	want := map[int64]string{waiting.Request.ID: domain.DecisionStatePending, answered.Request.ID: domain.DecisionStateAnswered,
		withdrawn.Request.ID: domain.DecisionStateWithdrawn, expiring.Request.ID: domain.DecisionStatePending}
	check := func(label string) {
		t.Helper()
		got := states()
		for id, w := range want {
			if got[id] != w {
				t.Errorf("%s: #%d は %q（%q のはず）", label, id, got[id], w)
			}
			if d, err := e.s.GetDecision(e.ctx, e.viewer, e.demo.Slug, id); err != nil || d.State != w {
				t.Errorf("%s: 1 件の #%d: %+v %v", label, id, d, err)
			}
		}
	}
	check("期限前")
	e.clock = e.clock.Add(2 * time.Minute)
	want[expiring.Request.ID] = domain.DecisionStateExpired
	check("期限後")
	// 期限切れは読んだだけで行を足さない
	if n := e.count("SELECT COUNT(*) FROM decision_request_events"); n != 2 {
		t.Errorf("出来事の行: %d（2 のはず）", n)
	}
	if n := e.count("SELECT COUNT(*) FROM decision_requests WHERE id = ? AND expires_at IS NOT NULL", expiring.Request.ID); n != 1 {
		t.Errorf("期限の行: %d", n)
	}
	if _, err := e.s.GetDecision(e.ctx, e.viewer, e.demo.Slug, 9999); errKind(err) != NotFound {
		t.Errorf("無い依頼: %v", err)
	}
}

// 届け: 依頼者のセッションに、届いた記録の無い回答と期限切れだけを返す。届いた記録を付けた後は返さない。
// 期限切れを届けた後に来た回答は、別の種類の記録としてもう一度届く。
func TestDecisionDelivery(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	me := inSession(e.editor, "sess-a")
	pending := func(a Actor) (answers, expired []int64) {
		t.Helper()
		p, err := e.s.PendingDecisions(e.ctx, a, e.demo.Slug, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range p.Answers {
			answers = append(answers, d.Request.ID)
		}
		for _, d := range p.Expired {
			expired = append(expired, d.Request.ID)
		}
		return answers, expired
	}
	waiting := e.ask(me, e.askInput(e.issue.Item.ID))
	answered := e.ask(me, e.askInput(e.issue.Item.ID))
	withdrawn := e.ask(me, e.askInput(e.issue.Item.ID))
	exp := e.askInput(e.issue.Item.ID)
	exp.ExpiresAt = e.clock.Add(time.Minute)
	expiring := e.ask(me, exp)
	other := e.ask(inSession(e.editor, "sess-b"), e.askInput(e.issue.Item.ID))
	_ = waiting

	if a, x := pending(me); len(a) != 0 || len(x) != 0 {
		t.Fatalf("何も起きていない: %v %v", a, x)
	}
	for _, id := range []int64{answered.Request.ID, other.Request.ID} {
		if _, err := e.answer(web(e.editor), id, 1, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.withdraw(me, withdrawn.Request.ID); err != nil {
		t.Fatal(err)
	}
	e.clock = e.clock.Add(2 * time.Minute)

	a, x := pending(me)
	if len(a) != 1 || a[0] != answered.Request.ID || len(x) != 1 || x[0] != expiring.Request.ID {
		t.Fatalf("届け: answers=%v expired=%v（%d と %d のはず）", a, x, answered.Request.ID, expiring.Request.ID)
	}
	// ほかのセッション・ほかの利用者には届かない
	if a, x := pending(inSession(e.editor, "sess-c")); len(a) != 0 || len(x) != 0 {
		t.Errorf("別のセッション: %v %v", a, x)
	}
	if a, _ := pending(inSession(e.editor, "sess-b")); len(a) != 1 || a[0] != other.Request.ID {
		t.Errorf("sess-b: %v", a)
	}
	if a, x := pending(inSession(e.editor2, "sess-a")); len(a) != 0 || len(x) != 0 {
		t.Errorf("同じセッション ID を名乗るほかの利用者: %v %v", a, x)
	}
	// 種類に合わない記録と届け先でない記録は付けない
	n, err := e.s.MarkDecisionsDelivered(e.ctx, me, e.demo.Slug, []DecisionReceipt{{ID: waiting.Request.ID, Kind: store.DecisionReceiptDeliver},
		{ID: expiring.Request.ID, Kind: store.DecisionReceiptDeliver}, {ID: answered.Request.ID, Kind: store.DecisionReceiptExpire},
		{ID: other.Request.ID, Kind: store.DecisionReceiptDeliver}})
	if err != nil || n != 0 {
		t.Errorf("合わない記録: %d %v", n, err)
	}
	if a, x := pending(me); len(a) != 1 || len(x) != 1 {
		t.Fatalf("前提が崩れています: 合わない記録で届けが減った: %v %v", a, x)
	}
	n, err = e.s.MarkDecisionsDelivered(e.ctx, me, e.demo.Slug, []DecisionReceipt{{ID: answered.Request.ID, Kind: store.DecisionReceiptDeliver},
		{ID: expiring.Request.ID, Kind: store.DecisionReceiptExpire}})
	if err != nil || n != 2 {
		t.Fatalf("届いた記録: %d %v", n, err)
	}
	if a, x := pending(me); len(a) != 0 || len(x) != 0 {
		t.Errorf("記録の後: %v %v", a, x)
	}
	// 期限切れを届けた後の回答は、回答としてもう一度届く
	if _, err := e.answer(web(e.editor), expiring.Request.ID, 2, ""); err != nil {
		t.Fatal(err)
	}
	if a, x := pending(me); len(a) != 1 || a[0] != expiring.Request.ID || len(x) != 0 {
		t.Errorf("期限切れの後の回答: %v %v", a, x)
	}
	if n, err := e.s.MarkDecisionsDelivered(e.ctx, me, e.demo.Slug, []DecisionReceipt{{ID: expiring.Request.ID, Kind: store.DecisionReceiptDeliver}}); err != nil || n != 1 {
		t.Errorf("回答の記録: %d %v", n, err)
	}
	if a, x := pending(me); len(a) != 0 || len(x) != 0 {
		t.Errorf("回答の記録の後: %v %v", a, x)
	}
	if _, err := e.s.MarkDecisionsDelivered(e.ctx, me, e.demo.Slug, []DecisionReceipt{{ID: 1, Kind: "read"}}); errKind(err) != Invalid {
		t.Errorf("知らない種類: %v", err)
	}
}

// ReadDecision は読んだのが届け先のときだけ届いた記録を付ける。種類は状態で選ぶ（回答済みは deliver・期限切れは expire）。
// 待ち・取り下げ・届け先でない読み手（別のセッション・別の利用者）は何も付けない（同じ依頼を届け先が読むと付く対照つき）。
func TestReadDecision(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	me := inSession(e.editor, "sess-a")
	read := func(a Actor, id int64) (string, int64) {
		t.Helper()
		d, n, err := e.s.ReadDecision(e.ctx, a, e.demo.Slug, id)
		if err != nil {
			t.Fatal(err)
		}
		return d.State, n
	}
	pendingCount := func() (int, int) {
		t.Helper()
		p, err := e.s.PendingDecisions(e.ctx, me, e.demo.Slug, 0)
		if err != nil {
			t.Fatal(err)
		}
		return len(p.Answers), len(p.Expired)
	}
	waiting := e.ask(me, e.askInput(e.issue.Item.ID))
	answered := e.ask(me, e.askInput(e.issue.Item.ID))
	withdrawn := e.ask(me, e.askInput(e.issue.Item.ID))
	exp := e.askInput(e.issue.Item.ID)
	exp.ExpiresAt = e.clock.Add(time.Minute)
	expiring := e.ask(me, exp)
	if _, err := e.answer(web(e.editor), answered.Request.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.withdraw(me, withdrawn.Request.ID); err != nil {
		t.Fatal(err)
	}
	e.clock = e.clock.Add(2 * time.Minute)

	if st, n := read(me, waiting.Request.ID); st != domain.DecisionStatePending || n != 0 {
		t.Errorf("待ち: %s %d", st, n)
	}
	if st, n := read(me, withdrawn.Request.ID); st != domain.DecisionStateWithdrawn || n != 0 {
		t.Errorf("取り下げ: %s %d", st, n)
	}
	for _, a := range []Actor{inSession(e.editor, "sess-b"), inSession(e.editor2, "sess-a"), inSession(e.viewer, "sess-a")} {
		for _, id := range []int64{answered.Request.ID, expiring.Request.ID} {
			if _, n := read(a, id); n != 0 {
				t.Errorf("届け先でない読み手（利用者 %d・%s）が #%d に記録を付けた", a.UserID, a.SessionID, id)
			}
		}
	}
	if a, x := pendingCount(); a != 1 || x != 1 {
		t.Fatalf("前提が崩れています: 届け先でない読み手で届けが減った: %d %d", a, x)
	}
	if st, n := read(me, answered.Request.ID); st != domain.DecisionStateAnswered || n != 1 {
		t.Errorf("回答済み: %s %d", st, n)
	}
	if st, n := read(me, expiring.Request.ID); st != domain.DecisionStateExpired || n != 1 {
		t.Errorf("期限切れ: %s %d", st, n)
	}
	if a, x := pendingCount(); a != 0 || x != 0 {
		t.Errorf("読んだ後の届け: %d %d", a, x)
	}
	if _, n := read(me, answered.Request.ID); n != 0 {
		t.Errorf("2 回目の読み取りで記録が増えた: %d", n)
	}
	if _, _, err := e.s.ReadDecision(e.ctx, me, e.demo.Slug, 99999); errKind(err) != NotFound {
		t.Errorf("無い依頼: %v", err)
	}
}

// 回答と取り下げは操作した時点の役割を見る。依頼の後に viewer に下げられた回答者は答えられず、依頼者は取り下げられない。
// 下げない ed2 は同じ形で通る（同じテストの対照）。
func TestDecisionRoleAtOperation(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	ed2, err := store.UserByID(e.ctx, e.admin, e.editor2.UserID)
	if err != nil {
		t.Fatal(err)
	}
	demote := func() {
		t.Helper()
		if _, err := e.s.SetMembership(e.ctx, e.root, e.demo, ed2, "viewer", ""); err != nil {
			t.Fatalf("viewer に下げる: %v", err)
		}
	}
	promote := func() {
		t.Helper()
		if _, err := e.s.SetMembership(e.ctx, e.root, e.demo, ed2, "editor", ""); err != nil {
			t.Fatalf("editor に戻す: %v", err)
		}
	}
	in := e.askInput(e.issue.Item.ID)
	in.Answerer = "ed2"
	control := e.ask(e.editor, in)
	if _, err := e.answer(web(e.editor2), control.Request.ID, 1, ""); err != nil {
		t.Fatalf("対照: editor の ed2 の回答: %v", err)
	}
	target := e.ask(e.editor, in)
	demote()
	if _, err := e.answer(web(e.editor2), target.Request.ID, 1, ""); errKind(err) != Forbidden {
		t.Errorf("viewer に下げた回答者の回答: %v", err)
	}
	promote()

	// 取り下げ: ed2 が出した依頼
	own := e.ask(e.editor2, e.askInput(e.issue.Item.ID))
	if _, err := e.withdraw(e.editor2, own.Request.ID); err != nil {
		t.Fatalf("対照: editor の ed2 の取り下げ: %v", err)
	}
	own2 := e.ask(e.editor2, e.askInput(e.issue.Item.ID))
	demote()
	if _, err := e.withdraw(e.editor2, own2.Request.ID); errKind(err) != Forbidden {
		t.Errorf("viewer に下げた依頼者の取り下げ: %v", err)
	}
	if n := e.count("SELECT COUNT(*) FROM decision_request_events"); n != 2 {
		t.Errorf("出来事の行: %d（対照の 2 件だけのはず）", n)
	}
}

// 期限は読む時点の時刻より後に限る。過去と今ちょうどは Invalid、未来は通る（対照）。
func TestDecisionAskRejectsPastExpiry(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	for _, at := range []time.Time{e.clock.Add(-time.Minute), e.clock} {
		in := e.askInput(e.issue.Item.ID)
		in.ExpiresAt = at
		if _, err := e.s.AskDecision(e.ctx, e.editor, in); errKind(err) != Invalid {
			t.Errorf("期限 %v（今 %v）: %v", at, e.clock, err)
		}
	}
	in := e.askInput(e.issue.Item.ID)
	in.ExpiresAt = e.clock.Add(time.Second)
	if d := e.ask(e.editor, in); d.State != domain.DecisionStatePending {
		t.Errorf("未来の期限: %s", d.State)
	}
	if n := e.count("SELECT COUNT(*) FROM decision_requests"); n != 1 {
		t.Errorf("依頼の行: %d（未来の期限の 1 件だけのはず）", n)
	}
}

// 出す: 承認する段と承認に当たる番号を受けて保存し、読み直しても同じ値で返す。段の 4 値以外・approval で番号が無いか選択肢の数を
// 超える・decision に番号、は domain の検査で Invalid に拒む（同じ入力から段と番号だけを直した依頼が通るのが対照）。
func TestDecisionAskStageAndApproveChoice(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	me := inSession(e.editor, "sess-a")
	approve := func(n int) *int { return &n }

	in := e.askInput(e.issue.Item.ID)
	in.Kind, in.Stage, in.ApproveChoice = domain.DecisionKindApproval, domain.DecisionStageDesign, approve(2)
	d := e.ask(me, in)
	if r := d.Request; r.Stage != domain.DecisionStageDesign || !r.HasApproveChoice || r.ApproveChoice != 2 {
		t.Errorf("出した依頼: stage=%q approve=%d/%v", r.Stage, r.ApproveChoice, r.HasApproveChoice)
	}
	got, err := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, d.Request.ID)
	if err != nil || got.Request.Stage != domain.DecisionStageDesign || !got.Request.HasApproveChoice || got.Request.ApproveChoice != 2 {
		t.Errorf("読み直し: %+v %v", got, err)
	}
	plain := e.ask(me, e.askInput(e.issue.Item.ID))
	if plain.Request.Stage != "" || plain.Request.HasApproveChoice {
		t.Errorf("段を省いた decision: stage=%q approve=%v", plain.Request.Stage, plain.Request.HasApproveChoice)
	}

	for _, tc := range []struct {
		name  string
		mod   func(*DecisionAskInput)
		field string
	}{
		{"段が review", func(in *DecisionAskInput) { in.Stage = "review" }, "stage"},
		{"approval で番号が無い", func(in *DecisionAskInput) { in.Kind = domain.DecisionKindApproval }, "approve_choice"},
		{"approval で番号が選択肢の数を超える", func(in *DecisionAskInput) { in.Kind, in.ApproveChoice = domain.DecisionKindApproval, approve(3) }, "approve_choice"},
		{"decision に番号", func(in *DecisionAskInput) { in.ApproveChoice = approve(1) }, "approve_choice"},
	} {
		in := e.askInput(e.issue.Item.ID)
		tc.mod(&in)
		_, err := e.s.AskDecision(e.ctx, me, in)
		var de *domain.DecisionError
		if errKind(err) != Invalid || !errors.As(err, &de) || de.Field != tc.field {
			t.Errorf("%s: %v（Invalid・field %s のはず）", tc.name, err, tc.field)
		}
	}
}

// DeliverDecisions は届いた記録を先に付けて、未届の回答と期限切れを返す（2 回目は返さない。1 回目が対照）。
// decision.requests を切にしたプロジェクトでは PendingDecisions も DeliverDecisions も空を返し、記録しない（入に戻すと同じものが出る）。
// GetDecision は届いた記録（セッション・種類・時刻）を Receipts に載せ、読んだだけでは記録しない。
func TestDeliverDecisionsAndReceipts(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	me := inSession(e.editor, "sess-a")
	answered := e.ask(me, e.askInput(e.issue.Item.ID))
	exp := e.askInput(e.issue.Item.ID)
	exp.ExpiresAt = e.clock.Add(time.Minute)
	expiring := e.ask(me, exp)
	if _, err := e.answer(web(e.editor), answered.Request.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	e.clock = e.clock.Add(2 * time.Minute)
	get := func(id int64) *Decision {
		t.Helper()
		d, err := e.s.GetDecision(e.ctx, e.viewer, e.demo.Slug, id)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if d := get(answered.Request.ID); d.Receipts == nil || len(d.Receipts) != 0 {
		t.Fatalf("届く前の Receipts: %#v（空で nil でないはず）", d.Receipts)
	}

	e.setRules("")
	if p, err := e.s.DeliverDecisions(e.ctx, me, e.demo.Slug, 0); err != nil || len(p.Answers)+len(p.Expired) != 0 {
		t.Fatalf("切のプロジェクトの届け: %+v %v", p, err)
	}
	e.setRules(decisionOn)
	p, err := e.s.DeliverDecisions(e.ctx, me, e.demo.Slug, 0)
	if err != nil || len(p.Answers) != 1 || p.Answers[0].Request.ID != answered.Request.ID || len(p.Expired) != 1 || p.Expired[0].Request.ID != expiring.Request.ID {
		t.Fatalf("1 回目の届け: %+v %v", p, err)
	}
	if p, err := e.s.DeliverDecisions(e.ctx, me, e.demo.Slug, 0); err != nil || len(p.Answers)+len(p.Expired) != 0 {
		t.Errorf("2 回目の届け: %+v %v", p, err)
	}
	for _, c := range []struct {
		id   int64
		kind string
	}{{answered.Request.ID, store.DecisionReceiptDeliver}, {expiring.Request.ID, store.DecisionReceiptExpire}} {
		rs := get(c.id).Receipts
		if len(rs) != 1 || rs[0].SessionID != "sess-a" || rs[0].Kind != c.kind || rs[0].UserID != e.editor.UserID || rs[0].CreatedAt.IsZero() {
			t.Errorf("#%d の Receipts: %+v（%s のはず）", c.id, rs, c.kind)
		}
	}
	// ReadDecision も付けた記録を Receipts に載せる
	other := e.ask(me, e.askInput(e.issue.Item.ID))
	if _, err := e.answer(web(e.editor), other.Request.ID, 2, ""); err != nil {
		t.Fatal(err)
	}
	if d, n, err := e.s.ReadDecision(e.ctx, me, e.demo.Slug, other.Request.ID); err != nil || n != 1 || len(d.Receipts) != 1 {
		t.Errorf("ReadDecision の Receipts: %+v %d %v", d, n, err)
	}
}

// DeliverDecisions は記録を先に付け、この呼び出しで新しく記録できたものだけを返す。同じセッションで並行に呼んでも、
// 同じ依頼を返すのは 1 回だけになる（主キーの重複で取り合うので、MySQL と SQLite のどちらでも同じ）。
// SQLite は接続が 1 本で呼び出しがほぼ直列になるので、読んでから記録する古い形もここではほとんど落ちない。
// 重なりの判定は継ぎ目で順を決める TestDeliverDecisionsInterleaved が担う。
// 先に別の経路（ReadDecision）が記録した依頼は返さない。対照は、記録の無い依頼が 1 回は返ること。
func TestDeliverDecisionsConcurrent(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	me := inSession(e.editor, "sess-a")
	var ids []int64
	for i := 0; i < 6; i++ {
		d := e.ask(me, e.askInput(e.issue.Item.ID))
		if _, err := e.answer(web(e.editor), d.Request.ID, 1, ""); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.Request.ID)
	}
	exp := e.askInput(e.issue.Item.ID)
	exp.ExpiresAt = e.clock.Add(time.Minute)
	expiring := e.ask(me, exp)
	e.clock = e.clock.Add(2 * time.Minute)
	// 先に decision_status の経路で 1 件だけ記録しておく（返らないはず）
	if _, n, err := e.s.ReadDecision(e.ctx, me, e.demo.Slug, ids[0]); err != nil || n != 1 {
		t.Fatalf("前提が崩れています: ReadDecision が記録しない: %d %v", n, err)
	}
	const callers = 8
	var wg sync.WaitGroup
	results := make([]*DecisionPending, callers)
	errs := make([]error, callers)
	start := make(chan struct{})
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = e.s.DeliverDecisions(e.ctx, me, e.demo.Slug, 0)
		}(i)
	}
	close(start)
	wg.Wait()
	got := map[string]int{}
	for i := 0; i < callers; i++ {
		if errs[i] != nil {
			t.Fatalf("%d 本目の届け: %v", i, errs[i])
		}
		for _, d := range results[i].Answers {
			got[fmt.Sprintf("deliver#%d", d.Request.ID)]++
		}
		for _, d := range results[i].Expired {
			got[fmt.Sprintf("expire#%d", d.Request.ID)]++
		}
	}
	want := map[string]int{fmt.Sprintf("expire#%d", expiring.Request.ID): 1}
	for _, id := range ids[1:] {
		want[fmt.Sprintf("deliver#%d", id)] = 1
	}
	if len(got) != len(want) {
		t.Errorf("並行の届けで返った依頼: %v（%v のはず）", got, want)
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%s を返した回数: %d（1 のはず）", k, got[k])
		}
	}
	if got[fmt.Sprintf("deliver#%d", ids[0])] != 0 {
		t.Errorf("先に記録した #%d を返した", ids[0])
	}
	// 記録は依頼ごとに 1 行
	for _, id := range append(ids, expiring.Request.ID) {
		d, err := e.s.GetDecision(e.ctx, e.viewer, e.demo.Slug, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Receipts) != 1 {
			t.Errorf("#%d の Receipts: %+v（1 行のはず）", id, d.Receipts)
		}
	}
}

// DeliverDecisions が読んでから記録を付けるまでの間に、同じセッションの別の経路の届けが同じ依頼を受け取ったら、
// 後から記録しようとした側は何も返さない（読んだだけでは自分の分にならない）。間に挟んだ側が回答と期限切れを受け取るのが対照。
func TestDeliverDecisionsInterleaved(t *testing.T) {
	e := newDecisionEnv(t, decisionOn)
	me := inSession(e.editor, "sess-a")
	answered := e.ask(me, e.askInput(e.issue.Item.ID))
	if _, err := e.answer(web(e.editor), answered.Request.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	exp := e.askInput(e.issue.Item.ID)
	exp.ExpiresAt = e.clock.Add(time.Minute)
	expiring := e.ask(me, exp)
	e.clock = e.clock.Add(2 * time.Minute)
	var inner *DecisionPending
	e.s.DecisionsRead = func() {
		e.s.DecisionsRead = nil // 挟むのは 1 回だけ
		var err error
		if inner, err = e.s.DeliverDecisions(e.ctx, me, e.demo.Slug, 0); err != nil {
			t.Fatal(err)
		}
	}
	outer, err := e.s.DeliverDecisions(e.ctx, me, e.demo.Slug, 0)
	if err != nil {
		t.Fatal(err)
	}
	if inner == nil || len(inner.Answers) != 1 || inner.Answers[0].Request.ID != answered.Request.ID ||
		len(inner.Expired) != 1 || inner.Expired[0].Request.ID != expiring.Request.ID {
		t.Fatalf("前提が崩れています: 間に挟んだ届けが回答と期限切れを受け取らない: %+v", inner)
	}
	if len(outer.Answers)+len(outer.Expired) != 0 {
		t.Errorf("先に読んだ側も同じ依頼を返した（2 度届く）: answers=%d expired=%d", len(outer.Answers), len(outer.Expired))
	}
}
