package core

// pre-ask-decision-check（Claude Code の PreToolUse・matcher AskUserQuestion）: 判断の依頼を尋ねる問いを、利用者に見せる前に
// サーバの経路 prompt と同じ判定で照合する。答えた後の照合（post-ask-decision-answer）だけでは、ずれた問いに利用者が答えてから
// 記録を拒むので、利用者は書き出しを直した問いにもう一度答えることになる。
//
// 照合する問いは post-ask-decision-answer と同じ規則で選ぶ（先頭の印は domain.DecisionPromptMarkID、書き出しの崩れは
// domain.DecisionPromptNearMissIDs）。判定はサーバの POST …/decisions/{id}/prompt-check（service.AnswerDecision の CheckOnly）が行い、
// ここでは問いの文・並べる選択肢の label・複数選択かを送るだけにする。規則を写すと、答えた後の拒否と見せる前の拒否が食い違う。
//
// 止める（deny）のは、答えても記録できないとサーバが判定したときだけ: 問いの形（decision_prompt_question）・選択肢の label
// （decision_prompt_option）・複数選択（decision_prompt_multi）・閉じた依頼（decision_closed）。閉じた依頼を尋ねても答えは記録されず、
// 利用者に答えの済んだ承認を尋ね直させるだけなので止める。それ以外（サーバの設定が無い・届かない・経路の無い古いサーバ・
// 別のセッションの依頼・依頼が無い・時間切れ）は判定できないので止めない。答えた後の hook がこれまでどおり結果を知らせる。

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/cli"
	"github.com/howashoji/looptrack/internal/client/session"
	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// promptCheck は照合する問い 1 つと依頼 1 件の組。
type promptCheck struct {
	ID          int64
	Question    string
	Options     []string
	MultiSelect bool
}

// promptChecks は tool_input の questions から、印の付いた問いと書き出しの崩れた問いを、依頼の ID ごとに問いの順で返す。
func promptChecks(ev hookio.Event) []promptCheck {
	if ev.Tool == nil {
		return nil
	}
	items, _ := ev.Tool.Input["questions"].([]any)
	var out []promptCheck
	for _, it := range items {
		q, _ := it.(map[string]any)
		text, _ := q["question"].(string)
		if text == "" {
			continue
		}
		var ids []int64
		if id, ok := domain.DecisionPromptMarkID(text); ok {
			ids = []int64{id}
		} else {
			ids = domain.DecisionPromptNearMissIDs(text)
		}
		if len(ids) == 0 {
			continue
		}
		multi, _ := q["multiSelect"].(bool)
		var options []string
		opts, _ := q["options"].([]any)
		for _, o := range opts {
			m, _ := o.(map[string]any)
			if label, _ := m["label"].(string); label != "" {
				options = append(options, label)
			}
		}
		for _, id := range ids {
			out = append(out, promptCheck{ID: id, Question: text, Options: options, MultiSelect: multi})
		}
	}
	return out
}

// PreAskDecisionCheck は判断の依頼を尋ねる問いを利用者に見せる前に照合し、答えても記録できない問いを止める。
func PreAskDecisionCheck(ctx context.Context, c *Call, ev hookio.Event) (hookio.Result, error) {
	if ev.Tool == nil || ev.Tool.RawName != askUserQuestionTool {
		return hookio.Result{}, nil
	}
	checks := promptChecks(ev)
	if len(checks) == 0 {
		return hookio.Result{}, nil // 印の無い質問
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
	for _, pc := range checks {
		err := m.DecisionPromptPreCheck(pc.ID, pc.Question, pc.Options, pc.MultiSelect)
		var ae *api.Error
		if err == nil || !errors.As(err, &ae) {
			continue // 通った・判定できない（届かない・経路の無い古いサーバ・時間切れ）
		}
		switch ae.Code {
		case "decision_prompt_question", "decision_prompt_option", "decision_prompt_multi":
			lines = append(lines, i18n.T(lang, "loop.decision_prompt.precheck", "id", pc.ID, "reason", decisionPromptWhy(lang, err)))
		case "decision_closed":
			lines = append(lines, i18n.T(lang, "loop.decision_prompt.precheck_closed", "id", pc.ID, "reason", decisionPromptWhy(lang, err)))
		}
	}
	if len(lines) == 0 {
		return hookio.Result{}, nil
	}
	return hookio.Result{Deny: strings.Join(lines, "\n"), Kind: "decision-precheck: deny"}, nil
}
