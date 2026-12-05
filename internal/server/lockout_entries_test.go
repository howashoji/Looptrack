package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/store"
)

// TestLockoutSameThresholdAtEveryEntry は、ログインの失敗による締め出しが 5 つの入口
// （パスワードのログイン・ログイン時の TOTP・ログイン時の TOTP 登録・パスワード変更の再認証・
// アカウント設定の TOTP 登録）で同じ閾値（lockPerLogin）で効くことを固定する。
// 失敗を lockPerLogin-1 回だけ別の IP から積み、入口で 1 回誤ると、その誤りは締め出されずに受け付けられる。
// その次の正しい入力が 429 になることで、閾値がちょうど lockPerLogin であることを入口ごとに示す。
func TestLockoutSameThresholdAtEveryEntry(t *testing.T) {
	const otherIP = "198.51.100.7" // 入口の要求とは別の IP。IP 単位の上限には数えさせない
	preload := func(e *env, login string) {
		e.t.Helper()
		// ログイン名の失敗は最後のログイン成功より後のものだけを数える。SQLite の時刻はミリ秒までなので、
		// 直前の成功と同じミリ秒に積むと数えられない。時刻を確実に進めてから積む。
		time.Sleep(5 * time.Millisecond)
		for i := 0; i < lockPerLogin-1; i++ {
			if err := store.RecordLoginAttempt(context.Background(), e.db, login, otherIP, "password", false); err != nil {
				e.t.Fatal(err)
			}
		}
	}
	notLocked := func(t *testing.T, what string, res *http.Response) {
		t.Helper()
		if res.StatusCode == http.StatusTooManyRequests {
			t.Fatalf("%s: lockPerLogin-1 回の失敗の時点で締め出された（閾値が lockPerLogin より小さい）", what)
		}
	}
	locked := func(t *testing.T, what string, res *http.Response, body string) {
		t.Helper()
		if res.StatusCode != http.StatusTooManyRequests || !strings.Contains(body, "一時的に制限") {
			t.Fatalf("%s: %d, want 429 と締め出しの文言", what, res.StatusCode)
		}
	}
	// pendingGone は、ログインの途中のセッションが消されてログイン画面へ戻されることを確かめる。
	pendingGone := func(t *testing.T, e *env, c *http.Client, path string) {
		t.Helper()
		res, _ := e.get(c, path)
		loc := res.Header.Get("Location")
		if res.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/im/login") || strings.HasPrefix(loc, "/im/login/totp") {
			t.Errorf("締め出しの後も途中のセッションが残る: GET %s → %d %s", path, res.StatusCode, loc)
		}
	}

	t.Run("login", func(t *testing.T) {
		e := newEnv(t)
		e.user("bob", "bob-password-12", "member")
		preload(e, "bob")
		c := e.client()
		res, _ := e.login(c, "bob", "wrong-password")
		notLocked(t, "誤ったパスワード", res)
		res, body := e.login(c, "bob", "bob-password-12")
		locked(t, "正しいパスワード", res, body)
	})

	t.Run("login_totp", func(t *testing.T) {
		e := newEnv(t)
		e.user("alice", "alice-password-1", "member")
		secret := e.enroll(e.client(), "alice", "alice-password-1")
		e.clock.Add(30 * time.Second)
		c := e.client()
		if res, _ := e.login(c, "alice", "alice-password-1"); res.Header.Get("Location") != "/im/login/totp" {
			t.Fatalf("パスワード後: %s, want /im/login/totp", res.Header.Get("Location"))
		}
		preload(e, "alice")
		_, page := e.get(c, "/im/login/totp")
		res, _ := e.post(c, "/im/login/totp", url.Values{"csrf": {csrfOf(t, page)}, "code": {"000000"}})
		notLocked(t, "誤ったコード", res)
		res, body := e.post(c, "/im/login/totp", url.Values{"csrf": {csrfOf(t, page)}, "code": {e.code(secret)}})
		locked(t, "正しいコード", res, body)
		pendingGone(t, e, c, "/im/login/totp")
	})

	t.Run("login_totp_setup", func(t *testing.T) {
		e := newEnv(t)
		e.user("carol", "carol-password-1", "member")
		c := e.client()
		if res, _ := e.login(c, "carol", "carol-password-1"); res.Header.Get("Location") != "/im/login/totp/setup" {
			t.Fatalf("パスワード後: %s, want /im/login/totp/setup", res.Header.Get("Location"))
		}
		_, page := e.get(c, "/im/login/totp/setup")
		secret := secretFromPage(t, page)
		preload(e, "carol")
		res, _ := e.post(c, "/im/login/totp/setup", url.Values{"csrf": {csrfOf(t, page)}, "code": {"000000"}})
		notLocked(t, "誤ったコード", res)
		res, body := e.post(c, "/im/login/totp/setup", url.Values{"csrf": {csrfOf(t, page)}, "code": {e.code(secret)}})
		locked(t, "正しいコード", res, body)
		pendingGone(t, e, c, "/im/login/totp/setup")
	})

	t.Run("account_password", func(t *testing.T) {
		e := newEnv(t)
		e.user("dave", "dave-password-1", "member")
		c := e.client()
		e.enroll(c, "dave", "dave-password-1")
		preload(e, "dave")
		change := func(current string) (*http.Response, string) {
			return e.formAt(c, "/im/account", "/im/account/password", url.Values{"current": {current}, "new": {"another-pass-12"}, "confirm": {"another-pass-12"}})
		}
		res, _ := change("wrong-password-1")
		notLocked(t, "誤った現在のパスワード", res)
		res, body := change("dave-password-1")
		locked(t, "正しい現在のパスワード", res, body)
	})

	t.Run("account_totp", func(t *testing.T) {
		e := newEnv(t)
		e.user("erin", "erin-password-12", "member")
		e.setTwoFactor(store.TwoFactorOptional)
		c := e.client()
		e.loginPasswordOnly(c, "erin", "erin-password-12")
		_, page := e.get(c, "/im/account/totp")
		secret := secretFromPage(t, page)
		preload(e, "erin")
		res, _ := e.post(c, "/im/account/totp", url.Values{"csrf": {csrfOf(t, page)}, "code": {"000000"}})
		notLocked(t, "誤ったコード", res)
		res, body := e.post(c, "/im/account/totp", url.Values{"csrf": {csrfOf(t, page)}, "code": {e.code(secret)}})
		locked(t, "正しいコード", res, body)
	})
}
