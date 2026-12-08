package core

// post-ask-decision-answer（Claude Code の PostToolUse・matcher AskUserQuestion）: 利用者が質問のツールで答えた判断の依頼の
// 回答を、経路 prompt でサーバに送る（docs/server/DESIGN.md の判断の依頼の節）。
//
// 入力の形は Claude Code の公開文書（hooks の PostToolUse と AskUserQuestion）と会話記録の実物で確かめた:
// tool_input は {questions: [{question, header, options: [{label, description}], multiSelect}]}、
// tool_response は {questions: […], answers: {<問いの文>: <選んだ label>}}（複数選択は label をカンマでつなぐ）。
//
// どの依頼への答えかは、AI が問いの文の先頭に入れた印（「判断 #<ID>:」か「Decision #<ID>:」。domain.DecisionPromptMarkID）で決める。
// 先頭に印の無い問い（文の途中に印が出てくるだけの問いを含む）には何も送らず、何も出さない。
// 先頭の印の後ろで書き出しを崩した問い（括弧の注記の後のコロン・ID の並び。domain.DecisionPromptNearMissIDs）は、印の ID ごとに
// 古いサーバへの送り直しをせずに送る。サーバは問いの形で拒んで正しい書き出しを返すので、記録しなかったことと書き出しを 1 行ずつ
// 文脈に入れる（黙って見送ると、AI は記録されたかどうかを推し量って同じ承認を尋ね直す）。
// 印のある問いは、問いの文と複数選択かどうかを答えに添えて送る。依頼から作った形の問いか・
// 複数選択でないか・依頼を出したセッションか・回答者本人か・選択肢と同じ文字列かはサーバが決めるので、ここでは見ない。
// 結果（記録できた・拒まれた）は 1 行ずつ文脈に入れる。拒まれた答えは記録されないので、AI が Web の受信箱へ案内できるようにする。
// サーバの設定が無いときは何もしない（ほかの hook と同じ fail-open）。
//
// loop の kit を入れていない Claude Code のプロジェクトでも答えを記録できるよう、core の配線に入れる（kitinit の coreWants）。
// Codex・Copilot には相当する質問のツールの PostToolUse が無いので配線しない。

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/cli"
	"github.com/howashoji/looptrack/internal/client/session"
	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// askUserQuestionTool は Claude Code の質問のツールの名前。
const askUserQuestionTool = "AskUserQuestion"

// decisionPromptTimeout は 1 要求の待ち時間。decisionPromptBudget は締切の無い ctx の持ち時間、
// decisionPromptMargin は持ち時間の締切の手前に残す時間（結果を書き出す分）。
const (
	decisionPromptTimeout = 1500 * time.Millisecond
	decisionPromptBudget  = 3500 * time.Millisecond
	decisionPromptMargin  = 300 * time.Millisecond
)

// promptAnswer は印の付いた問い 1 つへの答え。
type promptAnswer struct {
	ID          int64
	Option      string
	Question    string
	MultiSelect bool
	// NearMiss は書き出しを崩した問い（domain.DecisionPromptNearMissIDs）への答え
	NearMiss bool
}

// promptAnswers は tool_response の answers から、印の付いた問いへの答えを問いの文の順に返す。
func promptAnswers(ev hookio.Event) []promptAnswer {
	if ev.Tool == nil || ev.Tool.Response == nil || ev.Tool.Response.Failed {
		return nil
	}
	resp, _ := ev.Tool.Response.Raw.(map[string]any)
	answers, _ := resp["answers"].(map[string]any)
	questions := make([]string, 0, len(answers))
	for q := range answers {
		questions = append(questions, q)
	}
	sort.Strings(questions)
	var out []promptAnswer
	for _, q := range questions {
		option, _ := answers[q].(string)
		if option == "" {
			continue
		}
		if id, ok := domain.DecisionPromptMarkID(q); ok {
			out = append(out, promptAnswer{ID: id, Option: option, Question: q, MultiSelect: multiSelect(ev, q)})
			continue
		}
		for _, id := range domain.DecisionPromptNearMissIDs(q) {
			out = append(out, promptAnswer{ID: id, Option: option, Question: q, MultiSelect: multiSelect(ev, q), NearMiss: true})
		}
	}
	return out
}

// multiSelect は問いの文 q の問いが複数選択だったか。tool_input と tool_response の questions のどちらかが真なら真
// （見つからなければ偽。偽でもサーバは選択肢と同じ文字列かを見るので、カンマでつないだ答えの多くはそこで拒まれる）。
func multiSelect(ev hookio.Event, q string) bool {
	lists := []any{ev.Tool.Input["questions"]}
	if resp, ok := ev.Tool.Response.Raw.(map[string]any); ok {
		lists = append(lists, resp["questions"])
	}
	for _, l := range lists {
		items, _ := l.([]any)
		for _, it := range items {
			m, _ := it.(map[string]any)
			if text, _ := m["question"].(string); text == q {
				if b, _ := m["multiSelect"].(bool); b {
					return true
				}
			}
		}
	}
	return false
}

// PostAskDecisionAnswer は印の付いた問いへの利用者の答えを、判断の依頼の回答として送る。
func PostAskDecisionAnswer(ctx context.Context, c *Call, ev hookio.Event) (hookio.Result, error) {
	if ev.Tool == nil || ev.Tool.RawName != askUserQuestionTool {
		return hookio.Result{}, nil
	}
	answers := promptAnswers(ev)
	if len(answers) == 0 {
		return hookio.Result{}, nil // 印の無い質問・答えの無い結果
	}
	root := ev.ProjectDir
	if root == "" {
		root = c.root()
	}
	lang := c.lang()
	vars := session.WithHookSession(*c.Vars, hookSessionID(ev))
	m, err := cli.NewMemoryAccess(vars, root, lang, decisionPromptTimeout)
	if err != nil {
		return hookio.Result{}, nil // サーバの設定が無い
	}
	deadline := time.Now().Add(decisionPromptBudget)
	if d, ok := ctx.Deadline(); ok {
		deadline = d.Add(-decisionPromptMargin)
	}
	reqCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	m.WithContext(reqCtx)
	var lines []string
	failed := false
	for _, a := range answers {
		send := m.DecisionPromptAnswer
		if a.NearMiss {
			send = m.DecisionPromptCheck
		}
		if err := send(a.ID, a.Option, a.Question, a.MultiSelect); err != nil {
			failed = true
			// 問いの形で拒まれた答えは、受信箱へ回さずに正しい書き出し（サーバの理由に入る）で尋ね直してもらう
			var ae *api.Error
			if errors.As(err, &ae) && ae.Code == "decision_prompt_question" {
				lines = append(lines, i18n.T(lang, "loop.decision_prompt.misformed", "id", a.ID, "reason", decisionPromptWhy(lang, err)))
				continue
			}
			lines = append(lines, i18n.T(lang, "loop.decision_prompt.failed", "id", a.ID, "reason", decisionPromptWhy(lang, err)))
			continue
		}
		lines = append(lines, i18n.T(lang, "loop.decision_prompt.recorded", "id", a.ID, "option", a.Option))
	}
	kind := "decision-prompt: recorded"
	if failed {
		kind = "decision-prompt: failed"
		hookio.NoteFailure(ctx, kind)
	}
	return hookio.Result{Context: strings.Join(lines, "\n"), Kind: kind}, nil
}

// decisionPromptWhy は記録できなかった理由（1 行目だけ）。
func decisionPromptWhy(lang i18n.Lang, err error) string {
	first, _, _ := strings.Cut(cli.Message(lang, err), "\n")
	return first
}

// hookSessionID は hook の入力のセッション ID（session_id、空なら sessionId。値は文字列にそろえ、前後の空白を除く）。
// loop の hook（rawSessionID）と同じ読み方にする。
func hookSessionID(ev hookio.Event) string {
	v := toStr(ev.Raw["session_id"])
	if v == "" {
		v = toStr(ev.Raw["sessionId"])
	}
	return strings.TrimSpace(v)
}
