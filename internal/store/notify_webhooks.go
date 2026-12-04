package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// 判断の依頼を人に知らせる Webhook の送り先（利用者ごとに 1 つ）と、送った結果の記録（マイグレーション 0025）。
// 送り先の検査（https・host）と送る処理は service の 1 か所に置き、ここは行の読み書きだけを持つ。

// 送った結果の status。
const (
	DecisionNotificationSent   = "sent"
	DecisionNotificationFailed = "failed"
)

// DecisionNotification は送った結果の 1 行。
type DecisionNotification struct {
	ID        int64
	RequestID int64
	UserID    int64
	Host      string
	Status    string
	Detail    string
	CreatedAt time.Time
}

// NotifyWebhookURL は利用者の送り先を返す。設定が無ければ空文字と nil。
func NotifyWebhookURL(ctx context.Context, q execQuerier, userID int64) (string, error) {
	var u string
	err := q.QueryRowContext(ctx, "SELECT url FROM user_notify_webhooks WHERE user_id = ?", userID).Scan(&u)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return u, err
}

// SetNotifyWebhookURL は利用者の送り先を保存する。空文字なら行を消して「設定なし」に戻す（空文字のままは保存しない）。
func SetNotifyWebhookURL(ctx context.Context, q execQuerier, userID int64, url string, now time.Time) error {
	if url == "" {
		_, err := q.ExecContext(ctx, "DELETE FROM user_notify_webhooks WHERE user_id = ?", userID)
		return err
	}
	_, err := q.ExecContext(ctx, `INSERT INTO user_notify_webhooks (user_id, url, updated_at) VALUES (?, ?, ?)
ON DUPLICATE KEY UPDATE url = VALUES(url), updated_at = VALUES(updated_at)`, userID, url, now)
	return err
}

// InsertDecisionNotification は送った結果を 1 行足す。同じ依頼と利用者の組の 2 度目は足さず false を返す。
func InsertDecisionNotification(ctx context.Context, q execQuerier, n DecisionNotification) (bool, error) {
	res, err := q.ExecContext(ctx, `INSERT IGNORE INTO decision_notifications (request_id, user_id, host, status, detail, created_at)
VALUES (?, ?, ?, ?, ?, ?)`, n.RequestID, n.UserID, truncate(n.Host, 255), n.Status, truncate(n.Detail, 255), n.CreatedAt)
	if err != nil {
		return false, err
	}
	c, err := res.RowsAffected()
	return c > 0, err
}

// LatestDecisionNotification は利用者に送った結果のうち最新の 1 行を返す。無ければ ErrNotFound。
func LatestDecisionNotification(ctx context.Context, q execQuerier, userID int64) (DecisionNotification, error) {
	var n DecisionNotification
	err := q.QueryRowContext(ctx, `SELECT id, request_id, user_id, host, status, detail, created_at FROM decision_notifications
WHERE user_id = ? ORDER BY id DESC LIMIT 1`, userID).Scan(&n.ID, &n.RequestID, &n.UserID, &n.Host, &n.Status, &n.Detail, &n.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return n, ErrNotFound
	}
	return n, err
}

// DecisionNotificationsOf は依頼 1 件の送った結果をすべて返す（テストと調べ物のため）。
func DecisionNotificationsOf(ctx context.Context, q execQuerier, requestID int64) ([]DecisionNotification, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, request_id, user_id, host, status, detail, created_at FROM decision_notifications
WHERE request_id = ? ORDER BY id`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DecisionNotification
	for rows.Next() {
		var n DecisionNotification
		if err := rows.Scan(&n.ID, &n.RequestID, &n.UserID, &n.Host, &n.Status, &n.Detail, &n.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}
