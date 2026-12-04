package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// PR・CI・マージの事実をイシューに結んだ記録（issue_vcs_events。マイグレーション 0023）。追記専用で、書き換える関数と消す関数は持たない。
// CI のいまの値は読む側が最新の行から引く。事実の正規化（fact_key の作り方）・項目の検査・イシューへの結び付けは service が持つ。
// ここは読み書きの SQL だけを置く。

// 事実の種類（表の CHECK と同じ値）。
const (
	VCSKindPROpen   = "pr_open"
	VCSKindPRMerged = "pr_merged"
	VCSKindPRClosed = "pr_closed"
	VCSKindCI       = "ci"
	VCSKindMerge    = "merge"
)

// CI の結果（表の CHECK と同じ値）。CI でない事実は空（NULL）。
const (
	VCSCIPending = "pending"
	VCSCISuccess = "success"
	VCSCIFailure = "failure"
)

// 出どころ（表の CHECK と同じ値）。
const (
	VCSSourceGH     = "gh"
	VCSSourceGit    = "git"
	VCSSourceManual = "manual"
)

// 結び付けの根拠（表の CHECK と同じ値）。
const (
	VCSLinkBranch        = "branch"
	VCSLinkCommitSession = "commit_session"
	VCSLinkText          = "text"
	VCSLinkExplicit      = "explicit"
)

// VCSEvent は 1 件の事実を 1 件のイシューに結んだ 1 行。
type VCSEvent struct {
	ID           int64
	ProjectID    int64
	IssueID      int64
	IssueDisplay string
	Kind         string
	Host         string
	Repo         string
	// PRNumber は PR の番号（0 は無し。表では NULL）
	PRNumber int64
	// URL は PR の URL（空は無し。表では NULL）
	URL      string
	HeadSHA  string
	MergeSHA string
	// CIState は CI の結果（空は CI でない事実。表では NULL）
	CIState string
	// CIDetail はチェックの名前と結論の JSON（nil は無し。表では NULL）
	CIDetail   json.RawMessage
	Source     string
	LinkBy     string
	ObservedAt time.Time
	// FactKey は正規化した事実の sha256（16 進 64 文字）。同じイシューに同じ値の行は 1 つまで
	FactKey     string
	ActorUserID int64
	ActorLogin  string
	TokenID     int64
	SessionID   string
	Via         string
	CreatedAt   time.Time
}

const vcsEventSelect = `SELECT v.id, v.project_id, v.issue_id, COALESCE(i.display_id, ''), v.kind, v.host, v.repo, v.pr_number, v.url,
  v.head_sha, v.merge_sha, v.ci_state, v.ci_detail, v.source, v.link_by, v.observed_at, v.fact_key, v.actor_user_id, COALESCE(u.login, ''),
  COALESCE(v.token_id, 0), v.session_id, v.via, v.created_at
FROM issue_vcs_events v
LEFT JOIN issues i ON i.id = v.issue_id
LEFT JOIN users u ON u.id = v.actor_user_id`

func scanVCSEvent(row interface{ Scan(...any) error }) (VCSEvent, error) {
	var e VCSEvent
	var pr sql.NullInt64
	var url, ciState sql.NullString
	var detail []byte
	if err := row.Scan(&e.ID, &e.ProjectID, &e.IssueID, &e.IssueDisplay, &e.Kind, &e.Host, &e.Repo, &pr, &url,
		&e.HeadSHA, &e.MergeSHA, &ciState, &detail, &e.Source, &e.LinkBy, &e.ObservedAt, &e.FactKey, &e.ActorUserID, &e.ActorLogin,
		&e.TokenID, &e.SessionID, &e.Via, &e.CreatedAt); err != nil {
		return e, err
	}
	e.PRNumber, e.URL, e.CIState = pr.Int64, url.String, ciState.String
	if detail != nil {
		e.CIDetail = append(json.RawMessage(nil), detail...)
	}
	return e, nil
}

// InsertVCSEvent は事実を 1 行足し、その id と足したかを返す。同じイシューに同じ fact_key の行が既にあれば足さずに、
// 既にある行の id と false を返す（誤りにしない。同じ事実を何度送っても行は増えない）。
// INSERT IGNORE を使わないのは、MySQL でも SQLite でも CHECK の違反まで黙って飛ばすからで、種類などが一覧の外の値なら誤りを返す。
func InsertVCSEvent(ctx context.Context, q execQuerier, e VCSEvent) (int64, bool, error) {
	var pr, url, ciState, detail any
	if e.PRNumber != 0 {
		pr = e.PRNumber
	}
	if e.URL != "" {
		url = e.URL
	}
	if e.CIState != "" {
		ciState = e.CIState
	}
	if e.CIDetail != nil {
		detail = string(e.CIDetail)
	}
	res, err := q.ExecContext(ctx, `INSERT INTO issue_vcs_events (project_id, issue_id, kind, host, repo, pr_number, url, head_sha, merge_sha,
  ci_state, ci_detail, source, link_by, observed_at, fact_key, actor_user_id, token_id, session_id, via, created_at)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ProjectID, e.IssueID, e.Kind, truncate(e.Host, 255), truncate(e.Repo, 255), pr, url, e.HeadSHA, e.MergeSHA,
		ciState, detail, e.Source, e.LinkBy, e.ObservedAt, e.FactKey, e.ActorUserID, nullID(e.TokenID), truncate(e.SessionID, 128), e.Via, e.CreatedAt)
	if err == nil {
		id, err := res.LastInsertId()
		return id, err == nil, err
	}
	if !isDuplicateOn(err, "uk_issue_vcs_events_fact", "issue_vcs_events.issue_id, issue_vcs_events.fact_key") {
		return 0, false, err
	}
	var id int64
	// 施錠する読み取りにする。MySQL の REPEATABLE READ では、同じ取引の先の読み取りで時点が固定され、並行して確定した相手の行が
	// 施錠しない SELECT には見えないため（SQLite では FOR UPDATE を外して読む）
	if err := q.QueryRowContext(ctx, "SELECT id FROM issue_vcs_events WHERE issue_id = ? AND fact_key = ? FOR UPDATE", e.IssueID, e.FactKey).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, ErrNotFound
		}
		return 0, false, err
	}
	return id, false, nil
}

// ListIssueVCSEvents はプロジェクトのイシュー 1 件に結んだ事実を id の順（足した順）に全部返す（無ければ空）。
func ListIssueVCSEvents(ctx context.Context, q execQuerier, projectID, issueID int64) ([]VCSEvent, error) {
	rows, err := q.QueryContext(ctx, vcsEventSelect+" WHERE v.project_id = ? AND v.issue_id = ? ORDER BY v.id", projectID, issueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VCSEvent{}
	for rows.Next() {
		e, err := scanVCSEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
