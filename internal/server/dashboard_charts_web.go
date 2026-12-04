package server

import (
	"context"
	"fmt"
	"html/template"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// ダッシュボードのグラフ。数は service（ProjectAttention・IssueTrend・DailyTokens）と既存の集計から取り、ここでは SVG に描くだけにする。
// グラフはサーバで SVG の文字列に組み、外部のライブラリや CDN は使わない（CSP と、単体で動くデスクトップ版のため）。
// 色は static/app.css のクラスで当てる（明暗の配色を CSS の側で切り替える。style 属性は CSP で捨てられる）。
// 色だけに頼らないよう、どのグラフにも数とラベルを文字で添え、要素ごとに <title> を付ける。
// SVG に入れる文字は必ず template.HTMLEscapeString を通し、数は fmt で書く（利用者の値をそのまま入れない）。

// dashboardTrendWeeks は推移のグラフの週の数。
const dashboardTrendWeeks = 8

// chartCacheTTL は推移とトークンの集計を持つ長さ（基準値の保持と同じ。どちらも全期間の記録を読むので重い）。
const chartCacheTTL = baselineCacheTTL

// chartCache はプロジェクトと期間ごとの集計の結果（メモリだけ。並行に安全）。失敗した結果は持たない。
type chartCache[V any] struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[string]chartCacheEntry[V]
}

type chartCacheEntry[V any] struct {
	v  V
	at time.Time
}

func newChartCache[V any](now func() time.Time) *chartCache[V] {
	if now == nil {
		now = time.Now
	}
	return &chartCache[V]{now: now, entries: map[string]chartCacheEntry[V]{}}
}

func (c *chartCache[V]) get(key string, compute func() (V, error)) (V, error) {
	now := c.now()
	c.mu.Lock()
	e, ok := c.entries[key]
	c.mu.Unlock()
	if ok && !now.Before(e.at) && now.Sub(e.at) < chartCacheTTL {
		return e.v, nil
	}
	v, err := compute()
	if err != nil {
		return v, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, old := range c.entries {
		if now.Sub(old.at) >= chartCacheTTL || now.Before(old.at) {
			delete(c.entries, k)
		}
	}
	c.entries[key] = chartCacheEntry[V]{v, now}
	return v, nil
}

// dashboardCharts はダッシュボードのグラフの保持（Server が 1 つ持つ）。
type dashboardCharts struct {
	trend  *chartCache[[]service.TrendWeek]
	tokens *chartCache[[]service.TokenDay]
}

func newDashboardCharts(now func() time.Time) *dashboardCharts {
	return &dashboardCharts{trend: newChartCache[[]service.TrendWeek](now), tokens: newChartCache[[]service.TokenDay](now)}
}

// dashboardTile は上部の数字のタイル 1 つ。
type dashboardTile struct {
	Key, Label, Href string
	N                int
	// Failed は数を読めなかったこと（数の代わりに「取得できません」を出す）
	Failed bool
}

// dashboardBreakdown は未クローズの内訳の帯グラフ 1 本。
type dashboardBreakdown struct {
	Key, Label string
	Chart      template.HTML
	Legend     []chartPart
}

// chartPart は帯グラフ・凡例の 1 項目。Class は色のクラス（seg-0〜seg-5）。
type chartPart struct {
	Key, Label, Class string
	N                 int
}

// dashboardTiles は上部の数字のタイル。判断待ちは受信箱の依頼、レビュー待ちは In Review（どちらも service.ProjectAttention）。
func dashboardTiles(lang i18n.Lang, base, slug string, att service.Attention, decisionsFailed bool, inProgress, ready, bugs int) []dashboardTile {
	p := base + "/p/" + slug
	return []dashboardTile{
		{"decisions", i18n.T(lang, "server.web.dashboard.tile_decisions"), p + "/decisions", att.Decisions, decisionsFailed},
		{"review", i18n.T(lang, "server.web.dashboard.tile_review"), "#review", att.InReview, false},
		{"in_progress", i18n.T(lang, "server.web.dashboard.tile_in_progress"), "#work", inProgress, false},
		{"ready", i18n.T(lang, "server.web.dashboard.tile_ready"), "#work", ready, false},
		{"bugs", i18n.T(lang, "server.web.dashboard.tile_bugs"), p + "/", bugs, false},
	}
}

// dashboardBreakdowns は未クローズのイシューを状態・型・優先度ごとに数え、帯グラフにする。未クローズが無ければ nil。
func dashboardBreakdowns(lang i18n.Lang, set *domain.Set) []dashboardBreakdown {
	type group struct {
		key, label string
		values     []string
		of         func(domain.Issue) string
		name       func(string) string
	}
	open := []domain.Issue{}
	for _, it := range set.Items {
		if it.ID != "" && !it.IsClosed() {
			open = append(open, it)
		}
	}
	if len(open) == 0 {
		return nil
	}
	same := func(v string) string { return v }
	groups := []group{
		{"status", i18n.T(lang, "server.web.dashboard.breakdown_status"),
			slices.DeleteFunc(slices.Clone(domain.Statuses), func(s string) bool { return slices.Contains(domain.ClosedStatuses, s) }),
			func(it domain.Issue) string { return it.Status }, same},
		{"type", i18n.T(lang, "server.web.dashboard.breakdown_type"), domain.Types,
			func(it domain.Issue) string { return it.Type }, func(v string) string { return dashboardTypeName(lang, v) }},
		{"priority", i18n.T(lang, "server.web.dashboard.breakdown_priority"), domain.Priorities,
			func(it domain.Issue) string { return it.Priority }, same},
	}
	var out []dashboardBreakdown
	for _, g := range groups {
		count := map[string]int{}
		for _, it := range open {
			count[g.of(it)]++
		}
		var parts []chartPart
		for i, v := range g.values {
			if count[v] > 0 {
				parts = append(parts, chartPart{v, g.name(v), "seg-" + strconv.Itoa(i%6), count[v]})
			}
			delete(count, v)
		}
		// 一覧に無い値（手で書いた状態など）は最後にまとめる
		other := 0
		for _, n := range count {
			other += n
		}
		if other > 0 {
			parts = append(parts, chartPart{"other", i18n.T(lang, "server.web.dashboard.breakdown_other"), "seg-other", other})
		}
		aria := i18n.T(lang, "server.web.dashboard.breakdown_aria", "group", g.label, "total", len(open))
		out = append(out, dashboardBreakdown{Key: g.key, Label: g.label, Chart: stackBarSVG(lang, g.key, aria, parts, len(open)), Legend: parts})
	}
	return out
}

// dashboardTypeName は型の画面の名前（ボードと同じ文面。知らない型はそのまま出す）。
func dashboardTypeName(lang i18n.Lang, v string) string {
	switch v {
	case "requirement":
		return i18n.T(lang, "server.web.board.type_requirement")
	case "design":
		return i18n.T(lang, "server.web.board.type_design")
	case "task":
		return i18n.T(lang, "server.web.board.type_task")
	case "bug":
		return i18n.T(lang, "server.web.board.type_bug")
	case "test":
		return i18n.T(lang, "server.web.board.type_test")
	case "epic":
		return i18n.T(lang, "server.web.board.type_epic")
	}
	return v
}

// stackBarSVG は横 1 本の帯グラフ（幅は合計に対する割合）。
func stackBarSVG(lang i18n.Lang, key, aria string, parts []chartPart, total int) template.HTML {
	const w, h = 600.0, 28.0
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="chart chart-bar" data-chart="breakdown-%s" viewBox="0 0 %g %g" role="img" aria-label="%s">`, svgEsc(key), w, h, svgEsc(aria))
	x := 0.0
	for _, p := range parts {
		pw := w * float64(p.N) / float64(max(total, 1))
		fmt.Fprintf(&b, `<rect class="seg %s" data-key="%s" data-n="%d" x="%.2f" y="0" width="%.2f" height="%g"><title>%s</title></rect>`,
			p.Class, svgEsc(p.Key), p.N, x, pw, h, svgEsc(i18n.T(lang, "server.web.dashboard.segment", "name", p.Label, "count", p.N)))
		x += pw
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// chartSeries は折れ線 1 本。
type chartSeries struct {
	Key, Label string
	Values     []int
}

// lineChartSVG は週ごとの折れ線（点ごとに数を添える）。2 本目は破線と四角の印で 1 本目と見分ける（色だけに頼らない）。
func lineChartSVG(name, aria string, labels []string, series []chartSeries) template.HTML {
	const w, h, left, right, top, bottom = 640.0, 210.0, 40.0, 16.0, 22.0, 30.0
	top0 := 0
	for _, s := range series {
		for _, v := range s.Values {
			top0 = max(top0, v)
		}
	}
	ymax := niceCeil(top0)
	pw, ph := w-left-right, h-top-bottom
	n := len(labels)
	xAt := func(i int) float64 {
		if n <= 1 {
			return left + pw/2
		}
		return left + pw*float64(i)/float64(n-1)
	}
	yAt := func(v int) float64 { return top + ph - ph*float64(v)/float64(ymax) }
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="chart chart-line" data-chart="%s" viewBox="0 0 %g %g" role="img" aria-label="%s">`, svgEsc(name), w, h, svgEsc(aria))
	// 目盛り（0・半分・最大）
	for _, v := range []int{0, ymax / 2, ymax} {
		if v == ymax/2 && (ymax%2 != 0 || v == 0) {
			continue
		}
		y := yAt(v)
		fmt.Fprintf(&b, `<line class="grid" x1="%g" y1="%.2f" x2="%g" y2="%.2f"/><text class="axis" x="%g" y="%.2f" text-anchor="end">%d</text>`,
			left, y, w-right, y, left-6, y+4, v)
	}
	for i, l := range labels {
		fmt.Fprintf(&b, `<text class="axis" x="%.2f" y="%g" text-anchor="middle">%s</text>`, xAt(i), h-8, svgEsc(l))
	}
	for k, s := range series {
		pts := make([]string, len(s.Values))
		for i, v := range s.Values {
			pts[i] = fmt.Sprintf("%.2f,%.2f", xAt(i), yAt(v))
		}
		fmt.Fprintf(&b, `<polyline class="line line-%d" data-series="%s" points="%s"/>`, k, svgEsc(s.Key), strings.Join(pts, " "))
		for i, v := range s.Values {
			x, y := xAt(i), yAt(v)
			title := fmt.Sprintf("%s %s: %d", labels[i], s.Label, v)
			if k%2 == 0 {
				fmt.Fprintf(&b, `<circle class="pt pt-%d" cx="%.2f" cy="%.2f" r="3.5"><title>%s</title></circle>`, k, x, y, svgEsc(title))
			} else {
				fmt.Fprintf(&b, `<rect class="pt pt-%d" x="%.2f" y="%.2f" width="7" height="7"><title>%s</title></rect>`, k, x-3.5, y-3.5, svgEsc(title))
			}
			// 1 本目の数は点の上、2 本目は点の下に置いて重ならないようにする。2 本目でも下に余地が無い（軸の上の点）ときは
			// 右上に寄せる（下に置くと週のラベルに重なる）
			dx, dy := 0.0, -8.0
			if k%2 == 1 {
				if y+16 < top+ph {
					dy = 16
				} else {
					dx = 13
				}
			}
			fmt.Fprintf(&b, `<text class="val val-%d" data-series="%s" x="%.2f" y="%.2f" text-anchor="middle">%d</text>`, k, svgEsc(s.Key), x+dx, y+dy, v)
		}
	}
	b.WriteString(`</svg>`)
	return template.HTML(b.String())
}

// niceCeil は目盛りの最大（1・2・5 の 10 のべき乗倍で v 以上の最小。v が 0 以下なら 1）。
func niceCeil(v int) int {
	if v <= 1 {
		return 1
	}
	p := int(math.Pow(10, math.Floor(math.Log10(float64(v)))))
	for _, m := range []int{1, 2, 5, 10} {
		if m*p >= v {
			return m * p
		}
	}
	return 10 * p
}

// dashboardTrend は推移のグラフの値。Empty は期間に起票もクローズも無く、未クローズも 0 のとき。
type dashboardTrend struct {
	Chart, OpenChart template.HTML
	Rows             []dashboardTrendRow
	Empty            bool
}

type dashboardTrendRow struct {
	Week                  string
	Created, Closed, Open int
}

func dashboardTrendView(lang i18n.Lang, weeks []service.TrendWeek, loc *time.Location) dashboardTrend {
	out := dashboardTrend{Empty: true}
	labels := make([]string, len(weeks))
	created, closed, open := make([]int, len(weeks)), make([]int, len(weeks)), make([]int, len(weeks))
	for i, w := range weeks {
		labels[i] = w.Start.In(loc).Format("01/02")
		created[i], closed[i], open[i] = w.Created, w.Closed, w.Open
		if w.Created+w.Closed+w.Open > 0 {
			out.Empty = false
		}
		out.Rows = append(out.Rows, dashboardTrendRow{w.Start.In(loc).Format("2006-01-02"), w.Created, w.Closed, w.Open})
	}
	if out.Empty {
		return out
	}
	out.Chart = lineChartSVG("trend", i18n.T(lang, "server.web.dashboard.trend_aria"), labels, []chartSeries{
		{"created", i18n.T(lang, "server.web.dashboard.trend_created"), created},
		{"closed", i18n.T(lang, "server.web.dashboard.trend_closed"), closed}})
	out.OpenChart = lineChartSVG("trend-open", i18n.T(lang, "server.web.dashboard.trend_open_aria"), labels, []chartSeries{
		{"open", i18n.T(lang, "server.web.dashboard.trend_open"), open}})
	return out
}

// dashboardStageBar は工程の進みの行に添える進捗バー（段ごとに 1 区切り）。
func dashboardStageBar(lang i18n.Lang, row dashboardStageRow) (bar template.HTML, summary string) {
	n := len(row.Stages)
	if n == 0 {
		return "", ""
	}
	const w, h, gap = 360.0, 16.0, 3.0
	sw := (w - gap*float64(n-1)) / float64(n)
	passed, current := 0, ""
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="chart chart-stages" data-chart="stages-%s" viewBox="0 0 %g %g" role="img" aria-label="%s">`, svgEsc(row.ID), w, h,
		svgEsc(row.ID+": "+i18n.T(lang, "server.web.dashboard.stages_aria")))
	for i, s := range row.Stages {
		if s.State == "passed" {
			passed++
		}
		if (s.State == "current" || s.State == "current-unavailable") && current == "" {
			current = dashboardStageName(lang, s.Key)
		}
		fmt.Fprintf(&b, `<rect class="st st-%s" data-stage="%s" data-state="%s" x="%.2f" y="0" width="%.2f" height="%g" rx="3"><title>%s</title></rect>`,
			svgEsc(s.State), svgEsc(s.Key), svgEsc(s.State), float64(i)*(sw+gap), sw, h, svgEsc(s.Text))
	}
	b.WriteString(`</svg>`)
	summary = i18n.T(lang, "server.web.dashboard.stages_progress", "passed", passed, "total", n)
	if current != "" {
		summary += " " + i18n.T(lang, "server.web.dashboard.stages_current", "stage", current)
	}
	return template.HTML(b.String()), summary
}

// dashboardGauge は実測の値 1 つのゲージ。最大は期間の 90% 点（利用者の決定）。分布の無い値は Chart を空にして値だけを出す。
type dashboardGauge struct {
	Name, Value, Detail string
	Chart               template.HTML
}

// gaugeSVG は半円のゲージ。value / limit の割合まで弧を塗る（1 を超えたら 1 で止める）。
func gaugeSVG(key, aria, center string, value, limit float64) template.HTML {
	const cx, cy, r = 70.0, 66.0, 52.0
	f := 0.0
	if limit > 0 {
		f = math.Min(math.Max(value/limit, 0), 1)
	}
	x, y := cx-r*math.Cos(math.Pi*f), cy-r*math.Sin(math.Pi*f)
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="chart chart-gauge" data-chart="gauge-%s" data-ratio="%.3f" viewBox="0 0 140 84" role="img" aria-label="%s">`, svgEsc(key), f, svgEsc(aria))
	fmt.Fprintf(&b, `<path class="gauge-track" d="M %g %g A %g %g 0 0 1 %g %g"/>`, cx-r, cy, r, r, cx+r, cy)
	if f > 0 {
		fmt.Fprintf(&b, `<path class="gauge-fill" d="M %g %g A %g %g 0 0 1 %.2f %.2f"/>`, cx-r, cy, r, r, x, y)
	}
	fmt.Fprintf(&b, `<text class="gauge-val" x="%g" y="%g" text-anchor="middle">%s</text></svg>`, cx, cy-4, svgEsc(center))
	return template.HTML(b.String())
}

// dashboardGauges は実測の 3 つの値をゲージにする。待ち時間と In Review の時間は中央値を 90% 点に対して描き、
// AI の所要は分布を持たないので値だけを出す。
func dashboardGauges(lang i18n.Lang, b *service.BaselineReport) []dashboardGauge {
	minutes := func(v string) string { return i18n.T(lang, "server.web.dashboard.value_minutes", "value", v) }
	hours := func(v string) string { return i18n.T(lang, "server.web.dashboard.value_hours", "value", v) }
	one := func(key, name string, st service.BaselineStats, unit func(string) string) dashboardGauge {
		g := dashboardGauge{Name: name}
		if st.Median == nil {
			g.Value = i18n.T(lang, "server.web.dashboard.metric_na")
			return g
		}
		g.Value = dashboardMetricValue(st.Median, unit)
		p90 := *st.Median
		if st.P90 != nil {
			p90 = *st.P90
		}
		g.Detail = i18n.T(lang, "server.web.dashboard.gauge_values", "median", g.Value, "p90", dashboardMetricValue(&p90, unit), "n", st.N)
		g.Chart = gaugeSVG(key, name+": "+g.Detail, g.Value, *st.Median, p90)
		return g
	}
	ai := dashboardGauge{Name: i18n.T(lang, "server.web.dashboard.metric_ai"), Value: i18n.T(lang, "server.web.dashboard.metric_na")}
	if v := b.Metrics.AIMinutesPerHumanInput; v != nil {
		ai.Value = dashboardMetricValue(v, minutes)
		ai.Detail = i18n.T(lang, "server.web.dashboard.gauge_no_distribution")
	}
	return []dashboardGauge{
		one("wait", i18n.T(lang, "server.web.dashboard.metric_wait"), b.Conversation.Wait, minutes),
		one("review", i18n.T(lang, "server.web.dashboard.metric_review"), b.Review.Hours, hours),
		ai,
	}
}

// dashboardTokens は日ごとのトークンの棒グラフの値。Empty は期間の合計が 0 のとき。
type dashboardTokens struct {
	Chart        template.HTML
	Summary      string
	Empty, Error bool
}

func dashboardTokensView(lang i18n.Lang, days []service.TokenDay, loc *time.Location) dashboardTokens {
	var total, peak int64
	peakDay := ""
	for _, d := range days {
		total += d.Tokens
		if d.Tokens > peak {
			peak, peakDay = d.Tokens, d.Day.In(loc).Format("01/02")
		}
	}
	if total == 0 {
		return dashboardTokens{Empty: true}
	}
	const w, h, left, right, top, bottom = 640.0, 170.0, 8.0, 8.0, 18.0, 24.0
	pw, ph := w-left-right, h-top-bottom
	slot := pw / float64(len(days))
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="chart chart-tokens" data-chart="tokens" viewBox="0 0 %g %g" role="img" aria-label="%s">`, w, h,
		svgEsc(i18n.T(lang, "server.web.dashboard.tokens_aria")))
	fmt.Fprintf(&b, `<line class="grid" x1="%g" y1="%g" x2="%g" y2="%g"/>`, left, top+ph, w-right, top+ph)
	for i, d := range days {
		bh := ph * float64(d.Tokens) / float64(peak)
		x := left + slot*float64(i) + slot*0.15
		day := d.Day.In(loc).Format("01/02")
		fmt.Fprintf(&b, `<rect class="tok" data-day="%s" data-tokens="%d" x="%.2f" y="%.2f" width="%.2f" height="%.2f"><title>%s</title></rect>`,
			day, d.Tokens, x, top+ph-bh, slot*0.7, bh,
			svgEsc(i18n.T(lang, "server.web.dashboard.tokens_bar", "day", day, "tokens", groupDigits(d.Tokens))))
		if i%7 == 0 {
			fmt.Fprintf(&b, `<text class="axis" x="%.2f" y="%g" text-anchor="middle">%s</text>`, x+slot*0.35, h-6, day)
		}
		if d.Tokens == peak && peakDay == day {
			fmt.Fprintf(&b, `<text class="val" x="%.2f" y="%.2f" text-anchor="middle">%s</text>`, x+slot*0.35, top+ph-bh-5, groupDigits(peak))
		}
	}
	b.WriteString(`</svg>`)
	return dashboardTokens{Chart: template.HTML(b.String()),
		Summary: i18n.T(lang, "server.web.dashboard.tokens_total", "total", groupDigits(total), "day", peakDay, "max", groupDigits(peak))}
}

// groupDigits は 3 桁ごとに , を入れる。
func groupDigits(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

func svgEsc(s string) string { return template.HTMLEscapeString(s) }

// loadDashboardCharts は推移とトークンの集計を保持を通して読む（失敗はそれぞれの区画に出し、画面は返す）。
func (s *Server) loadDashboardCharts(ctx context.Context, lang i18n.Lang, pr store.Project, set *domain.Set, from, to time.Time, data map[string]any) {
	loc, now := s.svc.Loc, s.svc.Now()
	weekKey := fmt.Sprintf("%d/%d", pr.ID, service.BaselineWeekStart(now, loc).Unix())
	weeks, err := s.charts.trend.get(weekKey, func() ([]service.TrendWeek, error) {
		return s.svc.IssueTrend(ctx, pr, set, dashboardTrendWeeks, now)
	})
	if err != nil {
		s.cfg.Logger.Warn("dashboard trend", "project", pr.Slug, "err", err)
		data["TrendError"] = true
	} else {
		data["Trend"] = dashboardTrendView(lang, weeks, loc)
	}
	days, err := s.charts.tokens.get(fmt.Sprintf("%d/%d/%d", pr.ID, from.Unix(), to.Unix()), func() ([]service.TokenDay, error) {
		return s.svc.DailyTokens(ctx, pr, from, to)
	})
	if err != nil {
		s.cfg.Logger.Warn("dashboard tokens", "project", pr.Slug, "err", err)
		data["Tokens"] = dashboardTokens{Error: true}
	} else {
		data["Tokens"] = dashboardTokensView(lang, days, loc)
	}
}
