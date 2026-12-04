package server

import (
	"context"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/usage"
)

// ダッシュボードのグラフ（数字のタイル・未クローズの内訳・週ごとの推移・工程の進捗バー・実測のゲージ・日ごとのトークン）。
// 既知の記録から、SVG の要素に付けた数（data-*）と数の文字が期待どおりに出ることを見る。

// attrPairs は文字列の中の、re の 1 つ目と 2 つ目の組を順に返す。
func attrPairs(s string, re *regexp.Regexp) [][2]string {
	var out [][2]string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		out = append(out, [2]string{m[1], m[2]})
	}
	return out
}

var (
	tileRe    = regexp.MustCompile(`data-tile="([a-z_]+)"><a href="[^"]*"><b>([0-9]+)</b>`)
	segRe     = regexp.MustCompile(`<rect class="seg [a-z0-9-]+" data-key="([^"]+)" data-n="([0-9]+)"`)
	valRe     = regexp.MustCompile(`<text class="val val-[0-9]" data-series="([a-z]+)"[^>]*>([0-9]+)</text>`)
	weekRowRe = regexp.MustCompile(`<tr data-week="([0-9-]+)"><td>[0-9-]+</td><td>([0-9]+)</td><td>([0-9]+)</td><td>([0-9]+)</td></tr>`)
	tokRe     = regexp.MustCompile(`<rect class="tok" data-day="([0-9/]+)" data-tokens="([0-9]+)"`)
	gaugeRe   = regexp.MustCompile(`data-chart="gauge-([a-z]+)" data-ratio="([0-9.]+)"`)
)

// 既知の記録（先週に 2 件起票して 1 件をクローズ・今週に 2 件起票・In Review と In Progress が 1 件ずつ）から、
// タイル・内訳・推移の数が出る。推移の数は点の数の文字と「数で見る」の表の両方に出る。
func TestDashboardChartsFromRecords(t *testing.T) {
	l := newLoopsEnv(t)
	real := l.e.clock.Now()
	loc := l.e.s.svc.Loc
	ws := service.BaselineWeekStart(real, loc)
	prev := ws.In(loc).AddDate(0, 0, -7)
	l.e.clock.t = prev.Add(26 * time.Hour).UTC() // 先週の火曜 2:00
	a := l.create("先週に起票してクローズ", nil)
	b := l.create("先週に起票してレビュー待ち", map[string]any{"type": "bug"})
	l.e.clock.Add(time.Hour)
	l.status(a, "Done")
	l.e.clock.t = real
	l.status(b, "In Review")
	c := l.create("今週に起票して進めている", nil)
	l.status(c, "In Progress")
	l.create("今週に起票してまだ着手しない", map[string]any{"priority": "P1"})

	cl, _, _ := l.e.boardSession("ed", "ed-password-123", l.pr.Slug)
	for _, lang := range []i18n.Lang{"ja", "en"} {
		t.Run(string(lang), func(t *testing.T) {
			res, raw := l.e.get(cl, "/im/p/"+l.pr.Slug+"/dashboard", "Accept-Language", string(lang))
			if res.StatusCode != http.StatusOK {
				t.Fatalf("ダッシュボード: %d %s", res.StatusCode, raw)
			}
			page := html.UnescapeString(raw)

			// タイル: 判断待ち 0・レビュー待ち 1・進行中 1・着手可能 1・未解決の不具合 1（b は bug で In Review）
			tiles := map[string]string{}
			for _, p := range attrPairs(dashboardSection(page, "overview"), tileRe) {
				tiles[p[0]] = p[1]
			}
			want := map[string]string{"decisions": "0", "review": "1", "in_progress": "1", "ready": "1", "bugs": "1"}
			for k, v := range want {
				if tiles[k] != v {
					t.Errorf("タイル %s = %q（欲しいのは %s）。全体 %v", k, tiles[k], v, tiles)
				}
			}
			if !strings.Contains(page, `data-tile="review"><a href="#review">`) || !strings.Contains(page, `data-tile="decisions"><a href="/im/p/`+l.pr.Slug+`/decisions">`) {
				t.Error("タイルのリンク先が区画か受信箱になっていない")
			}

			// 内訳: 未クローズ 3 件の状態（Todo 1・In Progress 1・In Review 1）と型（bug 1・task 2）。数の 0 の区切りは描かない
			over := dashboardSection(page, "overview")
			byChart := func(name string) map[string]string {
				i := strings.Index(over, `data-chart="breakdown-`+name+`"`)
				if i < 0 {
					t.Fatalf("内訳 %s の SVG が無い", name)
				}
				part := over[i:]
				part = part[:strings.Index(part, "</svg>")]
				m := map[string]string{}
				for _, p := range attrPairs(part, segRe) {
					m[p[0]] = p[1]
				}
				return m
			}
			if got := byChart("status"); len(got) != 3 || got["Todo"] != "1" || got["In Progress"] != "1" || got["In Review"] != "1" {
				t.Errorf("状態の内訳: %v", got)
			}
			if got := byChart("type"); len(got) != 2 || got["bug"] != "1" || got["task"] != "2" {
				t.Errorf("型の内訳: %v", got)
			}

			// 推移: 8 週のうち最後の 2 週だけに数がある（先週は起票 2・クローズ 1・週の終わりの未クローズ 1、今週は起票 2・クローズ 0・未クローズ 3）
			trend := dashboardSection(page, "trend")
			rows := weekRowRe.FindAllStringSubmatch(trend, -1)
			if len(rows) != dashboardTrendWeeks {
				t.Fatalf("推移の表の行 %d（欲しいのは %d）: %q", len(rows), dashboardTrendWeeks, trend)
			}
			wantRows := make([][3]string, dashboardTrendWeeks)
			for i := range wantRows {
				wantRows[i] = [3]string{"0", "0", "0"}
			}
			wantRows[dashboardTrendWeeks-2] = [3]string{"2", "1", "1"}
			wantRows[dashboardTrendWeeks-1] = [3]string{"2", "0", "3"}
			for i, r := range rows {
				if [3]string{r[2], r[3], r[4]} != wantRows[i] {
					t.Errorf("推移の %s: %v（欲しいのは %v）", r[1], r[2:], wantRows[i])
				}
			}
			if rows[dashboardTrendWeeks-1][1] != ws.In(loc).Format("2006-01-02") || rows[dashboardTrendWeeks-2][1] != prev.Format("2006-01-02") {
				t.Errorf("週の始まり: %s・%s", rows[dashboardTrendWeeks-2][1], rows[dashboardTrendWeeks-1][1])
			}
			series := map[string][]string{}
			for _, p := range attrPairs(trend, valRe) {
				series[p[0]] = append(series[p[0]], p[1])
			}
			col := func(k int) []string {
				var out []string
				for _, r := range wantRows {
					out = append(out, r[k])
				}
				return out
			}
			for k, name := range []string{"created", "closed", "open"} {
				if strings.Join(series[name], ",") != strings.Join(col(k), ",") {
					t.Errorf("推移の数の文字 %s: %v（欲しいのは %v）", name, series[name], col(k))
				}
			}
			for _, empty := range []string{`data-empty="trend"`, `data-empty="breakdown"`} {
				if strings.Contains(page, empty) {
					t.Errorf("記録があるのに %s が出た", empty)
				}
			}
		})
	}
}

// 記録が 1 件も無いプロジェクトでは、内訳・推移・トークンに「無い」ことを示す文面が出て、グラフの SVG は描かない。
// 対照は同じプロジェクトに 1 件起票した後（内訳と推移のグラフが出て、無い文面は消える）。
func TestDashboardChartsEmpty(t *testing.T) {
	l := newLoopsEnv(t)
	cl, _, _ := l.e.boardSession("ed", "ed-password-123", l.pr.Slug)
	get := func(lang i18n.Lang) string {
		res, raw := l.e.get(cl, "/im/p/"+l.pr.Slug+"/dashboard", "Accept-Language", string(lang))
		if res.StatusCode != http.StatusOK {
			t.Fatalf("ダッシュボード: %d %s", res.StatusCode, raw)
		}
		return html.UnescapeString(raw)
	}
	for _, lang := range []i18n.Lang{"ja", "en"} {
		page := get(lang)
		for key, empty := range map[string]string{"server.web.dashboard.breakdown_none": "breakdown", "server.web.dashboard.trend_none": "trend", "server.web.dashboard.tokens_none": "tokens"} {
			text := i18n.T(lang, key)
			if strings.HasPrefix(text, "server.web.") || !strings.Contains(page, `data-empty="`+empty+`">`+text+`<`) {
				t.Errorf("%s: %s の文面が無い", lang, key)
			}
		}
		for _, chart := range []string{`data-chart="breakdown-`, `data-chart="trend"`, `data-chart="trend-open"`, `data-chart="tokens"`, `data-chart="gauge-`} {
			if strings.Contains(page, chart) {
				t.Errorf("%s: 記録が無いのに %s を描いた", lang, chart)
			}
		}
		if strings.Count(page, "<svg") != strings.Count(page, "</svg>") {
			t.Errorf("%s: SVG の開きと閉じの数が合わない", lang)
		}
	}
	// 対照: 起票すると内訳と推移が出る（推移の保持は 10 分なので、時計を進めてから読む）
	l.create("最初の 1 件", nil)
	l.e.clock.Add(baselineCacheTTL + time.Minute)
	page := get("ja")
	if !strings.Contains(page, `data-chart="breakdown-status"`) || !strings.Contains(page, `data-chart="trend"`) || strings.Contains(page, `data-empty="trend"`) {
		t.Errorf("起票した後に内訳か推移のグラフが出ない: %q", dashboardSection(page, "trend"))
	}
}

// 日ごとのトークン: 期間（直近の完了した 4 週）に入る会話の区間の差分を、区間を閉じた日に数える。
// 期間の外の区間とレポート対象外の会話は数えない（対照として同じ会話の期間内の区間は数える）。
func TestDashboardTokensFromSnapshots(t *testing.T) {
	l := newLoopsEnv(t)
	ctx := context.Background()
	loc := l.e.s.svc.Loc
	now := l.e.clock.Now()
	_, to := service.BaselineDefaultPeriod(now, loc)
	from := service.BaselineFromBefore(to, loc)
	var userID int64
	if err := l.e.db.QueryRow("SELECT id FROM users WHERE login = 'ed'").Scan(&userID); err != nil {
		t.Fatal(err)
	}
	day := func(n int, h int) time.Time {
		return from.In(loc).AddDate(0, 0, n).Add(time.Duration(h) * time.Hour).UTC()
	}
	n := 0
	snap := func(conv string, at time.Time, input int64, excluded bool) {
		n++
		if _, dup, err := store.InsertUsageSnapshot(ctx, l.e.db, store.UsageSnapshot{
			ProjectID: l.pr.ID, UserID: userID, Client: "claude-code", SessionID: "s-" + conv, ConversationID: conv,
			Trigger: usage.TriggerManual, Via: "cli", At: at, Counters: usage.Counters{Main: usage.Tokens{Input: input}},
			Excluded: excluded, DedupeKey: "dash-tok-" + strconv.Itoa(n),
		}); err != nil || dup {
			t.Fatalf("消費の挿入: dup=%v err=%v", dup, err)
		}
	}
	// 会話 a: 期間の前に 100（数えない）→ 2 日目に累計 1,100（差 1,000）→ 2 日目にもう一度 1,600（差 500）→ 9 日目に 4,600（差 3,000）
	snap("a", from.Add(-time.Hour), 100, false)
	snap("a", day(1, 10), 1100, false)
	snap("a", day(1, 20), 1600, false)
	snap("a", day(8, 9), 4600, false)
	// 会話 b はレポート対象外（数えない）
	snap("b", day(3, 9), 9999, true)

	cl, _, _ := l.e.boardSession("ed", "ed-password-123", l.pr.Slug)
	res, raw := l.e.get(cl, "/im/p/"+l.pr.Slug+"/dashboard", "Accept-Language", "ja")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("ダッシュボード: %d %s", res.StatusCode, raw)
	}
	page := html.UnescapeString(raw)
	bars := attrPairs(page, tokRe)
	if len(bars) != 28 {
		t.Fatalf("日の棒 %d 本（欲しいのは 28）", len(bars))
	}
	want := map[string]string{day(1, 0).In(loc).Format("01/02"): "1500", day(8, 0).In(loc).Format("01/02"): "3000"}
	for _, b := range bars {
		w, ok := want[b[0]]
		if !ok {
			w = "0"
		}
		if b[1] != w {
			t.Errorf("%s のトークン %s（欲しいのは %s）", b[0], b[1], w)
		}
	}
	summary := i18n.T("ja", "server.web.dashboard.tokens_total", "total", "4,500", "day", day(8, 0).In(loc).Format("01/02"), "max", "3,000")
	if !strings.Contains(page, summary) {
		t.Errorf("合計と最大の文面 %q が無い", summary)
	}
	if strings.Contains(page, `data-empty="tokens"`) {
		t.Error("記録があるのに無い文面が出た")
	}
}

// ゲージは中央値を期間の 90% 点に対する割合で描き、数の文字を真ん中に置く。分布の無い AI の所要は値だけを出す。
func TestDashboardGauges(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	b := &service.BaselineReport{}
	b.Conversation.Wait = service.BaselineStats{N: 9, Median: f(3), P90: f(12)}
	b.Review.Hours = service.BaselineStats{N: 4, Median: f(10), P90: f(5)} // 中央値が 90% 点を超えても 1 で止める
	b.Metrics.AIMinutesPerHumanInput = f(7)
	for _, lang := range []i18n.Lang{"ja", "en"} {
		gs := dashboardGauges(lang, b)
		if len(gs) != 3 {
			t.Fatalf("%s: ゲージ %d 個", lang, len(gs))
		}
		ratios := map[string]string{}
		for _, g := range gs {
			for _, p := range attrPairs(string(g.Chart), gaugeRe) {
				ratios[p[0]] = p[1]
			}
		}
		if ratios["wait"] != "0.250" || ratios["review"] != "1.000" || len(ratios) != 2 {
			t.Errorf("%s: 割合 %v", lang, ratios)
		}
		if !strings.Contains(string(gs[0].Chart), `>`+gs[0].Value+`</text>`) || gs[0].Value != dashboardMetricValue(f(3), func(v string) string {
			return i18n.T(lang, "server.web.dashboard.value_minutes", "value", v)
		}) {
			t.Errorf("%s: 待ち時間の数の文字: %q %q", lang, gs[0].Value, gs[0].Chart)
		}
		if gs[2].Chart != "" || gs[2].Detail != i18n.T(lang, "server.web.dashboard.gauge_no_distribution") {
			t.Errorf("%s: AI の所要: %+v", lang, gs[2])
		}
	}
	// 対照: 記録の無い値はゲージを描かず「無し」の文面だけ
	empty := dashboardGauges("ja", &service.BaselineReport{})
	for _, g := range empty {
		if g.Chart != "" || g.Value != i18n.T("ja", "server.web.dashboard.metric_na") {
			t.Errorf("記録の無いゲージ: %+v", g)
		}
	}
}

// ダッシュボードは外部の読み込み（script・link・img の外部の URL）を足していない。対照: 外部の URL の形は見つかる。
func TestDashboardNoExternalLoads(t *testing.T) {
	l := newLoopsEnv(t)
	l.create("1 件", nil)
	cl, _, _ := l.e.boardSession("ed", "ed-password-123", l.pr.Slug)
	_, page := l.e.get(cl, "/im/p/"+l.pr.Slug+"/dashboard", "Accept-Language", "ja")
	ext := regexp.MustCompile(`<(script|link|img)\b[^>]*(src|href)="(https?:)?//`)
	if !ext.MatchString(`<script src="https://cdn.example.invalid/x.js">`) || !ext.MatchString(`<link rel="stylesheet" href="//x.invalid/a.css">`) {
		t.Fatal("前提が崩れています: 外部の読み込みを見つけられない")
	}
	if m := ext.FindAllString(page, -1); len(m) > 0 {
		t.Errorf("外部の読み込みがある: %v", m)
	}
	if !strings.Contains(page, `data-chart="trend"`) {
		t.Fatal("前提が崩れています: グラフが描かれていない")
	}
}

// 工程の進捗バーは表の段と同じ数の区切りを、同じ並びと状態で描く。
func TestDashboardStageBars(t *testing.T) {
	s := newStagesEnv(t)
	bug := s.create("stg", "bug", verifyBody)
	s.red(bug)
	s.start(bug)
	cl, _, _ := s.boardSession("stg-ed", "stg-ed-password-1", "stg")
	page := s.dashboard(cl, "stg", "ja")
	sec := dashboardSection(page, "stages")
	items := dashboardStageItems(dashboardRow(sec, "data-stages", bug))
	if len(items) == 0 {
		t.Fatalf("前提が崩れています: 段の表が空: %q", sec)
	}
	i := strings.Index(sec, `data-stage-bar="`+bug+`"`)
	if i < 0 {
		t.Fatalf("進捗バーの行が無い: %q", sec)
	}
	bar := sec[i:]
	bar = bar[:strings.Index(bar, "</li>")]
	rects := attrPairs(bar, regexp.MustCompile(`<rect class="st st-[a-z-]+" data-stage="([a-z]+)" data-state="([a-z-]+)"`))
	if len(rects) != len(items) {
		t.Fatalf("区切り %d（段は %d）", len(rects), len(items))
	}
	passed := 0
	for k, r := range rects {
		if r[0] != items[k][0] || r[1] != items[k][1] {
			t.Errorf("%d 番目: %v（表は %v）", k, r, items[k])
		}
		if r[1] == "passed" {
			passed++
		}
	}
	if want := i18n.T("ja", "server.web.dashboard.stages_progress", "passed", passed, "total", len(items)); !strings.Contains(bar, want) {
		t.Errorf("進みの文 %q が無い: %q", want, bar)
	}
}
