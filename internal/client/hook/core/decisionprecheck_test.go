package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/howashoji/looptrack/internal/client/env"
)

// pre-ask-decision-check のテスト。入力の形は Claude Code の PreToolUse の AskUserQuestion（tool_input の questions だけで、
// tool_response は無い）に合わせる。判定はサーバ（prompt-check）が行うので、ここの偽サーバは依頼の ID ごとに決めた応答を返す。
// サーバの判定そのものは internal/server の TestDecisionPromptCheckREST が確かめる。

// checkReq はサーバが受け取った照合 1 件。
type checkReq struct {
	Path     string
	Session  string
	Question string
	Options  []string
	Multi    bool
	Keys     []string
}

// checkReply は依頼の ID への偽サーバの応答（status が 0 なら 200）。
type checkReply struct {
	Status int
	Code   string
	Msg    string
}

func fakeCheckServer(t *testing.T, replies map[int64]checkReply) (*httptest.Server, func() []checkReq) {
	t.Helper()
	var mu sync.Mutex
	var got []checkReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/prompt-check") {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "unknown_api", "message": "x"}})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Question string   `json:"question"`
			Options  []string `json:"options"`
			Multi    bool     `json:"multi_select"`
		}
		_ = json.Unmarshal(raw, &body)
		var keys map[string]any
		_ = json.Unmarshal(raw, &keys)
		var names []string
		for k := range keys {
			names = append(names, k)
		}
		mu.Lock()
		got = append(got, checkReq{Path: r.URL.Path, Session: r.Header.Get("X-Looptrack-Session"), Question: body.Question,
			Options: body.Options, Multi: body.Multi, Keys: names})
		mu.Unlock()
		for id, rep := range replies {
			if !strings.Contains(r.URL.Path, "/decisions/"+itoa(id)+"/") || rep.Status == 0 {
				continue
			}
			w.WriteHeader(rep.Status)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": rep.Code, "message": rep.Msg}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"decision": map[string]any{"id": 1, "state": "pending"}})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []checkReq {
		mu.Lock()
		defer mu.Unlock()
		return append([]checkReq(nil), got...)
	}
}

// preAskQ は PreToolUse の AskUserQuestion の問い 1 つ。
type preAskQ struct {
	Question string
	Options  []string
	Multi    bool
}

func preAskEvent(tool string, qs ...preAskQ) []byte {
	var questions []map[string]any
	for _, q := range qs {
		var opts []map[string]any
		for _, o := range q.Options {
			opts = append(opts, map[string]any{"label": o, "description": ""})
		}
		questions = append(questions, map[string]any{"question": q.Question, "header": "判断", "multiSelect": q.Multi, "options": opts})
	}
	in, _ := json.Marshal(map[string]any{"session_id": "sess-q", "hook_event_name": "PreToolUse", "tool_name": tool,
		"tool_input": map[string]any{"questions": questions}, "tool_use_id": "toolu_1"})
	return in
}

// runPreAsk は hook を走らせ、拒否の理由（止めないなら空）と出力の全文を返す。vars に追記・上書きできる。
func runPreAsk(t *testing.T, srvURL string, in []byte, extra map[string]string) (deny, out string) {
	t.Helper()
	dir, home := t.TempDir(), t.TempDir()
	vars := map[string]string{"LOOPTRACK_API_URL": srvURL, "LOOPTRACK_PROJECT": "p", "LOOPTRACK_TOKEN": "tok", "LOOPTRACK_LANG": "ja",
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": home, "APPDATA": home, "CLAUDE_PROJECT_DIR": dir}
	for k, v := range extra {
		if v == "" {
			delete(vars, k)
			continue
		}
		vars[k] = v
	}
	ev := env.FromMap(vars)
	e := &Env{Vars: &ev, Getwd: func() string { return dir }}
	var o, errb bytes.Buffer
	if code := Main(context.Background(), "pre-ask-decision-check", []string{"--agent", "claude-code"}, bytes.NewReader(in), &o, &errb, e); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	out = o.String()
	if strings.TrimSpace(out) == "" {
		return "", out
	}
	var res struct {
		Hook struct {
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("出力が JSON でない: %v: %q", err, out)
	}
	if res.Hook.Decision == "deny" {
		return res.Hook.Reason, out
	}
	return "", out
}

const head57 = "判断 #57: 設計 docs/design/04.md を承認しますか"

// 通す側: 決まった書き出しの問い（推奨の印の付いた label を含む）はサーバが通すので止めない。照合には問いの文・label・
// セッション ID を送る。印の無い問い・文の途中の印・ほかのツールは送らず、何も出さない（送る側の対照を同じテストに置く）。
func TestPreAskDecisionCheckPasses(t *testing.T) {
	srv, got := fakeCheckServer(t, nil)
	deny, out := runPreAsk(t, srv.URL, preAskEvent("AskUserQuestion",
		preAskQ{Question: head57 + "\n要約: 表を変えずに済みます", Options: []string{"承認する (Recommended)", "差し戻す"}},
		preAskQ{Question: "ついでに README も直しますか", Options: []string{"はい", "いいえ"}},
	), nil)
	if deny != "" || strings.TrimSpace(out) != "" {
		t.Errorf("通る問いを止めた: %q", out)
	}
	reqs := got()
	if len(reqs) != 1 || !strings.HasSuffix(reqs[0].Path, "/projects/p/decisions/57/prompt-check") || reqs[0].Session != "sess-q" ||
		reqs[0].Question != head57+"\n要約: 表を変えずに済みます" || strings.Join(reqs[0].Options, "|") != "承認する (Recommended)|差し戻す" ||
		reqs[0].Multi {
		t.Fatalf("送った照合: %+v", reqs)
	}
	for _, k := range reqs[0].Keys {
		if k == "option" {
			t.Errorf("照合に回答の欄 option を送った: %+v", reqs[0].Keys)
		}
	}
	for _, q := range []string{
		"どちらの案で進めますか",
		"どれも承認済みです。判断 #57 も記録済みです。どれを指していますか",
		"判断 #57 を取り下げますか",
		"判断 #48 と #49 の違いは何ですか",
	} {
		if deny, out := runPreAsk(t, srv.URL, preAskEvent("AskUserQuestion", preAskQ{Question: q, Options: []string{"はい"}}), nil); deny != "" ||
			strings.TrimSpace(out) != "" {
			t.Errorf("印の無い問い %q の出力: %q", q, out)
		}
	}
	if deny, _ := runPreAsk(t, srv.URL, preAskEvent("Bash", preAskQ{Question: head57, Options: []string{"x"}}), nil); deny != "" {
		t.Errorf("ほかのツールを止めた: %q", deny)
	}
	if n := len(got()); n != 1 {
		t.Errorf("印の無い問いとほかのツールで送った: %d 件", n)
	}
}

// 止める側: サーバが問いの形・label・複数選択・閉じた依頼で拒んだら deny で止め、サーバの理由（正しい書き出し）を返す。
// 言い換えた問い・書き出しの崩れ（括弧の注記・ID の並び）は、崩れた印の ID ごとに照合する。
func TestPreAskDecisionCheckDenies(t *testing.T) {
	q57 := checkReply{http.StatusBadRequest, "decision_prompt_question", "問いの文が判断の依頼 #57 から作った形ではないので、回答として記録しません。依頼への答えにする問いは「" + head57 + "」で始めてください"}
	srv, got := fakeCheckServer(t, map[int64]checkReply{
		57: q57,
		45: {http.StatusBadRequest, "decision_prompt_question", "依頼への答えにする問いは「判断 #45: 段 1 の設計を承認しますか」で始めてください"},
		48: {http.StatusBadRequest, "decision_prompt_question", "依頼への答えにする問いは「判断 #48: A を承認しますか」で始めてください"},
		49: {http.StatusBadRequest, "decision_prompt_question", "依頼への答えにする問いは「判断 #49: B を承認しますか」で始めてください"},
		61: {http.StatusBadRequest, "decision_prompt_option", "判断の依頼 #61 の選択肢に「OK」と同じ文字列がありません"},
		62: {http.StatusBadRequest, "decision_prompt_multi", "判断の依頼 #62 は 1 つを選ぶ依頼です"},
		63: {http.StatusConflict, "decision_closed", "判断の依頼 #63 には既に回答か取り下げの記録があります（answer）"},
	})
	cases := []struct {
		name string
		q    preAskQ
		ids  []string
		want []string
	}{
		{"言い換えた問い", preAskQ{Question: "判断 #57: COM-3635 の設計を承認しますか。", Options: []string{"承認する"}}, []string{"57"},
			[]string{"判断の依頼 #57 の回答として記録できない", "「" + head57 + "」"}},
		{"括弧の注記", preAskQ{Question: "判断 #45（p.1）: 段 1 の設計を承認しますか", Options: []string{"承認する"}}, []string{"45"},
			[]string{"「判断 #45: 段 1 の設計を承認しますか」"}},
		{"ID の並び", preAskQ{Question: "判断 #48・#49: A と B を承認しますか", Options: []string{"承認する"}}, []string{"48", "49"},
			[]string{"「判断 #48: A を承認しますか」", "「判断 #49: B を承認しますか」"}},
		{"依頼に無い label", preAskQ{Question: "判断 #61: 進めますか", Options: []string{"OK"}}, []string{"61"}, []string{"「OK」"}},
		{"複数選択", preAskQ{Question: "判断 #62: どれにしますか", Options: []string{"A", "B"}, Multi: true}, []string{"62"}, []string{"#62"}},
		{"閉じた依頼", preAskQ{Question: "判断 #63: 承認しますか", Options: []string{"承認する"}}, []string{"63"},
			[]string{"判断の依頼 #63 は閉じている", "looptrack decision show 63"}},
	}
	for _, c := range cases {
		before := len(got())
		deny, out := runPreAsk(t, srv.URL, preAskEvent("AskUserQuestion", c.q), nil)
		if deny == "" {
			t.Errorf("%s: 止めなかった: %q", c.name, out)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(deny, w) {
				t.Errorf("%s: 理由に %q が無い: %q", c.name, w, deny)
			}
		}
		reqs := got()[before:]
		if len(reqs) != len(c.ids) {
			t.Errorf("%s: 照合の件数 %d（%+v）", c.name, len(reqs), reqs)
			continue
		}
		for i, id := range c.ids {
			if !strings.HasSuffix(reqs[i].Path, "/decisions/"+id+"/prompt-check") || reqs[i].Multi != c.q.Multi {
				t.Errorf("%s: 照合 %d: %+v", c.name, i, reqs[i])
			}
		}
	}
	// 同じ呼び出しに通る問いと止まる問いがあれば、止まる問いの理由だけで止める
	srv2, _ := fakeCheckServer(t, map[int64]checkReply{57: q57})
	deny, _ := runPreAsk(t, srv2.URL, preAskEvent("AskUserQuestion",
		preAskQ{Question: "判断 #58: 進めますか", Options: []string{"はい"}},
		preAskQ{Question: "判断 #57: 言い換えた問い", Options: []string{"はい"}}), nil)
	if !strings.Contains(deny, "#57") || strings.Contains(deny, "#58") {
		t.Errorf("通る問いと止まる問いを並べた呼び出しの理由: %q", deny)
	}
}

// 判定できないとき（別のセッションの依頼・依頼が無い・経路の無い古いサーバ・サーバの誤り・届かない・設定が無い）は止めない。
// 対照として、同じ問いをサーバが問いの形で拒むと止まることを同じテストで確かめる。
func TestPreAskDecisionCheckFailOpen(t *testing.T) {
	q := preAskEvent("AskUserQuestion", preAskQ{Question: "判断 #70: 言い換えた問い", Options: []string{"はい"}})
	for name, rep := range map[string]checkReply{
		"別のセッション": {http.StatusForbidden, "decision_prompt_session", "別のセッションです"},
		"依頼が無い":   {http.StatusNotFound, "not_found", "ありません"},
		"他人の依頼":   {http.StatusForbidden, "forbidden", "回答者ではありません"},
		"サーバの誤り":  {http.StatusInternalServerError, "internal", "x"},
	} {
		srv, got := fakeCheckServer(t, map[int64]checkReply{70: rep})
		if deny, out := runPreAsk(t, srv.URL, q, nil); deny != "" || strings.TrimSpace(out) != "" {
			t.Errorf("%s: 止めた: %q", name, out)
		}
		if len(got()) != 1 {
			t.Errorf("%s: 前提が崩れています: 照合を送っていません", name)
		}
	}
	// 経路の無い古いサーバ（prompt-check に 404 unknown_api）
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "unknown_api", "message": "x"}})
	}))
	t.Cleanup(old.Close)
	if deny, _ := runPreAsk(t, old.URL, q, nil); deny != "" {
		t.Errorf("古いサーバで止めた: %q", deny)
	}
	// 届かないサーバ
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	if deny, _ := runPreAsk(t, gone.URL, q, nil); deny != "" {
		t.Errorf("届かないサーバで止めた: %q", deny)
	}
	// サーバの設定が無い
	if deny, _ := runPreAsk(t, "", q, map[string]string{"LOOPTRACK_API_URL": "", "LOOPTRACK_TOKEN": ""}); deny != "" {
		t.Errorf("設定が無いのに止めた: %q", deny)
	}
	// 対照: 同じ問いを問いの形で拒むサーバなら止まる
	srv, _ := fakeCheckServer(t, map[int64]checkReply{70: {http.StatusBadRequest, "decision_prompt_question", "「判断 #70: 進めますか」で始めてください"}})
	if deny, _ := runPreAsk(t, srv.URL, q, nil); deny == "" {
		t.Errorf("前提が崩れています: 問いの形で拒むサーバでも止まりません")
	}
}

// 英語の利用者には英語で止める（印の語は日英どちらでも読む）。
func TestPreAskDecisionCheckEnglish(t *testing.T) {
	srv, _ := fakeCheckServer(t, map[int64]checkReply{71: {http.StatusBadRequest, "decision_prompt_question", "Start with \"Decision #71: Approve?\""}})
	deny, _ := runPreAsk(t, srv.URL, preAskEvent("AskUserQuestion", preAskQ{Question: "Decision #71 (p.1): Approve the design?", Options: []string{"Yes"}}),
		map[string]string{"LOOPTRACK_LANG": "en"})
	if !strings.Contains(deny, "Stopped before asking") || !strings.Contains(deny, "Decision #71: Approve?") {
		t.Errorf("英語の理由: %q", deny)
	}
}
