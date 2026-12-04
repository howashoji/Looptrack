package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// v1 の記録から出す基準値（実験的。集計は service.BaselineReport）。
// GET /projects/{slug}/baseline?from=&to=  … from は含み to は含まない。既定は直近の完了した 4 週（月曜始まり）
//      ?format=md で表示用の文
// 権限はトークンレポートの集計と同じ（プロジェクトを読めれば閲覧者も可）。

// baselineNote は数え方の上で入らないものの 1 行（語と、要求の言語の文面）。
type baselineNote struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

type baselineJSON struct {
	Project   string         `json:"project"`
	Period    string         `json:"period"`   // 表示用（プロジェクトのローカル時刻）
	Timezone  string         `json:"timezone"` // 週の区切りと表示の時間帯（IANA 名）
	Generated string         `json:"generated"`
	Notes     []baselineNote `json:"notes"`
	*service.BaselineReport
}

// baselineNoteText は数え方の上で入らないものの文面（ID は文字列リテラルで書く。訳の抜けを見つけるテストのため）。
func baselineNoteText(lang i18n.Lang, code string) string {
	switch code {
	case service.BaselineNoteQuestionAnswers:
		return i18n.T(lang, "server.api.baseline.note.question_answers")
	case service.BaselineNoteListForm:
		return i18n.T(lang, "server.api.baseline.note.list_form")
	case service.BaselineNoteNoOrigin:
		return i18n.T(lang, "server.api.baseline.note.no_origin")
	case service.BaselineNoteUnmarkedStart:
		return i18n.T(lang, "server.api.baseline.note.unmarked_start")
	}
	return code
}

// baselineValueName は値の見出し。
func baselineValueName(lang i18n.Lang, value string) string {
	switch value {
	case service.BaselineValueConversation:
		return i18n.T(lang, "server.api.baseline.value.conversation")
	case service.BaselineValueReview:
		return i18n.T(lang, "server.api.baseline.value.review")
	case service.BaselineValueJudgment:
		return i18n.T(lang, "server.api.baseline.value.judgment")
	case service.BaselineValueRedGreen:
		return i18n.T(lang, "server.api.baseline.value.red_green")
	case service.BaselineValueVia:
		return i18n.T(lang, "server.api.baseline.value.via")
	}
	return value
}

// baselineReport は期間を決めて基準値を集計する。
func (s *Server) baselineReport(ctx context.Context, lang i18n.Lang, pr store.Project, fromArg, toArg string) (baselineJSON, error) {
	loc, now := s.svc.Loc, s.svc.Now().UTC()
	out := baselineJSON{Project: pr.Slug, Generated: s.stamp(), Timezone: loc.String(), Notes: []baselineNote{}}
	_, to := service.BaselineDefaultPeriod(now, loc)
	var err error
	if strings.TrimSpace(toArg) != "" {
		if to, err = parseTimeArg(lang, "to", toArg, false, loc); err != nil {
			return out, err
		}
	}
	from := service.BaselineFromBefore(to, loc)
	if strings.TrimSpace(fromArg) != "" {
		if from, err = parseTimeArg(lang, "from", fromArg, false, loc); err != nil {
			return out, err
		}
	}
	if !from.Before(to) {
		return out, invalid(i18n.T(lang, "server.api.err.report_period_empty", "from", from.In(loc).Format("2006-01-02 15:04"), "to", to.In(loc).Format("2006-01-02 15:04")))
	}
	rep, err := s.svc.BaselineReport(ctx, s.db, pr, from, to)
	if err != nil {
		return out, err
	}
	out.BaselineReport = rep
	out.Period = baselinePeriodText(lang, from, to, loc)
	for _, code := range rep.Limits.NotCounted {
		out.Notes = append(out.Notes, baselineNote{Code: code, Text: baselineNoteText(lang, code)})
	}
	return out, nil
}

// baselinePeriodText は期間の表示（プロジェクトのローカル時刻。/baseline とダッシュボードで共用）。
func baselinePeriodText(lang i18n.Lang, from, to time.Time, loc *time.Location) string {
	return i18n.T(lang, "server.api.report.period", "from", from.In(loc).Format("2006-01-02 15:04"), "to", to.In(loc).Format("2006-01-02 15:04"), "tz", tzLabel(lang, loc))
}

func (s *Server) apiBaseline(w http.ResponseWriter, r *http.Request) {
	pr, _, ok := s.projectFor(w, r, r.PathValue("slug"))
	if !ok {
		return
	}
	q := r.URL.Query()
	rep, err := s.baselineReport(r.Context(), reqLang(r), pr, q.Get("from"), q.Get("to"))
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	if q.Get("format") == "md" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write([]byte(baselineText(reqLang(r), rep, s.svc.Loc)))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// ---- 表示用の文（?format=md）

func optNum(lang i18n.Lang, v *float64) string {
	if v == nil {
		return i18n.T(lang, "server.api.baseline.na")
	}
	return strconv.FormatFloat(*v, 'f', 1, 64)
}

func fnum(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

func spanText(lang i18n.Lang, sp service.BaselineSpan, loc *time.Location) string {
	if sp.FirstAt == nil {
		return i18n.T(lang, "server.api.baseline.no_records")
	}
	return i18n.T(lang, "server.api.baseline.span", "first", sp.FirstAt.In(loc).Format("2006-01-02 15:04"), "last", sp.LastAt.In(loc).Format("2006-01-02 15:04"))
}

func statsText(lang i18n.Lang, st service.BaselineStats) string {
	return i18n.T(lang, "server.api.baseline.stats", "n", st.N, "median", optNum(lang, st.Median), "p90", optNum(lang, st.P90))
}

func countsText(lang i18n.Lang, rows []service.BaselineCount) string {
	if len(rows) == 0 {
		return i18n.T(lang, "server.api.baseline.na")
	}
	parts := make([]string, len(rows))
	for i, r := range rows {
		name := r.Name
		if name == "" {
			name = i18n.T(lang, "server.api.baseline.na")
		}
		parts[i] = fmt.Sprintf("%s %d", name, r.Count)
	}
	return strings.Join(parts, " / ")
}

func baselineText(lang i18n.Lang, rep baselineJSON, loc *time.Location) string {
	var b strings.Builder
	r := rep.BaselineReport
	fmt.Fprintf(&b, "# %s\n\n", i18n.T(lang, "server.api.baseline.title", "project", rep.Project))
	b.WriteString(i18n.T(lang, "server.api.report.period_line", "period", rep.Period) + "\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.definition", "version", r.DefinitionVersion) + "\n\n")

	m := r.Metrics
	fmt.Fprintf(&b, "## %s\n\n", i18n.T(lang, "server.api.baseline.metrics"))
	b.WriteString("- " + i18n.T(lang, "server.api.baseline.metric_ai_minutes", "value", optNum(lang, m.AIMinutesPerHumanInput),
		"work", fnum(r.Conversation.WorkM), "inputs", r.Conversation.Count) + "\n")
	b.WriteString("- " + i18n.T(lang, "server.api.baseline.metric_start", "n", m.StartSegments, "work", fnum(m.StartWorkM)) + "\n")
	b.WriteString("- " + i18n.T(lang, "server.api.baseline.metric_per_judgment", "review", optNum(lang, m.UtterancesPerReviewExit),
		"comment", optNum(lang, m.UtterancesPerJudgmentComment)) + "\n\n")

	c := r.Conversation
	fmt.Fprintf(&b, "## 1. %s\n\n", baselineValueName(lang, service.BaselineValueConversation))
	b.WriteString(i18n.T(lang, "server.api.baseline.conversation_counts", "count", c.Count, "human", c.Human, "intr", c.Intr,
		"auto", c.Auto, "start", c.Start, "conversations", c.Conversations) + "\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.conversation_wait", "stats", statsText(lang, c.Wait), "lt5", optNum(lang, c.Lt5Pct)) + "\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.records_line", "span", spanText(lang, c.BaselineSpan, loc)) + "\n\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.conversation_cols") + "\n| -- | --: | --: | --: | --: | --: | --: |\n")
	for _, w := range c.Weeks {
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %s | %s |\n", w.Week, w.Human, w.Intr, w.Auto, w.Start, fnum(w.WorkM), fnum(w.StartWorkM))
	}
	b.WriteString("\n")

	rv := r.Review
	fmt.Fprintf(&b, "## 2. %s\n\n", baselineValueName(lang, service.BaselineValueReview))
	b.WriteString(i18n.T(lang, "server.api.baseline.review_counts", "exited", rv.Count, "entered", rv.Entered,
		"by_to", countsText(lang, rv.ExitsByTo), "no_entry", rv.ExitsWithoutEntry) + "\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.review_hours", "stats", statsText(lang, rv.Hours), "over", rv.OverLong,
		"pending", rv.PendingAtEnd, "pending_over", rv.PendingOverLong) + "\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.records_line", "span", spanText(lang, rv.BaselineSpan, loc)) + "\n\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.review_cols") + "\n| -- | --: | --: |\n")
	for _, w := range rv.Weeks {
		fmt.Fprintf(&b, "| %s | %d | %d |\n", w.Week, w.Entered, w.Exited)
	}
	b.WriteString("\n")

	j := r.Judgment
	fmt.Fprintf(&b, "## 3. %s\n\n", baselineValueName(lang, service.BaselineValueJudgment))
	b.WriteString(i18n.T(lang, "server.api.baseline.judgment_counts", "count", j.Count, "decision", j.Decision, "sendback", j.Sendback,
		"feedback", j.Feedback, "rule", j.RuleOverride, "by_rule", countsText(lang, j.RuleOverrideByKey), "assignee", j.AssigneeOverride) + "\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.records_line", "span", spanText(lang, j.BaselineSpan, loc)) + "\n\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.judgment_cols") + "\n| -- | --: | --: | --: | --: | --: |\n")
	for _, w := range j.Weeks {
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d |\n", w.Week, w.Decision, w.Sendback, w.Feedback, w.RuleOverride, w.AssigneeOverride)
	}
	b.WriteString("\n")

	g := r.RedGreen
	fmt.Fprintf(&b, "## 4. %s\n\n", baselineValueName(lang, service.BaselineValueRedGreen))
	b.WriteString(i18n.T(lang, "server.api.baseline.red_counts", "count", g.Count, "passed", g.VerifyPassed) + "\n")
	b.WriteString("- " + i18n.T(lang, "server.api.baseline.red_series_red", "reds", g.FromRed.Reds, "pairs", g.FromRed.Pairs,
		"stats", statsText(lang, g.FromRed.Hours), "open", g.FromRed.OpenAtEnd) + "\n")
	b.WriteString("- " + i18n.T(lang, "server.api.baseline.red_series_failed", "reds", g.FromFailed.Reds, "pairs", g.FromFailed.Pairs,
		"stats", statsText(lang, g.FromFailed.Hours), "open", g.FromFailed.OpenAtEnd) + "\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.records_line", "span", spanText(lang, g.BaselineSpan, loc)) + "\n\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.red_cols") + "\n| -- | --: | --: | --: |\n")
	for _, w := range g.Weeks {
		fmt.Fprintf(&b, "| %s | %d | %d | %d |\n", w.Week, w.VerifyRed, w.VerifyFailed, w.VerifyPassed)
	}
	b.WriteString("\n")

	v := r.Via
	fmt.Fprintf(&b, "## 5. %s\n\n", baselineValueName(lang, service.BaselineValueVia))
	b.WriteString(i18n.T(lang, "server.api.baseline.via_counts", "count", v.Count) + "\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.records_line", "span", spanText(lang, v.BaselineSpan, loc)) + "\n\n")
	b.WriteString(i18n.T(lang, "server.api.baseline.via_cols") + "\n| -- | --: | --: | --: | --: |\n")
	for _, row := range v.ByVia {
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d |\n", row.Via, row.Total, row.AI, row.Human, row.Other)
	}
	b.WriteString("\n" + i18n.T(lang, "server.api.baseline.via_week_cols") + "\n| -- | --: |\n")
	for _, w := range v.Weeks {
		total := 0
		for _, n := range w.ByVia {
			total += n
		}
		fmt.Fprintf(&b, "| %s | %d |\n", w.Week, total)
	}
	b.WriteString("\n")

	l := r.Limits
	fmt.Fprintf(&b, "## %s\n\n", i18n.T(lang, "server.api.baseline.limits"))
	for _, rec := range l.Records {
		b.WriteString("- " + i18n.T(lang, "server.api.baseline.limit_records", "value", baselineValueName(lang, rec.Value), "span", spanText(lang, rec.BaselineSpan, loc)) + "\n")
	}
	for _, e := range l.EmptyWeeks {
		weeks := i18n.T(lang, "server.api.baseline.na")
		if len(e.Weeks) > 0 {
			weeks = strings.Join(e.Weeks, ", ")
		}
		b.WriteString("- " + i18n.T(lang, "server.api.baseline.limit_empty_weeks", "value", baselineValueName(lang, e.Value), "weeks", weeks) + "\n")
	}
	b.WriteString("- " + i18n.T(lang, "server.api.baseline.limit_segments", "convs", l.ConversationsWithoutSegments, "no_start", l.SegmentsWithoutStart) + "\n")
	b.WriteString("- " + i18n.T(lang, "server.api.baseline.limit_excluded", "n", l.ExcludedConversations) + "\n")
	b.WriteString("- " + i18n.T(lang, "server.api.baseline.limit_untimed", "n", l.UntimedComments) + "\n")
	for _, n := range rep.Notes {
		b.WriteString("- " + n.Text + "\n")
	}
	b.WriteString("\n" + i18n.T(lang, "server.api.baseline.week_tz", "tz", tzLabel(lang, loc)) + "\n")
	return b.String()
}
