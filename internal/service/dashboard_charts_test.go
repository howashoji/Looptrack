package service

import (
	"context"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/testutil"
)

// 推移の週ごとの未クローズの数は、いまの数から週の終わりより後の出来事を巻き戻して求める。
// 時計がずれて、いまより先の時刻で記録された起票があっても、過去の週の数がずれない。
// 対照として、いまの 30 秒後の起票と、いまより前の起票も同じ表に入れる。
func TestIssueTrendReadsEventsAheadOfClock(t *testing.T) {
	db := testutil.SQLiteDB(t)
	ctx := context.Background()
	clock := jst(10, 10, 0)
	s := New(db, func() time.Time { return clock })
	s.Loc = baselineLoc
	pid, err := store.CreateProject(ctx, db, store.Project{Slug: "demo", Prefix: "DEMO", Width: 4, Name: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := store.ProjectByID(ctx, db, pid)
	if err != nil {
		t.Fatal(err)
	}
	uid, err := store.CreateUser(ctx, db, "ed", "ed", "x", "member")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetMember(ctx, db, pid, uid, "editor"); err != nil {
		t.Fatal(err)
	}
	ed := Actor{UserID: uid, Via: "cli", Lang: i18n.JA}
	create := func(title string, at time.Time) {
		t.Helper()
		clock = at
		if _, err := s.Create(ctx, ed, p, CreateInput{Title: title}, i18n.JA); err != nil {
			t.Fatal(err)
		}
	}
	now := jst(18, 12, 0) // 水曜。今週の月曜は 11-16
	create("11-09 の週に起票", jst(10, 10, 0))
	create("いまの 30 秒後に起票", now.Add(30*time.Second))
	create("いまの 2 分後に起票（時計のずれ）", now.Add(2*time.Minute))
	create("いまの 3 日後に起票（時計のずれ）", now.Add(72*time.Hour))
	clock = now

	set, _, err := s.ProjectIssues(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	weeks, err := s.IssueTrend(ctx, p, set, 4, now)
	if err != nil {
		t.Fatal(err)
	}
	// 週は 10-26・11-02・11-09・11-16。未クローズは 4 件あるが、いままでに存在したのは 1 件だけ（残りはいまより後の起票）
	wantOpen := []int{0, 0, 1, 1}
	wantCreated := []int{0, 0, 1, 0} // いまより後の起票は今週の起票に数えない
	if len(weeks) != 4 {
		t.Fatalf("週の数 %d", len(weeks))
	}
	for i, w := range weeks {
		if w.Open != wantOpen[i] || w.Created != wantCreated[i] {
			t.Errorf("週 %s: Open=%d Created=%d（欲しいのは %d・%d）", w.Start.In(baselineLoc).Format("01-02"), w.Open, w.Created, wantOpen[i], wantCreated[i])
		}
	}
}
