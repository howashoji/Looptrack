package service

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

func errTimelinePostNotFound(id int64) *Error {
	return errm(NotFound, "not_found", i18n.M("service.err.timeline.not_found", "id", id))
}

// timelinePostKindOrder は並べる順（待機・依頼・知らせ）。
func timelinePostKindOrder(kind string) int {
	switch kind {
	case store.TimelinePostHold:
		return 0
	case store.TimelinePostRequest:
		return 1
	}
	return 2
}

func sortTimelinePosts(vs []TimelinePostView) {
	sort.SliceStable(vs, func(i, j int) bool {
		if a, b := timelinePostKindOrder(vs[i].Kind), timelinePostKindOrder(vs[j].Kind); a != b {
			return a < b
		}
		return vs[i].LastSeq < vs[j].LastSeq
	})
}

// timelineAddressee は宛先に当たるかを決める側の 1 本（読み手か、到達の状況の行）。Issues・Branches・Machines は読む時点で解決する宛先の材料で、
// Issues は着手の記録でそのセッションが着手した In Progress のイシュー（表示の ID）、Branches と Machines は在席で名乗った値。
// SessionID が空の読み手は持ち主として、その利用者のセッション全部の値を持つ（連絡の未読と同じ）。
type timelineAddressee struct {
	UserID    int64
	SessionID string
	Issues    map[string]bool
	Branches  map[string]bool
	Machines  map[string]bool
}

// timelinePostHits は宛先に当たるか。規則はここだけに置き、読み手の「自分に効く」と到達の状況の行の両方がこれを呼ぶ。
// session が空なら、そのセッションの無い読み手は持ち主として別のセッション宛ても見る（連絡の未読と同じ）。
func timelinePostHits(b store.TimelinePost, w timelineAddressee) bool {
	switch b.ToKind {
	case store.MessageToProject, store.TimelineToOthers: // 自分以外は、出したセッションを外す（timelinePostApplies）のが project と同じ
		return true
	case store.MessageToUser:
		return b.ToUserID == w.UserID
	case store.MessageToSession:
		return b.ToUserID == w.UserID && (w.SessionID == "" || b.ToSession == w.SessionID)
	case store.TimelineToIssue:
		return b.ToIssueDisplay != "" && w.Issues[b.ToIssueDisplay]
	case store.TimelineToBranch:
		return b.ToLabel != "" && w.Branches[b.ToLabel]
	case store.TimelineToMachine:
		return b.ToLabel != "" && w.Machines[b.ToLabel]
	}
	return false
}

// timelinePostOwn は w が書き込みを出したセッションか（出したセッション自身には効かせない）。
func timelinePostOwn(b store.TimelinePost, userID int64, session string) bool {
	return b.SenderUserID == userID && b.SenderSession == session
}

// timelinePostApplies は読み手のセッションに効くか（宛先に当たり、自分のセッションが出したものでない）。
func timelinePostApplies(b store.TimelinePost, w timelineAddressee) bool {
	return !timelinePostOwn(b, w.UserID, w.SessionID) && timelinePostHits(b, w)
}

// timelineResolved は読む時点で解決する宛先か。
func timelineResolved(kind string) bool { return slices.Contains(store.TimelineResolvedTargets, kind) }

// startersOf は着手の記録のうち、利用者のセッションが着手したイシュー（表示の ID）を返す。session が空なら利用者の全部。
// MCP で着手したイシューは会話に結んだ値（LinkedSessionID）でも当たる（在席の着手中のイシューと同じ判定・presenceIssues）。
func startersOf(starters []store.Starter, userID int64, session string) map[string]bool {
	out := map[string]bool{}
	for _, x := range starters {
		if x.UserID == userID && (session == "" || x.SessionID == session || x.LinkedSessionID == session) {
			out[x.DisplayID] = true
		}
	}
	return out
}

// presenceWho は在席の 1 行を、宛先に当たるかを決める側にする。
func presenceWho(r store.Presence, starters []store.Starter) timelineAddressee {
	return timelineAddressee{UserID: r.UserID, SessionID: r.SessionID, Issues: startersOf(starters, r.UserID, r.SessionID),
		Branches: labelSet(r.Branch), Machines: labelSet(r.MachineLabel)}
}

func labelSet(vs ...string) map[string]bool {
	out := map[string]bool{}
	for _, v := range vs {
		if v != "" {
			out[v] = true
		}
	}
	return out
}

// timelineReaderOf は読み手のセッションを、宛先に当たるかを決める側にする。need が偽なら（読む時点で解決する宛先が 1 件も無ければ）
// 着手の記録と在席を引かない。在席は最後に名乗った値を使う（動いているかは問わない。読んでいる本人は動いている）。
// セッションの無い読み手は持ち主として、その利用者の動いているセッションの値を全部持つ。
func (s *Service) timelineReaderOf(ctx context.Context, a Actor, p store.Project, need bool) (timelineAddressee, error) {
	w := timelineAddressee{UserID: a.UserID, SessionID: a.SessionID}
	if !need {
		return w, nil
	}
	starters, err := store.InProgressStarters(ctx, s.DB, p.ID)
	if err != nil {
		return w, err
	}
	w.Issues = startersOf(starters, a.UserID, a.SessionID)
	w.Branches, w.Machines = map[string]bool{}, map[string]bool{}
	if a.SessionID != "" {
		r, ok, err := store.PresenceOf(ctx, s.DB, p.ID, a.UserID, a.SessionID)
		if err != nil {
			return w, err
		}
		if ok {
			w.Branches, w.Machines = labelSet(r.Branch), labelSet(r.MachineLabel)
		}
		return w, nil
	}
	rows, err := store.ActivePresence(ctx, s.DB, p.ID, s.Now().Add(-PresenceActive))
	if err != nil {
		return w, err
	}
	for _, r := range rows {
		if r.UserID == a.UserID {
			maps.Copy(w.Branches, labelSet(r.Branch))
			maps.Copy(w.Machines, labelSet(r.MachineLabel))
		}
	}
	return w, nil
}

// timelinePostReleased は解除の条件を満たしたか（待機の解除の条件のイシューが Done か Canceled・添えた占有が返ったか切れたか取り直されたか、
// 依頼に添えたイシューが Done か Canceled）。依頼に添えるイシューは頼んだ作業そのものなので、それが閉じれば依頼も役目を終える。
// 待機と知らせに添えたイシューはコメントを残す先にすぎないので、解除の条件にしない。
func timelinePostReleased(b store.TimelinePost, now time.Time) bool {
	if b.Kind == store.TimelinePostRequest && b.IssueID != 0 && slices.Contains(domain.ClosedStatuses, b.IssueStatus) {
		return true
	}
	if b.ReleaseIssueID != 0 && slices.Contains(domain.ClosedStatuses, b.ReleaseIssueStatus) {
		return true
	}
	if b.ReleaseLease != "" {
		return b.LeaseHolderUserID == 0 || !b.LeaseAcquiredAt.Equal(b.ReleaseLeaseAcquiredAt) || !now.Before(b.LeaseExpiresAt)
	}
	return false
}

// timelinePostView は書き込みと出来事（番号の順）から、読む時点の状態を組み立てる。
func timelinePostView(b store.TimelinePost, events []store.TimelinePostEvent, slug string, w timelineAddressee, marks store.TimelinePostMarks, now time.Time) TimelinePostView {
	v := TimelinePostView{TimelinePost: b, ProjectSlug: slug, SameUser: b.SenderUserID == w.UserID, AppliesToMe: timelinePostApplies(b, w),
		Received: marks.Received, Acked: marks.Acked}
	withdrawn := false
	var contentAt time.Time
	for _, e := range events {
		v.LastVersion, v.LastSeq, v.UpdatedAt = e.Version, e.Seq, e.CreatedAt
		if e.Action == store.TimelinePostActionWithdraw {
			withdrawn, v.WithdrawReason, v.WithdrawnBy = true, e.Reason, e.ActorLogin
			continue
		}
		v.Version, v.Body, v.ExpiresAt, v.Author = e.Version, e.Body, e.ExpiresAt, e.ActorLogin
		contentAt = e.CreatedAt
	}
	if b.Kind == store.TimelinePostRequest && v.ExpiresAt.IsZero() && !contentAt.IsZero() {
		// 期限を持たずに保存された旧い依頼は、最新の版の時刻から既定の期限を持つものとして扱う（行は書き換えない）
		v.ExpiresAt = contentAt.Add(DefaultTimelinePostRequestTTL)
	}
	switch {
	case withdrawn:
		v.State = TimelinePostWithdrawn
	case timelinePostReleased(b, now):
		v.State = TimelinePostReleased
	case !v.ExpiresAt.IsZero() && !now.Before(v.ExpiresAt):
		v.State = TimelinePostExpired
	default:
		v.State = TimelinePostActive
	}
	return v
}

// timelinePostViews は読み手が読める書き込みの、読む時点の状態を id の順に返す。id が 0 でなければその 1 件だけを見る。
func (s *Service) timelinePostViews(ctx context.Context, a Actor, p store.Project, id int64) ([]TimelinePostView, error) {
	since, err := s.messageSince(ctx)
	if err != nil {
		return nil, err
	}
	now := s.Now()
	bs, err := store.ReadableTimelinePosts(ctx, s.DB, p.ID, a.UserID, since, now, id)
	if err != nil || len(bs) == 0 {
		return nil, err
	}
	evs, err := store.ReadableTimelinePostEvents(ctx, s.DB, p.ID, a.UserID, since, now, id)
	if err != nil {
		return nil, err
	}
	byID := map[int64][]store.TimelinePostEvent{}
	for _, e := range evs {
		byID[e.TimelinePostID] = append(byID[e.TimelinePostID], e)
	}
	marks, err := store.TimelinePostMarksOf(ctx, s.DB, p.ID, a.UserID, a.SessionID)
	if err != nil {
		return nil, err
	}
	w, err := s.timelineReaderOf(ctx, a, p, slices.ContainsFunc(bs, func(b store.TimelinePost) bool { return timelineResolved(b.ToKind) }))
	if err != nil {
		return nil, err
	}
	out := make([]TimelinePostView, 0, len(bs))
	for _, b := range bs {
		if len(byID[b.ID]) == 0 { // 出来事の無い行（投稿の取引の外で見えることは無いが、念のため出さない）
			continue
		}
		if id == 0 && b.Kind == store.TimelinePostUpdate { // 近況は効き続ける書き込みではないので、一覧・未達・軽い確認・件数に入れない
			continue
		}
		out = append(out, timelinePostView(b, byID[b.ID], p.Slug, w, marks[b.ID], now))
	}
	return out, nil
}

// timelinePostOne は読み手が読める書き込み 1 件を返す（読めなければ 404）。
func (s *Service) timelinePostOne(ctx context.Context, a Actor, p store.Project, id int64) (TimelinePostView, error) {
	vs, err := s.timelinePostViews(ctx, a, p, id)
	if err != nil {
		return TimelinePostView{}, err
	}
	if len(vs) == 0 {
		return TimelinePostView{}, errTimelinePostNotFound(id)
	}
	return vs[0], nil
}

// timelinePostBetweenReads はテストだけが設定する。timelinePostSeqThen が通し番号を読んだ後、書き込みを読む前に呼ぶ
// （その間に確定した投稿を差し込み、読む順を壊すとテストが落ちるようにする）。
var timelinePostBetweenReads func()

// timelinePostSeqThen はプロジェクトの最後の通し番号を先に読み、その後で read を呼ぶ。通し番号を返す読みはすべてこれを通す。
// 逆の順で読むと、2 つの読みの間に確定した投稿が結果に入らないのに通し番号には数えられ、手元の通し番号と比べる軽い確認が
// その投稿を読み飛ばす。先に読めば、古い通し番号を返しても次の確認でもう 1 回取りに行くだけで済む。
func (s *Service) timelinePostSeqThen(ctx context.Context, p store.Project, read func() error) (int64, error) {
	seq, err := store.TimelinePostHeadSeq(ctx, s.DB, p.ID)
	if err != nil {
		return 0, err
	}
	if timelinePostBetweenReads != nil {
		timelinePostBetweenReads()
	}
	return seq, read()
}

// timelinePostTTL は秒の指定を期限の長さにする。0 は「指定なし」で 0 を返す（既定を当てるかは呼ぶ側が決める）。負と上限超えは拒む。
func timelinePostTTL(seconds int64) (time.Duration, error) {
	if seconds < 0 || seconds > int64(MaxTimelinePostTTL/time.Second) {
		return 0, errm(Invalid, "invalid_argument", i18n.M("service.err.timeline.ttl", "max", int64(MaxTimelinePostTTL/time.Second)))
	}
	return time.Duration(seconds) * time.Second, nil
}

// timelinePostLabel は端末のラベルと、記録に残す要求のセッションを確かめる（どちらも相手に見える。連絡と同じ検査）。
func timelinePostLabel(a Actor, v string) (string, error) {
	label, err := cleanTranscriptLabel("machine_label", v)
	if err != nil {
		return "", err
	}
	if err := checkMessageText("machine_label", label); err != nil {
		return "", err
	}
	return label, checkMessageText("sender_session", a.SessionID)
}

// cleanTimelinePostReason は取り下げの理由を確かめる（任意・1 行・200 文字まで・資格情報を含まない）。理由には入力の値を載せない。
func cleanTimelinePostReason(v string) (string, error) {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > maxTimelinePostReason {
		return "", errm(Invalid, "invalid_argument", i18n.M("service.err.timeline.reason", "max", maxTimelinePostReason))
	}
	return v, checkMessageText("reason", v)
}

func timelinePostVia(a Actor) string {
	if a.Via == "" {
		return "api"
	}
	return a.Via
}

// writeTimelinePostEvent は投稿の出来事を書く。fn は取引の最後に通し番号の行を握った後で呼ばれ、書く出来事を返す（ここで前の出来事を読み直す）。
// 通し番号の行を握っている間は同じプロジェクトのほかの出来事が割り込まない。握るまでに確定した出来事は普通の読みでは見えない
// （取引の最初の SELECT でスナップショットが決まる）ので、fn はロックつきの読み（store.TimelinePostEventsOf）で前の出来事を読む。
// prep は取引の中で通し番号より前に行う書き込み（投稿の変わらない部分の行）で、nil でよい。
func (s *Service) writeTimelinePostEvent(ctx context.Context, p store.Project, prep func(tx *sql.Tx) error, fn func(tx *sql.Tx) (store.TimelinePostEvent, error)) error {
	if err := store.EnsureTimelinePostHead(ctx, s.DB, p.ID, s.Now()); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := checkProjectActive(ctx, tx, p); err != nil {
			return err
		}
		if prep != nil {
			if err := prep(tx); err != nil {
				return err
			}
		}
		return queueTimeline(tx, timelineSource{Origin: timelineFromPost, ProjectID: p.ID, post: func(tx *sql.Tx, seq int64, now time.Time) error {
			e, err := fn(tx)
			if err != nil {
				return err
			}
			e.ProjectID, e.Seq, e.CreatedAt = p.ID, seq, now
			return store.InsertTimelinePostEvent(ctx, tx, e)
		}})
	})
}

// checkTimelineUpdate は近況（update）だけの規則を確かめる。宛先は全員だけ（省けば全員）・本文は 500 文字まで・
// 期限と解除の条件は持たない。本文の文字と資格情報の検査はほかの種類と同じ checkMessageBody が掛ける。
func checkTimelineUpdate(in *TimelinePostInput) error {
	if strings.TrimSpace(in.To) == "" {
		in.To = store.MessageToProject
	}
	if strings.TrimSpace(in.To) != store.MessageToProject {
		return errm(Invalid, "invalid_argument", i18n.M("service.err.timeline.update_to"))
	}
	if utf8.RuneCountInString(in.Body) > maxTimelineUpdateBody {
		return errm(Rejected, "message_too_large", i18n.M("service.err.timeline.update_too_long", "max", maxTimelineUpdateBody))
	}
	if in.TTLSeconds != 0 || strings.TrimSpace(in.ReleaseIssue) != "" || strings.TrimSpace(in.ReleaseLease) != "" {
		return errm(Invalid, "invalid_argument", i18n.M("service.err.timeline.update_no_expiry"))
	}
	return nil
}

// checkTimelineTo は宛先の種類と値を確かめ、宛先の種類を返す。project・user・session は連絡と同じ検査（checkMessageTo）。
// issue・branch・machine・others は依頼と待機だけが取り、値は在席と同じ文字の検査を掛ける（ブランチと端末のラベルは在席の値と比べるため）。
// 値はその種類の欄だけに入れる（ほかの欄が入っていたら拒む）。in の ToIssue・ToBranch・ToMachine は整えた値に書き換える。
func checkTimelineTo(kind string, in *TimelinePostInput) (string, error) {
	to := strings.TrimSpace(in.To)
	in.ToIssue, in.ToBranch, in.ToMachine = strings.TrimSpace(in.ToIssue), strings.TrimSpace(in.ToBranch), strings.TrimSpace(in.ToMachine)
	resolved := timelineResolved(to)
	if !resolved {
		if in.ToIssue != "" || in.ToBranch != "" || in.ToMachine != "" {
			return "", errm(Invalid, "invalid_argument", i18n.M("service.err.timeline.to_value_mismatch"))
		}
		if !slices.Contains([]string{store.MessageToProject, store.MessageToUser, store.MessageToSession}, to) {
			return "", errm(Invalid, "invalid_argument", i18n.M("service.err.timeline.to"))
		}
		return checkMessageTo(in.To, in.User, in.Session)
	}
	if kind != store.TimelinePostRequest && kind != store.TimelinePostHold {
		return "", errm(Invalid, "invalid_argument", i18n.M("service.err.timeline.to_resolved_kind", "to", to))
	}
	if strings.TrimSpace(in.User) != "" || strings.TrimSpace(in.Session) != "" {
		return "", errm(Invalid, "invalid_argument", i18n.M("service.err.timeline.to_value_mismatch"))
	}
	want := map[string]string{store.TimelineToIssue: in.ToIssue, store.TimelineToBranch: in.ToBranch, store.TimelineToMachine: in.ToMachine}
	for k, v := range want {
		if (k == to) != (v != "") {
			return "", errm(Invalid, "invalid_argument", i18n.M("service.err.timeline.to_value_mismatch"))
		}
	}
	switch to {
	case store.TimelineToBranch:
		v, err := cleanPresenceText("to_branch", in.ToBranch)
		in.ToBranch = v
		return to, err
	case store.TimelineToMachine:
		v, err := cleanPresenceText("to_machine", in.ToMachine)
		in.ToMachine = v
		return to, err
	}
	return to, nil
}
