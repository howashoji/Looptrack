package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/migrations"
)

// seedDecisions は、プロジェクトに依頼を total 件入れる。うち open 件だけが未回答で、残りは回答済み。
func seedDecisions(t *testing.T, f *decisionFixture, total, open int) {
	t.Helper()
	tx, err := f.db.BeginTx(f.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < total; i++ {
		res, err := tx.ExecContext(f.ctx, `INSERT INTO decision_requests (project_id, issue_id, kind, question, options, recommended, rationale, blocking_session,
on_timeout, answerer_user_id, requester_user_id, via, created_at) VALUES (?, ?, 'decision', 'q', '["A","B"]', 1, 'r', ?, 'wait', ?, ?, 'cli', ?)`,
			f.pid, f.issueID, fmt.Sprintf("s%d", i%5), f.answerer, f.requester, f.now.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if i < total-open {
			id, _ := res.LastInsertId()
			if _, err := tx.ExecContext(f.ctx, `INSERT INTO decision_request_events (request_id, project_id, action, choice, note, actor_user_id, via, created_at)
VALUES (?, ?, 'answer', 0, '', ?, 'web', ?)`, id, f.pid, f.answerer, f.now.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// TestWaitingDecisionsPlanSQLite は、集計の問い合わせの実行計画で、依頼の表がプロジェクトの索引で引かれ、
// 出来事の表が依頼ごとに一意の索引で引かれることを確かめる。未回答だけを引く索引は無いので、依頼の表はプロジェクトの全行をなめる。
func TestWaitingDecisionsPlanSQLite(t *testing.T) {
	db, _ := sqliteTestDB(t)
	if _, err := Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	f := newDecisionFixture(t, db)
	seedDecisions(t, f, 50, 3)
	rows, err := db.QueryContext(f.ctx, `EXPLAIN QUERY PLAN SELECT r.requester_user_id, COALESCE(u.login, ''), r.blocking_session, COUNT(*), MIN(r.created_at), MAX(r.requester_machine)
FROM decision_requests r LEFT JOIN users u ON u.id = r.requester_user_id
WHERE r.project_id = ?
  AND NOT EXISTS (SELECT 1 FROM decision_request_events e WHERE e.request_id = r.id)
  AND (r.expires_at IS NULL OR r.expires_at > ? OR r.on_timeout = ?)
GROUP BY r.requester_user_id, u.login, r.blocking_session
ORDER BY MIN(r.created_at), r.requester_user_id, r.blocking_session`, f.pid, f.now.UTC(), DecisionOnTimeoutWait)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	all := strings.Join(plan, "\n")
	t.Log("\n" + all)
	if !strings.Contains(all, "k_decision_requests") {
		t.Fatalf("前提が崩れています: 依頼の表が索引で引かれていない\n%s", all)
	}
	if strings.Contains(all, "SCAN e") || strings.Contains(all, "SCAN decision_request_events") {
		t.Fatalf("出来事の表を全件なめています\n%s", all)
	}
}

// TestWaitingDecisionsScaleSQLite は、回答済みの依頼が増えても未回答の集計が変わらないことを確かめ、件数ごとの所要時間を記録する。
func TestWaitingDecisionsScaleSQLite(t *testing.T) {
	for _, n := range []int{100, 1000, 10000} {
		db, _ := sqliteTestDB(t)
		if _, err := Migrate(context.Background(), db, migrations.FS); err != nil {
			t.Fatal(err)
		}
		f := newDecisionFixture(t, db)
		seedDecisions(t, f, n, 3)
		const reps = 20
		start := time.Now()
		var got []DecisionWaiting
		for i := 0; i < reps; i++ {
			var err error
			if got, err = WaitingDecisionsBySession(f.ctx, db, f.pid, f.now.Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
		per := time.Since(start) / reps
		total := 0
		for _, w := range got {
			total += w.Count
		}
		if total != 3 {
			t.Fatalf("n=%d: 未回答の合計 = %d, want 3", n, total)
		}
		t.Logf("依頼 %d 件（未回答 3 件）: 1 回 %v", n, per)
	}
}
