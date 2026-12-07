package server

import (
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// ダッシュボードの「あなたの作業」の区画。誰の依頼を並べるかと並びは service.DecisionInbox にあり、
// ここでは画面が自分の分の上位を描くことと、無い・超えた・読めないときの形を見る。言語は Accept-Language で固定する。

// dashboardDecisions はダッシュボードを開き、「あなたの作業」の区画と画面全体を返す（200 でなければ落ちる）。
func dashboardDecisions(t *testing.T, e *env, cl *http.Client, slug string, lang i18n.Lang) (section, page string) {
	t.Helper()
	res, raw := e.get(cl, "/im/p/"+slug+"/dashboard", "Accept-Language", string(lang))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("%s: %d %s", lang, res.StatusCode, raw)
	}
	page = html.UnescapeString(raw)
	section = regexp.MustCompile(`(?s)<section class="panel" id="decisions" data-decisions-dashboard>.*?</section>`).FindString(page)
	if section == "" {
		t.Fatalf("%s: あなたの作業の区画が無い:\n%s", lang, page)
	}
	return section, page
}

// dashboardDecisionIDs は区画の行の data-decision を並びのまま返す。
func dashboardDecisionIDs(section string) []string {
	var ids []string
	for _, m := range regexp.MustCompile(`data-decision="([^"]+)"`).FindAllStringSubmatch(section, -1) {
		ids = append(ids, m[1])
	}
	return ids
}

func TestDashboardDecisions(t *testing.T) {
	e := newEnv(t)
	var logs syncBuffer
	e.s.cfg.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	pr := decisionProject(t, e, "dtn", true)
	ed := timelinePostMember(t, e, pr, "dtn-ed", "editor", "s1")
	timelinePostMember(t, e, pr, "dtn-ed2", "editor", "s2")
	ed.json(http.StatusCreated, "POST", "/projects/dtn/issues", map[string]any{"title": "止められているイシュー"}, nil)
	ask := func(answerer string) string {
		t.Helper()
		body := decisionAskBody("DTN-0001")
		if answerer != "" {
			body["answerer"] = answerer
		}
		var d decisionOne
		ed.json(http.StatusCreated, "POST", "/projects/dtn/decisions", body, &d)
		return fmt.Sprint(d.Decision.ID)
	}
	cl, _, _ := e.boardSession("dtn-ed", "dtn-ed-password-1", "dtn")
	const inbox = `href="/im/p/dtn/decisions"`

	// 0 件: 無いことを示す文面と、見出しの近くの受信箱へのリンク
	for _, lang := range []i18n.Lang{"ja", "en"} {
		sec, _ := dashboardDecisions(t, e, cl, "dtn", lang)
		for _, key := range []string{"server.web.dashboard.decisions_h2", "server.web.dashboard.decisions_none", "server.web.dashboard.decisions_link"} {
			if text := i18n.T(lang, key); strings.HasPrefix(text, "server.web.") || !strings.Contains(sec, text) {
				t.Errorf("%s: %s の文面が無い: %q", lang, key, sec)
			}
		}
		if len(dashboardDecisionIDs(sec)) != 0 || !strings.Contains(sec, inbox) {
			t.Errorf("%s: 0 件の区画: %q", lang, sec)
		}
	}

	// 自分が回答者の依頼は出て（対照）、ほかの人が回答者の依頼は出ない
	mine, others := ask(""), ask("dtn-ed2")
	for _, lang := range []i18n.Lang{"ja", "en"} {
		sec, _ := dashboardDecisions(t, e, cl, "dtn", lang)
		if got := dashboardDecisionIDs(sec); len(got) != 1 || got[0] != mine {
			t.Errorf("%s: 区画の依頼 %v（欲しいのは %s だけ。ほかの人の分は %s）", lang, got, mine, others)
		}
		if row := dashboardRow(sec, "data-decision", mine); !strings.Contains(row, inbox) || !strings.Contains(row, "DTN-0001") {
			t.Errorf("%s: 行に受信箱かイシューが無い: %q", lang, row)
		}
		if strings.Contains(sec, i18n.T(lang, "server.web.dashboard.decisions_none")) || strings.Contains(sec, "data-decisions-more") ||
			strings.Contains(sec, "data-decisions-truncated") {
			t.Errorf("%s: 1 件の区画に出ないはずの文がある: %q", lang, sec)
		}
	}

	// 上限を超えた分は件数にして受信箱へ導く（超えるのが 1 件と 2 件で、単数と複数の文面を見る）
	ids := []string{mine}
	for range dashboardTop {
		ids = append(ids, ask(""))
	}
	for _, over := range []int{1, 2} {
		if over == 2 {
			ids = append(ids, ask(""))
		}
		for _, lang := range []i18n.Lang{"ja", "en"} {
			sec, _ := dashboardDecisions(t, e, cl, "dtn", lang)
			if got := dashboardDecisionIDs(sec); strings.Join(got, ",") != strings.Join(ids[:dashboardTop], ",") {
				t.Errorf("%s: 区画の依頼 %v（欲しいのは %v）", lang, got, ids[:dashboardTop])
			}
			want := `<a ` + inbox + ` data-decisions-more>` + i18n.TN(lang, "server.web.dashboard.decisions_more", over, "count", over) + "</a>"
			if !strings.Contains(sec, want) {
				t.Errorf("%s: 超えた分の文面 %q が無い: %q", lang, want, sec)
			}
		}
	}

	// 読み取りに失敗しても 200 で、この区画だけに取れなかったことを出し、警告をログに残す
	warnings := func() int { return strings.Count(logs.String(), `level=WARN msg="dashboard decisions" project=dtn`) }
	if warnings() != 0 {
		t.Fatalf("前提が崩れています: 読み取りが通る間に警告がある: %s", logs.String())
	}
	// 依頼の本文を読むのは受信箱の一覧だけ（在席の状態の集計は読まない）。列の名前の変更は両方の方言で通る
	if _, err := e.db.Exec("ALTER TABLE decision_requests RENAME COLUMN rationale TO rationale_gone"); err != nil {
		t.Fatal(err)
	}
	for i, lang := range []i18n.Lang{"ja", "en"} {
		sec, page := dashboardDecisions(t, e, cl, "dtn", lang)
		if text := i18n.T(lang, "server.web.dashboard.decisions_error"); strings.HasPrefix(text, "server.web.") || !strings.Contains(sec, text) {
			t.Errorf("%s: 失敗の文面が無い: %q", lang, sec)
		}
		if len(dashboardDecisionIDs(sec)) != 0 || strings.Contains(sec, i18n.T(lang, "server.web.dashboard.decisions_none")) {
			t.Errorf("%s: 読めないのに行か「無い」文面が出た: %q", lang, sec)
		}
		for _, id := range dashboardSections {
			if !strings.Contains(page, id) {
				t.Errorf("%s: 区画 %s が無い", lang, id)
			}
		}
		if warnings() != i+1 {
			t.Errorf("%s: 警告のログの行数 %d（欲しいのは %d）: %s", lang, warnings(), i+1, logs.String())
		}
	}
}
