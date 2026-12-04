package server

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// プロジェクトの画面（ボード・ダッシュボード・判断の受信箱）のタブ。3 画面に同じタブが並び、いまの画面だけが選ばれた見た目
// （aria-current="page"）になること、受信箱のタブの件数は回答待ちが 1 件以上のときだけ出ることを、描いた HTML で確かめる。
// 言語は Accept-Language で固定する。

var projectTabPages = []struct{ tab, path string }{
	{"board", "/"}, {"dashboard", "/dashboard"}, {"decisions", "/decisions"},
}

// projectTabsNav は画面のタブの nav を返す（無ければ落ちる）。
func projectTabsNav(t *testing.T, e *env, cl *http.Client, slug, path string, lang i18n.Lang) string {
	t.Helper()
	res, raw := e.get(cl, "/im/p/"+slug+path, "Accept-Language", string(lang))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s %s: %d %s", lang, path, res.StatusCode, raw)
	}
	nav := regexp.MustCompile(`(?s)<nav class="ptabs[^"]*"[^>]*data-project-tabs>.*?</nav>`).FindString(html.UnescapeString(raw))
	if nav == "" {
		t.Fatalf("%s %s: タブが無い:\n%s", lang, path, raw)
	}
	return nav
}

func TestProjectTabsSameOnThreePages(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "ptb", true)
	timelinePostMember(t, e, pr, "ptb-ed", "editor", "s1")
	cl, _, _ := e.boardSession("ptb-ed", "ptb-ed-password-1", "ptb")
	tab := regexp.MustCompile(`<a class="ptab" href="([^"]*)" data-tab="([a-z]+)"( aria-current="page")?>([^<]*)`)
	for _, lang := range []i18n.Lang{"ja", "en"} {
		var first []string
		for _, pg := range projectTabPages {
			nav := projectTabsNav(t, e, cl, "ptb", pg.path, lang)
			got := tab.FindAllStringSubmatch(nav, -1)
			if len(got) != 3 {
				t.Fatalf("%s %s: タブが %d 個:\n%s", lang, pg.tab, len(got), nav)
			}
			var shape []string
			selected := 0
			for k, m := range got {
				want := projectTabPages[k]
				if m[1] != "/im/p/ptb"+want.path || m[2] != want.tab || strings.TrimSpace(m[4]) != i18n.T(lang, "server.web.tabs."+want.tab) {
					t.Errorf("%s %s: %d 番目のタブ = %q %q %q", lang, pg.tab, k+1, m[1], m[2], m[4])
				}
				// いまの画面のタブだけが選ばれている（ほかの 2 つは選ばれていない対照）
				if (m[3] != "") != (m[2] == pg.tab) {
					t.Errorf("%s %s: %s のタブの選択 = %q", lang, pg.tab, m[2], m[3])
				}
				if m[3] != "" {
					selected++
				}
				shape = append(shape, m[1]+"|"+m[4])
			}
			if selected != 1 {
				t.Errorf("%s %s: 選ばれたタブが %d 個", lang, pg.tab, selected)
			}
			// 3 画面で同じ並び・同じ文面
			if first == nil {
				first = shape
			} else if strings.Join(first, ",") != strings.Join(shape, ",") {
				t.Errorf("%s %s: タブが画面ごとに違う: %v / %v", lang, pg.tab, first, shape)
			}
		}
	}
}

func TestProjectTabsPendingBadge(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "ptc", true)
	ed := timelinePostMember(t, e, pr, "ptc-ed", "editor", "s1")
	timelinePostMember(t, e, pr, "ptc-ed2", "editor", "s2")
	ed.json(http.StatusCreated, "POST", "/projects/ptc/issues", map[string]any{"title": "止められているイシュー"}, nil)
	cl, _, _ := e.boardSession("ptc-ed", "ptc-ed-password-1", "ptc")
	badge := regexp.MustCompile(`<span class="ptab-badge" data-pending="(\d+)"`)
	check := func(want int) {
		t.Helper()
		for _, lang := range []i18n.Lang{"ja", "en"} {
			for _, pg := range projectTabPages {
				nav := projectTabsNav(t, e, cl, "ptc", pg.path, lang)
				got := badge.FindAllStringSubmatch(nav, -1)
				if want == 0 {
					if len(got) != 0 {
						t.Errorf("%s %s: 0 件なのに件数が出ている: %q", lang, pg.tab, nav)
					}
					continue
				}
				text := i18n.TN(lang, "server.web.tabs.pending", want, "count", want)
				if len(got) != 1 || got[0][1] != fmt.Sprint(want) || !strings.Contains(nav, text) {
					t.Errorf("%s %s: 件数 %d が出ていない（文面 %q）: %q", lang, pg.tab, want, text, nav)
				}
				// 件数は受信箱のタブの中だけにある
				if i := strings.Index(nav, `data-tab="decisions"`); i < 0 || !strings.Contains(nav[i:], `class="ptab-badge"`) {
					t.Errorf("%s %s: 件数が受信箱のタブの外にある: %q", lang, pg.tab, nav)
				}
			}
		}
	}
	// 0 件の対照: どの画面にも件数は出ない
	check(0)
	// 自分が答える依頼とほかの人が答える依頼の合計（全員分）を数える
	var mine, other decisionOne
	ed.json(http.StatusCreated, "POST", "/projects/ptc/decisions", decisionAskBody("PTC-0001"), &mine)
	body := decisionAskBody("PTC-0001")
	body["answerer"] = "ptc-ed2"
	ed.json(http.StatusCreated, "POST", "/projects/ptc/decisions", body, &other)
	check(2)
	// 取り下げた依頼は数えない
	ed.json(http.StatusOK, "POST", fmt.Sprintf("/projects/ptc/decisions/%d/withdraw", other.Decision.ID), nil, nil)
	check(1)
}

// boardPendingDecisions はボードの画面に埋め込んだ回答待ちの依頼を読む。
func boardPendingDecisions(t *testing.T, e *env, cl *http.Client, slug string) []boardDecisionJSON {
	t.Helper()
	res, raw := e.get(cl, "/im/p/"+slug+"/", "Accept-Language", "ja")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("ボード: %d", res.StatusCode)
	}
	m := regexp.MustCompile(`(?s)<script type="application/json" id="decisions">(.*?)</script>`).FindStringSubmatch(raw)
	if m == nil {
		t.Fatalf("ボードに依頼の JSON が無い:\n%s", raw)
	}
	var out []boardDecisionJSON
	if err := json.Unmarshal([]byte(m[1]), &out); err != nil {
		t.Fatalf("依頼の JSON が読めない: %v %q", err, m[1])
	}
	return out
}

func TestBoardEmbedsPendingDecisionsPerIssue(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "ptd", true)
	ed := timelinePostMember(t, e, pr, "ptd-ed", "editor", "s1")
	ed.json(http.StatusCreated, "POST", "/projects/ptd/issues", map[string]any{"title": "依頼のあるイシュー"}, nil)
	ed.json(http.StatusCreated, "POST", "/projects/ptd/issues", map[string]any{"title": "依頼の無いイシュー"}, nil)
	cl, _, _ := e.boardSession("ptd-ed", "ptd-ed-password-1", "ptd")
	if got := boardPendingDecisions(t, e, cl, "ptd"); len(got) != 0 {
		t.Fatalf("依頼の無いときの JSON = %+v", got)
	}
	body := decisionAskBody("PTD-0001")
	body["question"] = "</script><b>どちらで進めますか</b>"
	var d decisionOne
	ed.json(http.StatusCreated, "POST", "/projects/ptd/decisions", body, &d)
	got := boardPendingDecisions(t, e, cl, "ptd")
	if len(got) != 1 || got[0].ID != d.Decision.ID || got[0].Issue != "PTD-0001" || got[0].Question != body["question"] || got[0].Kind != "decision" {
		t.Fatalf("依頼のあるイシューの JSON = %+v", got)
	}
	// 依頼の無いイシューの分は入らない（イシュー詳細はイシューの ID で選ぶので、ここに無ければ出ない）
	for _, x := range got {
		if x.Issue == "PTD-0002" {
			t.Errorf("依頼の無いイシューが入っている: %+v", x)
		}
	}
	// 取り下げた依頼は外れる
	ed.json(http.StatusOK, "POST", fmt.Sprintf("/projects/ptd/decisions/%d/withdraw", d.Decision.ID), nil, nil)
	if got := boardPendingDecisions(t, e, cl, "ptd"); len(got) != 0 {
		t.Errorf("取り下げた後の JSON = %+v", got)
	}
}
