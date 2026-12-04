package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
)

// 工程の段階の材料の読み出し（判定は domain の stages.go）。どれも根拠として返すために行の ID を付けて読む。
// detail は MySQL では JSON 型で文字列の形が方言で変わるので、行を読んでから Go で解く。

// inPlaceholders は n 個の値の IN の中身（"?, ?, ?"）。n は 1 以上。
func inPlaceholders(n int) string {
	return "?" + strings.Repeat(", ?", n-1)
}

// StageVerifies はイシュー（issueIDs のどれか）の verify と verify_red（着手時の赤）の記録を、行の ID つきで
// イシューごとに古い順に返す。VerifyRuns と LastVerify は出来事の ID を返さないので、段の根拠にはこちらを使う。
// 一覧で読むときもイシューの数によらず 1 本のクエリで読む。
func StageVerifies(ctx context.Context, q execQuerier, issueIDs []int64) (map[int64][]domain.StageVerify, error) {
	out := map[int64][]domain.StageVerify{}
	if len(issueIDs) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(issueIDs))
	for _, id := range issueIDs {
		args = append(args, id)
	}
	rows, err := q.QueryContext(ctx, `SELECT id, issue_id, kind, at, via, detail FROM issue_events
 WHERE issue_id IN (`+inPlaceholders(len(issueIDs))+`) AND kind IN ('verify', 'verify_red')
 ORDER BY at ASC, id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v domain.StageVerify
		var issueID int64
		var kind string
		var detail []byte
		if err := rows.Scan(&v.EventID, &issueID, &kind, &v.At, &v.Via, &detail); err != nil {
			return nil, err
		}
		var d VerifyDetail
		if err := json.Unmarshal(detail, &d); err != nil {
			return nil, err
		}
		v.Red = kind == "verify_red"
		v.OK, v.Attachments, v.SelfReported = d.OK, len(d.Attachments), d.SelfReported
		for _, r := range d.Results {
			v.Statuses = append(v.Statuses, r.Status)
		}
		out[issueID] = append(out[issueID], v)
	}
	return out, rows.Err()
}

// StageDecisions はイシュー（issueIDs のどれか）に出た判断の依頼のうち、出来事（回答か取り下げ）のあるものを、
// 依頼のイシューごとに出来事の ID の順で返す。Own は立てない（どのイシューにとって自身の依頼かは読む側が決める）。
// 出来事の無い依頼（待ち・期限切れ）は返さない（期限切れは回答の行を作らない）。
func StageDecisions(ctx context.Context, q execQuerier, projectID int64, issueIDs []int64) (map[int64][]domain.StageDecision, error) {
	out := map[int64][]domain.StageDecision{}
	if len(issueIDs) == 0 {
		return out, nil
	}
	args := []any{projectID}
	for _, id := range issueIDs {
		args = append(args, id)
	}
	rows, err := q.QueryContext(ctx, `SELECT r.issue_id, r.kind, r.stage, r.approve_choice, e.id, e.action, e.choice, e.via, e.created_at
FROM decision_requests r
JOIN decision_request_events e ON e.request_id = r.id
WHERE r.project_id = ? AND r.issue_id IN (`+inPlaceholders(len(issueIDs))+`)
ORDER BY e.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d domain.StageDecision
		var issueID int64
		var approve, choice sql.NullInt64
		if err := rows.Scan(&issueID, &d.Kind, &d.Stage, &approve, &d.EventID, &d.Action, &choice, &d.Via, &d.At); err != nil {
			return nil, err
		}
		d.ApproveChoice, d.HasApproveChoice = approve.Int64, approve.Valid
		d.Choice, d.HasChoice = choice.Int64, choice.Valid
		out[issueID] = append(out[issueID], d)
	}
	return out, rows.Err()
}

// InProgressTransitions はプロジェクトのイシューの状態の出来事（status と、起票時の状態を持つ create）を古い順に返す。
// issueIDs が空ならプロジェクトの全イシュー。MCP の操作を後から会話に結んだ値（issue_event_sessions）も付ける
// （InProgressStarters と同じ材料。あちらは今 In Progress のイシューの最後の着手 1 件だけを返すので、区間は組めない）。
func InProgressTransitions(ctx context.Context, q execQuerier, projectID int64, issueIDs []int64) ([]domain.InProgressTransition, error) {
	query := `SELECT e.id, e.issue_id, e.at, e.kind, COALESCE(e.actor_user_id, 0), COALESCE(e.session_id, ''), COALESCE(l.session_id, ''), e.detail
FROM issue_events e
LEFT JOIN issue_event_sessions l ON l.event_id = e.id
WHERE e.project_id = ? AND e.issue_id IS NOT NULL AND e.kind IN ('status', 'create')`
	args := []any{projectID}
	if len(issueIDs) > 0 {
		query += " AND e.issue_id IN (" + inPlaceholders(len(issueIDs)) + ")"
		for _, id := range issueIDs {
			args = append(args, id)
		}
	}
	rows, err := q.QueryContext(ctx, query+" ORDER BY e.at ASC, e.id ASC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.InProgressTransition
	for rows.Next() {
		var t domain.InProgressTransition
		var kind string
		var detail []byte
		if err := rows.Scan(&t.EventID, &t.IssueID, &t.At, &kind, &t.UserID, &t.SessionID, &t.LinkedSessionID, &detail); err != nil {
			return nil, err
		}
		var d struct {
			To     string `json:"to"`
			Status string `json:"status"`
		}
		if len(detail) > 0 && json.Unmarshal(detail, &d) != nil {
			continue // 読めない detail は状態を変えた記録として扱えない
		}
		if kind == "create" {
			if d.Status == "" {
				continue // 起票時の状態の無い create は区間を開きも閉じもしない
			}
			t.ToStatus = d.Status
		} else {
			t.ToStatus = d.To
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// InProgressSpans はプロジェクトのイシュー（issueIDs が空なら全部）の着手の区間を返す（組み立ては domain.InProgressSpans）。
// コミットやほかの出来事を「そのとき誰がどのイシューに着手していたか」で結ぶ読み出しは、これを使う。
func InProgressSpans(ctx context.Context, q execQuerier, projectID int64, issueIDs []int64) ([]domain.InProgressSpan, error) {
	ts, err := InProgressTransitions(ctx, q, projectID, issueIDs)
	if err != nil {
		return nil, err
	}
	return domain.InProgressSpans(ts), nil
}

// SessionCommits はプロジェクトのコミットの出来事（timeline_events の commit）のうち、送ったセッションが sessions のどれかで、
// since 以降に載ったものを古い順に返す。件数だけの行（SHA の無い行）は返さない。
func SessionCommits(ctx context.Context, q execQuerier, projectID int64, sessions []string, since time.Time) ([]domain.StageCommit, error) {
	if len(sessions) == 0 {
		return nil, nil
	}
	args := []any{projectID, TimelineEventCommit, since}
	for _, s := range sessions {
		args = append(args, s)
	}
	rows, err := q.QueryContext(ctx, `SELECT id, actor_user_id, actor_session, via, created_at, detail FROM timeline_events
WHERE project_id = ? AND kind = ? AND created_at >= ? AND actor_session IN (`+inPlaceholders(len(sessions))+`)
ORDER BY created_at ASC, id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.StageCommit
	for rows.Next() {
		var c domain.StageCommit
		var detail []byte
		if err := rows.Scan(&c.EventID, &c.UserID, &c.Session, &c.Via, &c.At, &detail); err != nil {
			return nil, err
		}
		var d struct {
			SHA string `json:"sha"`
		}
		if json.Unmarshal(detail, &d) != nil || d.SHA == "" {
			continue
		}
		c.SHA = d.SHA
		out = append(out, c)
	}
	return out, rows.Err()
}

// BranchCommits はプロジェクトのコミットの出来事（timeline_events の commit）のうち、ブランチ名が branch のものを古い順に返す。
// セッションの無い行と件数だけの行（SHA の無い行）は返さない。事実を「そのブランチにコミットを送ったセッションの着手」で
// イシューに結ぶ読み出しが使う（結ぶ判定は domain.InProgressSpan.Covers）。
func BranchCommits(ctx context.Context, q execQuerier, projectID int64, branch string) ([]domain.StageCommit, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, actor_user_id, actor_session, via, created_at, detail FROM timeline_events
WHERE project_id = ? AND kind = ? AND actor_session <> '' AND JSON_UNQUOTE(JSON_EXTRACT(detail, '$.branch')) = ?
ORDER BY created_at ASC, id ASC`, projectID, TimelineEventCommit, branch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.StageCommit
	for rows.Next() {
		var c domain.StageCommit
		var detail []byte
		if err := rows.Scan(&c.EventID, &c.UserID, &c.Session, &c.Via, &c.At, &detail); err != nil {
			return nil, err
		}
		var d struct {
			SHA string `json:"sha"`
		}
		if json.Unmarshal(detail, &d) != nil || d.SHA == "" {
			continue
		}
		c.SHA = d.SHA
		out = append(out, c)
	}
	return out, rows.Err()
}

// StageVCSEvents はイシュー（issueIDs のどれか）に結んだ PR・CI・マージの事実（issue_vcs_events）を、行の ID つきで
// イシューごとに足した順で返す。一覧で読むときもイシューの数によらず 1 本のクエリで読む。
func StageVCSEvents(ctx context.Context, q execQuerier, projectID int64, issueIDs []int64) (map[int64][]domain.StageVCSFact, error) {
	out := map[int64][]domain.StageVCSFact{}
	if len(issueIDs) == 0 {
		return out, nil
	}
	args := []any{projectID}
	for _, id := range issueIDs {
		args = append(args, id)
	}
	rows, err := q.QueryContext(ctx, `SELECT id, issue_id, kind, head_sha, COALESCE(ci_state, ''), source, via, observed_at FROM issue_vcs_events
WHERE project_id = ? AND issue_id IN (`+inPlaceholders(len(issueIDs))+`)
ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var f domain.StageVCSFact
		var issueID int64
		if err := rows.Scan(&f.EventID, &issueID, &f.Kind, &f.HeadSHA, &f.CIState, &f.Source, &f.Via, &f.ObservedAt); err != nil {
			return nil, err
		}
		out[issueID] = append(out[issueID], f)
	}
	return out, rows.Err()
}
