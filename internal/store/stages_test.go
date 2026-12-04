package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/mdformat"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/testutil"
)

// 工程の段階の材料の読み出し（stages.go）を SQL を通る経路で確かめる。

type stagesStore struct {
	t   *testing.T
	ctx context.Context
	db  *sql.DB
	pid int64
	uid int64
	t0  time.Time
	seq int64
}

func newStagesStore(t *testing.T) *stagesStore {
	t.Helper()
	db := testutil.MigratedDB(t)
	ctx := context.Background()
	uid, err := store.CreateUser(ctx, db, "st", "st", "x", "member")
	if err != nil {
		t.Fatal(err)
	}
	pid, err := store.CreateProject(ctx, db, store.Project{Slug: "st", Prefix: "ST", Width: 4, Name: "st"})
	if err != nil {
		t.Fatal(err)
	}
	return &stagesStore{t: t, ctx: ctx, db: db, pid: pid, uid: uid, t0: time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)}
}

func (s *stagesStore) at(min int) time.Time { return s.t0.Add(time.Duration(min) * time.Minute) }

func (s *stagesStore) issue(n int) int64 {
	s.t.Helper()
	doc := &mdformat.Document{Front: []mdformat.Field{{Key: "id", Value: fmt.Sprintf("ST-%04d", n)}, {Key: "status", Value: "Todo"}}, GapNL: 2, TrailNL: 1}
	id, err := store.InsertDocument(s.ctx, s.db, s.pid, n, "x.md", doc, "cli")
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

// status は状態の出来事を足し、その行の ID を返す。
func (s *stagesStore) status(issueID int64, min int, to, via, session string) int64 {
	s.t.Helper()
	if err := store.InsertEvent(s.ctx, s.db, store.Event{ProjectID: s.pid, IssueID: issueID, Kind: "status", SessionID: session,
		Author: store.Author{UserID: s.uid, Via: via, At: s.at(min)}, Detail: map[string]any{"from": "x", "to": to}}); err != nil {
		s.t.Fatal(err)
	}
	var id int64
	if err := s.db.QueryRowContext(s.ctx, "SELECT MAX(id) FROM issue_events").Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

// link は MCP の操作の出来事を、後から届いたスナップショットの会話 session に結ぶ。
func (s *stagesStore) link(eventID int64, session string) {
	s.t.Helper()
	res, err := s.db.ExecContext(s.ctx, `INSERT INTO usage_snapshots (project_id, user_id, client, session_id, conversation_id, trigger_kind, at, dedupe_key)
 VALUES (?, ?, 'claude-code', ?, ?, 'stop', ?, ?)`, s.pid, s.uid, session, session, s.t0, fmt.Sprintf("d-%d", eventID))
	if err != nil {
		s.t.Fatal(err)
	}
	snap, _ := res.LastInsertId()
	if _, err := s.db.ExecContext(s.ctx, "INSERT INTO issue_event_sessions (event_id, user_id, session_id, snapshot_id, linked_at) VALUES (?, ?, ?, ?, ?)",
		eventID, s.uid, session, snap, s.t0); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stagesStore) commit(min int, session, sha string) int64 {
	s.t.Helper()
	s.seq++
	if err := store.InsertTimelineEvent(s.ctx, s.db, store.TimelineEvent{ProjectID: s.pid, Seq: s.seq, Kind: store.TimelineEventCommit, ActorUserID: s.uid,
		ActorSession: session, Detail: map[string]any{"branch": "main", "sha": sha}, Via: "cli", CreatedAt: s.at(min)}); err != nil {
		s.t.Fatal(err)
	}
	var id int64
	if err := s.db.QueryRowContext(s.ctx, "SELECT MAX(id) FROM timeline_events").Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s *stagesStore) linkedCommits(issueID int64) []int64 {
	s.t.Helper()
	spans, err := store.InProgressSpans(s.ctx, s.db, s.pid, []int64{issueID})
	if err != nil {
		s.t.Fatal(err)
	}
	var sessions []string
	for _, sp := range spans {
		sessions = append(sessions, sp.SessionID, sp.LinkedSessionID)
	}
	commits, err := store.SessionCommits(s.ctx, s.db, s.pid, sessions, s.t0)
	if err != nil {
		s.t.Fatal(err)
	}
	var out []int64
	for _, c := range domain.CommitsInSpans(spans, commits) {
		out = append(out, c.EventID)
	}
	return out
}

// ① MCP の着手（session_id は空）は、issue_event_sessions の結びで会話のセッションに差し替わる。結んだ会話のコミットは区間に入り、
// 結ぶ前の値（空）や別の会話のコミットは入らない。対照に、結びの無い MCP の着手では同じ会話のコミットが入らない。
func TestInProgressSpansLinkedSession(t *testing.T) {
	s := newStagesStore(t)
	linked, plain := s.issue(1), s.issue(2)
	ev := s.status(linked, 10, "In Progress", "mcp", "")
	s.link(ev, "conv-1")
	s.status(plain, 10, "In Progress", "mcp", "")

	spans, err := store.InProgressSpans(s.ctx, s.db, s.pid, []int64{linked})
	if err != nil || len(spans) != 1 || spans[0].SessionID != "" || spans[0].LinkedSessionID != "conv-1" || spans[0].StartEventID != ev ||
		spans[0].UserID != s.uid || !spans[0].To.IsZero() {
		t.Fatalf("結んだ区間: %+v %v", spans, err)
	}
	in := s.commit(20, "conv-1", "aaaaaaa")
	s.commit(21, "conv-2", "bbbbbbb")
	if got := s.linkedCommits(linked); len(got) != 1 || got[0] != in {
		t.Errorf("結んだ会話のコミット: %v（期待 %d）", got, in)
	}
	if got := s.linkedCommits(plain); len(got) != 0 {
		t.Errorf("結びの無い MCP の着手にコミットが入った: %v", got)
	}
}

// ② In Progress を 2 回出入りした区間は 2 つに分かれ、間（In Review の間）と 2 回目の出た後のコミットは入らない。
// 起票時の状態（create の status）も区間を開く。
func TestInProgressSpansTwoRounds(t *testing.T) {
	s := newStagesStore(t)
	it := s.issue(1)
	s.status(it, 10, "In Progress", "cli", "sess-a")
	s.status(it, 20, "In Review", "cli", "sess-a")
	s.status(it, 30, "In Progress", "cli", "sess-a")
	s.status(it, 40, "Done", "cli", "sess-a")
	spans, err := store.InProgressSpans(s.ctx, s.db, s.pid, nil)
	if err != nil || len(spans) != 2 {
		t.Fatalf("区間: %+v %v", spans, err)
	}
	if !spans[0].From.Equal(s.at(10)) || !spans[0].To.Equal(s.at(20)) || !spans[1].From.Equal(s.at(30)) || !spans[1].To.Equal(s.at(40)) {
		t.Errorf("区間の端: %+v", spans)
	}
	first := s.commit(15, "sess-a", "1111111")
	s.commit(25, "sess-a", "2222222") // In Review の間
	second := s.commit(35, "sess-a", "3333333")
	s.commit(45, "sess-a", "4444444") // 出た後
	if got := s.linkedCommits(it); len(got) != 2 || got[0] != first || got[1] != second {
		t.Errorf("2 回の区間のコミット: %v（期待 %d・%d）", got, first, second)
	}

	// 起票時に In Progress のイシューは create の出来事で区間が始まる
	created := s.issue(2)
	if err := store.InsertEvent(s.ctx, s.db, store.Event{ProjectID: s.pid, IssueID: created, Kind: "create", SessionID: "sess-c",
		Author: store.Author{UserID: s.uid, Via: "cli", At: s.at(50)}, Detail: map[string]any{"status": "In Progress"}}); err != nil {
		t.Fatal(err)
	}
	spans, err = store.InProgressSpans(s.ctx, s.db, s.pid, []int64{created})
	if err != nil || len(spans) != 1 || spans[0].SessionID != "sess-c" || !spans[0].From.Equal(s.at(50)) {
		t.Errorf("起票時の区間: %+v %v", spans, err)
	}
}
