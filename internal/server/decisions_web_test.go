package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 判断の依頼の受信箱（decisions_web.go）。一覧の規則は service.DecisionInbox、回答の検査は service.AnswerDecision にあり、
// ここでは画面が 2 表に分けて描くこと・フォームの回答が service を通って同じ理由で拒まれること・成功が 303 で戻ることを確かめる。
// 文面を見る検査は Accept-Language で言語を固定する。

// decisionArticle は受信箱の依頼 1 件の <article> を取り出す（無ければ空）。
func decisionArticle(page string, id int64) string {
	m := regexp.MustCompile(fmt.Sprintf(`(?s)<article class="decision" data-decision="%d".*?</article>`, id)).FindString(page)
	return m
}

// decisionSection は受信箱の表（mine か others）の <section> を取り出す。
func decisionSection(page, which string) string {
	return regexp.MustCompile(`(?s)<section class="panel" data-decisions="` + which + `">.*?</section>`).FindString(page)
}

// decisionFormPost は受信箱のフォームと同じ要求（application/x-www-form-urlencoded・同じオリジン）を送る。csrf が空なら付けない。
func (e *env) decisionFormPost(c *http.Client, csrf, slug string, id int64, form url.Values) (*http.Response, string) {
	e.t.Helper()
	if csrf != "" {
		form.Set("csrf", csrf)
	}
	return e.do(c, "POST", fmt.Sprintf("/im/p/%s/decisions/%d/answer", slug, id), form.Encode(),
		"Content-Type", "application/x-www-form-urlencoded", "Origin", e.srv.URL, "Sec-Fetch-Site", "same-origin", "Accept-Language", "ja")
}

func TestDecisionInboxPage(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "inb", true)
	ed := timelinePostMember(t, e, pr, "inb-ed", "editor", "s1")
	timelinePostMember(t, e, pr, "inb-ed2", "editor", "s2")
	ed.json(http.StatusCreated, "POST", "/projects/inb/issues", map[string]any{"title": "止められているイシュー"}, nil)
	ask := func(answerer string) int64 {
		t.Helper()
		body := decisionAskBody("INB-0001")
		if answerer != "" {
			body["answerer"] = answerer
		}
		body["rationale"] = "A は <script>x()</script> を避けるためです"
		var d decisionOne
		ed.json(http.StatusCreated, "POST", "/projects/inb/decisions", body, &d)
		return d.Decision.ID
	}
	mine, others, noteOnly := ask(""), ask("inb-ed2"), ask("")

	c, _, csrf := e.boardSession("inb-ed", "inb-ed-password-1", "inb")
	for _, lang := range []i18n.Lang{"ja", "en"} {
		t.Run(string(lang), func(t *testing.T) {
			res, page := e.get(c, "/im/p/inb/decisions", "Accept-Language", string(lang))
			if res.StatusCode != http.StatusOK {
				t.Fatalf("受信箱: %d", res.StatusCode)
			}
			for _, id := range []string{"server.web.decisions.h1", "server.web.decisions.mine", "server.web.decisions.others", "server.web.decisions.submit"} {
				if !strings.Contains(page, i18n.T(lang, id)) {
					t.Errorf("%s の文面が無い: %q", id, i18n.T(lang, id))
				}
			}
			// 自分が回答者の依頼はフォームつきで自分の表に、ほかの人宛ては読むだけの表に出る（同じ画面の対照）
			my, other := decisionSection(page, "mine"), decisionSection(page, "others")
			if a := decisionArticle(my, mine); a == "" || !strings.Contains(a, "data-answer-form") {
				t.Errorf("自分宛ての依頼 %d にフォームが無い:\n%s", mine, my)
			}
			if a := decisionArticle(other, others); a == "" || strings.Contains(a, "data-answer-form") || strings.Contains(a, "<form") {
				t.Errorf("ほかの人宛ての依頼 %d の表示（フォームは出ないはず）:\n%s", others, other)
			}
			if decisionArticle(my, others) != "" || decisionArticle(other, mine) != "" {
				t.Error("依頼が別の表にも出ている")
			}
			if strings.Contains(page, "data-decisions-off") {
				t.Error("入のプロジェクトで切の 1 行が出た")
			}
		})
	}
	// 利用者が入れた文はエスケープして出す
	if _, page := e.get(c, "/im/p/inb/decisions"); strings.Contains(page, "<script>x()") || !strings.Contains(page, "&lt;script&gt;x()") {
		t.Error("利用者が入れた文がエスケープされていない")
	}

	var issue struct {
		Comments []commentJSON `json:"comments"`
	}
	comments := func() []commentJSON {
		ed.json(http.StatusOK, "GET", "/issues/INB-0001", nil, &issue)
		return issue.Comments
	}
	before := len(comments())
	answer := url.Values{"choice": {"2"}, "note": {"B で進めてください"}}

	// CSRF の無い POST は 403、回答者でない editor の POST は 403。どちらもコメントは増えない
	if res, _ := e.decisionFormPost(c, "", "inb", mine, answer); res.StatusCode != http.StatusForbidden {
		t.Errorf("CSRF の無い回答: %d", res.StatusCode)
	}
	c2, _, csrf2 := e.boardSession("inb-ed2", "inb-ed2-password-1", "inb")
	if res, page := e.decisionFormPost(c2, csrf2, "inb", mine, answer); res.StatusCode != http.StatusForbidden ||
		!strings.Contains(page, `data-error-code="forbidden"`) {
		t.Errorf("回答者でない editor の回答: %d", res.StatusCode)
	}
	if n := len(comments()); n != before {
		t.Fatalf("拒んだ回答でコメントが増えた: %d → %d", before, n)
	}

	// 回答者の回答（対照）: 303 で受信箱へ戻り、「判断:」のコメントが 1 件増え、記録の経路は web、自分の表から消える
	res, _ := e.decisionFormPost(c, csrf, "inb", mine, answer)
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/im/p/inb/decisions" {
		t.Fatalf("回答: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	after := comments()
	if len(after) != before+1 || !strings.HasPrefix(after[len(after)-1].Content, "判断:") {
		t.Errorf("回答のコメント: %d → %d %+v", before, len(after), after)
	}
	var got decisionOne
	ed.json(http.StatusOK, "GET", fmt.Sprintf("/projects/inb/decisions/%d", mine), nil, &got)
	if got.Decision.State != "answered" || got.Decision.Event == nil || got.Decision.Event.Via != "web" ||
		got.Decision.Event.Choice == nil || *got.Decision.Event.Choice != 2 {
		t.Errorf("回答後の 1 件: %+v", got.Decision)
	}
	if _, page := e.get(c, "/im/p/inb/decisions"); decisionArticle(decisionSection(page, "mine"), mine) != "" ||
		decisionArticle(decisionSection(page, "mine"), noteOnly) == "" {
		t.Errorf("回答した依頼が自分の表に残っている（または対照の依頼 %d が消えた）", noteOnly)
	}

	// 回答済みへの 2 回目は 409 decision_closed。コメントは増えない
	res, page := e.decisionFormPost(c, csrf, "inb", mine, answer)
	if res.StatusCode != http.StatusConflict || !strings.Contains(page, `data-error-code="decision_closed"`) {
		t.Errorf("2 回目の回答: %d", res.StatusCode)
	}
	if n := len(comments()); n != before+1 {
		t.Errorf("2 回目の回答でコメントが変わった: %d", n)
	}

	// 案を選ばず文だけで答えられる
	res, _ = e.decisionFormPost(c, csrf, "inb", noteOnly, url.Values{"note": {"どちらでもなく C にしてください"}})
	if res.StatusCode != http.StatusSeeOther {
		t.Errorf("文だけの回答: %d", res.StatusCode)
	}
	if n := comments(); len(n) != before+2 || !strings.HasPrefix(n[len(n)-1].Content, "判断:") ||
		!strings.Contains(n[len(n)-1].Content, "どちらでもなく C にしてください") {
		t.Errorf("文だけの回答のコメント: %+v", n)
	}

	// 参加していないプロジェクトは 404
	if res, _ := e.get(c, "/im/p/nothere/decisions"); res.StatusCode != http.StatusNotFound {
		t.Errorf("無いプロジェクト: %d", res.StatusCode)
	}
}

// decision.requests が切のプロジェクトでも受信箱は 200 で、切であることを 1 行示し、残っている依頼に答えられる
// （入のプロジェクトでその 1 行が出ない対照は TestDecisionInboxPage）。
func TestDecisionInboxRulesOff(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "inboff", true)
	ed := timelinePostMember(t, e, pr, "off-ed", "editor", "s1")
	ed.json(http.StatusCreated, "POST", "/projects/inboff/issues", map[string]any{"title": "止められているイシュー"}, nil)
	var d decisionOne
	ed.json(http.StatusCreated, "POST", "/projects/inboff/decisions", decisionAskBody("INBOFF-0001"), &d)
	if err := store.SetRules(context.Background(), e.db, pr.ID, nil); err != nil {
		t.Fatal(err)
	}
	c, _, csrf := e.boardSession("off-ed", "off-ed-password-1", "inboff")
	for _, lang := range []i18n.Lang{"ja", "en"} {
		res, page := e.get(c, "/im/p/inboff/decisions", "Accept-Language", string(lang))
		want := i18n.T(lang, "server.web.decisions.off", "key", "decision.requests")
		if res.StatusCode != http.StatusOK || !strings.Contains(page, "data-decisions-off") || !strings.Contains(page, want) {
			t.Errorf("%s: 切のプロジェクトの受信箱: %d（%q が無い）", lang, res.StatusCode, want)
		}
		if decisionArticle(decisionSection(page, "mine"), d.Decision.ID) == "" {
			t.Errorf("%s: 残っている依頼が出ない", lang)
		}
	}
	if res, _ := e.decisionFormPost(c, csrf, "inboff", d.Decision.ID, url.Values{"choice": {"1"}}); res.StatusCode != http.StatusSeeOther {
		t.Errorf("切のプロジェクトでの回答: %d", res.StatusCode)
	}
}

// 期限切れでまだ答えていない依頼も受信箱に残り、「期限切れ」と示され、回答のフォームが出る。推奨で進む期限切れには
// AI が先へ進んでいることがあると 1 行添える。期限内の依頼（同じテストの対照）には、どちらも出ない。
func TestDecisionInboxExpired(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "inbexp", true)
	ed := timelinePostMember(t, e, pr, "exp-ed", "editor", "s1")
	ed.json(http.StatusCreated, "POST", "/projects/inbexp/issues", map[string]any{"title": "止められているイシュー"}, nil)
	ask := func(onTimeout string) int64 {
		t.Helper()
		body := decisionAskBody("INBEXP-0001")
		body["on_timeout"], body["expires_at"] = onTimeout, e.clock.Now().Add(time.Hour).UTC().Format(time.RFC3339)
		var d decisionOne
		ed.json(http.StatusCreated, "POST", "/projects/inbexp/decisions", body, &d)
		return d.Decision.ID
	}
	recommended, wait := ask("recommended"), ask("wait")
	e.clock.Add(2 * time.Hour)
	inTime := ask("wait") // 期限内（対照）
	c, _, csrf := e.boardSession("exp-ed", "exp-ed-password-1", "inbexp")
	for _, lang := range []i18n.Lang{"ja", "en"} {
		res, page := e.get(c, "/im/p/inbexp/decisions", "Accept-Language", string(lang))
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: 受信箱: %d", lang, res.StatusCode)
		}
		my := decisionSection(page, "mine")
		expired, proceeded := i18n.T(lang, "server.web.decisions.expired"), i18n.T(lang, "server.web.decisions.expired_recommended")
		for _, id := range []int64{recommended, wait} {
			a := decisionArticle(my, id)
			if !strings.Contains(a, `data-state="expired"`) || !strings.Contains(a, expired) || !strings.Contains(a, "data-answer-form") {
				t.Errorf("%s: 期限切れの依頼 %d の表示:\n%s", lang, id, a)
			}
		}
		if a := decisionArticle(my, recommended); !strings.Contains(a, proceeded) {
			t.Errorf("%s: 推奨で進む期限切れに %q が無い", lang, proceeded)
		}
		if a := decisionArticle(my, wait); strings.Contains(a, "data-proceeded") {
			t.Errorf("%s: 答えを待つ期限切れに推奨で進んだ 1 行が出た", lang)
		}
		if a := decisionArticle(my, inTime); a == "" || strings.Contains(a, "data-expired") || strings.Contains(a, "data-proceeded") ||
			!strings.Contains(a, `data-state="pending"`) {
			t.Errorf("%s: 期限内の依頼 %d の表示:\n%s", lang, inTime, a)
		}
	}
	// 期限切れにも答えられる
	if res, _ := e.decisionFormPost(c, csrf, "inbexp", recommended, url.Values{"choice": {"1"}}); res.StatusCode != http.StatusSeeOther {
		t.Errorf("期限切れへの回答: %d", res.StatusCode)
	}
}
