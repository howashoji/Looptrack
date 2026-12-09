package server

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hook/core"
)

// precheck は PreToolUse の pre-ask-decision-check を会話のセッション ID sid で動かし、拒否の理由（止めないなら空）を返す。
func (b *hostDecisionBox) precheck(sid string, extra map[string]string, question string, options ...string) string {
	b.t.Helper()
	vars := map[string]string{}
	for k, v := range b.vars {
		vars[k] = v
	}
	for k, v := range extra {
		vars[k] = v
	}
	var opts []any
	for _, o := range options {
		opts = append(opts, map[string]any{"label": o, "description": ""})
	}
	in := map[string]any{"session_id": sid, "cwd": vars["CLAUDE_PROJECT_DIR"], "hook_event_name": "PreToolUse", "tool_name": "AskUserQuestion",
		"tool_input": map[string]any{"questions": []any{map[string]any{"question": question, "header": "判断", "multiSelect": false, "options": opts}}}}
	raw, _ := json.Marshal(in)
	var out, errb bytes.Buffer
	cv := clientenv.FromMap(vars)
	le := &core.Env{Vars: &cv, Getwd: func() string { return vars["CLAUDE_PROJECT_DIR"] }}
	if code := core.Main(context.Background(), "pre-ask-decision-check", []string{"--agent", "claude-code"}, bytes.NewReader(raw), &out, &errb, le); code != 0 {
		b.t.Fatalf("pre-ask-decision-check: exit %d: %s", code, errb.String())
	}
	got := map[string]any{}
	if s := strings.TrimSpace(out.String()); s != "" {
		if err := json.Unmarshal([]byte(s), &got); err != nil {
			b.t.Fatalf("hook の出力を読めない: %v: %s", err, s)
		}
	}
	spec, _ := got["hookSpecificOutput"].(map[string]any)
	if d, _ := spec["permissionDecision"].(string); d != "deny" {
		return ""
	}
	s, _ := spec["permissionDecisionReason"].(string)
	return s
}

// TestDecisionPromptPreCheckE2E: CLI の decision ask で出した依頼を、PreToolUse の hook が実物のサーバの判定で照合する通しの確かめ。
// 決まった書き出しと推奨の印の付いた label は通し、言い換えた問い・書き出しの崩れ・依頼に無い label は止める。照合では記録せず、
// 止めた後に正しい書き出しで答えた 1 回だけが記録される（利用者は 1 回だけ答える）。答えの済んだ依頼を尋ねる問いも止める。
// 別のセッションの問いは判定できないので止めない。
func TestDecisionPromptPreCheckE2E(t *testing.T) {
	e, b, _ := newHostDecisionBox(t, "dpe")
	convEnv := map[string]string{"CLAUDE_CODE_SESSION_ID": "conv-1"}
	id, _ := b.ask("DPE-0001", convEnv)
	mark := "判断 #" + strconv.FormatInt(id, 10)
	head := mark + ": どちらの案で進めますか"

	for _, c := range []struct {
		name, q string
		opts    []string
	}{
		{"言い換えた問い", mark + ": DPE-0001 の設計を承認しますか。", []string{"案 A", "案 B"}},
		{"括弧の注記", mark + "（p.1）: どちらの案で進めますか", []string{"案 A", "案 B"}},
		{"ID の並び", mark + "・#" + strconv.FormatInt(id+1000, 10) + ": どちらの案で進めますか", []string{"案 A", "案 B"}},
		{"依頼に無い label", head, []string{"承認する", "差し戻す"}},
	} {
		deny := b.precheck("conv-1", convEnv, c.q, c.opts...)
		if deny == "" {
			t.Errorf("%s: 止めなかった", c.name)
			continue
		}
		if c.name != "依頼に無い label" && !strings.Contains(deny, "「"+head+"」") {
			t.Errorf("%s: 理由に正しい書き出しが無い: %q", c.name, deny)
		}
	}
	if _, answered := hostDecisionState(t, e, id); answered {
		t.Fatalf("照合で記録された")
	}
	if deny := b.precheck("conv-1", convEnv, head+"\n設計は docs/design/04.md です", "案 A (Recommended)", "案 B"); deny != "" {
		t.Errorf("決まった書き出しの問いを止めた: %q", deny)
	}
	if deny := b.precheck("conv-other", convEnv, mark+": 言い換えた問い", "案 A"); deny != "" {
		t.Errorf("別のセッションの問いを止めた（判定できないので通す）: %q", deny)
	}
	if _, answered := hostDecisionState(t, e, id); answered {
		t.Fatalf("照合で記録された")
	}
	if s := b.answer(id, "conv-1", convEnv); !strings.Contains(s, "記録しました") {
		t.Fatalf("前提が崩れています: 正しい書き出しの答えが記録されない: %q", s)
	}
	if deny := b.precheck("conv-1", convEnv, head, "案 A", "案 B"); !strings.Contains(deny, "閉じている") {
		t.Errorf("答えの済んだ依頼を尋ねる問いを止めない: %q", deny)
	}
}
