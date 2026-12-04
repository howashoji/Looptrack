package server

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/store"
)

// TestBoardAppBarFoldsLinks は、ボードの帯に並べる操作を「起票」だけに絞り（ダッシュボードはヘッダの下のタブ）、ほかの画面へのリンクを
// 「その他」（details.appbar-more）にたたんでいることを、描いた HTML で確かめる。並べると幅 1280 でも帯が 2 段に折り返し、
// プロジェクト名の下の件数と時刻が省略された。幅ごとの見え方は deploy/dev/appbar-check.sh が実際のブラウザで測る。
// viewer（起票が出ない）と英語の画面も見る。メニューの中のリンクの数と順・title の文面が変わると落ちる。
func TestBoardAppBarFoldsLinks(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pr := e.project("req")
	action := regexp.MustCompile(`class="appbar-action"`)
	item := regexp.MustCompile(`<a class="appbar-more-item" href="([^"]*)" title="([^"]*)">([^<]*)</a>`)
	for _, tc := range []struct {
		login, role, lang string
		client            *http.Client
		actions           int
		summary           string
		names             []string
		reportTitle       string
	}{
		{"jaeditor", "editor", "ja", e.client(), 1, "その他", []string{"占有", "在席", "記憶", "連絡", "レポート作成"},
			"トークンレポートの作成を AI に依頼する（次のセッション開始時に AI が拾う）"},
		{"javiewer", "viewer", "ja", e.client(), 0, "その他", []string{"占有", "在席", "記憶", "連絡", "レポート作成"},
			"トークンレポートの作成を AI に依頼する（次のセッション開始時に AI が拾う）"},
		{"eneditor", "editor", "en", enClient(), 1, "More", []string{"Leases", "Presence", "Memory", "Messages", "Token report"},
			"Ask an AI to write a token report; it picks the request up when its next session starts"},
	} {
		u := e.user(tc.login, tc.login+"-password-1", "member")
		store.SetMember(ctx, e.db, pr.ID, u.ID, tc.role)
		e.enroll(tc.client, tc.login, tc.login+"-password-1")
		res, page := e.get(tc.client, "/im/p/req/")
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: ボード %d", tc.login, res.StatusCode)
		}
		start, end := strings.Index(page, `<header class="appbar`), strings.Index(page, "</header>")
		if start < 0 || end < start {
			t.Fatalf("%s: 共通ヘッダが無い", tc.login)
		}
		header := page[start:end]
		if n := len(action.FindAllString(header, -1)); n != tc.actions {
			t.Errorf("%s: 帯に並ぶ操作（appbar-action）が %d 個, want %d", tc.login, n, tc.actions)
		}
		if got := strings.Contains(header, `id="newIssue"`); got != (tc.role == "editor") {
			t.Errorf("%s: 起票ボタンの有無 = %v", tc.login, got)
		}
		// ダッシュボードは帯の操作ではなくタブにある（帯に残らない）
		if strings.Contains(header, `class="appbar-action" href="/im/p/req/dashboard"`) || !strings.Contains(header, `href="/im/p/req/dashboard" data-tab="dashboard"`) {
			t.Errorf("%s: ダッシュボードが帯の操作に残っているか、タブに無い", tc.login)
		}
		i := strings.Index(header, `<details class="appbar-more">`)
		if i < 0 {
			t.Fatalf("%s: 「その他」のメニュー（details.appbar-more）が無い:\n%s", tc.login, header)
		}
		menu := header[i : i+strings.Index(header[i:], "</details>")]
		if !strings.Contains(menu, "<summary>"+tc.summary+"</summary>") {
			t.Errorf("%s: メニューの見出しが %q でない:\n%s", tc.login, tc.summary, menu)
		}
		// たたんだリンクはメニューの中にだけあり、帯には残らない
		outside := header[:i] + header[i+len(menu):]
		paths := []string{"leases", "presence", "memory", "messages", "report-requests"}
		for _, p := range paths {
			if strings.Contains(outside, `href="/im/p/req/`+p+`"`) {
				t.Errorf("%s: %s のリンクがメニューの外にある", tc.login, p)
			}
		}
		got := item.FindAllStringSubmatch(menu, -1)
		if len(got) != len(paths) {
			t.Fatalf("%s: メニューのリンクが %d 個, want %d:\n%s", tc.login, len(got), len(paths), menu)
		}
		for k, m := range got {
			if m[1] != "/im/p/req/"+paths[k] || m[3] != tc.names[k] || m[2] == "" {
				t.Errorf("%s: メニューの %d 番目 = %q %q %q, want /im/p/req/%s・%q・title あり", tc.login, k+1, m[1], m[3], m[2], paths[k], tc.names[k])
			}
		}
		if got[4][2] != tc.reportTitle {
			t.Errorf("%s: レポート作成の title = %q, want %q", tc.login, got[4][2], tc.reportTitle)
		}
	}
}
