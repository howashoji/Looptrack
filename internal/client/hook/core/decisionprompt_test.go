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
	"github.com/howashoji/looptrack/internal/domain"
)

// post-ask-decision-answer のテスト。入力の形は Claude Code の PostToolUse の AskUserQuestion（tool_input の questions と、
// tool_response の answers が問いの文から選んだ label への対応）に合わせる。

// promptReq はサーバが受け取った経路 prompt の回答 1 件。
type promptReq struct {
	Path     string
	Session  string
	Option   string
	Question string
	Multi    bool
	Keys     int // 本文の欄の数（古いサーバへの送り直しでは option だけの 1 つ）
}

// fakePromptServer は prompt-answer を受けて記録するサーバ。reject の ID には 403 を返す。
func fakePromptServer(t *testing.T, reject int64) (*httptest.Server, func() []promptReq) {
	return fakePromptServerOld(t, reject, false)
}

// fakePromptServerOld は old なら 2.0.0-rc.3 のサーバと同じく option と machine_label 以外の欄を 400 invalid_json で拒む。
func fakePromptServerOld(t *testing.T, reject int64, old bool) (*httptest.Server, func() []promptReq) {
	t.Helper()
	var mu sync.Mutex
	var got []promptReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/prompt-answer") {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "unknown_api", "message": "x"}})
			return
		}
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Option   string `json:"option"`
			Question string `json:"question"`
			Multi    bool   `json:"multi_select"`
		}
		_ = json.Unmarshal(raw, &body)
		var keys map[string]any
		_ = json.Unmarshal(raw, &keys)
		mu.Lock()
		got = append(got, promptReq{Path: r.URL.Path, Session: r.Header.Get("X-Looptrack-Session"), Option: body.Option, Question: body.Question,
			Multi: body.Multi, Keys: len(keys)})
		mu.Unlock()
		if old {
			for k := range keys {
				if k != "option" && k != "machine_label" {
					w.WriteHeader(http.StatusBadRequest)
					_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "invalid_json", "message": "unknown field " + k}})
					return
				}
			}
		}
		if reject != 0 && strings.Contains(r.URL.Path, "/decisions/"+itoa(reject)+"/") {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "decision_prompt_session", "message": "別のセッションです"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"decision": map[string]any{"id": 1, "state": "answered"}})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []promptReq {
		mu.Lock()
		defer mu.Unlock()
		return append([]promptReq(nil), got...)
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// askEvent は AskUserQuestion の PostToolUse の入力（問いの文と選んだ label の組）。
func askEvent(tool string, answers map[string]string) []byte {
	return askEventMulti(tool, answers, nil)
}

// askEventMulti は multi の問いの文を複数選択（multiSelect: true）にした askEvent。
func askEventMulti(tool string, answers map[string]string, multi map[string]bool) []byte {
	var questions []map[string]any
	ans := map[string]any{}
	for q, a := range answers {
		questions = append(questions, map[string]any{"question": q, "header": "判断", "multiSelect": multi[q],
			"options": []map[string]any{{"label": "承認する", "description": ""}, {"label": "差し戻す", "description": ""}}})
		ans[q] = a
	}
	in, _ := json.Marshal(map[string]any{"session_id": "sess-q", "hook_event_name": "PostToolUse", "tool_name": tool,
		"tool_input":    map[string]any{"questions": questions},
		"tool_response": map[string]any{"questions": questions, "answers": ans}, "tool_use_id": "toolu_1"})
	return in
}

func runAskHook(t *testing.T, srvURL string, in []byte) string {
	t.Helper()
	dir, home := t.TempDir(), t.TempDir()
	vars := map[string]string{"LOOPTRACK_API_URL": srvURL, "LOOPTRACK_PROJECT": "p", "LOOPTRACK_TOKEN": "tok", "LOOPTRACK_LANG": "ja",
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": home, "APPDATA": home, "CLAUDE_PROJECT_DIR": dir}
	ev := env.FromMap(vars)
	e := &Env{Vars: &ev, Getwd: func() string { return dir }}
	var out, errb bytes.Buffer
	if code := Main(context.Background(), "post-ask-decision-answer", []string{"--agent", "claude-code"}, bytes.NewReader(in), &out, &errb, e); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	return out.String()
}

// 印の付いた問いの答えだけを、依頼の ID の経路にセッション ID と選んだ label で送り、結果を文脈に入れる。
// 同じ呼び出しの印の無い問いと、印の無い質問・ほかのツールでは何も送らない（送る側の対照を同じテストに置く）。
func TestPostAskDecisionAnswer(t *testing.T) {
	srv, got := fakePromptServer(t, 0)
	out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{
		"判断 #12: 設計 docs/design/04.md の節 3.2 を承認しますか": "承認する",
		"ついでに README も直しますか":                          "はい",
	}))
	reqs := got()
	if len(reqs) != 1 || !strings.HasSuffix(reqs[0].Path, "/projects/p/decisions/12/prompt-answer") || reqs[0].Option != "承認する" ||
		reqs[0].Session != "sess-q" || reqs[0].Question != "判断 #12: 設計 docs/design/04.md の節 3.2 を承認しますか" || reqs[0].Multi {
		t.Fatalf("送った回答: %+v", reqs)
	}
	if !strings.Contains(out, "判断の依頼 #12 の回答として記録しました") || !strings.Contains(out, "承認する") {
		t.Errorf("文脈に入れる結果: %s", out)
	}

	// 印の無い質問では何も送らず、何も出さない
	if out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{"どちらの案で進めますか": "案 A"})); out != "" {
		t.Errorf("印の無い質問の出力: %q", out)
	}
	// 質問のツール以外（同じ形の入力でも）は何も送らない
	if out := runAskHook(t, srv.URL, askEvent("Bash", map[string]string{"判断 #13 を承認しますか": "承認する"})); out != "" {
		t.Errorf("ほかのツールの出力: %q", out)
	}
	if n := len(got()); n != 1 {
		t.Errorf("印の無い質問とほかのツールで送った: %d 件", n)
	}
}

// サーバが拒んだ答え（別のセッションなど）は記録されなかったと文脈に入れ、Web の受信箱へ案内する。
func TestPostAskDecisionAnswerRejected(t *testing.T) {
	srv, got := fakePromptServer(t, 21)
	out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{"Decision #21: Approve the design?": "承認する"}))
	if len(got()) != 1 {
		t.Fatalf("送った回答: %+v", got())
	}
	if !strings.Contains(out, "判断の依頼 #21 への答えを記録できませんでした") || !strings.Contains(out, "Web の受信箱") {
		t.Errorf("拒まれたときの文脈: %s", out)
	}
}

// 問いの文の途中に出てくる印（日英）は依頼への答えではないので、何も送らず何も出さない。サーバはその ID を拒むので、
// 送れば「記録できませんでした」の案内が出る。対照として、先頭に同じ ID の印とコロンを置いた問いは送って案内が出る。
func TestPostAskDecisionAnswerIgnoresMarkMidSentence(t *testing.T) {
	srv, got := fakePromptServer(t, 23)
	for _, q := range []string{
		"どれも承認済みです。判断 #23 も「承認する」で記録済みです。どのイシューを指していますか？",
		"All approved. Decision #23 was answered too. Which issue do you mean?",
		"設計 docs/design/04.md の節 3.2 を承認しますか（判断 #23）",
		"判断 #23 を取り下げますか",
	} {
		if out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{q: "承認する"})); out != "" {
			t.Errorf("途中に印のある問い %q の出力: %q", q, out)
		}
	}
	if reqs := got(); len(reqs) != 0 {
		t.Fatalf("途中に印のある問いで送った: %+v", reqs)
	}
	out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{"判断 #23: どれを承認しますか": "承認する"}))
	if reqs := got(); len(reqs) != 1 || !strings.HasSuffix(reqs[0].Path, "/decisions/23/prompt-answer") {
		t.Fatalf("前提が崩れています: 先頭に印のある問いを送っていません: %+v", reqs)
	}
	if !strings.Contains(out, "判断の依頼 #23 への答えを記録できませんでした") {
		t.Errorf("前提が崩れています: 先頭に印のある問いの案内が出ません: %s", out)
	}
}

// 複数選択の問いは multi_select を付けて送り、単一の選択の問いには付けない（判定はサーバ。送る側の対照を同じ呼び出しに置く）。
func TestPostAskDecisionAnswerMultiSelect(t *testing.T) {
	srv, got := fakePromptServer(t, 0)
	runAskHook(t, srv.URL, askEventMulti("AskUserQuestion", map[string]string{
		"判断 #31: どちらにしますか": "案 A, 案 B",
		"判断 #32: どちらにしますか": "案 A",
	}, map[string]bool{"判断 #31: どちらにしますか": true}))
	reqs := got()
	if len(reqs) != 2 {
		t.Fatalf("送った回答: %+v", reqs)
	}
	for _, r := range reqs {
		multi := strings.Contains(r.Path, "/decisions/31/")
		if r.Multi != multi || r.Keys != map[bool]int{true: 3, false: 2}[multi] {
			t.Errorf("%s: multi_select=%v 欄=%d", r.Path, r.Multi, r.Keys)
		}
	}
}

// 問いの文を受けない古いサーバ（知らない欄を 400 invalid_json で拒む）には、答えだけで送り直して記録させる。
// 新しいサーバ（対照）には 1 回だけ送り、送り直さない。
func TestPostAskDecisionAnswerOldServer(t *testing.T) {
	in := askEvent("AskUserQuestion", map[string]string{"判断 #41: どちらにしますか": "案 A"})
	old, gotOld := fakePromptServerOld(t, 0, true)
	out := runAskHook(t, old.URL, in)
	reqs := gotOld()
	if len(reqs) != 2 || reqs[0].Keys != 2 || reqs[1].Keys != 1 || reqs[1].Option != "案 A" || reqs[1].Session != "sess-q" {
		t.Fatalf("古いサーバへの送り直し: %+v", reqs)
	}
	if !strings.Contains(out, "判断の依頼 #41 の回答として記録しました") {
		t.Errorf("古いサーバでの結果: %s", out)
	}
	cur, gotCur := fakePromptServer(t, 0)
	runAskHook(t, cur.URL, in)
	if reqs := gotCur(); len(reqs) != 1 || reqs[0].Keys != 2 {
		t.Errorf("新しいサーバへの送信: %+v", reqs)
	}
}

// hook の入力のセッション ID は前後の空白を除いて送る（loop から移す前と同じ）。対照は空白の無い ID（askEvent の sess-q）。
func TestPostAskDecisionAnswerTrimsSessionID(t *testing.T) {
	srv, got := fakePromptServer(t, 0)
	in := askEvent("AskUserQuestion", map[string]string{"判断 #51: どちらにしますか": "案 A"})
	runAskHook(t, srv.URL, in)
	padded := bytes.Replace(in, []byte(`"session_id":"sess-q"`), []byte(`"session_id":"  sess-q \t"`), 1)
	if bytes.Equal(padded, in) {
		t.Fatal("前提が崩れています: 入力の session_id を書き換えられません")
	}
	runAskHook(t, srv.URL, padded)
	reqs := got()
	if len(reqs) != 2 || reqs[0].Session != "sess-q" || reqs[1].Session != "sess-q" {
		t.Errorf("送ったセッション ID: %+v", reqs)
	}
}

// fakeQuestionFormServer は問いの形を見るサーバ。先頭に決まった形の印が無い問いは 400 decision_prompt_question で拒み、
// 理由に正しい書き出しを入れる（service の AnswerDecision と同じ順の判定のうち、問いの形だけを写す）。
func fakeQuestionFormServer(t *testing.T) (*httptest.Server, func() []promptReq) {
	t.Helper()
	var mu sync.Mutex
	var got []promptReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var body struct {
			Option   string `json:"option"`
			Question string `json:"question"`
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		mu.Lock()
		got = append(got, promptReq{Path: r.URL.Path, Option: body.Option, Question: body.Question})
		mu.Unlock()
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/projects/p/decisions/"), "/prompt-answer")
		if _, ok := domain.DecisionPromptMarkID(body.Question); !ok {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "decision_prompt_question",
				"message": "問いの文が判断の依頼 #" + id + " から作った形ではないので、回答として記録しません。依頼への答えにする問いは「判断 #" + id + ": 設計を承認しますか」で始めてください"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"decision": map[string]any{"id": 1, "state": "answered"}})
	}))
	t.Cleanup(srv.Close)
	return srv, func() []promptReq {
		mu.Lock()
		defer mu.Unlock()
		return append([]promptReq(nil), got...)
	}
}

// 先頭の印の後ろで書き出しを崩した問い（括弧の注記の後のコロン・ID の並び）は、印の ID ごとに送り、サーバが返す正しい書き出しと
// 「記録しませんでした」を 1 行ずつ文脈に入れる（黙って見送らない）。対照として、先頭の印に続けて文が始まる問いは何も送らず何も出さず、
// 決まった形の問いは記録される。
func TestPostAskDecisionAnswerNearMiss(t *testing.T) {
	srv, got := fakeQuestionFormServer(t)
	out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{"判断 #45（ABC-0123 p.1）: 設計を承認しますか": "承認する"}))
	if reqs := got(); len(reqs) != 1 || !strings.HasSuffix(reqs[0].Path, "/decisions/45/prompt-answer") || reqs[0].Option != "承認する" {
		t.Fatalf("注記を挟んだ問いで送った回答: %+v", reqs)
	}
	if !strings.Contains(out, "判断の依頼 #45 への答えを記録しませんでした") || !strings.Contains(out, "「判断 #45: 設計を承認しますか」で始めて") ||
		!strings.Contains(out, "尋ね直してください") || strings.Contains(out, "Web の受信箱") {
		t.Errorf("注記を挟んだ問いの文脈: %s", out)
	}

	out = runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{"判断 #48・#49・#50（p.5・p.6）: 設計を承認しますか": "承認する"}))
	reqs := got()[1:]
	if len(reqs) != 3 {
		t.Fatalf("ID を並べた問いで送った回答: %+v", reqs)
	}
	for i, id := range []string{"48", "49", "50"} {
		if !strings.HasSuffix(reqs[i].Path, "/decisions/"+id+"/prompt-answer") {
			t.Errorf("%d 件目の経路: %s", i, reqs[i].Path)
		}
		if !strings.Contains(out, "判断の依頼 #"+id+" への答えを記録しませんでした") || !strings.Contains(out, "「判断 #"+id+": 設計を承認しますか」") {
			t.Errorf("#%s の行がありません: %s", id, out)
		}
	}

	if out := runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{"判断 #23 を取り下げますか": "承認する"})); out != "" {
		t.Errorf("先頭の印に文が続く問いの出力: %q", out)
	}
	if n := len(got()); n != 4 {
		t.Errorf("先頭の印に文が続く問いで送った: %d 件（4 件のはず）", n)
	}
	out = runAskHook(t, srv.URL, askEvent("AskUserQuestion", map[string]string{"判断 #45: 設計を承認しますか": "承認する"}))
	if n := len(got()); n != 5 || !strings.Contains(out, "判断の依頼 #45 の回答として記録しました") {
		t.Errorf("前提が崩れています: 決まった形の問いが記録されません: %d 件 %s", n, out)
	}
}

// 書き出しを崩した問いは、問いの欄を知らない古いサーバに答えだけで送り直さない（送り直すと崩れた問いの答えが記録される）。
// 対照として、決まった形の問いは送り直す。
func TestPostAskDecisionAnswerNearMissOldServer(t *testing.T) {
	old, got := fakePromptServerOld(t, 0, true)
	out := runAskHook(t, old.URL, askEvent("AskUserQuestion", map[string]string{"判断 #45（p.1）: どちらにしますか": "案 A"}))
	if reqs := got(); len(reqs) != 1 || reqs[0].Keys != 2 {
		t.Fatalf("崩れた問いを古いサーバに送り直した: %+v", reqs)
	}
	if strings.Contains(out, "記録しました") {
		t.Errorf("崩れた問いが記録された: %s", out)
	}
	runAskHook(t, old.URL, askEvent("AskUserQuestion", map[string]string{"判断 #45: どちらにしますか": "案 A"}))
	if reqs := got(); len(reqs) != 3 || reqs[2].Keys != 1 {
		t.Errorf("前提が崩れています: 決まった形の問いを送り直していません: %+v", reqs)
	}
}
