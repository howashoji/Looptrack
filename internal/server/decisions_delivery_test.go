package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/client/cli"
	clienv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/store"
)

// 判断の依頼の届け。hook（session-start-messages・user-prompt-messages）は deliver で回答と期限切れを受け取って注入する。
// サーバは届いた記録を先に付け、記録できたものだけを返す。MCP は next・set_status の応答に同じ届けを添える。読み取り専用の project_summary は
// 件数だけを出し、記録を残さない。
// 届いた記録は GET decisions/{id} と decision_status の receipts で読める。文面を見る検査は言語を固定する
// （hook は LOOPTRACK_LANG、REST と MCP は Accept-Language）。

// decReq は前段が見た要求 1 件（判断の依頼の経路だけ）。
type decReq struct {
	method, path, body string
}

// decisionFront は判断の依頼の経路への要求を順に記録する前段。fail が空でない間は、経路に fail を含む decisions の要求に 500 を返す。
type decisionFront struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []decReq
	fail string
}

func newDecisionFront(t *testing.T, target string) *decisionFront {
	t.Helper()
	u, _ := url.Parse(target)
	proxy := httputil.NewSingleHostReverseProxy(u)
	f := &decisionFront{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/decisions/") {
			b, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(strings.NewReader(string(b)))
			f.mu.Lock()
			f.reqs = append(f.reqs, decReq{method: r.Method, path: r.URL.Path, body: string(b)})
			fail := f.fail
			f.mu.Unlock()
			if fail != "" && strings.Contains(r.URL.Path, fail) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":{"code":"internal","message":"x"}}`))
				return
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *decisionFront) setFail(v string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fail = v
}

func (f *decisionFront) take() []decReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.reqs
	f.reqs = nil
	return out
}

// decisionDeliverySetup は判断の依頼を入にしたプロジェクト・依頼者（セッション sess-a）・hook の端末を作る。
// 端末の要求は前段を通る。
func decisionDeliverySetup(t *testing.T, slug string) (*env, *apiClient, *tlTerm, *decisionFront) {
	t.Helper()
	e := newEnv(t)
	pr := decisionProject(t, e, slug, true)
	ed := timelinePostMember(t, e, pr, slug+"-ed", "editor", "sess-a")
	ed.json(http.StatusCreated, "POST", "/projects/"+slug+"/issues", map[string]any{"title": "止められているイシュー"}, nil)
	term := e.tlTerm(ed.token, slug, "box-a", "sess-a")
	front := newDecisionFront(t, e.srv.URL)
	term.vars["LOOPTRACK_API_URL"] = front.srv.URL + "/im"
	return e, ed, term, front
}

// decisionAsk は依頼を 1 件出して ID を返す。
func decisionAsk(t *testing.T, c *apiClient, slug string, body map[string]any) int64 {
	t.Helper()
	var one decisionOne
	c.json(http.StatusCreated, "POST", "/projects/"+slug+"/decisions", body, &one)
	return one.Decision.ID
}

// decisionAnswer は回答者の画面のセッションで答える。
func decisionAnswer(t *testing.T, e *env, login, slug string, id int64, choice int, note string) {
	t.Helper()
	c, _, csrf := e.boardSession(login, login+"-password-1", slug)
	if code, body := decisionAnswerWeb(e, c, csrf, slug, id, map[string]any{"choice": choice, "note": note}); code != http.StatusOK {
		t.Fatalf("回答: %d %v", code, body)
	}
}

// decisionReceipts は GET decisions/{id} の receipts（欄が無ければ失敗）。
func decisionReceipts(t *testing.T, c *apiClient, slug string, id int64) []decisionReceiptJSON {
	t.Helper()
	var raw map[string]map[string]json.RawMessage
	c.json(http.StatusOK, "GET", fmt.Sprintf("/projects/%s/decisions/%d", slug, id), nil, &raw)
	b, ok := raw["decision"]["receipts"]
	if !ok {
		t.Fatalf("1 件の応答に receipts の欄が無い: %v", raw)
	}
	var rs []decisionReceiptJSON
	if err := json.Unmarshal(b, &rs); err != nil || rs == nil {
		t.Fatalf("receipts が配列でない: %s", b)
	}
	return rs
}

// 受け入れ条件: hook の届け（SessionStart と UserPromptSubmit の両方・要求の順・本文の items・2 回目に出ないこと・
// 期限切れの推奨・届いた記録の欄）。
func TestDecisionDeliveryHook(t *testing.T) {
	e, ed, term, front := decisionDeliverySetup(t, "ddh")
	id := decisionAsk(t, ed, "ddh", decisionAskBody("DDH-0001"))
	if rs := decisionReceipts(t, ed, "ddh", id); len(rs) != 0 {
		t.Fatalf("届く前の receipts: %+v（空の配列のはず）", rs)
	}
	// 回答前の注入には出ない（deliver は送るが何も返らず、記録も付かない）
	front.take()
	if got := term.prompt(); strings.Contains(got, "[判断の依頼]") {
		t.Errorf("回答前に注入した: %q", got)
	}
	if reqs := front.take(); len(reqs) != 1 || reqs[0].method != "POST" || !strings.HasSuffix(reqs[0].path, "/decisions/deliver") {
		t.Errorf("回答前の要求: %+v（deliver だけのはず）", reqs)
	}
	if rs := decisionReceipts(t, ed, "ddh", id); len(rs) != 0 {
		t.Errorf("回答前の deliver が記録を付けた: %+v", rs)
	}
	decisionAnswer(t, e, "ddh-ed", "ddh", id, 2, "B で進めてください")

	// 1 回目（SessionStart）: ID・問い・選ばれた選択肢が出る（検出の側の対照）
	got := contextOf(term.hook("session-start-messages", "SessionStart", map[string]any{"source": "startup"}))
	for _, want := range []string{"[判断の依頼]", fmt.Sprintf("判断の依頼 #%d（answered", id), "> どちらの案で進めますか", "選ばれた選択肢: 2\n> 案 B",
		"> B で進めてください", "この結果が届くのはこの 1 回だけなので、読み直すときは MCP の decision_status か looptrack decision show <ID> を使ってください。"} {
		if !strings.Contains(got, want) {
			t.Errorf("SessionStart の注入に %q が無い: %q", want, got)
		}
	}
	// 要求は deliver の 1 本だけ（読んでから記録を送る 2 本の形は残っていない）
	reqs := front.take()
	if len(reqs) != 1 || reqs[0].method != "POST" || !strings.HasSuffix(reqs[0].path, "/decisions/deliver") {
		t.Fatalf("要求（deliver の 1 本のはず）: %+v", reqs)
	}
	rs := decisionReceipts(t, ed, "ddh", id)
	if len(rs) != 1 || rs[0].SessionID != "sess-a" || rs[0].Kind != "deliver" || rs[0].CreatedAt == "" {
		t.Errorf("届いた記録: %+v", rs)
	}
	// 2 回目（UserPromptSubmit）: 同じ回答は出ない。記録も 1 行のまま
	if got := term.prompt(); strings.Contains(got, fmt.Sprintf("判断の依頼 #%d（", id)) || strings.Contains(got, "[判断の依頼]") {
		t.Errorf("2 回目に同じ回答を注入した: %q", got)
	}
	if reqs := front.take(); len(reqs) != 1 || !strings.HasSuffix(reqs[0].path, "/decisions/deliver") {
		t.Errorf("2 回目の要求: %+v（deliver だけのはず）", reqs)
	}
	if rs := decisionReceipts(t, ed, "ddh", id); len(rs) != 1 {
		t.Errorf("2 回目の後の届いた記録: %+v（1 行のはず）", rs)
	}

	// 期限切れ（答えが無いときは推奨）は UserPromptSubmit で届き、推奨の選択肢を含む。kind は expire
	exp := decisionAskBody("DDH-0001")
	exp["on_timeout"] = "recommended"
	exp["expires_at"] = e.clock.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	eid := decisionAsk(t, ed, "ddh", exp)
	e.clock.Add(2 * time.Hour)
	got = term.prompt()
	for _, want := range []string{fmt.Sprintf("判断の依頼 #%d（expired", eid), "推奨の選択肢 1 で進めてください:\n> 案 A"} {
		if !strings.Contains(got, want) {
			t.Errorf("期限切れの注入に %q が無い: %q", want, got)
		}
	}
	if reqs := front.take(); len(reqs) != 1 || !strings.HasSuffix(reqs[0].path, "/decisions/deliver") {
		t.Errorf("期限切れの要求: %+v", reqs)
	}
	if rs := decisionReceipts(t, ed, "ddh", eid); len(rs) != 1 || rs[0].Kind != "expire" {
		t.Errorf("期限切れの届いた記録: %+v", rs)
	}
	if got := term.prompt(); strings.Contains(got, fmt.Sprintf("判断の依頼 #%d（", eid)) {
		t.Errorf("期限切れを 2 回注入した: %q", got)
	}
}

// 受け入れ条件: decision.requests が切のプロジェクトでは判断の依頼の文が出ず、hook は exit 0（term.hook が確かめる）。
// pending か receipts が失敗しても、連絡とタイムラインの注入は出る。対照は入にしたときに同じ回答が出ること。
func TestDecisionDeliveryHookOffAndFailure(t *testing.T) {
	e, ed, term, front := decisionDeliverySetup(t, "ddo")
	id := decisionAsk(t, ed, "ddo", decisionAskBody("DDO-0001"))
	decisionAnswer(t, e, "ddo-ed", "ddo", id, 1, "")
	pr, err := store.ProjectBySlug(context.Background(), e.db, "ddo")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetRules(context.Background(), e.db, pr.ID, []byte(`{"decision":{"requests":false}}`)); err != nil {
		t.Fatal(err)
	}
	if got := term.prompt(); strings.Contains(got, "[判断の依頼]") {
		t.Errorf("切のプロジェクトで注入した: %q", got)
	}
	// deliver が 500 でも、連絡は出る（連絡は別のセッションから送る）。前段が拒んだ要求はサーバに届かないので記録も付かない
	if err := store.SetRules(context.Background(), e.db, pr.ID, []byte(decisionRulesOn)); err != nil {
		t.Fatal(err)
	}
	front.setFail("/decisions/")
	other := timelinePostMember(t, e, pr, "ddo-ot", "editor", "sess-o")
	other.json(http.StatusCreated, "POST", "/projects/ddo/messages", map[string]any{"to": "project", "body": "試験の連絡です"}, nil)
	got := term.prompt()
	if !strings.Contains(got, "> 試験の連絡です") || strings.Contains(got, "[判断の依頼]") {
		t.Errorf("deliver が失敗したときの注入（連絡は出て、判断の依頼は出ない）: %q", got)
	}
	if reqs := front.take(); len(reqs) == 0 {
		t.Fatalf("前提が崩れています: 失敗させた deliver の要求が届いていません")
	}
	if rs := decisionReceipts(t, ed, "ddo", id); len(rs) != 0 {
		t.Errorf("失敗した deliver で記録が残った: %+v", rs)
	}
	// 対照: 失敗を外すと 1 回届いて記録が残り、その次のターンには出ない（切のときと失敗のときに記録していない）
	front.setFail("")
	if got := term.prompt(); !strings.Contains(got, fmt.Sprintf("判断の依頼 #%d（answered", id)) {
		t.Errorf("失敗を外した後に出ない: %q", got)
	}
	if got := term.prompt(); strings.Contains(got, fmt.Sprintf("判断の依頼 #%d（", id)) {
		t.Errorf("記録の後にもう一度出た: %q", got)
	}
}

// 受け入れ条件: 注入の文面は ja と en の両方にある（hook の言語を固定して確かめる）。
func TestDecisionDeliveryHookLang(t *testing.T) {
	for _, c := range []struct {
		lang string
		want []string
	}{
		{"ja", []string{"[判断の依頼] あなたがこのセッションで出した判断の依頼に届いた結果です（回答 1 件", "選ばれた選択肢: 1\n> 案 A",
			"この結果が届くのはこの 1 回だけなので、読み直すときは MCP の decision_status か looptrack decision show <ID> を使ってください。"}},
		{"en", []string{"[Decision requests] Results for decision requests you made in this session (answers: 1", "Chosen option: 1\n> 案 A",
			"Recommended option: 1", "Each result is delivered only this once, so to read it again use the MCP tool decision_status or looptrack decision show <ID>."}},
	} {
		t.Run(c.lang, func(t *testing.T) {
			slug := "ddl" + c.lang
			e, ed, term, _ := decisionDeliverySetup(t, slug)
			term.vars["LOOPTRACK_LANG"] = c.lang
			id := decisionAsk(t, ed, slug, decisionAskBody(strings.ToUpper(slug)+"-0001"))
			decisionAnswer(t, e, slug+"-ed", slug, id, 1, "")
			got := term.prompt()
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("%s の注入に %q が無い: %q", c.lang, w, got)
				}
			}
		})
	}
}

// 受け入れ条件: MCP の next・set_status の応答に未届の回答が添えられ、届いた記録が残る。project_summary は件数だけで記録を残さない（サブテスト）。
// 同じセッションの次の呼び出しには出ない（1 回目に出ることが対照）。未届が 0 件なら decisions の欄は無い。
func TestDecisionDeliveryMCP(t *testing.T) {
	for _, tool := range []string{"next", "set_status"} {
		t.Run(tool, func(t *testing.T) {
			slug := map[string]string{"next": "dmn", "set_status": "dms"}[tool]
			e := newEnv(t)
			pr := decisionProject(t, e, slug, true)
			ed := timelinePostMember(t, e, pr, slug+"-ed", "editor", "s1")
			issue := strings.ToUpper(slug) + "-0001"
			ed.json(http.StatusCreated, "POST", "/projects/"+slug+"/issues", map[string]any{"title": "止められているイシュー"}, nil)
			m := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": slug, "X-Looptrack-Session": "s1"})
			statuses := []string{"In Progress", "Todo"}
			calls := 0
			call := func() (string, map[string]any) {
				calls++
				switch tool {
				case "next":
					return m.call("next", map[string]any{"dry_run": true}, false)
				}
				// set_status は同じ状態への変更を避けて交互に動かす
				return m.call("set_status", map[string]any{"id": issue, "status": statuses[(calls-1)%2]}, false)
			}
			id := decisionAsk(t, ed, slug, decisionAskBody(issue))
			// 未届が 0 件: 文にも data にも出ない
			if text, data := call(); strings.Contains(text, "[判断の依頼]") || data["decisions"] != nil {
				t.Errorf("回答前の %s: %s %v", tool, text, data["decisions"])
			}
			decisionAnswer(t, e, slug+"-ed", slug, id, 2, "")
			text, data := call()
			if !strings.Contains(text, fmt.Sprintf("判断の依頼 #%d（answered", id)) || !strings.Contains(text, "選ばれた選択肢: 2\n> 案 B") {
				t.Errorf("1 回目の %s に回答が無い: %s", tool, text)
			}
			dd, _ := data["decisions"].(map[string]any)
			if as, _ := dd["answers"].([]any); len(as) != 1 {
				t.Errorf("1 回目の %s の data.decisions: %v", tool, data["decisions"])
			}
			if rs := decisionReceipts(t, ed, slug, id); len(rs) != 1 || rs[0].SessionID != "s1" || rs[0].Kind != "deliver" {
				t.Errorf("%s の届いた記録: %+v", tool, rs)
			}
			if text, data := call(); strings.Contains(text, fmt.Sprintf("判断の依頼 #%d（", id)) || data["decisions"] != nil {
				t.Errorf("2 回目の %s に同じ回答が出た: %s", tool, text)
			}
			if p := decisionPending(t, ed, slug); len(p.Answers) != 0 {
				t.Errorf("%s の後の pending: %+v", tool, p.Answers)
			}
		})
	}
	// project_summary だけは期待が違う（件数だけを出し、記録を残さない）
	t.Run("project_summary", testDecisionSummaryCountsOnly)
}

// testDecisionSummaryCountsOnly は TestDecisionDeliveryMCP の project_summary の分。
// 受け入れ条件: MCP の project_summary は読み取り専用なので、未届の回答と期限切れの件数だけを出し、届いた記録を残さない。
// 2 回呼んでも 2 回とも件数が出て、中身（問い・選ばれた選択肢）は出ない。未届が 0 件なら件数の行も data の欄も出ない。
// 対照は同じセッションの next で、その後に回答が添えられて記録が残る（project_summary が記録していなかった証拠）。
func testDecisionSummaryCountsOnly(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "dsc", true)
	ed := timelinePostMember(t, e, pr, "dsc-ed", "editor", "s1")
	ed.json(http.StatusCreated, "POST", "/projects/dsc/issues", map[string]any{"title": "止められているイシュー"}, nil)
	m := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": "dsc", "X-Looptrack-Session": "s1"})
	summary := func() (string, map[string]any) { return m.call("project_summary", map[string]any{}, false) }
	before, _ := summary()
	id := decisionAsk(t, ed, "dsc", decisionAskBody("DSC-0001"))
	// 未届が 0 件: 件数の行も data の欄も無く、依頼を出す前と同じ文面
	if text, data := summary(); text != before || strings.Contains(text, "判断の依頼") || data["decision_counts"] != nil || data["decisions"] != nil {
		t.Errorf("未届が 0 件の project_summary: %q（前: %q） %v", text, before, data)
	}
	decisionAnswer(t, e, "dsc-ed", "dsc", id, 2, "")
	exp := decisionAskBody("DSC-0001")
	exp["on_timeout"] = "recommended"
	exp["expires_at"] = e.clock.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	eid := decisionAsk(t, ed, "dsc", exp)
	e.clock.Add(2 * time.Hour)
	for i := 1; i <= 2; i++ {
		text, data := summary()
		if !strings.Contains(text, "判断の依頼: このセッションに未届の回答 1 件・答えが無いまま期限を過ぎたもの 1 件") {
			t.Errorf("%d 回目の project_summary に件数が無い: %q", i, text)
		}
		for _, leak := range []string{"どちらの案で進めますか", "案 B", "選ばれた選択肢", fmt.Sprintf("判断の依頼 #%d", id), fmt.Sprintf("判断の依頼 #%d", eid)} {
			if strings.Contains(text, leak) {
				t.Errorf("%d 回目の project_summary に中身 %q が出た: %q", i, leak, text)
			}
		}
		dc, _ := data["decision_counts"].(map[string]any)
		if dc["answers"] != float64(1) || dc["expired"] != float64(1) || data["decisions"] != nil {
			t.Errorf("%d 回目の project_summary の data: decision_counts=%v decisions=%v", i, data["decision_counts"], data["decisions"])
		}
		if rs := decisionReceipts(t, ed, "dsc", id); len(rs) != 0 {
			t.Errorf("%d 回目の project_summary が回答に届いた記録を残した: %+v", i, rs)
		}
		if rs := decisionReceipts(t, ed, "dsc", eid); len(rs) != 0 {
			t.Errorf("%d 回目の project_summary が期限切れに届いた記録を残した: %+v", i, rs)
		}
	}
	// 対照: その後の next に回答と期限切れが添えられ、記録が残る
	text, _ := m.call("next", map[string]any{"dry_run": true}, false)
	if !strings.Contains(text, fmt.Sprintf("判断の依頼 #%d（answered", id)) || !strings.Contains(text, fmt.Sprintf("判断の依頼 #%d（expired", eid)) {
		t.Fatalf("前提が崩れています: project_summary の後の next に回答と期限切れが無い: %q", text)
	}
	if rs := decisionReceipts(t, ed, "dsc", id); len(rs) != 1 || rs[0].Kind != "deliver" {
		t.Errorf("前提が崩れています: next が届いた記録を残さない: %+v", rs)
	}
	// 届いた後の project_summary は 0 件に戻り、文面も依頼を出す前と同じ
	if text, data := summary(); text != before || data["decision_counts"] != nil {
		t.Errorf("届いた後の project_summary: %q %v", text, data["decision_counts"])
	}
}

// 確かめる（動きは変えない）: decision_status はプロジェクト別ルール decision.requests を見ないので、切のプロジェクトでも
// 依頼者のセッションが読めば届いた記録を残す。hook の pending と MCP の添え書き（next）は切のときに何も届けない。
// この経路による違いをいまの動きとして固定する。揃えるときはこのテストの期待を変える。
func TestDecisionStatusRecordsWhenOff(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "dso", true)
	ed := timelinePostMember(t, e, pr, "dso-ed", "editor", "s1")
	ed.json(http.StatusCreated, "POST", "/projects/dso/issues", map[string]any{"title": "止められているイシュー"}, nil)
	m := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": "dso", "X-Looptrack-Session": "s1"})
	id := decisionAsk(t, ed, "dso", decisionAskBody("DSO-0001"))
	decisionAnswer(t, e, "dso-ed", "dso", id, 1, "")
	if err := store.SetRules(context.Background(), e.db, pr.ID, []byte(`{"decision":{"requests":false}}`)); err != nil {
		t.Fatal(err)
	}
	if p := decisionPending(t, ed, "dso"); len(p.Answers) != 0 {
		t.Errorf("前提が崩れています: 切のプロジェクトの pending に回答が出た: %+v", p.Answers)
	}
	if text, data := m.call("next", map[string]any{"dry_run": true}, false); strings.Contains(text, "[判断の依頼]") || data["decisions"] != nil {
		t.Errorf("前提が崩れています: 切のプロジェクトの next に回答が添えられた: %q", text)
	}
	if _, data := m.call("decision_status", map[string]any{"id": id}, false); data["recorded"] != float64(1) {
		t.Errorf("切のプロジェクトの decision_status の recorded: %v（いまの動きは 1）", data["recorded"])
	}
	if rs := decisionReceipts(t, ed, "dso", id); len(rs) != 1 || rs[0].Kind != "deliver" {
		t.Errorf("切のプロジェクトの届いた記録: %+v（いまの動きは deliver が 1 行）", rs)
	}
}

// 受け入れ条件: hook の届けと MCP の next が同じセッションで重なっても、同じ回答を受け取るのは片方だけ。
// 重なりは service の DecisionsRead で作る（先に来た側が未届を読んだ後・記録を付ける前に、もう片方の届けを丸ごと挟む）。
// hook が先に読む順と MCP が先に読む順の両方で確かめる。対照は重ならないとき（別々の回答）で、それぞれが自分の回答を受け取る。
func TestDecisionDeliveryHookMCPInterleave(t *testing.T) {
	e, ed, term, _ := decisionDeliverySetup(t, "dhi")
	m := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": "dhi", "X-Looptrack-Session": "sess-a"})
	web, _, csrf := e.boardSession("dhi-ed", "dhi-ed-password-1", "dhi") // 回答の画面のセッション（2 回目のログインは TOTP を求めるので 1 つを使い回す）
	answered := func() int64 {
		id := decisionAsk(t, ed, "dhi", decisionAskBody("DHI-0001"))
		if code, body := decisionAnswerWeb(e, web, csrf, "dhi", id, map[string]any{"choice": 2}); code != http.StatusOK {
			t.Fatalf("回答: %d %v", code, body)
		}
		return id
	}
	mark := func(id int64) string { return fmt.Sprintf("判断の依頼 #%d（answered", id) }
	next := func() string {
		text, _ := m.call("next", map[string]any{"dry_run": true}, false)
		return text
	}

	// between は、先に来た届けが読んだ後・記録の前に、もう片方の経路を 1 回だけ挟む
	between := func(other func() string) *string {
		var got string
		e.s.svc.DecisionsRead = func() {
			e.s.svc.DecisionsRead = nil
			got = other()
		}
		return &got
	}
	once := func(order string, id int64, first, second string) {
		t.Helper()
		n := 0
		for _, got := range []string{first, second} {
			if strings.Contains(got, mark(id)) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: 回答 #%d を受け取った経路の数 %d（1 のはず）: 先 %q / 挟んだ側 %q", order, id, n, first, second)
		}
	}
	// hook が先に読み、記録の前に next が挟まる
	a := answered()
	inner := between(next)
	once("hook が先", a, term.prompt(), *inner)
	if e.s.svc.DecisionsRead != nil {
		t.Fatalf("前提が崩れています: hook の届けが読んだ後の継ぎ目を通っていません")
	}
	// next が先に読み、記録の前に hook が挟まる
	b := answered()
	inner = between(term.prompt)
	once("MCP が先", b, next(), *inner)
	if e.s.svc.DecisionsRead != nil {
		t.Fatalf("前提が崩れています: next の届けが読んだ後の継ぎ目を通っていません")
	}
	// 対照: 重ならないときは、それぞれが自分の回答を受け取る
	c := answered()
	if got := term.prompt(); !strings.Contains(got, mark(c)) {
		t.Errorf("対照の hook に回答 #%d が無い: %q", c, got)
	}
	d := answered()
	if got := next(); !strings.Contains(got, mark(d)) {
		t.Errorf("対照の next に回答 #%d が無い: %q", d, got)
	}
	for _, id := range []int64{a, b, c, d} {
		if rs := decisionReceipts(t, ed, "dhi", id); len(rs) != 1 || rs[0].Kind != "deliver" {
			t.Errorf("#%d の届いた記録: %+v（1 行のはず）", id, rs)
		}
	}
	// 届いた記録の後でも、decision_status と GET …/decisions/{id} で読み直せる（記録は増えない）
	if text, data := m.call("decision_status", map[string]any{"id": a}, false); !strings.Contains(text, "案 B") || data["recorded"] != float64(0) {
		t.Errorf("記録の後の decision_status: %q recorded=%v", text, data["recorded"])
	}
	var one struct {
		Decision struct {
			State string `json:"state"`
		} `json:"decision"`
	}
	ed.json(http.StatusOK, "GET", fmt.Sprintf("/projects/dhi/decisions/%d", b), nil, &one)
	if one.Decision.State != "answered" {
		t.Errorf("記録の後の GET の状態: %+v", one)
	}
}

// 受け入れ条件: 同じ届けの経路（POST …/decisions/deliver）を同じセッションで並行に呼んでも、同じ依頼を返すのは片方だけ。
// 回答 5 件・並行 8 本で、返った依頼を数える（どの依頼もちょうど 1 回）。MySQL と SQLite の両方で通る。
// SQLite は接続が 1 本で要求がほぼ直列になるので、読んでから記録する古い形に戻してもこのテストはほとんど落ちない。
// 重なりの判定は継ぎ目（DecisionsRead）で順を決める TestDecisionDeliveryHookMCPInterleave が担う。
func TestDecisionDeliverConcurrentREST(t *testing.T) {
	e, ed, _, _ := decisionDeliverySetup(t, "dcr")
	web, _, csrf := e.boardSession("dcr-ed", "dcr-ed-password-1", "dcr")
	want := map[int64]bool{}
	for i := 0; i < 5; i++ {
		id := decisionAsk(t, ed, "dcr", decisionAskBody("DCR-0001"))
		if code, body := decisionAnswerWeb(e, web, csrf, "dcr", id, map[string]any{"choice": 1}); code != http.StatusOK {
			t.Fatalf("回答: %d %v", code, body)
		}
		want[id] = true
	}
	const callers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[int64]int{}
	start := make(chan struct{})
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			// t.Fatal を呼ぶ ed.json は使わない（テストの goroutine の外から FailNow を呼ばない。ed.do も通信の誤りでは t.Fatal を呼ぶ）
			code, _, b := ed.do("POST", "/projects/dcr/decisions/deliver", nil)
			var p decisionPendingBody
			if err := json.Unmarshal(b, &p); code != http.StatusOK || err != nil {
				t.Errorf("deliver: %d %s %v", code, b, err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for _, d := range p.Answers {
				got[d.ID]++
			}
		}()
	}
	close(start)
	wg.Wait()
	if len(got) != len(want) {
		t.Errorf("並行の deliver で返った依頼: %v（%v のはず）", got, want)
	}
	for id := range want {
		if got[id] != 1 {
			t.Errorf("#%d を返した回数: %d（1 のはず）", id, got[id])
		}
	}
}

// 受け入れ条件: decision_status の結果にも receipts があり、届けた記録が載る。届いていない依頼では空の配列。
func TestDecisionStatusReceipts(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "dsr", true)
	ed := timelinePostMember(t, e, pr, "dsr-ed", "editor", "s1")
	ed.json(http.StatusCreated, "POST", "/projects/dsr/issues", map[string]any{"title": "止められているイシュー"}, nil)
	m := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": "dsr", "X-Looptrack-Session": "s1"})
	id := decisionAsk(t, ed, "dsr", decisionAskBody("DSR-0001"))
	receipts := func(data map[string]any) []any {
		d, _ := data["decision"].(map[string]any)
		rs, ok := d["receipts"].([]any)
		if !ok {
			t.Fatalf("decision_status の結果に receipts の配列が無い: %v", d)
		}
		return rs
	}
	if _, data := m.call("decision_status", map[string]any{"id": id}, false); len(receipts(data)) != 0 {
		t.Errorf("回答前の receipts: %v", receipts(data))
	}
	decisionAnswer(t, e, "dsr-ed", "dsr", id, 1, "")
	_, data := m.call("decision_status", map[string]any{"id": id}, false)
	rs := receipts(data)
	if len(rs) != 1 {
		t.Fatalf("回答後の receipts: %v", rs)
	}
	r0, _ := rs[0].(map[string]any)
	if r0["session_id"] != "s1" || r0["kind"] != "deliver" || r0["created_at"] == "" {
		t.Errorf("receipts の要素: %v", r0)
	}
	// 一覧と pending の要素には receipts を載せない（読み込んでいないので空と区別できない）
	var list struct {
		Decisions []map[string]any `json:"decisions"`
	}
	ed.json(http.StatusOK, "GET", "/projects/dsr/decisions", nil, &list)
	if len(list.Decisions) != 1 {
		t.Fatalf("一覧: %+v", list)
	}
	if _, ok := list.Decisions[0]["receipts"]; ok {
		t.Errorf("一覧の要素に receipts が載った: %v", list.Decisions[0])
	}
}

// 受け入れ条件: CLI の decision show は読むだけで、届いた記録を残さない（人のターミナルから読んだだけで「AI に届いた」と記録しない）。
// 依頼者のセッションから show しても、pending に同じ回答が残る。対照は同じセッションの decision_status が記録を残すこと。
func TestDecisionShowDoesNotDeliver(t *testing.T) {
	e, ed, term, _ := decisionDeliverySetup(t, "dsd")
	id := decisionAsk(t, ed, "dsd", decisionAskBody("DSD-0001"))
	decisionAnswer(t, e, "dsd-ed", "dsd", id, 1, "")
	vars := clienv.Overlay(clienv.FromMap(term.vars), map[string]string{"LOOPTRACK_SESSION_ID": "sess-a", "LOOPTRACK_API_URL": e.srv.URL + "/im"})
	var out, errb bytes.Buffer
	if code := cli.DecisionMain([]string{"show", fmt.Sprint(id)}, cli.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, vars); code != 0 ||
		!strings.Contains(out.String(), fmt.Sprintf("#%d", id)) {
		t.Fatalf("decision show: %d %q %q", code, out.String(), errb.String())
	}
	if p := decisionPending(t, ed, "dsd"); len(p.Answers) != 1 || p.Answers[0].ID != id {
		t.Errorf("show の後の pending: %+v（同じ回答が残るはず）", p.Answers)
	}
	if rs := decisionReceipts(t, ed, "dsd", id); len(rs) != 0 {
		t.Errorf("show が届いた記録を残した: %+v", rs)
	}
	// 対照: 同じセッションの decision_status は記録を残す
	m := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": "dsd", "X-Looptrack-Session": "sess-a"})
	if _, data := m.call("decision_status", map[string]any{"id": id}, false); data["recorded"] != float64(1) {
		t.Errorf("前提が崩れています: 同じセッションの decision_status が記録しない: %v", data)
	}
	if p := decisionPending(t, ed, "dsd"); len(p.Answers) != 0 {
		t.Errorf("decision_status の後の pending: %+v", p.Answers)
	}
}
