package service

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/store"
)

// v1 の記録から出す基準値（DESIGN.md の API の表の baseline）。REST の GET /projects/{slug}/baseline と
// CLI の looptrack issue baseline は、どちらもこの集計を通る。数え方を変えたら BaselineDefinitionVersion を上げる。
//
// 5 つの値と数え方:
//   - conversation: 会話の区間（usage_snapshots.segments）。会話 ID・start・kind が同じ区間を 1 回に数え、
//     start が期間に入るものを kind ごとに数える。再開した会話は同じ区間を複数のスナップショットに持つので、
//     重なりは最後に届いたスナップショットの値を採る。human の累計（usage_snapshots.human）は使わない
//   - review: In Review に入った時刻（status の detail.to か create の detail.status）と出た時刻（status の detail.from）を
//     イシューごとに対にし、出た時刻が期間に入るものを数える
//   - judgment: 先頭語のコメント（判断・差し戻し・フィードバック）と、rule_override（detail.rule ごと）と担当の上書き
//   - red_green: イシューごとに最初の赤から最初の全成功の verify までを対にする。赤は verify_red と失敗のある verify の 2 通り
//   - via: 期間の操作を via と kind で数え、AI と人の別は付与漏れの判定と同じ条件で分ける
//
// 利用者ごとの内訳は出さない（行動の記録を個人ごとに並べない）。

// BaselineDefinitionVersion は数え方の版。数え方を変えたら上げる（応答に入れ、比べる側が同じ定義かを確かめられるようにする）。
const BaselineDefinitionVersion = 1

// statusInReview は人の判断待ちの状態。
const statusInReview = "In Review"

// baselineLongWait は判断までの時間で長いとみなす長さ（summary の滞留の印と同じ 48 時間）。
const baselineLongWait = 48 * time.Hour

// 区間の kind（usagesnap の segments と同じ語）。
const (
	segStart = "start"
	segHuman = "human"
	segIntr  = "intr"
	segAuto  = "auto"
)

// 値の名前（limits の行と、週の内訳の空きの行で使う）。
const (
	BaselineValueConversation = "conversation"
	BaselineValueReview       = "review"
	BaselineValueJudgment     = "judgment"
	BaselineValueRedGreen     = "red_green"
	BaselineValueVia          = "via"
)

// BaselineValues は値の並び（応答と表示の順）。
var BaselineValues = []string{BaselineValueConversation, BaselineValueReview, BaselineValueJudgment, BaselineValueRedGreen, BaselineValueVia}

// 数え方の上で入らないもの（limits.not_counted の語。表示の文面は呼ぶ側が言語ごとに作る）。
const (
	BaselineNoteQuestionAnswers = "question_answers" // 質問の画面の回答は区間にならない
	BaselineNoteListForm        = "list_form"        // ブロックの並びの発言は、送信済みのスナップショットでは区間に入っていない
	BaselineNoteNoOrigin        = "no_origin"        // origin の欄が無い古い版の Claude Code の会話は、人の発言が区間にならない
	BaselineNoteUnmarkedStart   = "unmarked_start"   // 人と印の付かない入力で始まった会話は start の区間になる
)

// BaselineNotes は limits.not_counted に必ず出す語（データから数えられないので、毎回同じものを出す）。
var BaselineNotes = []string{BaselineNoteQuestionAnswers, BaselineNoteListForm, BaselineNoteNoOrigin, BaselineNoteUnmarkedStart}

// BaselineSpan は記録の最初と最後の時刻（記録が無ければ両方 nil）。
type BaselineSpan struct {
	FirstAt *time.Time `json:"first_at"`
	LastAt  *time.Time `json:"last_at"`
}

func (s *BaselineSpan) add(t time.Time) {
	t = t.UTC()
	if s.FirstAt == nil || t.Before(*s.FirstAt) {
		v := t
		s.FirstAt = &v
	}
	if s.LastAt == nil || t.After(*s.LastAt) {
		v := t
		s.LastAt = &v
	}
}

// BaselineStats は分布の要約（中央値と 90% 点。件数が 0 なら nil）。
type BaselineStats struct {
	N      int      `json:"n"`
	Median *float64 `json:"median"`
	P90    *float64 `json:"p90"`
}

// BaselineConversationWeek は会話の区間の週ごとの内訳。
type BaselineConversationWeek struct {
	Week       string  `json:"week"`
	Human      int     `json:"human"`
	Intr       int     `json:"intr"`
	Auto       int     `json:"auto"`
	Start      int     `json:"start"`
	WorkM      float64 `json:"work_m"`       // human・intr・auto の所要の合計（分）
	StartWorkM float64 `json:"start_work_m"` // start の区間の所要の合計（分）
}

// BaselineConversation は値 1「人の指示の回数と待ち時間」。
type BaselineConversation struct {
	Count         int     `json:"count"` // 会話での発言（human と intr）
	Human         int     `json:"human"`
	Intr          int     `json:"intr"`
	Auto          int     `json:"auto"`
	Start         int     `json:"start"`
	Conversations int     `json:"conversations"` // 期間に区間が入る会話の数
	WorkM         float64 `json:"work_m"`        // human・intr・auto の所要の合計（分）
	StartWorkM    float64 `json:"start_work_m"`  // start の区間の所要の合計（分。指標には入れない）
	// Wait は human の区間の待ち（idle_m。分）。Lt5Pct は 5 分未満の割合（%）
	Wait   BaselineStats `json:"wait_m"`
	Lt5Pct *float64      `json:"wait_lt5_pct"`
	BaselineSpan
	Weeks []BaselineConversationWeek `json:"weeks"`
}

// BaselineReviewWeek は In Review の週ごとの内訳。
type BaselineReviewWeek struct {
	Week    string `json:"week"`
	Entered int    `json:"entered"`
	Exited  int    `json:"exited"`
}

// BaselineCount は名前と件数の 1 行。
type BaselineCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// BaselineReview は値 2「In Review の滞留と判断までの時間」。
type BaselineReview struct {
	Count             int             `json:"count"` // 期間に In Review を出た遷移
	Entered           int             `json:"entered"`
	ExitsByTo         []BaselineCount `json:"exits_by_to"`
	ExitsWithoutEntry int             `json:"exits_without_entry"` // 入った記録の無い出（取り込み分など）。時間には入れない
	// Hours は入ってから出るまで（時間）。OverLong は 48 時間を超えた件数
	Hours    BaselineStats `json:"hours"`
	OverLong int           `json:"over_48h"`
	// PendingAtEnd は期間の終わりに In Review に残っていたイシュー（入った記録のあるもの）。PendingOverLong はそのうち 48 時間を超えたもの
	PendingAtEnd    int `json:"pending_at_end"`
	PendingOverLong int `json:"pending_over_48h"`
	BaselineSpan
	Weeks []BaselineReviewWeek `json:"weeks"`
}

// BaselineJudgmentWeek は先頭語のコメントと上書きの週ごとの内訳。
type BaselineJudgmentWeek struct {
	Week             string `json:"week"`
	Decision         int    `json:"decision"`
	Sendback         int    `json:"sendback"`
	Feedback         int    `json:"feedback"`
	RuleOverride     int    `json:"rule_override"`
	AssigneeOverride int    `json:"assignee_override"`
}

// BaselineJudgment は値 3「差し戻しと上書きの回数」（先頭語のコメントと上書き）。
type BaselineJudgment struct {
	Count             int             `json:"count"` // 下の件数の合計
	Decision          int             `json:"decision"`
	Sendback          int             `json:"sendback"`
	Feedback          int             `json:"feedback"`
	RuleOverride      int             `json:"rule_override"`
	RuleOverrideByKey []BaselineCount `json:"rule_override_by_rule"`
	// AssigneeOverride は担当の上書き（assignee_override と assignee_takeover の合計）
	AssigneeOverride int `json:"assignee_override"`
	BaselineSpan
	Weeks []BaselineJudgmentWeek `json:"weeks"`
}

// BaselineRedSeries は赤の 1 通り（verify_red か、失敗のある verify）からの対。
type BaselineRedSeries struct {
	Reds      int           `json:"reds"`        // 期間の赤の記録
	Pairs     int           `json:"pairs"`       // 期間に緑になった対
	Hours     BaselineStats `json:"hours"`       // 最初の赤から最初の全成功まで（時間）
	OpenAtEnd int           `json:"open_at_end"` // 期間の終わりに緑になっていなかった赤
}

// BaselineRedGreenWeek は赤と緑の週ごとの内訳。
type BaselineRedGreenWeek struct {
	Week         string `json:"week"`
	VerifyRed    int    `json:"verify_red"`
	VerifyFailed int    `json:"verify_failed"`
	VerifyPassed int    `json:"verify_passed"`
}

// BaselineRedGreen は値 4「赤から緑までの記録」。
type BaselineRedGreen struct {
	Count        int               `json:"count"` // 期間の verify_red と verify の記録
	FromRed      BaselineRedSeries `json:"from_verify_red"`
	FromFailed   BaselineRedSeries `json:"from_failed_verify"`
	VerifyPassed int               `json:"verify_passed"`
	BaselineSpan
	Weeks []BaselineRedGreenWeek `json:"weeks"`
}

// BaselineViaRow は via と kind の組の件数（AI・人・どちらとも決められないもの）。
type BaselineViaRow struct {
	Via   string `json:"via"`
	Kind  string `json:"kind"`
	Total int    `json:"total"`
	AI    int    `json:"ai"`
	Human int    `json:"human"`
	Other int    `json:"other"`
}

// BaselineViaWeek は経路ごとの週の内訳。
type BaselineViaWeek struct {
	Week  string         `json:"week"`
	ByVia map[string]int `json:"by_via"`
}

// BaselineVia は値 5「操作の経路ごとの件数」。
type BaselineVia struct {
	Count int              `json:"count"`
	ByVia []BaselineViaRow `json:"by_via"` // via ごとの合計（Kind は空）
	Rows  []BaselineViaRow `json:"rows"`   // via と kind の組
	BaselineSpan
	Weeks []BaselineViaWeek `json:"weeks"`
}

// BaselineMetrics は 2 つの指標。分母が 0 なら nil。
type BaselineMetrics struct {
	// AIMinutesPerHumanInput は人の入力 1 回あたりの AI の所要（分）。分子は human・intr・auto の work_m の合計、
	// 分母は human と intr の件数。start の区間はどちらにも入れず、StartSegments と StartWorkM に別に出す
	AIMinutesPerHumanInput *float64 `json:"ai_minutes_per_human_input"`
	StartSegments          int      `json:"start_segments"`
	StartWorkM             float64  `json:"start_work_m"`
	// 判断の記録 1 件あたりの人の発言。会話での発言（human と intr）を、In Review を出た遷移と、
	// 判断・差し戻しの先頭語のコメントのそれぞれで割る（2 つは足さない）
	UtterancesPerReviewExit      *float64 `json:"utterances_per_review_exit"`
	UtterancesPerJudgmentComment *float64 `json:"utterances_per_judgment_comment"`
}

// BaselineValueSpan は値ごとの記録の範囲（期間の終わりまでの全期間。記録の始まりを見るため）。
type BaselineValueSpan struct {
	Value string `json:"value"`
	BaselineSpan
}

// BaselineEmptyWeeks は値ごとの、記録が 1 件も無い週。
type BaselineEmptyWeeks struct {
	Value string   `json:"value"`
	Weeks []string `json:"weeks"`
}

// BaselineLimits は「データの限界」。
type BaselineLimits struct {
	Records                      []BaselineValueSpan  `json:"records"`
	EmptyWeeks                   []BaselineEmptyWeeks `json:"empty_weeks"`
	ConversationsWithoutSegments int                  `json:"conversations_without_segments"` // 期間にスナップショットがあり区間を 1 つも持たない会話
	SegmentsWithoutStart         int                  `json:"segments_without_start"`         // 始まりの時刻が無い区間（期間に入るかを決められない）
	ExcludedConversations        int                  `json:"excluded_conversations"`         // レポート対象外の会話（期間に区間かスナップショットがあるもの。合計から外す）
	UntimedComments              int                  `json:"untimed_comments"`               // 取り込み分で時刻の無いコメント（全期間）
	NotCounted                   []string             `json:"not_counted"`                    // BaselineNotes
}

// BaselineReport は基準値の集計の結果。時刻はすべて UTC。週は loc の月曜 0:00 の日付（YYYY-MM-DD）。
type BaselineReport struct {
	DefinitionVersion int                  `json:"definition_version"`
	Experimental      bool                 `json:"experimental"`
	From              time.Time            `json:"from"`
	To                time.Time            `json:"to"`
	Weeks             []string             `json:"weeks"`
	Conversation      BaselineConversation `json:"conversation"`
	Review            BaselineReview       `json:"review"`
	Judgment          BaselineJudgment     `json:"judgment"`
	RedGreen          BaselineRedGreen     `json:"red_green"`
	Via               BaselineVia          `json:"via"`
	Metrics           BaselineMetrics      `json:"metrics"`
	Limits            BaselineLimits       `json:"limits"`
}

// BaselineWeekStart は t を含む週（loc の月曜 0:00）の始まりを返す。
func BaselineWeekStart(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	d := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
	back := (int(d.Weekday()) + 6) % 7 // 月曜 = 0
	return d.AddDate(0, 0, -back)
}

// BaselineDefaultPeriod は既定の期間（直近の完了した 4 週）を返す。to は now を含む週の月曜 0:00（含まない）。
func BaselineDefaultPeriod(now time.Time, loc *time.Location) (from, to time.Time) {
	to = BaselineWeekStart(now, loc)
	return BaselineFromBefore(to, loc), to.UTC()
}

// BaselineFromBefore は to の 4 週前の同じ現地時刻を返す（from を省いたときの始まり）。
// 日付の計算は loc で行う。UTC で 28 日引くと、夏時間の切り替えを挟んだときに現地時刻が 1 時間ずれる。
func BaselineFromBefore(to time.Time, loc *time.Location) time.Time {
	return to.In(loc).AddDate(0, 0, -28).UTC()
}

// baselineWeeks は [from, to) に掛かる週の始まりの並び。
func baselineWeeks(from, to time.Time, loc *time.Location) []time.Time {
	var out []time.Time
	for w := BaselineWeekStart(from, loc); w.Before(to); w = w.AddDate(0, 0, 7) {
		out = append(out, w)
	}
	return out
}

// segmentRow は segments の 1 要素（数え方に使う項目だけ）。
type segmentRow struct {
	Start *string  `json:"start"`
	Kind  string   `json:"kind"`
	IdleM *float64 `json:"idle_m"`
	WorkM float64  `json:"work_m"`
}

type segKey struct {
	conv, start, kind string
}

type segVal struct {
	start time.Time
	row   segmentRow
}

// BaselineReport はプロジェクトの期間 [from, to) の基準値を集計する。
func (s *Service) BaselineReport(ctx context.Context, q store.Queryer, p store.Project, from, to time.Time) (*BaselineReport, error) {
	snaps, err := store.BaselineReportSnapshots(ctx, q, p.ID)
	if err != nil {
		return nil, err
	}
	events, err := store.BaselineReportEvents(ctx, q, p.ID, to)
	if err != nil {
		return nil, err
	}
	comments, untimed, err := store.BaselineReportComments(ctx, q, p.ID, to)
	if err != nil {
		return nil, err
	}
	return buildBaselineReport(snaps, events, comments, untimed, from, to, s.Loc), nil
}

// weekIndex は週の始まり → 並びの位置。
type weekIndex struct {
	loc   *time.Location
	index map[time.Time]int
}

func (w weekIndex) of(t time.Time) (int, bool) {
	i, ok := w.index[BaselineWeekStart(t, w.loc)]
	return i, ok
}

func inPeriod(t, from, to time.Time) bool { return !t.Before(from) && t.Before(to) }

func buildBaselineReport(snaps []store.BaselineReportSnapshot, events []store.BaselineReportEvent, comments []store.BaselineReportComment,
	untimed int, from, to time.Time, loc *time.Location) *BaselineReport {
	from, to = from.UTC(), to.UTC()
	rep := &BaselineReport{DefinitionVersion: BaselineDefinitionVersion, Experimental: true, From: from, To: to, Weeks: []string{}}
	weeks := baselineWeeks(from, to, loc)
	wi := weekIndex{loc: loc, index: map[time.Time]int{}}
	for i, w := range weeks {
		wi.index[w] = i
		rep.Weeks = append(rep.Weeks, w.Format("2006-01-02"))
	}
	records := map[string]*BaselineSpan{}
	for _, v := range BaselineValues {
		records[v] = &BaselineSpan{}
	}
	weekHas := map[string][]bool{}
	for _, v := range BaselineValues {
		weekHas[v] = make([]bool, len(weeks))
	}
	mark := func(value string, t time.Time) {
		if i, ok := wi.of(t); ok && inPeriod(t, from, to) {
			weekHas[value][i] = true
		}
	}

	rep.Conversation = buildConversation(snaps, from, to, rep.Weeks, wi, records[BaselineValueConversation], &rep.Limits, mark)
	rep.Review = buildReview(events, from, to, rep.Weeks, wi, records[BaselineValueReview], mark)
	rep.Judgment = buildJudgment(events, comments, from, to, rep.Weeks, wi, records[BaselineValueJudgment], mark)
	rep.RedGreen = buildRedGreen(events, from, to, rep.Weeks, wi, records[BaselineValueRedGreen], mark)
	rep.Via = buildVia(events, from, to, rep.Weeks, wi, records[BaselineValueVia], mark)

	c := rep.Conversation
	m := &rep.Metrics
	utter := c.Human + c.Intr
	m.AIMinutesPerHumanInput = ratio(c.WorkM, utter)
	m.StartSegments, m.StartWorkM = c.Start, c.StartWorkM
	m.UtterancesPerReviewExit = ratio(float64(utter), rep.Review.Count)
	m.UtterancesPerJudgmentComment = ratio(float64(utter), rep.Judgment.Decision+rep.Judgment.Sendback)

	lim := &rep.Limits
	lim.UntimedComments = untimed
	lim.NotCounted = append([]string(nil), BaselineNotes...)
	lim.Records = []BaselineValueSpan{}
	lim.EmptyWeeks = []BaselineEmptyWeeks{}
	for _, v := range BaselineValues {
		lim.Records = append(lim.Records, BaselineValueSpan{Value: v, BaselineSpan: *records[v]})
		empty := []string{}
		for i, has := range weekHas[v] {
			if !has {
				empty = append(empty, rep.Weeks[i])
			}
		}
		lim.EmptyWeeks = append(lim.EmptyWeeks, BaselineEmptyWeeks{Value: v, Weeks: empty})
	}
	return rep
}

func buildConversation(snaps []store.BaselineReportSnapshot, from, to time.Time, weekNames []string, wi weekIndex,
	record *BaselineSpan, lim *BaselineLimits, mark func(string, time.Time)) BaselineConversation {
	out := BaselineConversation{Weeks: make([]BaselineConversationWeek, len(weekNames))}
	for i, w := range weekNames {
		out.Weeks[i].Week = w
	}
	excluded := map[string]bool{}
	inPeriodConv := map[string]bool{} // 期間にスナップショットのある会話
	hasSegments := map[string]bool{}
	segs := map[segKey]segVal{}
	// 始まりの時刻が無い区間は start で束ねられないので、会話ごとに 1 つのスナップショットが持つ数の最大を採る
	// （スナップショットは会話の全区間を持つので、足すと再開のたびに数え直してしまう）
	noStart := map[string]int{}
	for _, sn := range snaps {
		if sn.Excluded {
			excluded[sn.ConversationID] = true
		}
		if inPeriod(sn.At, from, to) {
			inPeriodConv[sn.ConversationID] = true
		}
		if len(sn.Segments) == 0 {
			continue
		}
		var rows []segmentRow
		err := json.Unmarshal(sn.Segments, &rows)
		if err != nil {
			continue // 読めない区間は数えない（受け取りで JSON の形は確かめている）
		}
		if len(rows) > 0 {
			hasSegments[sn.ConversationID] = true
		}
		missing := 0
		for _, r := range rows {
			var st time.Time
			if r.Start != nil {
				st, err = time.Parse(time.RFC3339Nano, *r.Start)
			}
			if r.Start == nil || err != nil {
				missing++
				continue
			}
			k := segKey{conv: sn.ConversationID, start: st.UTC().Format(time.RFC3339Nano), kind: r.Kind}
			// 同じ区間は後に届いたスナップショットほど伸びている（応答が足される）ので、最後の値を採る。
			// snaps は会話 → 時刻 → ID の順なので、上書きすれば最後のものが残る
			segs[k] = segVal{start: st.UTC(), row: r}
		}
		if inPeriod(sn.At, from, to) && !sn.Excluded && missing > noStart[sn.ConversationID] {
			noStart[sn.ConversationID] = missing
		}
	}
	convs := map[string]bool{}
	var waits []float64
	lt5 := 0
	excludedInPeriod := map[string]bool{}
	for conv := range inPeriodConv {
		if excluded[conv] {
			excludedInPeriod[conv] = true
		}
	}
	for k, v := range segs {
		if excluded[k.conv] {
			if inPeriod(v.start, from, to) {
				excludedInPeriod[k.conv] = true
			}
			continue
		}
		if v.start.Before(to) {
			record.add(v.start)
		}
		if !inPeriod(v.start, from, to) {
			continue
		}
		mark(BaselineValueConversation, v.start)
		out.BaselineSpan.add(v.start)
		convs[k.conv] = true
		wk, _ := wi.of(v.start)
		w := &out.Weeks[wk]
		switch k.kind {
		case segHuman:
			out.Human++
			w.Human++
			if v.row.IdleM != nil {
				waits = append(waits, *v.row.IdleM)
				if *v.row.IdleM < 5 {
					lt5++
				}
			}
		case segIntr:
			out.Intr++
			w.Intr++
		case segAuto:
			out.Auto++
			w.Auto++
		case segStart:
			out.Start++
			w.Start++
			out.StartWorkM += v.row.WorkM
			w.StartWorkM += v.row.WorkM
			continue
		default:
			continue // 知らない kind は数えない
		}
		out.WorkM += v.row.WorkM
		w.WorkM += v.row.WorkM
	}
	out.Count = out.Human + out.Intr
	out.Conversations = len(convs)
	out.Wait = stats(waits)
	if len(waits) > 0 {
		v := round1(100 * float64(lt5) / float64(len(waits)))
		out.Lt5Pct = &v
	}
	out.WorkM, out.StartWorkM = round1(out.WorkM), round1(out.StartWorkM)
	for i := range out.Weeks {
		out.Weeks[i].WorkM, out.Weeks[i].StartWorkM = round1(out.Weeks[i].WorkM), round1(out.Weeks[i].StartWorkM)
	}
	for conv := range inPeriodConv {
		if !hasSegments[conv] && !excluded[conv] {
			lim.ConversationsWithoutSegments++
		}
	}
	for conv, n := range noStart {
		if !excluded[conv] {
			lim.SegmentsWithoutStart += n
		}
	}
	lim.ExcludedConversations = len(excludedInPeriod)
	return out
}

// eventDetail は数え方に使う detail の項目。
type eventDetail struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Status string `json:"status"`
	Rule   string `json:"rule"`
	OK     *bool  `json:"ok"`
	Failed int    `json:"failed"`
}

func detailOf(e store.BaselineReportEvent) eventDetail {
	var d eventDetail
	if len(e.Detail) > 0 {
		_ = json.Unmarshal(e.Detail, &d)
	}
	return d
}

// enteredReview は In Review に入った記録か（status の to、または create の status）。
func enteredReview(e store.BaselineReportEvent, d eventDetail) bool {
	return (e.Kind == "status" && d.To == statusInReview) || (e.Kind == "create" && d.Status == statusInReview)
}

// byIssue は events（イシュー → 時刻 → ID の順）をイシューごとの並びに分ける。
func byIssue(events []store.BaselineReportEvent) [][]store.BaselineReportEvent {
	var out [][]store.BaselineReportEvent
	for i := 0; i < len(events); {
		j := i
		for j < len(events) && events[j].IssueID == events[i].IssueID {
			j++
		}
		if events[i].IssueID != 0 {
			out = append(out, events[i:j])
		}
		i = j
	}
	return out
}

func buildReview(events []store.BaselineReportEvent, from, to time.Time, weekNames []string, wi weekIndex,
	record *BaselineSpan, mark func(string, time.Time)) BaselineReview {
	out := BaselineReview{ExitsByTo: []BaselineCount{}, Weeks: make([]BaselineReviewWeek, len(weekNames))}
	for i, w := range weekNames {
		out.Weeks[i].Week = w
	}
	byTo := map[string]int{}
	var hours []float64
	for _, list := range byIssue(events) {
		var entered *time.Time
		for _, e := range list {
			d := detailOf(e)
			switch {
			case enteredReview(e, d):
				record.add(e.At)
				if inPeriod(e.At, from, to) {
					mark(BaselineValueReview, e.At)
					out.BaselineSpan.add(e.At)
					out.Entered++
					wk, _ := wi.of(e.At)
					out.Weeks[wk].Entered++
				}
				if entered == nil { // 入ったまま再び入った記録（取り込みの重なりなど）は最初の入りを採る
					t := e.At
					entered = &t
				}
			case e.Kind == "status" && d.From == statusInReview:
				record.add(e.At)
				if inPeriod(e.At, from, to) {
					mark(BaselineValueReview, e.At)
					out.BaselineSpan.add(e.At)
					out.Count++
					byTo[d.To]++
					wk, _ := wi.of(e.At)
					out.Weeks[wk].Exited++
					if entered == nil {
						out.ExitsWithoutEntry++
					} else {
						dur := e.At.Sub(*entered)
						hours = append(hours, dur.Hours())
						if dur > baselineLongWait {
							out.OverLong++
						}
					}
				}
				entered = nil
			}
		}
		if entered != nil { // 期間の終わりに In Review に残っている（events は to より前だけ）
			out.PendingAtEnd++
			if to.Sub(*entered) > baselineLongWait {
				out.PendingOverLong++
			}
		}
	}
	out.Hours = stats(hours)
	out.ExitsByTo = sortedCounts(byTo)
	return out
}

func buildJudgment(events []store.BaselineReportEvent, comments []store.BaselineReportComment, from, to time.Time,
	weekNames []string, wi weekIndex, record *BaselineSpan, mark func(string, time.Time)) BaselineJudgment {
	out := BaselineJudgment{RuleOverrideByKey: []BaselineCount{}, Weeks: make([]BaselineJudgmentWeek, len(weekNames))}
	for i, w := range weekNames {
		out.Weeks[i].Week = w
	}
	for _, c := range comments {
		record.add(c.CreatedAt)
		if !inPeriod(c.CreatedAt, from, to) {
			continue
		}
		wk, _ := wi.of(c.CreatedAt)
		w := &out.Weeks[wk]
		switch c.Lead {
		case domain.LeadDecision:
			out.Decision++
			w.Decision++
		case domain.LeadSendback:
			out.Sendback++
			w.Sendback++
		case domain.LeadFeedback:
			out.Feedback++
			w.Feedback++
		default:
			continue
		}
		mark(BaselineValueJudgment, c.CreatedAt)
		out.BaselineSpan.add(c.CreatedAt)
	}
	byRule := map[string]int{}
	for _, e := range events {
		if e.Kind != "rule_override" && e.Kind != "assignee_override" && e.Kind != "assignee_takeover" {
			continue
		}
		record.add(e.At)
		if !inPeriod(e.At, from, to) {
			continue
		}
		mark(BaselineValueJudgment, e.At)
		out.BaselineSpan.add(e.At)
		wk, _ := wi.of(e.At)
		if e.Kind == "rule_override" {
			out.RuleOverride++
			out.Weeks[wk].RuleOverride++
			byRule[detailOf(e).Rule]++
		} else {
			out.AssigneeOverride++
			out.Weeks[wk].AssigneeOverride++
		}
	}
	out.RuleOverrideByKey = sortedCounts(byRule)
	out.Count = out.Decision + out.Sendback + out.Feedback + out.RuleOverride + out.AssigneeOverride
	return out
}

// verifyFailed は verify の記録に失敗があるか（ok が偽か、failed が 1 以上）。
func verifyFailed(d eventDetail) bool { return (d.OK != nil && !*d.OK) || d.Failed > 0 }

func buildRedGreen(events []store.BaselineReportEvent, from, to time.Time, weekNames []string, wi weekIndex,
	record *BaselineSpan, mark func(string, time.Time)) BaselineRedGreen {
	out := BaselineRedGreen{Weeks: make([]BaselineRedGreenWeek, len(weekNames))}
	for i, w := range weekNames {
		out.Weeks[i].Week = w
	}
	var redHours, failHours []float64
	for _, list := range byIssue(events) {
		var red, fail *time.Time
		for _, e := range list {
			if e.Kind != "verify" && e.Kind != "verify_red" {
				continue
			}
			record.add(e.At)
			d := detailOf(e)
			in := inPeriod(e.At, from, to)
			var wk int
			if in {
				mark(BaselineValueRedGreen, e.At)
				out.BaselineSpan.add(e.At)
				out.Count++
				wk, _ = wi.of(e.At)
			}
			switch {
			case e.Kind == "verify_red":
				if in {
					out.FromRed.Reds++
					out.Weeks[wk].VerifyRed++
				}
				if red == nil {
					t := e.At
					red = &t
				}
			case verifyFailed(d):
				if in {
					out.FromFailed.Reds++
					out.Weeks[wk].VerifyFailed++
				}
				if fail == nil {
					t := e.At
					fail = &t
				}
			default: // 全成功の verify
				if in {
					out.VerifyPassed++
					out.Weeks[wk].VerifyPassed++
				}
				if red != nil {
					if in {
						out.FromRed.Pairs++
						redHours = append(redHours, e.At.Sub(*red).Hours())
					}
					red = nil
				}
				if fail != nil {
					if in {
						out.FromFailed.Pairs++
						failHours = append(failHours, e.At.Sub(*fail).Hours())
					}
					fail = nil
				}
			}
		}
		if red != nil {
			out.FromRed.OpenAtEnd++
		}
		if fail != nil {
			out.FromFailed.OpenAtEnd++
		}
	}
	out.FromRed.Hours, out.FromFailed.Hours = stats(redHours), stats(failHours)
	return out
}

func buildVia(events []store.BaselineReportEvent, from, to time.Time, weekNames []string, wi weekIndex,
	record *BaselineSpan, mark func(string, time.Time)) BaselineVia {
	out := BaselineVia{ByVia: []BaselineViaRow{}, Rows: []BaselineViaRow{}, Weeks: make([]BaselineViaWeek, len(weekNames))}
	for i, w := range weekNames {
		out.Weeks[i] = BaselineViaWeek{Week: w, ByVia: map[string]int{}}
	}
	type key struct{ via, kind string }
	rows, vias := map[key]*BaselineViaRow{}, map[string]*BaselineViaRow{}
	for _, e := range events {
		record.add(e.At)
		if !inPeriod(e.At, from, to) {
			continue
		}
		mark(BaselineValueVia, e.At)
		out.BaselineSpan.add(e.At)
		out.Count++
		wk, _ := wi.of(e.At)
		out.Weeks[wk].ByVia[e.Via]++
		k := key{e.Via, e.Kind}
		if rows[k] == nil {
			rows[k] = &BaselineViaRow{Via: e.Via, Kind: e.Kind}
		}
		if vias[e.Via] == nil {
			vias[e.Via] = &BaselineViaRow{Via: e.Via}
		}
		for _, r := range []*BaselineViaRow{rows[k], vias[e.Via]} {
			r.Total++
			switch e.Actor {
			case store.EventActorAI:
				r.AI++
			case store.EventActorHuman:
				r.Human++
			default:
				r.Other++
			}
		}
	}
	for _, r := range rows {
		out.Rows = append(out.Rows, *r)
	}
	sort.Slice(out.Rows, func(i, j int) bool {
		if out.Rows[i].Via != out.Rows[j].Via {
			return out.Rows[i].Via < out.Rows[j].Via
		}
		return out.Rows[i].Kind < out.Rows[j].Kind
	})
	for _, r := range vias {
		out.ByVia = append(out.ByVia, *r)
	}
	sort.Slice(out.ByVia, func(i, j int) bool { return out.ByVia[i].Via < out.ByVia[j].Via })
	return out
}

func sortedCounts(m map[string]int) []BaselineCount {
	out := []BaselineCount{}
	for k, v := range m {
		out = append(out, BaselineCount{Name: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// stats は中央値と 90% 点（線形補間。小数 1 桁に丸める）。
func stats(v []float64) BaselineStats {
	out := BaselineStats{N: len(v)}
	if len(v) == 0 {
		return out
	}
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	med, p90 := round1(quantile(s, 0.5)), round1(quantile(s, 0.9))
	out.Median, out.P90 = &med, &p90
	return out
}

func quantile(sorted []float64, q float64) float64 {
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	return sorted[lo] + (sorted[hi]-sorted[lo])*(pos-float64(lo))
}

func ratio(num float64, den int) *float64 {
	if den == 0 {
		return nil
	}
	v := round1(num / float64(den))
	return &v
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
