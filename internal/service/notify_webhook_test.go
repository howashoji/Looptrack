package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 判断の依頼の知らせ（notify_webhook.go）のテスト。受け側は httptest の TLS のサーバで立て、送信の器をその器に差し替える
// （本番の器は内向きの IP を拒むので、127.0.0.1 の受け側には届かない。その拒否は TestWebhookDialRefusesInternal で確かめる）。

// webhookSink は受け取った要求の本文を貯める受け側。status は返す HTTP の状態。
type webhookSink struct {
	mu     sync.Mutex
	bodies []string
	status int
	srv    *httptest.Server
}

func newWebhookSink(t *testing.T, status int) *webhookSink {
	t.Helper()
	k := &webhookSink{status: status}
	k.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		k.mu.Lock()
		k.bodies = append(k.bodies, string(b))
		k.mu.Unlock()
		w.WriteHeader(k.status)
	}))
	t.Cleanup(k.srv.Close)
	return k
}

func (k *webhookSink) got() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.bodies...)
}

// webhookURL は受け側の URL に、送り先の鍵を模した道筋と問い合わせを付けたもの（記録に残らないことを確かめるため）。
func (k *webhookSink) webhookURL() string {
	return k.srv.URL + "/hooks/SECRET-PATH-KEY?token=SECRET-QUERY"
}

func newNotifyEnv(t *testing.T, sink *webhookSink) *decisionEnv {
	t.Helper()
	e := newDecisionEnv(t, decisionOn)
	e.s.WebhookClient = sink.srv.Client()
	return e
}

// setWebhookRow は送り先の行を直に書く。受け側は 127.0.0.1 にあり、保存の検査（SetNotifyWebhook）は内向きの宛先を拒むため。
// 保存の検査そのものは TestNormalizeNotifyWebhookURL で確かめる。
func setWebhookRow(t *testing.T, e *decisionEnv, a Actor, url string) {
	t.Helper()
	if err := store.SetNotifyWebhookURL(e.ctx, e.admin, a.UserID, url, e.clock); err != nil {
		t.Fatal(err)
	}
}

func notificationsOf(t *testing.T, e *decisionEnv, id int64) []store.DecisionNotification {
	t.Helper()
	ns, err := store.DecisionNotificationsOf(e.ctx, e.admin, id)
	if err != nil {
		t.Fatal(err)
	}
	return ns
}

// 回答者が送り先を設定していれば 1 回だけ届き、設定していない利用者（同じ依頼の依頼者・別の依頼の回答者）には送らない。
// 本文は問いの要約と受信箱のリンクだけで、イシューの本文・選択肢・根拠・送り先の鍵は入らない。
func TestDecisionNotifyWebhook(t *testing.T) {
	sink := newWebhookSink(t, http.StatusOK)
	e := newNotifyEnv(t, sink)
	issue, err := e.s.Create(e.ctx, e.editor, e.demo, CreateInput{Title: "止まっている", Body: "ISSUE-BODY-MARKER の本文"}, i18n.JA)
	if err != nil {
		t.Fatal(err)
	}
	// 回答者 ed2 だけが送り先を持つ（依頼者 ed は持たない）
	setWebhookRow(t, e, e.editor2, sink.webhookURL())
	in := e.askInput(issue.Item.ID)
	in.Answerer = "ed2"
	in.Question = "どちらの案で進めますか\n2 行目は載せない"
	in.Rationale = "RATIONALE-MARKER の理由です"
	in.Options = []string{"OPTION-MARKER-A", "OPTION-MARKER-B"}
	in.LinkBase = "https://issues.example.com/looptrack/"
	d := e.ask(inSession(e.editor, "s1"), in)
	e.s.WaitNotifications()

	bodies := sink.got()
	if len(bodies) != 1 {
		t.Fatalf("届いた数 = %d（1 のはず）: %q", len(bodies), bodies)
	}
	var n decisionNotice
	if err := json.Unmarshal([]byte(bodies[0]), &n); err != nil {
		t.Fatalf("本文が JSON でない: %v %q", err, bodies[0])
	}
	if n.Event != "decision.requested" || n.DecisionID != d.Request.ID || n.Issue != issue.Item.ID || n.Project != e.demo.Slug ||
		n.URL != "https://issues.example.com/looptrack/p/demo/decisions" || n.Question != "どちらの案で進めますか …" {
		t.Errorf("本文の項目: %+v", n)
	}
	if !strings.Contains(n.Text, n.URL) || n.Content != n.Text {
		t.Errorf("text / content: %q %q", n.Text, n.Content)
	}
	for _, bad := range []string{"ISSUE-BODY-MARKER", "RATIONALE-MARKER", "OPTION-MARKER", "2 行目", "SECRET-PATH-KEY", "SECRET-QUERY"} {
		if strings.Contains(bodies[0], bad) {
			t.Errorf("本文に %q が入っている: %s", bad, bodies[0])
		}
	}
	ns := notificationsOf(t, e, d.Request.ID)
	if len(ns) != 1 || ns[0].Status != store.DecisionNotificationSent || ns[0].UserID != e.editor2.UserID || ns[0].Host != "127.0.0.1" {
		t.Errorf("記録: %+v", ns)
	}

	// 設定していない利用者（ed）が回答者の依頼には送らず、記録も残さない
	in2 := e.askInput(issue.Item.ID)
	d2 := e.ask(inSession(e.editor, "s1"), in2)
	e.s.WaitNotifications()
	if got := sink.got(); len(got) != 1 {
		t.Errorf("設定の無い回答者に送った: %d 件", len(got))
	}
	if ns := notificationsOf(t, e, d2.Request.ID); len(ns) != 0 {
		t.Errorf("設定の無い回答者の記録: %+v", ns)
	}

	// 消すと送らない（設定していた側の対照）
	if err := e.s.SetNotifyWebhook(e.ctx, e.editor2, ""); err != nil {
		t.Fatal(err)
	}
	in3 := e.askInput(issue.Item.ID)
	in3.Answerer = "ed2"
	e.ask(inSession(e.editor, "s1"), in3)
	e.s.WaitNotifications()
	if got := sink.got(); len(got) != 1 {
		t.Errorf("消した後に送った: %d 件", len(got))
	}
	if set, err := e.s.NotifyWebhook(e.ctx, e.editor2); err != nil || set.Host != "" || set.Last == nil || set.Last.Status != store.DecisionNotificationSent {
		t.Errorf("消した後の設定: %+v %v", set, err)
	}
}

// 受け側が失敗を返しても、落ちていても、依頼は記録され、失敗の記録が残る（理由に URL の鍵は入らない）。
func TestDecisionNotifyWebhookFailure(t *testing.T) {
	sink := newWebhookSink(t, http.StatusInternalServerError)
	e := newNotifyEnv(t, sink)
	setWebhookRow(t, e, e.editor, sink.webhookURL())
	d := e.ask(inSession(e.editor, "s1"), e.askInput(e.issue.Item.ID))
	e.s.WaitNotifications()
	if _, err := e.s.GetDecision(e.ctx, e.editor, e.demo.Slug, d.Request.ID); err != nil {
		t.Fatalf("依頼が記録されていない: %v", err)
	}
	ns := notificationsOf(t, e, d.Request.ID)
	if len(ns) != 1 || ns[0].Status != store.DecisionNotificationFailed || ns[0].Detail != "http_status 500" {
		t.Fatalf("失敗の記録: %+v", ns)
	}

	// 受け側が落ちている（接続できない）
	sink.srv.Close()
	d2 := e.ask(inSession(e.editor, "s1"), e.askInput(e.issue.Item.ID))
	e.s.WaitNotifications()
	ns = notificationsOf(t, e, d2.Request.ID)
	if len(ns) != 1 || ns[0].Status != store.DecisionNotificationFailed || !strings.HasPrefix(ns[0].Detail, "request_error") {
		t.Fatalf("接続できないときの記録: %+v", ns)
	}
	if strings.Contains(ns[0].Detail, "SECRET") {
		t.Errorf("理由に URL の鍵が入っている: %q", ns[0].Detail)
	}
	set, err := e.s.NotifyWebhook(e.ctx, e.editor)
	if err != nil || set.Host != "127.0.0.1" || set.Last == nil || set.Last.Status != store.DecisionNotificationFailed {
		t.Errorf("設定画面の値: %+v %v", set, err)
	}
}

// 送り先の検査: https だけ・利用者情報なし・内向きの宛先なし。通るもの（対照）も同じ表で確かめる。
func TestNormalizeNotifyWebhookURL(t *testing.T) {
	for _, c := range []struct {
		in   string
		code string // 空なら通る
	}{
		{"https://hooks.example.com/services/x", ""},
		{"  https://hooks.example.com/x  ", ""},
		{"", ""},
		{"http://hooks.example.com/x", "notify_webhook_url"},
		{"ftp://hooks.example.com/x", "notify_webhook_url"},
		{"https:///x", "notify_webhook_url"},
		{"hooks.example.com/x", "notify_webhook_url"},
		{"https://hooks.example.com/a b", "notify_webhook_url"},
		{"https://" + strings.Repeat("a", 2100) + ".com/", "notify_webhook_url"},
		{"https://user:pass@hooks.example.com/x", "notify_webhook_userinfo"},
		{"https://localhost/x", "notify_webhook_internal"},
		{"https://app.localhost/x", "notify_webhook_internal"},
		{"https://127.0.0.1/x", "notify_webhook_internal"},
		{"https://10.0.0.5/x", "notify_webhook_internal"},
		{"https://192.168.1.1:8443/x", "notify_webhook_internal"},
		{"https://169.254.169.254/latest", "notify_webhook_internal"},
		{"https://[::1]/x", "notify_webhook_internal"},
		{"https://[fd00::1]/x", "notify_webhook_internal"},
		{"https://93.184.216.34/x", ""},
		{"https://hooks.example.com./x", ""},
		{"https://localhost./x", "notify_webhook_internal"},
		{"https://2130706433/x", "notify_webhook_internal"},
		{"https://127.1/x", "notify_webhook_internal"},
		{"https://0x7f.1/x", "notify_webhook_internal"},
		{"https://0x7f000001/x", "notify_webhook_internal"},
		{"https://127.0.0.1./x", "notify_webhook_internal"},
		{"https://[::7f00:1]/x", "notify_webhook_internal"},
		{"https://[64:ff9b::a00:1]/x", "notify_webhook_internal"},
		{"https://[2001:4860:4860::8888]/x", ""},
		{"https://hooks2.example.com/x", ""},
	} {
		_, err := NormalizeNotifyWebhookURL(c.in)
		if got := memErrCode(err); got != c.code {
			t.Errorf("%q: code=%q err=%v（%q のはず）", c.in, got, err, c.code)
		}
	}
}

// 接続の直前の判定: 内向きの IP を拒み、外の IP を通す（通る側の対照を同じ表に置く）。
func TestWebhookDialRefusesInternal(t *testing.T) {
	for _, c := range []struct {
		addr string
		ok   bool
	}{
		{"93.184.216.34:443", true},
		{"[2606:2800:220:1:248:1893:25c8:1946]:443", true},
		{"127.0.0.1:443", false},
		{"10.1.2.3:443", false},
		{"172.16.0.1:443", false},
		{"192.168.0.1:443", false},
		{"169.254.169.254:80", false},
		{"100.64.0.1:443", false},
		{"0.0.0.0:443", false},
		{"[::1]:443", false},
		{"[::ffff:127.0.0.1]:443", false},
		{"[fe80::1]:443", false},
		{"[fc00::1]:443", false},
		{"224.0.0.1:443", false},
		{"not-an-ip:443", false},
		{"[::7f00:1]:443", false},            // IPv4 互換
		{"[2002:7f00:1::1]:443", false},      // 6to4
		{"[64:ff9b::7f00:1]:443", false},     // NAT64
		{"[64:ff9b:1::7f00:1]:443", false},   // NAT64（ローカル用）
		{"[fec0::1]:443", false},             // site-local
		{"[2001:0:4136:e378::1]:443", false}, // Teredo
		{"[2001:db8::1]:443", false},
		{"[3fff::1]:443", false},
		{"[::]:443", false},
		{"[fe80::1%en0]:443", false},
		{"192.88.99.1:443", false},
		{"255.255.255.255:443", false},
		{"[2001:4860:4860::8888]:443", true},
		{"[2a00:1450:4001::1]:443", true},
		{"1.1.1.1:443", true},
	} {
		err := webhookDialControl("tcp", c.addr, nil)
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v（通る=%v のはず）", c.addr, err, c.ok)
		}
	}
	if !webhookAddrAllowed(netip.MustParseAddr("8.8.8.8")) {
		t.Error("前提が崩れています: 外の IP が拒まれる")
	}
}

// 同時に送る数は maxConcurrentNotices まで: 受け側を止めておき、同時に入ってきた要求の数の最大を見る。
func TestDecisionNotifyConcurrencyLimit(t *testing.T) {
	var mu sync.Mutex
	inflight, peak := 0, 0
	release := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		inflight++
		peak = max(peak, inflight)
		mu.Unlock()
		<-release
		mu.Lock()
		inflight--
		mu.Unlock()
	}))
	defer srv.Close()
	e := newDecisionEnv(t, decisionOn)
	e.s.WebhookClient = srv.Client()
	setWebhookRow(t, e, e.editor, srv.URL+"/hook")
	const n = maxConcurrentNotices + 4
	for range n {
		e.ask(inSession(e.editor, "s1"), e.askInput(e.issue.Item.ID))
	}
	// 上限まで受け側に入るのを待つ（締切つき）。超えた分は空きを待っている
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		cur := inflight
		mu.Unlock()
		if cur >= maxConcurrentNotices || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(release)
	e.s.WaitNotifications()
	mu.Lock()
	defer mu.Unlock()
	if peak != maxConcurrentNotices {
		t.Errorf("同時に送った数の最大 = %d（%d のはず）", peak, maxConcurrentNotices)
	}
	var total int
	if err := e.admin.QueryRowContext(e.ctx, "SELECT COUNT(*) FROM decision_notifications WHERE status = 'sent'").Scan(&total); err != nil || total != n {
		t.Errorf("送れた数 = %d err=%v（%d のはず）", total, err, n)
	}
}

// 本番の器は 127.0.0.1 の受け側に接続しない（受け側は立っていて、差し替えた器なら届く。その対照は TestDecisionNotifyWebhook）。
func TestDecisionNotifyDefaultClientRefusesLoopback(t *testing.T) {
	sink := newWebhookSink(t, http.StatusOK)
	e := newDecisionEnv(t, decisionOn)
	// 行を直に書き、送る時点の判定だけを確かめる
	setWebhookRow(t, e, e.editor, sink.webhookURL())
	d := e.ask(inSession(e.editor, "s1"), e.askInput(e.issue.Item.ID))
	e.s.WaitNotifications()
	if got := sink.got(); len(got) != 0 {
		t.Fatalf("本番の器が内向きの宛先に送った: %d 件", len(got))
	}
	ns := notificationsOf(t, e, d.Request.ID)
	if len(ns) != 1 || ns[0].Status != store.DecisionNotificationFailed || ns[0].Detail != "blocked_address" {
		t.Fatalf("記録: %+v", ns)
	}
}
