package server

import (
	"html/template"
	"net/http"
	"strconv"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
)

// /p/{slug}/dashboard: 記録を読んで 3 層のループの状態と直近の実測を 1 枚に並べる画面（閲覧だけ）。
// 集計と判定はここに書かない。① ② ③ は summary と同じ statusItems・Set.Ready・loopLayers、セッションは
// 在席の画面と同じ service.SessionStates、実測は基準値の API と同じ service.BaselineReport を保持（baseline_cache.go）を通して呼び、
// 工程の進みは REST・MCP と同じ service.ListInProgressStages（段を導く規則は domain の stages.go）を呼び、
// 「あなたの作業」は受信箱と同じ service.DecisionInbox の Mine を呼び、ここでは表示の形だけを決める。

// dashboardTop は「あなたの作業」の依頼・① の進行中と着手可能・③ の未応答で出す上位の件数。
const dashboardTop = 5

// dashboardMetric は実測の区画の 1 行（値が無ければ Value は空）。
type dashboardMetric struct {
	Name, Value string
	N           int
}

// dashboardMetricValue は値を小数 1 桁にして unit で単位を付ける（記録が無ければ空）。
func dashboardMetricValue(v *float64, unit func(value string) string) string {
	if v == nil {
		return ""
	}
	return unit(strconv.FormatFloat(*v, 'f', 1, 64))
}

// dashboardStage は工程の進みの区画の段 1 つ。State は画面の data-state の値、Text は段の名前と状態を文にしたもの。
type dashboardStage struct {
	Key, State, Text string
}

// dashboardStageRow は工程の進みの区画の 1 行。工程の型が決まらないイシュー（epic など）は Flow も Stages も空。
type dashboardStageRow struct {
	ID, Title, Flow string
	Stages          []dashboardStage
	// Bar は段ごとに区切った進捗バー、Progress は通った段の数といまの段の文（段が無ければどちらも空）
	Bar      template.HTML
	Progress string
}

// dashboardStageRows は進行中の一覧の上位（top の並びのまま）に、service が導いた段階を当てて画面の行にする。
func dashboardStageRows(lang i18n.Lang, top []issueJSON, list []service.IssueStages) []dashboardStageRow {
	byID := map[string]service.IssueStages{}
	for _, st := range list {
		byID[st.Issue] = st
	}
	out := make([]dashboardStageRow, 0, len(top))
	for _, it := range top {
		st := byID[it.ID]
		row := dashboardStageRow{ID: it.ID, Title: it.Title, Flow: dashboardFlowName(lang, st.Flow)}
		for _, s := range st.Stages {
			state, text := dashboardStageState(lang, s, s.Key == st.Current)
			row.Stages = append(row.Stages, dashboardStage{s.Key, state,
				i18n.T(lang, "server.web.dashboard.stage_cell", "stage", dashboardStageName(lang, s.Key), "state", text)})
		}
		row.Bar, row.Progress = dashboardStageBar(lang, row)
		out = append(out, row)
	}
	return out
}

// dashboardStageState は段の状態を、data-state の値と画面の文にする。いまの段（順に見て最初に通っていない段）は
// 証跡の源が無い段のこともあるので、そのときは両方を書く。
func dashboardStageState(lang i18n.Lang, s domain.StageResult, current bool) (state, text string) {
	switch {
	case !s.Available && current:
		return "current-unavailable", i18n.T(lang, "server.web.dashboard.stage_state_current_unavailable")
	case !s.Available:
		return "unavailable", i18n.T(lang, "server.web.dashboard.stage_state_unavailable")
	case s.Passed:
		return "passed", i18n.T(lang, "server.web.dashboard.stage_state_passed")
	case current:
		return "current", i18n.T(lang, "server.web.dashboard.stage_state_current")
	}
	return "pending", i18n.T(lang, "server.web.dashboard.stage_state_pending")
}

// dashboardFlowName は工程の型の画面の名前（型が決まらなければ空）。
func dashboardFlowName(lang i18n.Lang, flow string) string {
	switch flow {
	case domain.FlowBug:
		return i18n.T(lang, "server.web.dashboard.flow_bug")
	case domain.FlowFeature:
		return i18n.T(lang, "server.web.dashboard.flow_feature")
	case domain.FlowDocs:
		return i18n.T(lang, "server.web.dashboard.flow_docs")
	case domain.FlowIrreversible:
		return i18n.T(lang, "server.web.dashboard.flow_irreversible")
	}
	return flow
}

// dashboardStageName は段の画面の名前（知らないキーはそのまま出す）。
func dashboardStageName(lang i18n.Lang, key string) string {
	switch key {
	case domain.StageSolution:
		return i18n.T(lang, "server.web.dashboard.stage_solution")
	case domain.StageDesign:
		return i18n.T(lang, "server.web.dashboard.stage_design")
	case domain.StagePlan:
		return i18n.T(lang, "server.web.dashboard.stage_plan")
	case domain.StageRed:
		return i18n.T(lang, "server.web.dashboard.stage_red")
	case domain.StageImplement:
		return i18n.T(lang, "server.web.dashboard.stage_implement")
	case domain.StageFix:
		return i18n.T(lang, "server.web.dashboard.stage_fix")
	case domain.StageGreen:
		return i18n.T(lang, "server.web.dashboard.stage_green")
	case domain.StageCheck:
		return i18n.T(lang, "server.web.dashboard.stage_check")
	case domain.StageConfirm:
		return i18n.T(lang, "server.web.dashboard.stage_confirm")
	case domain.StageExecute:
		return i18n.T(lang, "server.web.dashboard.stage_execute")
	case domain.StageCI:
		return i18n.T(lang, "server.web.dashboard.stage_ci")
	case domain.StagePR:
		return i18n.T(lang, "server.web.dashboard.stage_pr")
	case domain.StageMerge:
		return i18n.T(lang, "server.web.dashboard.stage_merge")
	}
	return key
}

// dashboardPage は /p/{slug}/dashboard。プロジェクトを閲覧できない利用者にはボードと同じ 404 の画面を返す。
func (s *Server) dashboardPage(w http.ResponseWriter, r *http.Request, p *principal) {
	ctx, lang, slug := r.Context(), reqLang(r), r.PathValue("slug")
	pr, _, err := s.resolveProject(ctx, lang, p.User, slug)
	if err != nil {
		s.notFoundPage(w, r, i18n.T(lang, "server.api.err.project_not_found", "project", slug))
		return
	}
	set, rows, err := s.svc.ProjectIssues(ctx, pr)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	// あなたの作業（受信箱の自分の表の上位。誰の表に出すかと並びは service にある）。読み取りに失敗しても画面は返し、区画に取れなかったことを出す
	var decisions []decisionView
	var decisionsMore int
	var decisionsTruncated, decisionsError bool
	box, err := s.svc.DecisionInbox(ctx, service.Actor{UserID: p.User.ID, Via: "web", Lang: lang}, pr.Slug)
	if err != nil {
		s.cfg.Logger.Warn("dashboard decisions", "project", pr.Slug, "err", err)
		decisionsError = true
	} else {
		top := box.Mine[:min(dashboardTop, len(box.Mine))]
		decisions = s.decisionViews(lang, pr.Slug, p.Session.CSRFToken, top, false)
		decisionsMore, decisionsTruncated = len(box.Mine)-len(top), box.Truncated
	}
	// ① いまの周
	inProgress, ready := statusItems(pr, set, rows, "In Progress"), set.Ready()
	readyTop := itemsJSON(pr, rows, ready[:min(dashboardTop, len(ready))])
	// 工程の進み（stages.view が入のプロジェクトだけ。行は ① の進行中の上位と同じ）。読めないルールは切と同じに扱い、
	// ほかの区画は出す。段階の読み取りに失敗しても画面は返し、区画に取れなかったことを出す
	var stageRows []dashboardStageRow
	var stagesError bool
	rules, rerr := domain.ParseRules(pr.Rules)
	stagesOn := rerr == nil && rules.StagesViewEnabled()
	if stagesOn {
		list, err := s.svc.ListInProgressStages(ctx, service.Actor{UserID: p.User.ID, Via: "web", Lang: lang}, pr.Slug)
		if err != nil {
			s.cfg.Logger.Warn("dashboard stages", "project", pr.Slug, "err", err)
			stagesError = true
		} else {
			stageRows = dashboardStageRows(lang, inProgress[:min(dashboardTop, len(inProgress))], list)
		}
	}
	// ② 人の判断待ち・③ 外からの反応（summary と同じ判定。48 時間超の印は reviewItems が付ける）
	review, fb, _, err := s.loopLayers(ctx, lang, pr, rows, statusItems(pr, set, rows, "In Review"), counts(set), dashboardTop)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	type feedbackRow struct {
		feedbackIssueJSON
		At string
	}
	fbRows := make([]feedbackRow, 0, len(fb.Issues))
	for _, it := range fb.Issues {
		at := it.FirstAt
		if t, err := time.Parse(time.RFC3339, it.FirstAt); err == nil {
			at = t.In(s.svc.Loc).Format("2006-01-02 15:04")
		}
		fbRows = append(fbRows, feedbackRow{it, at})
	}
	// セッション（在席の画面と同じ状態つきの一覧。状態の規則は service.SessionStates にある）
	list, err := s.svc.SessionStates(ctx, service.Actor{UserID: p.User.ID, Via: "web", Lang: lang}, pr)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	sessions := s.presenceRows(lang, list)
	// 実測（基準値の既定の期間。保持を通して読む）。集計に失敗しても画面は返し、区画に取れなかったことを出す
	data := map[string]any{"User": p.User, "CSRF": p.Session.CSRFToken, "Base": s.cfg.BasePath, "Slug": pr.Slug, "Name": pr.Name,
		"InProgress": inProgress[:min(dashboardTop, len(inProgress))], "InProgressCount": len(inProgress),
		"Ready": readyTop, "ReadyCount": len(ready), "Top": dashboardTop,
		"StagesOn": stagesOn, "Stages": stageRows, "StagesError": stagesError,
		"Decisions": decisions, "DecisionsMore": decisionsMore, "DecisionsTruncated": decisionsTruncated, "DecisionsError": decisionsError,
		"Review": review, "StaleHours": int(reviewStaleAfter / time.Hour),
		"Feedback": fbRows, "FeedbackCount": fb.Count, "FeedbackIssues": fb.IssueCount, "FeedbackMore": fb.IssueCount - len(fb.Issues),
		"Sessions": sessions, "Minutes": int(service.PresenceActive / time.Minute), "Hours": int(service.PresenceStopWindow / time.Hour)}
	if decisionsError {
		box = nil
	}
	setProjectTabs(data, tabDashboard, box)
	// 上部の数字のタイルと未クローズの内訳（判断待ちとレビュー待ちの数え方は service.ProjectAttention）
	// 判断の依頼が読めなくても画面は返し、判断待ちのタイルだけを「取得できません」にする（区画 decisions と同じ扱い）
	att, err := s.svc.ProjectAttention(ctx, pr, set)
	if err != nil {
		s.cfg.Logger.Warn("dashboard attention", "project", pr.Slug, "err", err)
	}
	c := counts(set)
	data["Tiles"] = dashboardTiles(lang, s.cfg.BasePath, pr.Slug, att, err != nil, len(inProgress), len(ready), c.OpenBugs)
	data["Breakdowns"] = dashboardBreakdowns(lang, set)
	data["TrendWeeks"] = dashboardTrendWeeks
	b, from, to, err := s.cachedBaseline(ctx, pr)
	if err != nil {
		s.cfg.Logger.Warn("dashboard baseline", "project", pr.Slug, "err", err)
		data["MetricsError"] = true
	} else {
		minutes := func(v string) string { return i18n.T(lang, "server.web.dashboard.value_minutes", "value", v) }
		hours := func(v string) string { return i18n.T(lang, "server.web.dashboard.value_hours", "value", v) }
		metrics := []dashboardMetric{
			{i18n.T(lang, "server.web.dashboard.metric_wait"), dashboardMetricValue(b.Conversation.Wait.Median, minutes), b.Conversation.Wait.N},
			{i18n.T(lang, "server.web.dashboard.metric_review"), dashboardMetricValue(b.Review.Hours.Median, hours), b.Review.Hours.N},
			{i18n.T(lang, "server.web.dashboard.metric_ai"), dashboardMetricValue(b.Metrics.AIMinutesPerHumanInput, minutes), b.Conversation.Count},
		}
		empty := true
		for _, m := range metrics {
			if m.Value != "" {
				empty = false
			}
		}
		data["Period"], data["Metrics"], data["MetricsEmpty"] = baselinePeriodText(lang, from, to, s.svc.Loc), metrics, empty
		data["Gauges"] = dashboardGauges(lang, b)
	}
	// 推移とトークン（トークンは実測と同じ期間）。どちらも読めなくても画面は返し、区画に取れなかったことを出す
	s.loadDashboardCharts(ctx, lang, pr, set, from, to, data)
	s.render(w, r, http.StatusOK, "dashboard.html", data)
}
