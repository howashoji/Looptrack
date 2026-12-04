package service

import (
	"context"
	"database/sql"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 在席（DESIGN.md §9-9）。どの利用者のどの端末のセッションが、どのブランチ・イシューで動いているかを参加者に見せる。
// 規則（動いているかの判定・保持・文字の検査・作業ツリーのパスを持たないこと）はこのファイルの 1 か所に置き、REST・Web・summary はここの関数を呼ぶ。
//
// 権限: 参加者全員が読め、書けるのは本人のセッションだけ。行のキーに利用者が入るので、他人のセッション ID を名乗っても他人の行は変えられない。
// 着手中のイシューはクライアントから受け取らない。読むときに着手の記録（store.InProgressStarters）から引くので、全員に見える値を名乗らせずに済み、
// 終えたイシューが次に送るまで残ることもない。

const (
	// PresenceActive は最後に送ってから動いていると見なす長さ。
	PresenceActive = 15 * time.Minute
	// PresenceRetention は最後に送ってから行を残す長さ。
	PresenceRetention = 7 * 24 * time.Hour
	// PresenceStopWindow は最後に送ってから停止として一覧に出す長さ（状態つきの一覧だけが使う。超えた行は出さない）。
	// 夜に止めたセッションを翌朝に見つけられ、保持の長さに収まる値にしてある。
	PresenceStopWindow = 24 * time.Hour
	// maxPresenceRows は 1 回に返すセッションの数（summary は AI の文脈に入るので上限を置く）。
	maxPresenceRows = 50
	// maxPresencePerUser は利用者ごとにプロジェクトで持てる行の数。超えたら自分の古い行から消す
	// （セッション ID はクライアントが名乗る値なので、上限が無いと 1 人が一覧から他人を押し出せる）。
	maxPresencePerUser = 20
)

var (
	presenceAgentRe = regexp.MustCompile(`^[a-z0-9-]{0,32}$`)
	presenceHeadRe  = regexp.MustCompile(`^(?:[0-9a-f]{7,64})?$`)
)

// PresenceInput は hook が送る値。セッションは Actor.SessionID で受け取る。
type PresenceInput struct {
	Project      string
	Agent        string
	MachineLabel string
	Branch       string
	HeadSHA      string
	// Directory は作業ツリーのディレクトリの名前（最後の要素だけ）
	Directory string
	// Start はセッションの開始の印（hook が SessionStart の送信に付ける）。付いた送信だけを取引に包み、タイムラインに開始の出来事を書く。
	// 在席の行が新しくできたかでは決めない（終了の後に遅れて届いた送信や、上限と保持期間で行が消えた後の送信が偽の開始になる）
	Start bool
}

// 在席の状態。返答待ちは判断の依頼の記録から導き、作業中と停止は最後に送った時刻で分ける。
const (
	PresenceStateWorking = "working"
	PresenceStateWaiting = "waiting"
	PresenceStateStopped = "stopped"
)

// PresenceState は動いているセッション 1 本。
type PresenceState struct {
	store.Presence
	// Issues はこのセッションが着手した In Progress のイシュー
	Issues []string
	// Own は要求したセッション自身か
	Own bool
	// State は working・waiting・stopped のどれか
	State string
	// PendingDecisions は返答待ちに数える判断の依頼の件数
	PendingDecisions int
	// WaitingSince は返答待ちの依頼のうち最も古いものを出した時刻（無ければゼロ値）
	WaitingSince time.Time
	// NoPresence は在席の行が無く依頼から作った行か（最後に送った時刻を持たない）
	NoPresence bool
	// Idle は最後に送ってからの長さ（サーバの時計で数える。NoPresence なら 0）
	Idle time.Duration
}

// cleanPresenceText は端末のラベル・ブランチ・ディレクトリの名前を確かめる。viewer も名乗れて summary で他人の AI の文脈に入るので、
// 文として読めない形（domain.PresenceText）だけを受け取り、資格情報も拒む。
func cleanPresenceText(field, v string) (string, error) {
	v = strings.TrimSpace(v)
	if !domain.PresenceText(v) {
		return "", errm(Invalid, "invalid_argument", i18n.M("service.err.presence.format", "field", field))
	}
	return v, checkMessageText(field, v)
}

// presenceSession は要求のセッション ID を確かめる。セッションの無い要求は在席を持たない。
func presenceSession(a Actor) error {
	if a.SessionID == "" {
		return errm(Invalid, "invalid_argument", i18n.M("service.err.presence.no_session"))
	}
	return checkMessageText("session", a.SessionID)
}

// ReportPresence は本人のセッションの在席を書く。役割は問わない（viewer の AI も動いているセッションなので一覧に出す）。
func (s *Service) ReportPresence(ctx context.Context, a Actor, in PresenceInput) error {
	if err := presenceSession(a); err != nil {
		return err
	}
	label, err := cleanPresenceText("machine_label", in.MachineLabel)
	if err != nil {
		return err
	}
	branch, err := cleanPresenceText("branch", in.Branch)
	if err != nil {
		return err
	}
	dir, err := cleanPresenceText("directory", in.Directory)
	if err != nil {
		return err
	}
	if strings.ContainsAny(dir, `/\`) { // 絶対パスを全員に見せない（ディレクトリの名前だけを受け取る）
		return errm(Invalid, "invalid_argument", i18n.M("service.err.presence.directory"))
	}
	agent, head := strings.TrimSpace(in.Agent), strings.TrimSpace(in.HeadSHA)
	if !presenceAgentRe.MatchString(agent) {
		return errm(Invalid, "invalid_argument", i18n.M("service.err.presence.format", "field", "agent"))
	}
	if !presenceHeadRe.MatchString(head) {
		return errm(Invalid, "invalid_argument", i18n.M("service.err.presence.format", "field", "head_sha"))
	}
	u, p, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(in.Project))
	if err != nil {
		return err
	}
	now := s.Now()
	write := func(q store.Queryer) error {
		if err := store.UpsertPresence(ctx, q, store.Presence{ProjectID: p.ID, UserID: u.ID, SessionID: a.SessionID, Agent: agent, MachineLabel: label,
			Branch: branch, HeadSHA: head, Directory: dir, LastSeenAt: now}); err != nil {
			return err
		}
		return store.TrimPresence(ctx, q, p.ID, u.ID, a.SessionID, maxPresencePerUser)
	}
	if !in.Start { // 印の無い送信（古いクライアントと、開始より後の送信）はこれまでどおり取引の外で書く
		return write(s.DB)
	}
	if err := store.EnsureTimelinePostHead(ctx, s.DB, p.ID, now); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if err := write(tx); err != nil {
			return err
		}
		return queueTimeline(tx, timelineSource{Origin: timelineFromSession, Kind: timelineSessionStart, ProjectID: p.ID, UserID: u.ID, Session: a.SessionID,
			Machine: label, TokenID: a.TokenID, Via: a.Via, At: now, Detail: map[string]any{"agent": agent, "branch": branch}})
	})
}

// presenceOwn は行が要求したセッション自身か。種類の違うセッション（MCP の接続 ID と会話の ID）は比べられないので、
// 同じ利用者の行は自分のものと見る（自分のセッションを「ほかのセッション」と決めつけないため）。
func presenceOwn(a Actor, r store.Presence) bool {
	if a.SessionID == "" || r.UserID != a.UserID {
		return false
	}
	return r.SessionID == a.SessionID || CrossPath(a.SessionID, r.SessionID)
}

// presenceIssues は行のセッションが着手したイシューを返す。利用者も比べる（セッション ID はクライアントが名乗る値なので、
// 他人の着手を自分のものとして見せない）。MCP で着手したイシューは会話に結んだ値（LinkedSessionID）で当たる。
func presenceIssues(r store.Presence, starters []store.Starter) []string {
	var out []string
	for _, x := range starters {
		if x.UserID == r.UserID && (x.SessionID == r.SessionID || x.LinkedSessionID == r.SessionID) {
			out = append(out, x.DisplayID)
		}
	}
	return out
}

// fairPresence は利用者ごとに新しい順の順位を付け、順位の小さい行から max 行を選び、新しい順に並べ直す（1 人の行で一覧が埋まらないように）。
func fairPresence(rows []store.Presence, max int) []store.Presence {
	if len(rows) <= max {
		return rows
	}
	seen := map[int64]int{}
	rank := make(map[*store.Presence]int, len(rows))
	picked := make([]*store.Presence, 0, len(rows))
	for i := range rows {
		rank[&rows[i]] = seen[rows[i].UserID]
		seen[rows[i].UserID]++
		picked = append(picked, &rows[i])
	}
	sort.SliceStable(picked, func(i, j int) bool { return rank[picked[i]] < rank[picked[j]] })
	picked = picked[:max]
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].LastSeenAt.After(picked[j].LastSeenAt) })
	out := make([]store.Presence, 0, max)
	for _, p := range picked {
		out = append(out, *p)
	}
	return out
}

// EndPresence は本人のセッションの在席を外す（SessionEnd）。行が無ければ何も消さない。
// 終了はこの送信そのものが印なので、取引に包んでタイムラインに終了の出来事を書く（端末のラベルは消す前の在席から引く）。
func (s *Service) EndPresence(ctx context.Context, a Actor, slug string) error {
	if err := presenceSession(a); err != nil {
		return err
	}
	u, p, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return err
	}
	now := s.Now()
	if err := store.EnsureTimelinePostHead(ctx, s.DB, p.ID, now); err != nil {
		return err
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		label, err := store.PresenceMachineLabel(ctx, tx, p.ID, u.ID, a.SessionID)
		if err != nil {
			return err
		}
		if err := store.DeletePresence(ctx, tx, p.ID, u.ID, a.SessionID); err != nil {
			return err
		}
		return queueTimeline(tx, timelineSource{Origin: timelineFromSession, Kind: timelineSessionEnd, ProjectID: p.ID, UserID: u.ID, Session: a.SessionID,
			Machine: label, TokenID: a.TokenID, Via: a.Via, At: now})
	})
}

// ProjectPresence はプロジェクトで動いているセッション（最後に送ってから PresenceActive 以内）を新しい順に返す（権限は呼ぶ側が確かめた後）。
// 行の範囲は状態に関わらず変えない（タイムラインの宛先と「いま」が同じ範囲を使う）。状態は working か waiting になる。
func (s *Service) ProjectPresence(ctx context.Context, a Actor, p store.Project) ([]PresenceState, error) {
	now := s.Now()
	rows, err := store.ActivePresence(ctx, s.DB, p.ID, now.Add(-PresenceActive))
	if err != nil {
		return nil, err
	}
	rows = fairPresence(rows, maxPresenceRows)
	out := make([]PresenceState, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	starters, err := store.InProgressStarters(ctx, s.DB, p.ID)
	if err != nil {
		return nil, err
	}
	waits, err := s.waitingBySession(ctx, p, now)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out = append(out, presenceStateOf(a, r, starters, waits[presenceKey{r.UserID, r.SessionID}], now))
	}
	return out, nil
}

// presenceKey は依頼と在席を結ぶキー。セッション ID はクライアントが名乗る値なので利用者も比べる（presenceIssues と同じ考え方）。
type presenceKey struct {
	user    int64
	session string
}

// waitingBySession は返答待ちの依頼の集計を利用者とセッションで引ける形にする。
func (s *Service) waitingBySession(ctx context.Context, p store.Project, now time.Time) (map[presenceKey]store.DecisionWaiting, error) {
	list, err := store.WaitingDecisionsBySession(ctx, s.DB, p.ID, now)
	if err != nil {
		return nil, err
	}
	return waitingIndex(list), nil
}

func waitingIndex(list []store.DecisionWaiting) map[presenceKey]store.DecisionWaiting {
	out := make(map[presenceKey]store.DecisionWaiting, len(list))
	for _, w := range list {
		out[presenceKey{w.UserID, w.Session}] = w
	}
	return out
}

// presenceStateOf は在席の行に状態を付ける。返答待ちの依頼が 1 件以上あれば在席の時刻に関わらず waiting
// （人の番であることを先に見せる。動いているかは経過時間で読める）。無ければ PresenceActive 以内で working、超えれば stopped。
func presenceStateOf(a Actor, r store.Presence, starters []store.Starter, w store.DecisionWaiting, now time.Time) PresenceState {
	st := PresenceState{Presence: r, Own: presenceOwn(a, r), Issues: presenceIssues(r, starters), Idle: max(now.Sub(r.LastSeenAt), 0)}
	switch {
	case w.Count > 0:
		st.State, st.PendingDecisions, st.WaitingSince = PresenceStateWaiting, w.Count, w.Oldest
	case !r.LastSeenAt.Before(now.Add(-PresenceActive)):
		st.State = PresenceStateWorking
	default:
		st.State = PresenceStateStopped
	}
	return st
}

// SessionStates はプロジェクトのセッションを状態つきで返す（権限は呼ぶ側が確かめた後。自分のセッションも含む）。
// 出すのは、最後に送ってから PresenceStopWindow 以内の在席と、返答待ちの依頼があるセッション。在席の行が無いセッション
// （MCP の接続 ID で出した依頼や hook の無い AI）は依頼の利用者・端末のラベル・セッションから行を作る。
// 並びは waiting（WaitingSince の古い順）・working（新しい順）・stopped（新しい順）。上限の行数は waiting と working から先に埋め、
// 残りを stopped に使う（停止の行が動いている行を押し出さないため）。
func (s *Service) SessionStates(ctx context.Context, a Actor, p store.Project) ([]PresenceState, error) {
	now := s.Now()
	rows, err := store.ActivePresence(ctx, s.DB, p.ID, now.Add(-PresenceStopWindow))
	if err != nil {
		return nil, err
	}
	waitList, err := store.WaitingDecisionsBySession(ctx, s.DB, p.ID, now)
	if err != nil {
		return nil, err
	}
	starters, err := store.InProgressStarters(ctx, s.DB, p.ID)
	if err != nil {
		return nil, err
	}
	waits := waitingIndex(waitList)
	all := make([]PresenceState, 0, len(rows)+len(waitList))
	seen := map[presenceKey]bool{}
	for _, r := range rows {
		k := presenceKey{r.UserID, r.SessionID}
		seen[k] = true
		all = append(all, presenceStateOf(a, r, starters, waits[k], now))
	}
	for _, w := range waitList { // 停止の期間より前に送った在席か、在席の行が無いセッションの依頼
		k := presenceKey{w.UserID, w.Session}
		if seen[k] {
			continue
		}
		seen[k] = true
		r, ok, err := store.PresenceOf(ctx, s.DB, p.ID, w.UserID, w.Session)
		if err != nil {
			return nil, err
		}
		if ok {
			all = append(all, presenceStateOf(a, r, starters, w, now))
			continue
		}
		r = store.Presence{ProjectID: p.ID, UserID: w.UserID, UserLogin: w.UserLogin, SessionID: w.Session, MachineLabel: w.Machine}
		st := presenceStateOf(a, r, starters, w, now)
		st.NoPresence, st.Idle = true, 0
		all = append(all, st)
	}
	return orderSessionStates(all, maxPresenceRows), nil
}

// orderSessionStates は状態ごとに並べ、waiting と working から先に max 行まで埋める。各段の中では利用者ごとに公平に選ぶ（fairPresence と同じ考え方）。
func orderSessionStates(all []PresenceState, max int) []PresenceState {
	rank := map[string]int{PresenceStateWaiting: 0, PresenceStateWorking: 1, PresenceStateStopped: 2}
	sort.SliceStable(all, func(i, j int) bool {
		x, y := all[i], all[j]
		if rank[x.State] != rank[y.State] {
			return rank[x.State] < rank[y.State]
		}
		if x.State == PresenceStateWaiting && !x.WaitingSince.Equal(y.WaitingSince) {
			return x.WaitingSince.Before(y.WaitingSince)
		}
		return x.LastSeenAt.After(y.LastSeenAt)
	})
	split := 0
	for split < len(all) && all[split].State != PresenceStateStopped {
		split++
	}
	out := fairStates(all[:split], max)
	return append(out, fairStates(all[split:], max-len(out))...)
}

// fairStates は並びを保ったまま、利用者ごとの順位の小さい行から max 行を選ぶ。
func fairStates(rows []PresenceState, max int) []PresenceState {
	if max <= 0 {
		return []PresenceState{}
	}
	if len(rows) <= max {
		return rows
	}
	seen := map[int64]int{}
	idx := make([]int, len(rows))
	rank := make([]int, len(rows))
	for i := range rows {
		idx[i] = i
		rank[i] = seen[rows[i].UserID]
		seen[rows[i].UserID]++
	}
	sort.SliceStable(idx, func(i, j int) bool { return rank[idx[i]] < rank[idx[j]] })
	idx = idx[:max]
	sort.Ints(idx)
	out := make([]PresenceState, 0, max)
	for _, i := range idx {
		out = append(out, rows[i])
	}
	return out
}

// ListSessionStates は参加者にプロジェクトのセッションを状態つきで返す（GET /presence）。
func (s *Service) ListSessionStates(ctx context.Context, a Actor, slug string) ([]PresenceState, store.Project, error) {
	_, p, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return nil, p, err
	}
	list, err := s.SessionStates(ctx, a, p)
	return list, p, err
}

// OtherPresence は ProjectPresence から要求したセッション自身を除く（summary が使う）。
func (s *Service) OtherPresence(ctx context.Context, a Actor, p store.Project) ([]PresenceState, error) {
	all, err := s.ProjectPresence(ctx, a, p)
	if err != nil {
		return nil, err
	}
	out := make([]PresenceState, 0, len(all))
	for _, st := range all {
		if !st.Own {
			out = append(out, st)
		}
	}
	return out, nil
}

// PurgePresence は保持の長さを過ぎた在席を消す（定期の処理）。
func (s *Service) PurgePresence(ctx context.Context) error {
	return store.PurgePresence(ctx, s.DB, s.Now().Add(-PresenceRetention))
}
