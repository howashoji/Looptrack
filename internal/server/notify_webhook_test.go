package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/howashoji/looptrack/internal/store"
)

// 判断の依頼の知らせ（service の notify_webhook.go）の画面と経路。規則の本体は service にあり、ここでは
// アカウント設定画面から保存・拒否・消去ができること、URL の残り（鍵）を画面に出さないこと、
// REST と MCP の依頼が受信箱へのリンクを付けて 1 回だけ送ることを確かめる。

// TestAccountNotifyWebhook は画面の経路での保存・拒否・消去を確かめる。
func TestAccountNotifyWebhook(t *testing.T) {
	e := newEnv(t)
	c, uid := accountLangUser(t, e)
	read := func() string {
		v, err := store.NotifyWebhookURL(context.Background(), e.db, uid)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	_, page := e.get(c, "/im/account")
	if !strings.Contains(page, `action="/im/account/notify"`) || !strings.Contains(page, `name="url"`) {
		t.Fatalf("送り先のフォームが画面に無い")
	}

	const hook = "https://hooks.example.com/services/T000/B000/SECRETKEY"
	res, _ := e.formAt(c, "/im/account", "/im/account/notify", url.Values{"url": {hook}})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/im/account?done=notify" {
		t.Fatalf("保存: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if got := read(); got != hook {
		t.Fatalf("保存した値 = %q", got)
	}
	page = mustGet(t, e, c, "/im/account")
	if !strings.Contains(page, "hooks.example.com") || strings.Contains(page, "SECRETKEY") {
		t.Errorf("画面に host だけが出ていない（URL の残りが出ている・host が無い）")
	}

	// 拒む値は 400 で、保存した値は変わらない
	for _, bad := range []string{"http://hooks.example.com/x", "https://127.0.0.1/x", "https://u:p@hooks.example.com/x", "not a url"} {
		res, _ := e.formAt(c, "/im/account", "/im/account/notify", url.Values{"url": {bad}})
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%q: %d, want 400", bad, res.StatusCode)
		}
		if got := read(); got != hook {
			t.Errorf("%q を拒んだ後の値 = %q", bad, got)
		}
	}
	// CSRF が無ければ拒む
	if res, _ := e.post(c, "/im/account/notify", url.Values{"url": {"https://other.example.com/x"}}); res.StatusCode != http.StatusForbidden {
		t.Errorf("CSRF なし: %d", res.StatusCode)
	}

	// 消すと行が無くなり、画面は「設定されていません」になる
	res, _ = e.formAt(c, "/im/account", "/im/account/notify", url.Values{"clear": {"1"}})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/im/account?done=notify-off" {
		t.Fatalf("消去: %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if got := read(); got != "" {
		t.Errorf("消した後の値 = %q", got)
	}
	if page := mustGet(t, e, c, "/im/account"); strings.Contains(page, "hooks.example.com") {
		t.Errorf("消した後も送り先が画面に出ている")
	}
}

// notifySink は受け側（httptest の TLS のサーバ）と、受け取った本文。
type notifySink struct {
	mu     sync.Mutex
	bodies []map[string]any
	srv    *httptest.Server
}

func newNotifySink(t *testing.T) *notifySink {
	t.Helper()
	k := &notifySink{}
	k.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		k.mu.Lock()
		k.bodies = append(k.bodies, m)
		k.mu.Unlock()
	}))
	t.Cleanup(k.srv.Close)
	return k
}

func (k *notifySink) got() []map[string]any {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]map[string]any(nil), k.bodies...)
}

// notifyRouteEnv は判断の依頼を入にしたプロジェクトと、送り先を受け側に向けた editor を作る。
// 受け側は 127.0.0.1 にあるので、送り先の行は直に書き、送信の器を受け側の器に差し替える（宛先の制限は service のテストで見る）。
// 依頼者は偽の X-Forwarded-Host・X-Forwarded-Proto を付けて要求する（リンクの基点に要求の値を使わないことの検査）。
func notifyRouteEnv(t *testing.T, e *env, sink *notifySink) *apiClient {
	t.Helper()
	e.s.svc.WebhookClient = sink.srv.Client()
	pr := decisionProject(t, e, "dnw", true)
	ed := timelinePostMember(t, e, pr, "dnw-ed", "editor", "s1")
	ed.json(http.StatusCreated, "POST", "/projects/dnw/issues", map[string]any{"title": "止められているイシュー"}, nil)
	if err := store.SetNotifyWebhookURL(context.Background(), e.db, mustUser(t, e, "dnw-ed").ID, sink.srv.URL+"/hook", e.clock.Now()); err != nil {
		t.Fatal(err)
	}
	ed.header["X-Forwarded-Host"] = "evil.example"
	ed.header["X-Forwarded-Proto"] = "https"
	return ed
}

// TestDecisionNotifyWebhookRoutes は REST と MCP の依頼が回答者の送り先へ 1 回ずつ送ること、公開の URL の設定が無いサーバでは
// リンクを付けないこと（偽の X-Forwarded-Host を付けた要求でも、その host が本文に出ないこと）を確かめる。
func TestDecisionNotifyWebhookRoutes(t *testing.T) {
	sink := newNotifySink(t)
	e := newEnv(t)
	if e.s.cfg.PublicURL != "" {
		t.Fatalf("前提が崩れています: 公開の URL が設定されている（%q）", e.s.cfg.PublicURL)
	}
	ed := notifyRouteEnv(t, e, sink)

	var one decisionOne
	ed.json(http.StatusCreated, "POST", "/projects/dnw/decisions", decisionAskBody("DNW-0001"), &one)
	// 送信は別の goroutine なので、届く順をそろえるために REST の分を待ってから MCP で出す
	e.s.svc.WaitNotifications()
	m := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": "dnw", "X-Looptrack-Session": "s1",
		"X-Forwarded-Host": "evil.example", "X-Forwarded-Proto": "https"})
	m.call("decision_ask", decisionAskBody("DNW-0001"), false)
	e.s.svc.WaitNotifications()

	bodies := sink.got()
	if len(bodies) != 2 {
		t.Fatalf("届いた数 = %d（REST と MCP の 2 のはず）: %v", len(bodies), bodies)
	}
	for i, b := range bodies {
		raw, _ := json.Marshal(b)
		if _, ok := b["url"]; ok || strings.Contains(string(raw), "evil.example") || strings.Contains(string(raw), "127.0.0.1") {
			t.Errorf("%d 件目にリンクか要求の host が入っている: %s", i+1, raw)
		}
		if b["issue"] != "DNW-0001" || b["question"] != "どちらの案で進めますか" {
			t.Errorf("%d 件目の本文: %v", i+1, b)
		}
		if strings.Contains(string(raw), "表を変えずに") || strings.Contains(string(raw), ed.token) {
			t.Errorf("%d 件目に根拠かトークンが入っている: %s", i+1, raw)
		}
	}
	if bodies[0]["decision_id"] != float64(one.Decision.ID) {
		t.Errorf("REST の依頼の ID: %v, want %d", bodies[0]["decision_id"], one.Decision.ID)
	}
}

// TestDecisionNotifyWebhookPublicURL は公開の URL（LOOPTRACK_PUBLIC_URL）があるサーバではその URL でリンクを付け、
// 偽の X-Forwarded-Host を付けた要求でも基点が変わらないことを確かめる（上のリンク無しの対照）。
// MCP は公開の URL があると Host を検査するので（mcpHostAllowed）、ここでは REST だけを見る。リンクの基点は同じ関数から取る。
func TestDecisionNotifyWebhookPublicURL(t *testing.T) {
	sink := newNotifySink(t)
	e := newEnvWith(t, func(cfg *Config) {
		cfg.AllowNoAdmin = true
		cfg.PublicURL = "https://issues.example.com/"
	})
	ed := notifyRouteEnv(t, e, sink)
	ed.json(http.StatusCreated, "POST", "/projects/dnw/decisions", decisionAskBody("DNW-0001"), nil)
	e.s.svc.WaitNotifications()
	bodies := sink.got()
	if len(bodies) != 1 {
		t.Fatalf("届いた数 = %d: %v", len(bodies), bodies)
	}
	raw, _ := json.Marshal(bodies[0])
	if link, _ := bodies[0]["url"].(string); link != "https://issues.example.com"+e.s.cfg.BasePath+"/p/dnw/decisions" || strings.Contains(string(raw), "evil.example") {
		t.Errorf("リンク = %q（本文 %s）", link, raw)
	}
}
