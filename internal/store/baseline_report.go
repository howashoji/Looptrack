package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
)

// 基準値の集計（service.BaselineReport）が読む行。集計そのものは service で行い、ここは行を返すだけにする。
// JSON の列（usage_snapshots.segments・issue_events.detail）は生のまま返し、Go の側で解く
// （MySQL と SQLite で同じ結果にするため。JSON_TABLE のような方言の違う関数を使わない）。
// verify.go の BaselineSections（検証コマンドの基準の節）とは別の話なので、名前は BaselineReport で始める。

// BaselineReportSnapshot は usage_snapshots の 1 行（区間の集計に使う列だけ）。
type BaselineReportSnapshot struct {
	ID             int64
	ConversationID string
	At             time.Time
	Excluded       bool
	Segments       json.RawMessage // NULL なら nil
}

// BaselineReportSnapshots はプロジェクトのスナップショットを全部返す（会話 → 時刻 → ID の順）。
// 区間の開始が期間に入るかは区間ごとに見るので、期間では絞らない（期間の後に届いた行も期間内の区間を持つ）。
func BaselineReportSnapshots(ctx context.Context, q execQuerier, projectID int64) ([]BaselineReportSnapshot, error) {
	rows, err := q.QueryContext(ctx, `SELECT s.id, s.conversation_id, s.at, s.excluded, s.segments
FROM usage_snapshots s WHERE s.project_id = ? ORDER BY s.conversation_id, s.at, s.id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BaselineReportSnapshot
	for rows.Next() {
		var s BaselineReportSnapshot
		var seg []byte
		if err := rows.Scan(&s.ID, &s.ConversationID, &s.At, &s.Excluded, &seg); err != nil {
			return nil, err
		}
		if seg != nil {
			s.Segments = append(json.RawMessage(nil), seg...)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// 操作の主体の区別（BaselineReportEvent.Actor）。
const (
	EventActorAI    = "ai"
	EventActorHuman = "human"
)

// BaselineReportEvent は issue_events の 1 行。Detail は数え方に使う kind のときだけ持つ。
type BaselineReportEvent struct {
	ID      int64
	IssueID int64
	Kind    string
	Via     string
	At      time.Time
	Actor   string // EventActorAI・EventActorHuman・""（どちらとも決められない）
	Detail  json.RawMessage
}

// baselineDetailKinds は detail を読む kind（In Review の出入り・赤と緑・上書き）。
var baselineDetailKinds = sqlStringList([]string{"status", "create", "verify", "verify_red", "rule_override"})

// BaselineReportEvents はプロジェクトの to より前のイベントを、イシュー → 時刻 → ID の順で返す。
// In Review の滞留と赤から緑までは、期間より前に始まった対も数えるので from では絞らない。
// AI と人の別は UsageCoverage と同じ条件（usageAIEventCond・usageHumanEventCond）で決める。
func BaselineReportEvents(ctx context.Context, q execQuerier, projectID int64, to time.Time) ([]BaselineReportEvent, error) {
	rows, err := q.QueryContext(ctx, `SELECT e.id, COALESCE(e.issue_id, 0), e.kind, e.via, e.at,
  CASE WHEN `+usageAIEventCond+` THEN '`+EventActorAI+`' WHEN `+usageHumanEventCond+` THEN '`+EventActorHuman+`' ELSE '' END,
  CASE WHEN e.kind IN `+baselineDetailKinds+` THEN e.detail END
FROM issue_events e WHERE e.project_id = ? AND e.at < ?
ORDER BY e.issue_id, e.at, e.id`, projectID, to.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BaselineReportEvent
	for rows.Next() {
		var e BaselineReportEvent
		var detail []byte
		if err := rows.Scan(&e.ID, &e.IssueID, &e.Kind, &e.Via, &e.At, &e.Actor, &detail); err != nil {
			return nil, err
		}
		if detail != nil {
			e.Detail = append(json.RawMessage(nil), detail...)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// BaselineReportComment は先頭語のあるコメントの 1 件（本文は返さない）。
type BaselineReportComment struct {
	CreatedAt time.Time
	Lead      string // domain.LeadDecision・LeadSendback・LeadFeedback
}

// baselineLeadKinds は数える先頭語（セッション要約は人の判断の記録ではないので数えない）。
var baselineLeadKinds = []string{domain.LeadDecision, domain.LeadSendback, domain.LeadFeedback}

// BaselineReportComments は、プロジェクトの to より前に書かれた先頭語のあるコメントと、
// 時刻の無い（取り込み分の）コメントの件数を返す。先頭語の判定は leadCond（綴りは domain.LeadWordSpellings）。
func BaselineReportComments(ctx context.Context, q execQuerier, projectID int64, to time.Time) ([]BaselineReportComment, int, error) {
	lead, anyLead := "CASE", ""
	for i, k := range baselineLeadKinds {
		lead += " WHEN " + leadCond("c", k) + " THEN '" + k + "'"
		if i > 0 {
			anyLead += " OR "
		}
		anyLead += leadCond("c", k)
	}
	lead += " ELSE '' END"
	rows, err := q.QueryContext(ctx, `SELECT c.created_at, `+lead+`
FROM comments c JOIN issues i ON i.id = c.issue_id
WHERE i.project_id = ? AND c.created_at IS NOT NULL AND c.created_at < ? AND (`+anyLead+`)
ORDER BY c.created_at, c.id`, projectID, to.UTC())
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []BaselineReportComment
	for rows.Next() {
		var c BaselineReportComment
		if err := rows.Scan(&c.CreatedAt, &c.Lead); err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var untimed int
	err = q.QueryRowContext(ctx, `SELECT COUNT(*) FROM comments c JOIN issues i ON i.id = c.issue_id
WHERE i.project_id = ? AND c.created_at IS NULL`, projectID).Scan(&untimed)
	return out, untimed, err
}
