package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/cli"
	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hook/loop"
	"github.com/howashoji/looptrack/internal/i18n"
)

// promptMessages は user-prompt-messages を、会話のセッション ID sid と b.vars に extra を重ねた環境で動かし、文脈に入れた文を返す。
func (b *hostDecisionBox) promptMessages(sid string, extra map[string]string) string {
	b.t.Helper()
	vars := map[string]string{"LOOPTRACK_LOOP_HANDOFF_BACKEND": "command"}
	for k, v := range b.vars {
		vars[k] = v
	}
	for k, v := range extra {
		vars[k] = v
	}
	in := map[string]any{"session_id": sid, "cwd": vars["CLAUDE_PROJECT_DIR"], "hook_event_name": "UserPromptSubmit", "prompt": "続けてください"}
	raw, _ := json.Marshal(in)
	var out, errb bytes.Buffer
	le := &loop.Env{Getenv: func(k string) string { return vars[k] }, Environ: func() []string { return nil },
		Getwd: func() string { return vars["CLAUDE_PROJECT_DIR"] }}
	if code := loop.Main(context.Background(), "user-prompt-messages", []string{"--agent", "claude-code"}, bytes.NewReader(raw), &out, &errb, le); code != 0 {
		b.t.Fatalf("user-prompt-messages: exit %d: %s", code, errb.String())
	}
	got := map[string]any{}
	if s := strings.TrimSpace(out.String()); s != "" {
		if err := json.Unmarshal([]byte(s), &got); err != nil {
			b.t.Fatalf("hook の出力を読めない: %v: %s", err, s)
		}
	}
	spec, _ := got["hookSpecificOutput"].(map[string]any)
	s, _ := spec["additionalContext"].(string)
	return s
}

// TestDecisionInboxAnswerDeliveryHostSession: 器の ID だけが渡る窓の CLI で出した依頼に Web の受信箱で答えても、
// 次のターンの hook（user-prompt-messages。会話のセッション ID で deliver を呼ぶ）には届かない。届けは依頼者のセッションで照合するため。
// 答えは decision show で読め、依頼の案内も「次のターンには届かない」と伝える。いまの振る舞いを固定する（届けるための結び直しは作らない）。
// 対照として、会話のセッション ID が渡る窓の依頼は同じ流れで届く。
func TestDecisionInboxAnswerDeliveryHostSession(t *testing.T) {
	e, b, ed := newHostDecisionBox(t, "dhd")
	wc, _, csrf := e.boardSession("dhd-ed", "dhd-ed-password-1", "dhd")
	answer := func(id int64) {
		t.Helper()
		if code, body := decisionAnswerWeb(e, wc, csrf, "dhd", id, map[string]any{"choice": 2, "note": "B で進めてください"}); code != http.StatusOK {
			t.Fatalf("前提が崩れています: 受信箱の回答が通らない: %d %v", code, body)
		}
	}

	// 対照: CLAUDE_CODE_SESSION_ID が渡る窓の依頼は次のターンに届く
	convEnv := map[string]string{"CLAUDE_CODE_SESSION_ID": "conv-1", "CLAUDE_CODE_HOST_SESSION_ID": "host-1"}
	conv, _ := b.ask("DHD-0001", convEnv)
	if req, _ := hostDecisionState(t, e, conv); req != "conv-1" {
		t.Fatalf("前提が崩れています: 会話の ID が渡る窓の依頼者のセッション = %q", req)
	}
	answer(conv)
	if s := b.promptMessages("conv-1", convEnv); !strings.Contains(s, fmt.Sprintf("判断の依頼 #%d（answered", conv)) {
		t.Fatalf("前提が崩れています: 会話の ID の窓の依頼の回答が次のターンに届かない（届かないことの確かめが空振りする）: %q", s)
	}

	// 本件: 器の ID だけが渡る窓。hook の入力の session_id は会話の ID（conv-2）
	host := map[string]string{"CLAUDE_CODE_HOST_SESSION_ID": "host-1"}
	id, out := b.ask("DHD-0001", host)
	if req, _ := hostDecisionState(t, e, id); req != "host-1" {
		t.Fatalf("前提が崩れています: 器の窓の依頼者のセッション = %q", req)
	}
	if w := i18n.T("ja", "server.decision.prompt_howto_inbox", "id", id); !strings.Contains(w, "次のターンには届きません") ||
		!strings.Contains(w, fmt.Sprintf("looptrack decision show %d", id)) || !strings.Contains(out, w) {
		t.Errorf("器の窓の案内に「次のターンには届かない」と decision show が出ない: %s", out)
	}
	answer(id)
	if got := b.promptMessages("conv-2", host); strings.Contains(got, fmt.Sprintf("判断の依頼 #%d（", id)) {
		t.Errorf("器の窓の依頼の回答が会話の ID の hook に届いた（案内と文書の「届かない」と食い違う）: %q", got)
	}
	// 答えは decision show で読める（読んでも届いた記録は付かない）
	var sout, serr bytes.Buffer
	vars := map[string]string{}
	for k, v := range b.vars {
		vars[k] = v
	}
	vars["CLAUDE_CODE_HOST_SESSION_ID"] = "host-1"
	if code := cli.DecisionMain([]string{"show", strconv.FormatInt(id, 10)}, cli.IO{Stdin: strings.NewReader(""), Stdout: &sout, Stderr: &serr}, clientenv.FromMap(vars)); code != 0 {
		t.Fatalf("decision show: exit %d: %s", code, serr.String())
	}
	if !strings.Contains(sout.String(), "answered") || !strings.Contains(sout.String(), "B で進めてください") {
		t.Errorf("decision show に回答が出ない: %s", sout.String())
	}
	// 回答は器の ID 宛ての未届として残っている
	ed.header["X-Looptrack-Session"], ed.header["X-Looptrack-Session-Kind"] = "host-1", "host"
	if p := decisionPending(t, ed, "dhd"); len(p.Answers) != 1 || p.Answers[0].ID != id {
		t.Errorf("器の ID で引いた未届の回答: %+v（本件の依頼 1 件のはず）", p.Answers)
	}
}
