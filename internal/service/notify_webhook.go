package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 判断の依頼を人に知らせる Webhook。送り先は利用者ごとに 1 つで、既定は無し（設定の無い利用者には何も送らない）。
// 規則（送り先の検査・本文・送る先の制限・結果の記録）はこのファイルの 1 か所に置き、Web の設定画面と AskDecision はここを呼ぶ。
//
// 送るのは依頼を記録した後で、送る処理は依頼の取引の外（別の goroutine）で行う。送り先が遅くても落ちていても依頼は記録され、
// 依頼を出した AI の応答も待たせない。結果は依頼と利用者の組ごとに 1 行（decision_notifications）に残し、失敗はサーバのログにも出す。
//
// 本文は問いの要約と受信箱へのリンクだけにする。イシューの本文・選択肢・根拠・資格情報は載せない（送り先は Looptrack の外にあるため）。
//
// 送り先へのリクエストはサーバから外へ出るので、SSRF を次のように防ぐ:
//   - URL は https だけ。利用者情報（user:pass@）は持たせない
//   - 接続する直前の IP（名前を引いた後の実際の宛先）を見て、グローバルなユニキャストで特別用途の範囲に入らないものだけに接続する
//     （保存のときに名前を引いて確かめても、送るときに別の IP を返されれば素通りになるため、判定は接続の時点で行う）
//   - リダイレクトは追わない。環境のプロキシは使わない（プロキシを経ると宛先の IP を確かめられない）
//   - 時間切れは全体で webhookTimeout。応答の本文は捨てる（読むのは上限まで）

// maxWebhookURLBytes は送り先の URL の上限（列の長さ）。
const maxWebhookURLBytes = 2048

// webhookTimeout は 1 回の送信の時間切れ（接続・TLS・応答の待ちを含む全体）。
const webhookTimeout = 5 * time.Second

// webhookQuestionRunes は本文に載せる問いの要約の文字数の上限。
const webhookQuestionRunes = 120

// errWebhookBlockedAddr は宛先が内向きの IP だったときの誤り（記録の detail は blocked_address）。
var errWebhookBlockedAddr = errors.New("blocked_address")

// webhookAddrAllowed は Webhook の宛先として接続してよい IP かを返す。拒む範囲を並べるのではなく、通すものだけを決める:
// IPv4（IPv4 を写した IPv6 を含む）はグローバルなユニキャストで webhookBlockedV4 に入らないもの、
// IPv6 はグローバルなユニキャストの割り当て（2000::/3）で webhookBlockedV6 に入らないものだけ。
// IPv4 互換（::7f00:1）・NAT64（64:ff9b::/96・64:ff9b:1::/48）・site-local（fec0::/10）・ULA・リンクローカルは 2000::/3 の外なので通らない。
func webhookAddrAllowed(a netip.Addr) bool {
	if !a.IsValid() || a.Zone() != "" {
		return false
	}
	a = a.Unmap()
	if a.Is4() {
		if !a.IsGlobalUnicast() || a.IsPrivate() {
			return false
		}
		for _, p := range webhookBlockedV4 {
			if p.Contains(a) {
				return false
			}
		}
		return true
	}
	if !webhookGlobalV6.Contains(a) {
		return false
	}
	for _, p := range webhookBlockedV6 {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// webhookGlobalV6 は IPv6 のグローバルなユニキャストの割り当て。
var webhookGlobalV6 = netip.MustParsePrefix("2000::/3")

// webhookBlockedV4 は IPv4 の特別用途の範囲（IANA の special-purpose registry のうち、外へ届かないもの）。
var webhookBlockedV4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

// webhookBlockedV6 は 2000::/3 の中の特別用途の範囲（IETF のプロトコルの割り当て（Teredo の 2001::/32 を含む）・文書用・6to4）。
var webhookBlockedV6 = []netip.Prefix{
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

// webhookDialControl は接続の直前に宛先の IP を確かめる（名前を引いた後の値なので、DNS の付け替えでも外さない）。
func webhookDialControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errWebhookBlockedAddr
	}
	a, err := netip.ParseAddr(host)
	if err != nil || !webhookAddrAllowed(a) {
		return errWebhookBlockedAddr
	}
	return nil
}

// defaultWebhookClient は本番で使う送信の器。
var defaultWebhookClient = &http.Client{
	Timeout: webhookTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
	Transport: &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: webhookTimeout, Control: webhookDialControl}).DialContext,
		TLSHandshakeTimeout:   webhookTimeout,
		ResponseHeaderTimeout: webhookTimeout,
		MaxIdleConns:          4,
		IdleConnTimeout:       30 * time.Second,
	},
}

// NormalizeNotifyWebhookURL は送り先の入力を確かめ、前後の空白を除いた値を返す。空は「設定なし」として空を返す。
func NormalizeNotifyWebhookURL(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	invalid := errm(Invalid, "notify_webhook_url", i18n.M("service.err.notify_webhook.url", "max", maxWebhookURLBytes))
	if len(v) > maxWebhookURLBytes || !utf8.ValidString(v) || strings.ContainsFunc(v, func(r rune) bool { return r < 0x20 || r == 0x7f || r == ' ' }) {
		return "", invalid
	}
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Opaque != "" {
		return "", invalid
	}
	if u.User != nil {
		return "", errm(Invalid, "notify_webhook_userinfo", i18n.M("service.err.notify_webhook.userinfo"))
	}
	internal := errm(Invalid, "notify_webhook_internal", i18n.M("service.err.notify_webhook.internal"))
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return "", internal
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if !webhookAddrAllowed(a) {
			return "", internal
		}
		return v, nil
	}
	// 最後のラベルが数の名前（2130706433・127.1・0x7f.1）は、名前を引く側が IPv4 の古い書き方として読むことがある。
	// どこを指すかを確かめられないので、内向きかどうかに関わらず拒む（IP を書くなら 4 つに区切った 10 進で書く）。
	if numericLabel(host[strings.LastIndex(host, ".")+1:]) {
		return "", internal
	}
	return v, nil
}

// numericLabel は名前のラベルが数（10 進か 0x で始まる 16 進）かを返す。
func numericLabel(l string) bool {
	if l == "" {
		return false
	}
	digits := "0123456789"
	if strings.HasPrefix(l, "0x") {
		l, digits = l[2:], "0123456789abcdef"
	}
	return strings.Trim(l, digits) == ""
}

// NotifyWebhookSetting は設定画面に出す送り先と、最後に送った結果。URL は資格情報を含みうるので host だけを出す。
type NotifyWebhookSetting struct {
	// Host は送り先の host（設定が無ければ空）
	Host string
	// Last は最後に送った結果（無ければ nil）
	Last *store.DecisionNotification
}

// NotifyWebhook は利用者 a の送り先の設定を読む。
func (s *Service) NotifyWebhook(ctx context.Context, a Actor) (NotifyWebhookSetting, error) {
	var out NotifyWebhookSetting
	raw, err := store.NotifyWebhookURL(ctx, s.DB, a.UserID)
	if err != nil {
		return out, err
	}
	if raw != "" {
		if u, err := url.Parse(raw); err == nil {
			out.Host = u.Hostname()
		}
	}
	last, err := store.LatestDecisionNotification(ctx, s.DB, a.UserID)
	if err == nil {
		out.Last = &last
	} else if !errors.Is(err, store.ErrNotFound) {
		return out, err
	}
	return out, nil
}

// SetNotifyWebhook は利用者 a の送り先を保存する。空なら設定を消して何も送らない状態に戻す。
func (s *Service) SetNotifyWebhook(ctx context.Context, a Actor, raw string) error {
	v, err := NormalizeNotifyWebhookURL(raw)
	if err != nil {
		return err
	}
	if a.UserID == 0 {
		return errm(Forbidden, "forbidden", i18n.M("service.err.notify_webhook.no_user"))
	}
	return store.SetNotifyWebhookURL(ctx, s.DB, a.UserID, v, s.Now())
}

// decisionNotice は Webhook の本文。問いの要約と受信箱へのリンクだけを載せる（イシューの本文・選択肢・根拠は載せない）。
// text と content は同じ文で、チャットの受け口（text を読むもの・content を読むもの）がそのまま表示できるように両方に置く。
type decisionNotice struct {
	Event      string `json:"event"`
	Text       string `json:"text"`
	Content    string `json:"content"`
	Project    string `json:"project"`
	Issue      string `json:"issue"`
	DecisionID int64  `json:"decision_id"`
	Kind       string `json:"kind"`
	Question   string `json:"question"`
	URL        string `json:"url,omitempty"`
	CreatedAt  string `json:"created_at"`
}

// questionSummary は問いの 1 行目を webhookQuestionRunes 文字までに縮める。
func questionSummary(q string) string {
	q = strings.TrimSpace(q)
	if i := strings.IndexAny(q, "\r\n"); i >= 0 {
		q = strings.TrimSpace(q[:i]) + " …"
	}
	if r := []rune(q); len(r) > webhookQuestionRunes {
		q = string(r[:webhookQuestionRunes]) + "…"
	}
	return q
}

// buildDecisionNotice は依頼 r の本文を組む。linkBase は公開の基点（https://host/looptrack。空ならリンクを付けない）。
func buildDecisionNotice(lang i18n.Lang, r store.DecisionRequest, slug, linkBase string) decisionNotice {
	n := decisionNotice{Event: "decision.requested", Project: slug, Issue: r.IssueDisplay, DecisionID: r.ID, Kind: r.Kind,
		Question: questionSummary(r.Question), CreatedAt: r.CreatedAt.UTC().Format(time.RFC3339)}
	if linkBase = strings.TrimRight(linkBase, "/"); linkBase != "" {
		n.URL = linkBase + "/p/" + url.PathEscape(slug) + "/decisions"
	}
	n.Text = i18n.T(lang, "service.notify_webhook.text", "project", slug, "issue", r.IssueDisplay, "question", n.Question)
	if n.URL != "" {
		n.Text += "\n" + n.URL
	}
	n.Content = n.Text
	return n
}

// notifyDecision は回答者に送り先があれば、依頼 r の知らせを別の goroutine で送る。設定が無ければ何もしない。
// 送り先の読み取りの失敗も依頼を失敗にしない（ログに残すだけ）。
func (s *Service) notifyDecision(ctx context.Context, answerer store.User, r store.DecisionRequest, slug, linkBase string) {
	raw, err := store.NotifyWebhookURL(ctx, s.DB, answerer.ID)
	if err != nil {
		s.logger().Warn("decision notification skipped", "request", r.ID, "user", answerer.Login, "err", err)
		return
	}
	if raw == "" {
		return
	}
	lang := i18n.JA
	if answerer.Lang.Valid {
		if l, ok := i18n.Parse(answerer.Lang.String); ok {
			lang = l
		}
	}
	notice := buildDecisionNotice(lang, r, slug, linkBase)
	s.notifyWG.Add(1)
	go func() {
		defer s.notifyWG.Done()
		// 同時に送るのは maxConcurrentNotices までにする（受け側が遅いときに接続を積み上げない）。空きを待つ間も依頼は記録済み
		notifySlots <- struct{}{}
		defer func() { <-notifySlots }()
		s.sendDecisionNotice(raw, answerer, r, notice)
	}()
}

// maxConcurrentNotices は同時に送る知らせの数の上限（プロセス全体）。
const maxConcurrentNotices = 8

var notifySlots = make(chan struct{}, maxConcurrentNotices)

// WaitNotifications は送信中の知らせがすべて終わるまで待つ（テストで使う）。
func (s *Service) WaitNotifications() { s.notifyWG.Wait() }

// WaitNotificationsContext は送信中の知らせが終わるか ctx が切れるまで待ち、終わったかを返す（サーバの停止の前に使う）。
// 送信は 1 件ずつ webhookTimeout で切れるので、ctx はその数倍あれば足りる。
func (s *Service) WaitNotificationsContext(ctx context.Context) bool {
	done := make(chan struct{})
	go func() {
		s.notifyWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

func (s *Service) logger() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *Service) webhookClient() *http.Client {
	if s.WebhookClient != nil {
		return s.WebhookClient
	}
	return defaultWebhookClient
}

// sendDecisionNotice は 1 回だけ送り、結果を記録する。失敗はやり直さない（同じ依頼を 2 度送らないため）。
func (s *Service) sendDecisionNotice(raw string, answerer store.User, r store.DecisionRequest, notice decisionNotice) {
	host := ""
	if u, err := url.Parse(raw); err == nil {
		host = u.Hostname()
	}
	status, detail := store.DecisionNotificationSent, ""
	if err := s.postWebhook(raw, notice); err != nil {
		status, detail = store.DecisionNotificationFailed, err.Error()
		s.logger().Warn("decision notification failed", "request", r.ID, "user", answerer.Login, "host", host, "detail", detail)
	}
	ctx, cancel := context.WithTimeout(context.Background(), webhookTimeout)
	defer cancel()
	if _, err := store.InsertDecisionNotification(ctx, s.DB, store.DecisionNotification{RequestID: r.ID, UserID: answerer.ID, Host: host,
		Status: status, Detail: detail, CreatedAt: s.Now()}); err != nil {
		s.logger().Warn("decision notification not recorded", "request", r.ID, "user", answerer.Login, "status", status, "err", err)
	}
}

// postWebhook は本文を JSON で送る。誤りの文は URL のパスと問い合わせを含めない（送り先の鍵を記録に残さないため）。
func (s *Service) postWebhook(raw string, notice decisionNotice) error {
	body, err := json.Marshal(notice)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), webhookTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, raw, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid_url")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "looptrack-webhook")
	resp, err := s.webhookClient().Do(req)
	if err != nil {
		return webhookErr(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return errors.New("http_status " + strconv.Itoa(resp.StatusCode))
	}
	return nil
}

// webhookErr は送信の誤りを記録の語にする。url.Error は URL 全体を含むので、中の誤りだけを使う。
func webhookErr(err error) error {
	if errors.Is(err, errWebhookBlockedAddr) {
		return errWebhookBlockedAddr
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() || errors.Is(err, context.DeadlineExceeded) {
		return errors.New("timeout")
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return errors.New("request_error: " + ue.Err.Error())
	}
	return errors.New("request_error")
}
