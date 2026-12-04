package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// 判断の依頼（decision_requests・decision_request_events・decision_request_receipts。マイグレーション 0021。段の列は 0022）。3 つとも追記専用。
// いまの状態（待ち・回答済み・取り下げ）は出来事から引き、期限切れは読む時点で判定する（行は書き換えない）。
// 項目の検査・期限切れの判定・届け先の決定は service が持つ。ここは読み書きの SQL だけを置く。

// 依頼の種類（表の CHECK と同じ値）。
const (
	DecisionKindDecision = "decision"
	DecisionKindApproval = "approval"
)

// 期限を過ぎたときの扱い（表の CHECK と同じ値）。
const (
	DecisionOnTimeoutWait        = "wait"
	DecisionOnTimeoutRecommended = "recommended"
)

// 出来事の種類（表の CHECK と同じ値）。依頼ごとに 1 行までで、2 行目は一意の索引で拒まれる。
const (
	DecisionActionAnswer   = "answer"
	DecisionActionWithdraw = "withdraw"
)

// 届いた記録の種類（表の CHECK と同じ値）。deliver は回答を届けた記録、expire は答えが無いまま期限が切れたことを届けた記録。
// 期限切れの後に来た回答も届けられるよう、同じ依頼・利用者・セッションでも種類ごとに別の行にする。
const (
	DecisionReceiptDeliver = "deliver"
	DecisionReceiptExpire  = "expire"
)

// DecisionRequest は判断の依頼の変わらない部分と、あれば出来事（回答か取り下げ）。
type DecisionRequest struct {
	ID           int64
	ProjectID    int64
	IssueID      int64 // 止めているイシュー（必須）
	IssueDisplay string
	Kind         string
	Question     string
	Options      []string
	// Stage は承認する段（空は段を持たない。0022 より前の行も空）
	Stage string
	// Recommended は推奨の選択肢の番号
	Recommended int64
	// ApproveChoice は承認に当たる選択肢の番号。HasApproveChoice が false なら値は無い（kind decision と、0022 より前の行）
	ApproveChoice    int64
	HasApproveChoice bool
	Rationale        string
	BlockingSession  string
	OnTimeout        string
	// ExpiresAt は期限（無ければゼロ値）
	ExpiresAt        time.Time
	AnswererUserID   int64 // 答える利用者（必須）
	AnswererLogin    string
	RequesterUserID  int64
	RequesterLogin   string
	RequesterMachine string
	RequesterSession string
	TokenID          int64
	Via              string
	CreatedAt        time.Time
	// Event は回答か取り下げの出来事（まだ無ければ nil。依頼ごとに 1 行まで）
	Event *DecisionRequestEvent
}

// DecisionRequestEvent は回答か取り下げの 1 行。
type DecisionRequestEvent struct {
	ID        int64
	RequestID int64
	ProjectID int64
	Action    string
	// Choice は選んだ選択肢の番号。HasChoice が false なら値は無い（取り下げと、選択肢に無い答えを Note だけで返した回答）
	Choice       int64
	HasChoice    bool
	Note         string
	ActorUserID  int64
	ActorLogin   string
	ActorMachine string
	ActorSession string
	TokenID      int64
	Via          string
	CreatedAt    time.Time
}

// DecisionRequestReceipt は回答を届けた記録の 1 行。Kind は読むときだけ埋まる（足すときは InsertDecisionRequestReceipts の引数で渡す）。
type DecisionRequestReceipt struct {
	RequestID int64
	UserID    int64
	SessionID string // 無ければ空文字
	Kind      string
	CreatedAt time.Time
}

const decisionRequestSelect = `SELECT r.id, r.project_id, r.issue_id, COALESCE(i.display_id, ''), r.kind, r.stage, r.question, r.options,
  r.recommended, r.approve_choice, r.rationale, r.blocking_session, r.on_timeout, r.expires_at, r.answerer_user_id, COALESCE(a.login, ''),
  r.requester_user_id, COALESCE(q.login, ''), r.requester_machine, r.requester_session, COALESCE(r.token_id, 0), r.via, r.created_at,
  e.id, e.action, e.choice, e.note, e.actor_user_id, COALESCE(eu.login, ''), e.actor_machine, e.actor_session, COALESCE(e.token_id, 0), e.via, e.created_at
FROM decision_requests r
LEFT JOIN issues i ON i.id = r.issue_id
LEFT JOIN users a ON a.id = r.answerer_user_id
LEFT JOIN users q ON q.id = r.requester_user_id
LEFT JOIN decision_request_events e ON e.request_id = r.id
LEFT JOIN users eu ON eu.id = e.actor_user_id`

func scanDecisionRequest(row interface{ Scan(...any) error }) (DecisionRequest, error) {
	var r DecisionRequest
	var options []byte
	var expires sql.NullTime
	var approve sql.NullInt64
	var evID, evChoice, evActor, evToken sql.NullInt64
	var evAction, evNote, evActorLogin, evMachine, evSession, evVia sql.NullString
	var evCreated sql.NullTime
	err := row.Scan(&r.ID, &r.ProjectID, &r.IssueID, &r.IssueDisplay, &r.Kind, &r.Stage, &r.Question, &options,
		&r.Recommended, &approve, &r.Rationale, &r.BlockingSession, &r.OnTimeout, &expires, &r.AnswererUserID, &r.AnswererLogin,
		&r.RequesterUserID, &r.RequesterLogin, &r.RequesterMachine, &r.RequesterSession, &r.TokenID, &r.Via, &r.CreatedAt,
		&evID, &evAction, &evChoice, &evNote, &evActor, &evActorLogin, &evMachine, &evSession, &evToken, &evVia, &evCreated)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(options, &r.Options); err != nil {
		return r, err
	}
	r.ExpiresAt = expires.Time
	r.ApproveChoice, r.HasApproveChoice = approve.Int64, approve.Valid
	if evID.Valid {
		r.Event = &DecisionRequestEvent{ID: evID.Int64, RequestID: r.ID, ProjectID: r.ProjectID, Action: evAction.String,
			Choice: evChoice.Int64, HasChoice: evChoice.Valid, Note: evNote.String, ActorUserID: evActor.Int64, ActorLogin: evActorLogin.String,
			ActorMachine: evMachine.String, ActorSession: evSession.String, TokenID: evToken.Int64, Via: evVia.String, CreatedAt: evCreated.Time}
	}
	return r, nil
}

func queryDecisionRequests(ctx context.Context, q execQuerier, query string, args ...any) ([]DecisionRequest, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DecisionRequest{}
	for rows.Next() {
		r, err := scanDecisionRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// InsertDecisionRequest は依頼の変わらない部分を 1 行足し、その id を返す（Event は見ない）。
func InsertDecisionRequest(ctx context.Context, q execQuerier, r DecisionRequest) (int64, error) {
	options := r.Options
	if options == nil {
		options = []string{}
	}
	b, err := json.Marshal(options)
	if err != nil {
		return 0, err
	}
	var expires any
	if !r.ExpiresAt.IsZero() {
		expires = r.ExpiresAt
	}
	var approve any
	if r.HasApproveChoice {
		approve = r.ApproveChoice
	}
	res, err := q.ExecContext(ctx, `INSERT INTO decision_requests (project_id, issue_id, kind, stage, question, options, recommended, approve_choice, rationale,
  blocking_session, on_timeout, expires_at, answerer_user_id, requester_user_id, requester_machine, requester_session, token_id, via, created_at)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ProjectID, r.IssueID, r.Kind, r.Stage, r.Question, string(b), r.Recommended, approve, r.Rationale,
		truncate(r.BlockingSession, 128), r.OnTimeout, expires, r.AnswererUserID, r.RequesterUserID,
		truncate(r.RequesterMachine, 64), truncate(r.RequesterSession, 128), nullID(r.TokenID), r.Via, r.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// InsertDecisionRequestEvent は回答か取り下げを 1 行足し、その id を返す。同じ依頼に 2 行目を足すと一意の索引で拒まれる
// （IsDuplicateKey が true のエラーをそのまま返す。回答と取り下げが競ったときは先に入った 1 行だけが残る）。
// 取り下げに選んだ番号を付けると表の CHECK で拒まれる。
func InsertDecisionRequestEvent(ctx context.Context, q execQuerier, e DecisionRequestEvent) (int64, error) {
	var choice any
	if e.HasChoice {
		choice = e.Choice
	}
	res, err := q.ExecContext(ctx, `INSERT INTO decision_request_events (request_id, project_id, action, choice, note, actor_user_id, actor_machine,
  actor_session, token_id, via, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.RequestID, e.ProjectID, e.Action, choice, e.Note, e.ActorUserID, truncate(e.ActorMachine, 64), truncate(e.ActorSession, 128), nullID(e.TokenID), e.Via, e.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// InsertDecisionRequestReceipts は種類 kind（DecisionReceiptDeliver / DecisionReceiptExpire）の届いた記録を足し、足した件数を返す。
// 同じ行の 2 度目は何も足さない（InsertTimelinePostReceipts と同じ）。種類が違えば同じ依頼・利用者・セッションでも別の行になる。
func InsertDecisionRequestReceipts(ctx context.Context, q execQuerier, kind string, rs []DecisionRequestReceipt) (int64, error) {
	if len(rs) == 0 {
		return 0, nil
	}
	values := make([]string, len(rs))
	vals := make([]any, 0, len(rs)*5)
	for i, r := range rs {
		values[i] = "(?, ?, ?, ?, ?)"
		vals = append(vals, r.RequestID, r.UserID, r.SessionID, kind, r.CreatedAt)
	}
	res, err := q.ExecContext(ctx, "INSERT IGNORE INTO decision_request_receipts (request_id, user_id, session_id, kind, created_at) VALUES "+
		strings.Join(values, ", "), vals...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DecisionRequestReceipts は依頼 1 件の届いた記録を、足した順（時刻・種類・セッションの順）にすべて返す（無ければ空）。
func DecisionRequestReceipts(ctx context.Context, q execQuerier, requestID int64) ([]DecisionRequestReceipt, error) {
	rows, err := q.QueryContext(ctx, `SELECT request_id, user_id, session_id, kind, created_at FROM decision_request_receipts
WHERE request_id = ? ORDER BY created_at, kind, session_id`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DecisionRequestReceipt{}
	for rows.Next() {
		var r DecisionRequestReceipt
		if err := rows.Scan(&r.RequestID, &r.UserID, &r.SessionID, &r.Kind, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DecisionRequestByID はプロジェクトの依頼 1 件を出来事つきで返す（無ければ ErrNotFound）。
func DecisionRequestByID(ctx context.Context, q execQuerier, projectID, id int64) (DecisionRequest, error) {
	return scanDecisionRequest(q.QueryRowContext(ctx, decisionRequestSelect+" WHERE r.project_id = ? AND r.id = ?", projectID, id))
}

// ListDecisionRequests はプロジェクトの依頼を出来事つきで id の順に limit 件まで返す。pendingOnly なら出来事（回答・取り下げ）の
// 無いものだけを返す。期限切れはここでは外さない（読む時点の判定は service が行う）。
func ListDecisionRequests(ctx context.Context, q execQuerier, projectID int64, pendingOnly bool, limit int) ([]DecisionRequest, error) {
	cond := "r.project_id = ?"
	if pendingOnly {
		cond += " AND e.id IS NULL"
	}
	return queryDecisionRequests(ctx, q, decisionRequestSelect+" WHERE "+cond+" ORDER BY r.id LIMIT ?", projectID, limit)
}

// CountPendingDecisionRequests はプロジェクトの出来事（回答・取り下げ）の無い依頼の数を、limit 件を上限にして返す。
// 本文や選択肢を読まないので、件数だけが要る呼び出し（ハブの一覧）が行を流さずに済む。期限切れは外さない（ListDecisionRequests の pendingOnly と同じ）。
func CountPendingDecisionRequests(ctx context.Context, q execQuerier, projectID int64, limit int) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT r.id FROM decision_requests r
LEFT JOIN decision_request_events e ON e.request_id = r.id
WHERE r.project_id = ? AND e.id IS NULL ORDER BY r.id LIMIT ?) t`, projectID, limit).Scan(&n)
	return n, err
}

// DecisionAnswersToDeliver は、利用者のセッションが出した依頼のうち、回答済みでそのセッションへ届けた記録がまだ無いものを
// id の順に limit 件まで返す。届け先は依頼の requester_session と session が一致するものだけ（空文字どうしも一致）。
func DecisionAnswersToDeliver(ctx context.Context, q execQuerier, projectID, userID int64, session string, limit int) ([]DecisionRequest, error) {
	return queryDecisionRequests(ctx, q, decisionRequestSelect+` WHERE r.project_id = ? AND r.requester_user_id = ? AND r.requester_session = ?
  AND e.action = ?
  AND NOT EXISTS (SELECT 1 FROM decision_request_receipts x WHERE x.request_id = r.id AND x.user_id = ? AND x.session_id = ? AND x.kind = ?)
ORDER BY r.id LIMIT ?`, projectID, userID, session, DecisionActionAnswer, userID, session, DecisionReceiptDeliver, limit)
}

// DecisionExpiriesToDeliver は、利用者のセッションが出した依頼のうち、出来事（回答・取り下げ）が無いまま now の時点で期限を過ぎ、
// 期限切れを届けた記録がまだ無いものを id の順に limit 件まで返す。届け先の決め方は DecisionAnswersToDeliver と同じ。
// 期限ちょうどの時刻からを過ぎたと数える（service の判定と同じ）。
func DecisionExpiriesToDeliver(ctx context.Context, q execQuerier, projectID, userID int64, session string, now time.Time, limit int) ([]DecisionRequest, error) {
	return queryDecisionRequests(ctx, q, decisionRequestSelect+` WHERE r.project_id = ? AND r.requester_user_id = ? AND r.requester_session = ?
  AND e.id IS NULL AND r.expires_at IS NOT NULL AND r.expires_at <= ?
  AND NOT EXISTS (SELECT 1 FROM decision_request_receipts x WHERE x.request_id = r.id AND x.user_id = ? AND x.session_id = ? AND x.kind = ?)
ORDER BY r.id LIMIT ?`, projectID, userID, session, now, userID, session, DecisionReceiptExpire, limit)
}

// DecisionWaiting は、返答待ちに数える依頼を (依頼者, 止めているセッション) ごとにまとめた 1 行（在席の状態が使う）。
type DecisionWaiting struct {
	UserID    int64
	UserLogin string
	Session   string // blocking_session（無ければ空文字）
	Count     int
	// Oldest はまとめた依頼のうち最も古い created_at
	Oldest time.Time
	// Machine は依頼に残った端末のラベル（同じセッションの依頼は同じ端末から出るので、値の大きいほうを 1 つ選ぶ）
	Machine string
}

// WaitingDecisionsBySession は、プロジェクトの依頼のうち now の時点で人の返答を待っているものを
// (requester_user_id, blocking_session) ごとにまとめ、最も古い依頼の時刻の順に返す。
// 返答待ちに数えるのは、出来事（回答・取り下げ）が無く、期限が無いか期限前か、期限を過ぎても on_timeout が wait のもの。
// 期限ちょうどの時刻からを過ぎたと数える（domain.DecisionState と同じ）。件数の上限で新しい依頼を落とさないよう、行ではなく集計で返す。
func WaitingDecisionsBySession(ctx context.Context, q execQuerier, projectID int64, now time.Time) ([]DecisionWaiting, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.requester_user_id, COALESCE(u.login, ''), r.blocking_session, COUNT(*), MIN(r.created_at), MAX(r.requester_machine)
FROM decision_requests r LEFT JOIN users u ON u.id = r.requester_user_id
WHERE r.project_id = ?
  AND NOT EXISTS (SELECT 1 FROM decision_request_events e WHERE e.request_id = r.id)
  AND (r.expires_at IS NULL OR r.expires_at > ? OR r.on_timeout = ?)
GROUP BY r.requester_user_id, u.login, r.blocking_session
ORDER BY MIN(r.created_at), r.requester_user_id, r.blocking_session`, projectID, now.UTC(), DecisionOnTimeoutWait)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DecisionWaiting{}
	for rows.Next() {
		var w DecisionWaiting
		var oldest sql.NullTime
		if err := rows.Scan(&w.UserID, &w.UserLogin, &w.Session, &w.Count, &oldest, &w.Machine); err != nil {
			return nil, err
		}
		w.Oldest = oldest.Time
		out = append(out, w)
	}
	return out, rows.Err()
}
