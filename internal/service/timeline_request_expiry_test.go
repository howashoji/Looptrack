package service

import (
	"database/sql"
	"slices"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 依頼の効き目の終わり方のテスト。添えたイシューがクローズしたら依頼は効かなくなり、期限を省いた依頼も既定の期限を持つ。
// 期限を持たずに保存された依頼は、最新の版の時刻から既定の期限で切れる。

// legacyTimelineEvent は期限を持たない出来事を store に直接書く（期限を省けば期限を持たなかったころの依頼の行を作る）。
// id が 0 なら書き込みの行も足す。書き込みの id を返す。
func (e *attachEnv) legacyTimelineEvent(a Actor, id int64, action string, version int64, body string) int64 {
	e.t.Helper()
	var prep func(tx *sql.Tx) error
	if id == 0 {
		b := store.TimelinePost{ProjectID: e.demo.ID, Kind: store.TimelinePostRequest, ToKind: store.MessageToProject, SenderUserID: a.UserID,
			SenderSession: a.SessionID, Via: timelinePostVia(a), CreatedAt: e.s.Now()}
		prep = func(tx *sql.Tx) error {
			var err error
			id, err = store.InsertTimelinePost(e.ctx, tx, b)
			return err
		}
	}
	err := e.s.writeTimelinePostEvent(e.ctx, e.demo, prep, func(tx *sql.Tx) (store.TimelinePostEvent, error) {
		return store.TimelinePostEvent{TimelinePostID: id, Action: action, Version: version, Body: body, ActorUserID: a.UserID,
			ActorSession: a.SessionID, Via: timelinePostVia(a)}, nil
	})
	if err != nil {
		e.t.Fatalf("期限の無い出来事を書く: %v", err)
	}
	return id
}

// 添えたイシューが Done か Canceled になった依頼は、未達・未了解・一覧から外れて released になる。
// 対照: 開いたイシューを添えた依頼は未了解に出続ける。
func TestTimelinePostRequestReleasedByIssue(t *testing.T) {
	e := newAttachEnv(t)
	ed, vi := inSession(e.editor, "sess-ed"), inSession(e.viewer, "sess-vi")
	open, err := e.s.Create(e.ctx, e.editor, e.demo, CreateInput{Title: "開いたまま"}, i18n.JA)
	if err != nil {
		t.Fatal(err)
	}
	done := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostRequest, To: store.MessageToProject, Body: "終わったら外れる依頼", Issue: e.issue.Item.ID})
	canceled := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostRequest, To: store.MessageToProject, Body: "取りやめで外れる依頼", Issue: e.issue2.Item.ID})
	kept := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostRequest, To: store.MessageToProject, Body: "残る依頼", Issue: open.Item.ID})
	all := []int64{done.ID, canceled.ID, kept.ID}
	if p := e.pending(vi, 0); !slices.Equal(timelinePostIDs(p.Unacked), all) || !slices.Equal(timelinePostIDs(p.Undelivered), all) {
		t.Fatalf("前提が崩れています: クローズの前の未了解 %v・未達 %v", timelinePostIDs(p.Unacked), timelinePostIDs(p.Undelivered))
	}
	if _, err := e.s.SetStatus(e.ctx, e.editor, e.demo, e.issue.Row.ID, "Done", "終えました", ""); err != nil {
		t.Fatalf("Done: %v", err)
	}
	if _, err := e.s.SetStatus(e.ctx, e.editor, e.demo, e.issue2.Row.ID, "Canceled", "やめます", ""); err != nil {
		t.Fatalf("Canceled: %v", err)
	}
	p := e.pending(vi, 0)
	if !slices.Equal(timelinePostIDs(p.Unacked), []int64{kept.ID}) || p.UnackedTotal != 1 {
		t.Errorf("クローズの後の未了解: %v（%d 件）。開いたイシューの依頼 %d だけのはず", timelinePostIDs(p.Unacked), p.UnackedTotal, kept.ID)
	}
	if !slices.Equal(timelinePostIDs(p.Undelivered), []int64{kept.ID}) {
		t.Errorf("クローズの後の未達: %v", timelinePostIDs(p.Undelivered))
	}
	if got := e.timelinePostList(vi); !slices.Equal(got, []int64{kept.ID}) {
		t.Errorf("クローズの後の一覧: %v", got)
	}
	for _, id := range []int64{done.ID, canceled.ID} {
		if d, err := e.s.GetTimelinePost(e.ctx, vi, e.demo.Slug, id); err != nil || d.State != TimelinePostReleased {
			t.Errorf("イシューのクローズで解けた依頼 %d の状態: %+v %v", id, d, err)
		}
	}
	if d, err := e.s.GetTimelinePost(e.ctx, vi, e.demo.Slug, kept.ID); err != nil || d.State != TimelinePostActive {
		t.Errorf("対照: 開いたイシューの依頼の状態: %+v %v", d, err)
	}
}

// 添えたイシューがクローズしても、待機と知らせの状態は変わらない（解けるのは依頼だけ）。
func TestTimelinePostIssueCloseKeepsHoldAndInfo(t *testing.T) {
	e := newAttachEnv(t)
	ed, vi := inSession(e.editor, "sess-ed"), inSession(e.viewer, "sess-vi")
	hold := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostHold, To: store.MessageToProject, Body: "待機", Issue: e.issue.Item.ID})
	info := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostInfo, To: store.MessageToProject, Body: "知らせ", Issue: e.issue.Item.ID})
	req := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostRequest, To: store.MessageToProject, Body: "依頼", Issue: e.issue.Item.ID})
	if _, err := e.s.SetStatus(e.ctx, e.editor, e.demo, e.issue.Row.ID, "Done", "終えました", ""); err != nil {
		t.Fatalf("Done: %v", err)
	}
	if got := e.timelinePostList(vi); !slices.Equal(got, []int64{hold.ID, info.ID}) {
		t.Errorf("クローズの後の一覧: %v（待機 %d と知らせ %d は残り、依頼 %d は外れるはず）", got, hold.ID, info.ID, req.ID)
	}
}

// 期限を省いた依頼は出した時点から 7 日の期限を持つ。知らせは期限を持たないまま、待機は 2 時間のまま。
func TestTimelinePostRequestDefaultTTL(t *testing.T) {
	e := newAttachEnv(t)
	base := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	now := base
	e.s.Now = func() time.Time { return now }
	ed, vi := inSession(e.editor, "sess-ed"), inSession(e.viewer, "sess-vi")
	req := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostRequest, To: store.MessageToProject, Body: "期限を省いた依頼"})
	if want := base.Add(DefaultTimelinePostRequestTTL); !req.ExpiresAt.Equal(want) || DefaultTimelinePostRequestTTL != 7*24*time.Hour {
		t.Fatalf("期限を省いた依頼の期限: %v（%v のはず）", req.ExpiresAt, base.Add(7*24*time.Hour))
	}
	short := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostRequest, To: store.MessageToProject, Body: "1 時間の依頼", TTLSeconds: 3600})
	if !short.ExpiresAt.Equal(base.Add(time.Hour)) {
		t.Errorf("対照: 期限を指定した依頼: %v", short.ExpiresAt)
	}
	info := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostInfo, To: store.MessageToProject, Body: "期限の無い知らせ"})
	if !info.ExpiresAt.IsZero() {
		t.Errorf("知らせの期限: %v（期限を持たないはず）", info.ExpiresAt)
	}
	hold := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostHold, To: store.MessageToProject, Body: "待機"})
	if !hold.ExpiresAt.Equal(base.Add(DefaultTimelinePostHoldTTL)) {
		t.Errorf("待機の期限: %v", hold.ExpiresAt)
	}
	upd := e.mustPost(ed, TimelinePostInput{Kind: store.TimelinePostUpdate, Body: "近況"})
	if !upd.ExpiresAt.IsZero() {
		t.Errorf("近況の期限: %v（期限を持たないはず）", upd.ExpiresAt)
	}
	now = base.Add(7*24*time.Hour - time.Second)
	if !slices.Contains(timelinePostIDs(e.pending(vi, 0).Unacked), req.ID) {
		t.Fatalf("対照: 期限の 1 秒前の未了解に依頼が無い")
	}
	now = base.Add(7 * 24 * time.Hour)
	if slices.Contains(timelinePostIDs(e.pending(vi, 0).Unacked), req.ID) {
		t.Errorf("7 日を過ぎた依頼が未了解に残っている")
	}
	if got := e.timelinePostList(vi); !slices.Equal(got, []int64{info.ID}) {
		t.Errorf("7 日後の一覧: %v（知らせ %d だけのはず）", got, info.ID)
	}
}

// 期限を持たずに保存された依頼は、最新の版（最後の投稿か改訂）の時刻から 7 日で切れる。改訂で期限を指定しなければ今から 7 日を付ける。
func TestTimelinePostLegacyRequestExpiry(t *testing.T) {
	e := newAttachEnv(t)
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	now := base
	e.s.Now = func() time.Time { return now }
	ed, vi := inSession(e.editor, "sess-ed"), inSession(e.viewer, "sess-vi")
	plain := e.legacyTimelineEvent(ed, 0, store.TimelinePostActionPost, 1, "期限の無い依頼")
	revised := e.legacyTimelineEvent(ed, 0, store.TimelinePostActionPost, 1, "後で改訂された依頼")
	now = base.Add(3 * 24 * time.Hour)
	e.legacyTimelineEvent(ed, revised, store.TimelinePostActionRevise, 2, "改訂した依頼")
	d, err := e.s.GetTimelinePost(e.ctx, vi, e.demo.Slug, revised)
	if err != nil || !d.ExpiresAt.Equal(now.Add(7*24*time.Hour)) {
		t.Errorf("改訂された旧い依頼の期限: %+v %v（最新の版の時刻 %v から 7 日のはず）", d, err, now)
	}
	now = base.Add(7*24*time.Hour - time.Second)
	if got := timelinePostIDs(e.pending(vi, 0).Unacked); !slices.Equal(got, []int64{plain, revised}) {
		t.Fatalf("対照: 7 日の 1 秒前の未了解: %v", got)
	}
	now = base.Add(7 * 24 * time.Hour)
	if got := timelinePostIDs(e.pending(vi, 0).Unacked); !slices.Equal(got, []int64{revised}) {
		t.Errorf("投稿から 7 日後の未了解: %v（改訂した %d だけが残るはず）", got, revised)
	}
	if d, err := e.s.GetTimelinePost(e.ctx, vi, e.demo.Slug, plain); err != nil || d.State != TimelinePostExpired {
		t.Errorf("7 日を過ぎた旧い依頼の状態: %+v %v", d, err)
	}
	now = base.Add(10*24*time.Hour - time.Second)
	if got := e.timelinePostList(vi); !slices.Equal(got, []int64{revised}) {
		t.Errorf("対照: 改訂から 7 日の 1 秒前の一覧: %v", got)
	}
	now = base.Add(10 * 24 * time.Hour)
	if got := e.timelinePostList(vi); len(got) != 0 {
		t.Errorf("改訂から 7 日後の一覧: %v", got)
	}
	// 本文だけの改訂は、期限の無い旧い依頼に今から 7 日の期限を付ける
	r, err := e.s.ReviseTimelinePost(e.ctx, ed, TimelinePostReviseInput{Project: e.demo.Slug, ID: plain, Body: "改訂し直した依頼"})
	if err != nil || r.State != TimelinePostActive || !r.ExpiresAt.Equal(now.Add(7*24*time.Hour)) {
		t.Errorf("旧い依頼の本文だけの改訂: %+v %v", r, err)
	}
}
