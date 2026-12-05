package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 全プロジェクトの判断の依頼の受信箱（GET /decisions。decisions_web.go の crossDecisionsPage）。
// 並べる規則はプロジェクトごとの受信箱（service.DecisionInbox）をそのまま使うので、ここでは
// 参加しているプロジェクトだけをまとめること・種類の絞り込み・回答の後の戻り先と拒まれたときの画面を確かめる。

// crossArticle は全プロジェクトの受信箱の依頼 1 件を、プロジェクトと id で取り出す（無ければ空）。
// 依頼の id だけではプロジェクトをまたいで取り違えうるので、行に付くプロジェクトの印も合わせて見る。
func crossArticle(page, slug string, id int64) string {
	re := regexp.MustCompile(fmt.Sprintf(`(?s)<article class="decision" data-decision="%d".*?</article>`, id))
	for _, a := range re.FindAllString(page, -1) {
		if strings.Contains(a, `data-project="`+slug+`"`) {
			return a
		}
	}
	return ""
}

// crossOthers はほかの人宛ての表（畳んだ <details>）を取り出す。
func crossOthers(page string) string {
	return regexp.MustCompile(`(?s)<details class="panel" data-decisions="others">.*?</details>`).FindString(page)
}

func TestCrossDecisionInbox(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	xa, xb, xc := decisionProject(t, e, "xa", true), decisionProject(t, e, "xb", true), decisionProject(t, e, "xc", true)

	// 見る人は管理者で、xa と xb にだけ参加する。xc には参加しない（管理者なので xc の受信箱そのものは開ける）
	me := e.user("x-me", "x-me-password-1", "admin")
	for _, pr := range []store.Project{xa, xb} {
		if err := store.SetMember(ctx, e.db, pr.ID, me.ID, "editor"); err != nil {
			t.Fatal(err)
		}
	}
	meAPI := e.apiAs(me)
	meAPI.header["X-Looptrack-Session"], meAPI.header["Accept-Language"] = "s-me", "ja"
	oth := timelinePostMember(t, e, xa, "x-oth", "editor", "s-oth")
	othUser, _ := store.UserByLogin(ctx, e.db, "x-oth")
	for _, pr := range []store.Project{xb, xc} {
		if err := store.SetMember(ctx, e.db, pr.ID, othUser.ID, "editor"); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"xa", "xb", "xc"} {
		oth.json(http.StatusCreated, "POST", "/projects/"+slug+"/issues", map[string]any{"title": "止められているイシュー"}, nil)
	}
	ask := func(c *apiClient, slug, answerer string, approval bool) int64 {
		t.Helper()
		body := decisionAskBody(strings.ToUpper(slug) + "-0001")
		body["answerer"] = answerer
		if approval {
			body["kind"], body["approve_choice"] = "approval", 1
		}
		var d decisionOne
		c.json(http.StatusCreated, "POST", "/projects/"+slug+"/decisions", body, &d)
		return d.Decision.ID
	}
	mineA, approvalA, othA := ask(meAPI, "xa", "x-me", false), ask(meAPI, "xa", "x-me", true), ask(oth, "xa", "x-oth", false)
	mineB, othB := ask(meAPI, "xb", "x-me", false), ask(oth, "xb", "x-oth", false)
	hidden := ask(oth, "xc", "x-oth", false)

	c, _, csrf := e.boardSession("x-me", "x-me-password-1", "xa")

	// 2 プロジェクトの依頼を、自分宛て（フォームつき）とほかの人宛て（読むだけ）に分けて並べる
	for _, lang := range []i18n.Lang{"ja", "en"} {
		res, page := e.get(c, "/im/decisions", "Accept-Language", string(lang))
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: 全プロジェクトの受信箱: %d", lang, res.StatusCode)
		}
		for _, id := range []string{"server.web.cross_decisions.h1", "server.web.decisions.mine", "server.web.decisions.others", "server.web.decisions.submit"} {
			if !strings.Contains(page, i18n.T(lang, id)) {
				t.Errorf("%s: %s の文面が無い: %q", lang, id, i18n.T(lang, id))
			}
		}
		my, other := decisionSection(page, "mine"), crossOthers(page)
		for _, d := range []struct {
			slug string
			id   int64
		}{{"xa", mineA}, {"xa", approvalA}, {"xb", mineB}} {
			a := crossArticle(my, d.slug, d.id)
			if a == "" || !strings.Contains(a, "data-answer-form") || !strings.Contains(a, `name="return" value="cross"`) ||
				!strings.Contains(a, fmt.Sprintf(`action="/im/p/%s/decisions/%d/answer"`, d.slug, d.id)) ||
				!strings.Contains(a, `href="/im/p/`+d.slug+`/decisions"`) {
				t.Errorf("%s: 自分宛ての依頼 %s/%d の表示:\n%s", lang, d.slug, d.id, a)
			}
			if crossArticle(other, d.slug, d.id) != "" {
				t.Errorf("%s: 自分宛ての依頼 %s/%d がほかの人宛ての表にも出た", lang, d.slug, d.id)
			}
		}
		for _, d := range []struct {
			slug string
			id   int64
		}{{"xa", othA}, {"xb", othB}} {
			a := crossArticle(other, d.slug, d.id)
			if a == "" || strings.Contains(a, "<form") {
				t.Errorf("%s: ほかの人宛ての依頼 %s/%d の表示（フォームは出ないはず）:\n%s", lang, d.slug, d.id, a)
			}
			if crossArticle(my, d.slug, d.id) != "" {
				t.Errorf("%s: ほかの人宛ての依頼 %s/%d が自分の表にも出た", lang, d.slug, d.id)
			}
		}
		// 参加していない xc の依頼は、管理者でも並ばない
		if crossArticle(page, "xc", hidden) != "" || strings.Contains(page, `data-project="xc"`) {
			t.Errorf("%s: 参加していないプロジェクトの依頼が並んだ", lang)
		}
	}
	// 対照: xc の依頼は実在し、管理者はプロジェクトの受信箱でなら読める（並ばないのは参加分に絞ったから）
	if res, page := e.get(c, "/im/p/xc/decisions"); res.StatusCode != http.StatusOK || decisionArticle(page, hidden) == "" {
		t.Fatalf("前提が崩れています: xc の受信箱に依頼 %d が無い（%d）", hidden, res.StatusCode)
	}

	// ?kind=approval で承認の依頼だけに絞る。知らない値は絞り込まない
	_, page := e.get(c, "/im/decisions?kind=approval")
	if crossArticle(page, "xa", approvalA) == "" {
		t.Errorf("承認の絞り込みで承認の依頼 %d が消えた（対照）", approvalA)
	}
	for _, d := range []struct {
		slug string
		id   int64
	}{{"xa", mineA}, {"xb", mineB}, {"xa", othA}, {"xb", othB}} {
		if crossArticle(page, d.slug, d.id) != "" {
			t.Errorf("承認の絞り込みで判断の依頼 %s/%d が出た", d.slug, d.id)
		}
	}
	if a := crossArticle(page, "xa", approvalA); !strings.Contains(a, `name="kind" value="approval"`) {
		t.Errorf("絞り込みを保つ hidden が無い:\n%s", a)
	}
	if !strings.Contains(page, `data-kind="approval" aria-current="page"`) {
		t.Error("絞り込んだ種類が選ばれた表示になっていない")
	}
	if _, page := e.get(c, "/im/decisions?kind=bogus"); crossArticle(page, "xa", mineA) == "" || crossArticle(page, "xa", approvalA) == "" {
		t.Error("知らない種類の値で絞り込まれた")
	}
	if _, page := e.get(c, "/im/decisions?kind=decision"); crossArticle(page, "xa", mineA) == "" || crossArticle(page, "xa", approvalA) != "" {
		t.Error("判断の種類の絞り込み")
	}

	// 見出しは <h1> ごと比べる（全プロジェクトの見出しはプロジェクトの見出しを部分として含む）
	h1 := func(id string) string { return "<h1>" + i18n.T("ja", id) + "</h1>" }
	post := func(slug string, id int64, form url.Values) (*http.Response, string) {
		t.Helper()
		form.Set("choice", "1")
		return e.decisionFormPost(c, csrf, slug, id, form)
	}
	state := func(slug string, id int64) string {
		t.Helper()
		var got decisionOne
		meAPI.json(http.StatusOK, "GET", fmt.Sprintf("/projects/%s/decisions/%d", slug, id), nil, &got)
		if got.Decision.State == "answered" && (got.Decision.Event == nil || got.Decision.Event.Via != "web") {
			t.Errorf("%s/%d の回答の経路: %+v", slug, id, got.Decision.Event)
		}
		return got.Decision.State
	}

	// 拒まれた回答（回答者でない依頼）は、全プロジェクトの受信箱の上に理由を出す。記録は変わらない
	res, page := post("xa", othA, url.Values{"return": {"cross"}})
	if res.StatusCode != http.StatusForbidden || !strings.Contains(page, `data-error-code="forbidden"`) ||
		!strings.Contains(page, h1("server.web.cross_decisions.h1")) || strings.Contains(page, h1("server.web.decisions.h1")) {
		t.Errorf("拒まれた回答（全プロジェクトから）: %d\n%s", res.StatusCode, page)
	}
	if st := state("xa", othA); st != "pending" {
		t.Errorf("拒んだ回答で状態が変わった: %s", st)
	}
	// 対照: return が無ければ、同じ拒否をプロジェクトの受信箱に出す
	if res, page := post("xa", othA, url.Values{}); res.StatusCode != http.StatusForbidden ||
		!strings.Contains(page, h1("server.web.decisions.h1")) || strings.Contains(page, h1("server.web.cross_decisions.h1")) {
		t.Errorf("拒まれた回答（プロジェクトから）: %d", res.StatusCode)
	}

	// 回答は service.AnswerDecision を通って記録され、/decisions へ 303 で戻る。kind に URL を入れても付かない
	res, _ = post("xa", mineA, url.Values{"return": {"cross"}, "kind": {"https://evil.example/"}})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/im/decisions" {
		t.Errorf("回答（全プロジェクトから）: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	if st := state("xa", mineA); st != "answered" {
		t.Errorf("回答が記録されていない: %s", st)
	}
	// 絞り込みは知っている種類だけ戻り先に保つ
	res, _ = post("xa", approvalA, url.Values{"return": {"cross"}, "kind": {"approval"}})
	if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/im/decisions?kind=approval" {
		t.Errorf("絞り込みつきの回答: %d %q", res.StatusCode, res.Header.Get("Location"))
	}
	// 戻り先に任意の URL を渡しても、そこへは飛ばない（固定のプロジェクトの受信箱へ戻る）
	res, _ = post("xb", mineB, url.Values{"return": {"https://evil.example/x"}})
	if loc := res.Header.Get("Location"); res.StatusCode != http.StatusSeeOther || loc != "/im/p/xb/decisions" || strings.Contains(loc, "evil") {
		t.Errorf("任意の戻り先: %d %q", res.StatusCode, loc)
	}
	if st := state("xb", mineB); st != "answered" {
		t.Errorf("任意の戻り先を付けた回答が記録されていない: %s", st)
	}

	// 回答済みへの 2 回目は 409 で、理由を全プロジェクトの受信箱に出す。答えた依頼は自分の表から消える
	res, page = post("xa", mineA, url.Values{"return": {"cross"}})
	if res.StatusCode != http.StatusConflict || !strings.Contains(page, `data-error-code="decision_closed"`) ||
		!strings.Contains(page, h1("server.web.cross_decisions.h1")) {
		t.Errorf("2 回目の回答: %d", res.StatusCode)
	}
	if crossArticle(decisionSection(page, "mine"), "xa", mineA) != "" || crossArticle(crossOthers(page), "xa", othA) == "" {
		t.Error("回答した依頼が残っている（または対照のほかの人宛ての依頼が消えた）")
	}
}
