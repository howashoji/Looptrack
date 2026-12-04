package service

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/internal/usage"
)

// ダッシュボードのグラフとハブのカードが使う集計。数え方はここの 1 か所に置き、画面のハンドラは描くだけにする。
//   - ProjectAttention: 人の対応が要るものの件数（回答待ちの判断の依頼・In Review・未応答のフィードバック）
//   - IssueTrend: 週ごとの起票とクローズと、週の終わりの未クローズの数
//   - DailyTokens: 期間の日ごとのトークン消費（トークンレポートと同じ区間の差分から数える）

// Attention は人の対応が要るものの件数。
type Attention struct {
	// Decisions は受信箱に並ぶ回答待ちの判断の依頼（回答も取り下げも無いもの。期限切れも含む。全員分）
	Decisions int
	// InReview は In Review のイシュー
	InReview int
	// Feedback は未応答のフィードバックのコメント（summary の「外からの反応」と同じ数え方）
	Feedback int
}

// ProjectAttention はプロジェクトの人の対応が要るものを数える。set は呼ぶ側が読んだプロジェクトのイシュー。
// 判断の依頼の数え方は受信箱（DecisionInbox の Mine と Others の合計）と同じにする。読む上限も同じで、超えた分は数えない。
func (s *Service) ProjectAttention(ctx context.Context, p store.Project, set *domain.Set) (Attention, error) {
	var a Attention
	for _, it := range set.Items {
		if it.ID != "" && it.Status == statusInReview {
			a.InReview++
		}
	}
	fb, err := store.PendingFeedbacks(ctx, s.DB, p.ID)
	if err != nil {
		return a, err
	}
	a.Feedback = len(fb)
	// 出来事の無い依頼は期限切れも含めて受信箱に並ぶ（decisionInInbox）ので、行を読まず件数だけを数える。
	// 4 秒ごとのハブの読み込みでも本文を流さない。上限は受信箱と同じ
	n, err := store.CountPendingDecisionRequests(ctx, s.DB, p.ID, maxDecisionInbox)
	if err != nil {
		return a, err // 読めた分（InReview・Feedback）は返す。呼ぶ側は判断の依頼だけを取得できなかったと出せる
	}
	a.Decisions = n
	return a, nil
}

// TrendWeek は週 1 つ（月曜 0:00 から 7 日。現地時刻）の起票とクローズ。Open は週の終わり（今週はいま）の未クローズの数。
type TrendWeek struct {
	Start   time.Time
	Created int
	Closed  int
	Open    int
}

// IssueTrend は now を含む週までの weeks 週の推移を古い順に返す。
// 起票は記録の create、クローズは状態の変更のうち未クローズからクローズ（domain.ClosedStatuses）へのものを数える。
// クローズから戻したものは Closed から引かない（その週にクローズした事実は残る）。
// 未クローズの数は、いまの未クローズの数（set）から週の終わりより後の出来事を巻き戻して求める
// （取り込んだイシューは create の記録を持たないので、前から積み上げると数え損なうため）。
func (s *Service) IssueTrend(ctx context.Context, p store.Project, set *domain.Set, weeks int, now time.Time) ([]TrendWeek, error) {
	if weeks <= 0 {
		return []TrendWeek{}, nil
	}
	loc := s.Loc
	first := BaselineWeekStart(now, loc).AddDate(0, 0, -7*(weeks-1))
	out := make([]TrendWeek, weeks)
	for i := range out {
		out[i].Start = first.AddDate(0, 0, 7*i).UTC()
	}
	ends := make([]time.Time, weeks)
	for i := range ends {
		if i+1 < weeks {
			ends[i] = out[i+1].Start
		} else {
			ends[i] = now.UTC().Add(time.Nanosecond) // 今週はいまの時刻の出来事まで含める
		}
	}
	openNow := 0
	for _, it := range set.Items {
		if it.ID != "" && !it.IsClosed() {
			openNow++
		}
	}
	// いまより後の出来事は今週の数には入れず、いまの未クローズの数（set）に入っている分として巻き戻しにだけ使う。
	// 時計がずれて now より先の時刻で記録された出来事も、set の数には入っている。読まないと過去の週の未クローズの数だけがずれるので、
	// 上限は十分に先（1 年後）に置く。上限は秒より細かくしない（SQLite は時刻を文字列で比べるので、小数の付いた上限ではいまの秒の出来事が外れる）
	events, err := store.BaselineReportEvents(ctx, s.DB, p.ID, now.UTC().Truncate(time.Second).AddDate(1, 0, 0))
	if err != nil {
		return nil, err
	}
	closed := func(st string) bool { return slices.Contains(domain.ClosedStatuses, st) }
	// delta[i] は週 i の終わりより後に起きた、未クローズの数の増減（いまの数から引けば週の終わりの数になる）
	delta := make([]int, weeks)
	for _, e := range events {
		if e.Kind != "create" && e.Kind != "status" {
			continue
		}
		var d struct {
			From   string `json:"from"`
			To     string `json:"to"`
			Status string `json:"status"`
		}
		if len(e.Detail) > 0 {
			_ = json.Unmarshal(e.Detail, &d)
		}
		change := 0 // この出来事で未クローズの数がいくつ増えたか
		switch {
		case e.Kind == "create" && !closed(d.Status):
			change = 1
		case e.Kind == "status" && !closed(d.From) && closed(d.To):
			change = -1
		case e.Kind == "status" && closed(d.From) && !closed(d.To):
			change = 1
		}
		at := e.At.UTC()
		for i := range out {
			if !at.Before(out[i].Start) && at.Before(ends[i]) {
				if e.Kind == "create" {
					out[i].Created++
				} else if change == -1 {
					out[i].Closed++
				}
			}
			if !at.Before(ends[i]) {
				delta[i] += change
			}
		}
	}
	for i := range out {
		out[i].Open = max(openNow-delta[i], 0)
	}
	return out, nil
}

// TokenDay は 1 日（現地時刻の 0:00 から）のトークン消費。
type TokenDay struct {
	Day    time.Time
	Tokens int64
}

// DailyTokens は [from, to) の日ごとのトークン消費を古い順に返す（記録の無い日は 0）。数え方はトークンレポート
// （usage.BuildReport）と同じで、区間の差分を区間の終わりの時刻の日に数え、レポート対象外の会話の区間は数えない。
func (s *Service) DailyTokens(ctx context.Context, p store.Project, from, to time.Time) ([]TokenDay, error) {
	loc := s.Loc
	var out []TokenDay
	index := map[string]int{}
	for d := dayStart(from, loc); d.Before(to); d = d.AddDate(0, 0, 1) {
		index[d.Format("2006-01-02")] = len(out)
		out = append(out, TokenDay{Day: d.UTC()})
	}
	snaps, err := store.UsageForPeriod(ctx, s.DB, p.ID, from, to)
	if err != nil {
		return nil, err
	}
	for _, st := range usage.Stages(snaps, domain.ClosedStatuses) {
		if st.Excluded || !usage.InPeriod(st, from, to) {
			continue
		}
		if i, ok := index[st.Snapshot.At.In(loc).Format("2006-01-02")]; ok {
			out[i].Tokens += st.Delta.Total()
		}
	}
	if out == nil {
		out = []TokenDay{}
	}
	return out, nil
}

// dayStart は t を含む日の 0:00（loc の現地時刻）。
func dayStart(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
}
