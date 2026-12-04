package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/i18n"
)

// TestDecisionExpiresAtFromTTL は --ttl をいまからの長さとして RFC 3339（UTC）の期限にし、--expires-at はそのまま送ることを確かめる。
// --ttl は実行の時刻で値が変わるので golden には記録できず、ここで幅を持たせて比べる。
func TestDecisionExpiresAtFromTTL(t *testing.T) {
	parse := func(extra ...string) *Values {
		t.Helper()
		args := append([]string{"ask", "DEMO-0001", "q", "--recommended", "1", "--on-timeout", "wait"}, extra...)
		v, _, err := Parse(DecisionCommand(i18n.JA), "looptrack decision", args)
		if err != nil {
			t.Fatalf("引数を読めません: %v", err)
		}
		return v
	}
	c := &Ctx{Lang: i18n.JA}

	before := time.Now().UTC().Truncate(time.Second)
	got, err := c.decisionExpiresAt(parse("--ttl", "2h"))
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, got)
	if err != nil {
		t.Fatalf("RFC 3339 で読めません: %q", got)
	}
	if lo, hi := before.Add(2*time.Hour), time.Now().UTC().Add(2*time.Hour+time.Second); at.Before(lo) || at.After(hi) {
		t.Fatalf("--ttl 2h の期限 %s が %s〜%s の外です", at, lo, hi)
	}
	if _, z := at.Zone(); z != 0 {
		t.Fatalf("期限が UTC ではありません: %q", got)
	}

	if got, err := c.decisionExpiresAt(parse("--expires-at", "2026-12-24T18:00:00+09:00")); err != nil || got != "2026-12-24T18:00:00+09:00" {
		t.Fatalf("--expires-at をそのまま送っていません: %q %v", got, err)
	}
	if got, err := c.decisionExpiresAt(parse()); err != nil || got != "" {
		t.Fatalf("期限を省いたのに値があります: %q %v", got, err)
	}
	for _, bad := range [][]string{{"--ttl", "soon"}, {"--ttl", "500ms"}, {"--ttl", "1h", "--expires-at", "2026-12-24T18:00:00Z"}} {
		if got, err := c.decisionExpiresAt(parse(bad...)); err == nil {
			t.Fatalf("%v を拒んでいません: %q", bad, got)
		}
	}
}

// TestDecisionAskSendsStageAndApproveChoice は、ask が --stage と --approve-choice を要求の stage と approve_choice に入れ、
// 省いたときは項目ごと送らないことを確かめる（項目を知らないサーバでも既定の依頼が通るように）。送る側の呼び出しが、送らない側の確認の対照になる。
// サーバが承認の番号の欠けを拒んだときは、その文面が CLI のエラーに出ることも見る。
func TestDecisionAskSendsStageAndApproveChoice(t *testing.T) {
	var got map[string]json.RawMessage
	reject := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = nil
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/projects/demo/decisions") {
			t.Errorf("想定外の要求: %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("要求の本文を読めません: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		if reject {
			w.WriteHeader(http.StatusBadRequest)
			msg, _ := json.Marshal(i18n.T(i18n.JA, "domain.decision.err.approve_choice_required"))
			io.WriteString(w, `{"error":{"code":"invalid_argument","message":`+string(msg)+`}}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"decision":{"id":3,"issue":"DEMO-0001","kind":"approval","stage":"design","question":"q","options":["はい","いいえ"],`+
			`"recommended":1,"approve_choice":1,"on_timeout":"wait","answerer":"alice","requester":"bob","created_at":"2026-12-02T01:00:00Z","state":"pending"}}`)
	}))
	t.Cleanup(srv.Close)
	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errb bytes.Buffer
		m := map[string]string{"LOOPTRACK_API_URL": srv.URL, "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "t", "LOOPTRACK_MACHINE_LABEL": "desk-a",
			"LOOPTRACK_LANG": "ja", "HOME": t.TempDir(), "CLAUDE_PROJECT_DIR": t.TempDir()}
		m["USERPROFILE"] = m["HOME"]
		code := DecisionMain(args, IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, env.FromMap(m))
		return code, out.String(), errb.String()
	}
	base := []string{"ask", "DEMO-0001", "q", "--option", "はい", "--option", "いいえ", "--recommended", "1", "--on-timeout", "wait", "--kind", "approval"}

	// 送る側（対照）: 2 つの項目が書いた値で届き、表示にも出る
	code, out, errOut := run(append(append([]string(nil), base...), "--stage", "design", "--approve-choice", "1")...)
	if code != 0 {
		t.Fatalf("approval の依頼が通りません: %d %q", code, errOut)
	}
	if string(got["stage"]) != `"design"` || string(got["approve_choice"]) != "1" {
		t.Fatalf("前提が崩れています: 指定した項目が送られていません: stage=%s approve_choice=%s", got["stage"], got["approve_choice"])
	}
	if !strings.Contains(out, i18n.T(i18n.JA, "cli.decision.approve_choice", "n", 1)) || !strings.Contains(out, i18n.T(i18n.JA, "cli.decision.stage", "stage", "design")) {
		t.Errorf("承認の番号と段が表示に出ていません:\n%s", out)
	}

	// 0 を明示した側: 省いたのと同じに扱わず、0 のまま送る（範囲の検査はサーバが行う）
	code, _, errOut = run(append(append([]string(nil), base...), "--approve-choice", "0")...)
	if code != 0 {
		t.Fatalf("0 を明示した依頼が通りません: %d %q", code, errOut)
	}
	if v, ok := got["approve_choice"]; !ok || string(v) != "0" {
		t.Errorf("明示した --approve-choice 0 が 0 で送られていません: %s（有無 %v）", v, ok)
	}

	// 省いた側: 項目ごと送らない（サーバの拒否を返させ、文面が CLI に出ることも見る）
	reject = true
	code, _, errOut = run(base...)
	if got == nil {
		t.Fatal("前提が崩れています: 要求が届いていません")
	}
	for _, k := range []string{"stage", "approve_choice"} {
		if v, ok := got[k]; ok {
			t.Errorf("省いた %s を送っています: %s", k, v)
		}
	}
	if code != 1 || !strings.Contains(errOut, i18n.T(i18n.JA, "domain.decision.err.approve_choice_required")) {
		t.Errorf("サーバの拒否が読める文面で出ていません: %d %q", code, errOut)
	}
}
