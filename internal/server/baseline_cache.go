package server

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// 基準値の集計はプロジェクトの全期間のスナップショットを読むので、表示のたびに回すと重い。
// ダッシュボードの画面はここに短く持った結果を読む。REST の /baseline は期間を指定できるので、これを通さず毎回集計する。

// baselineCacheTTL は集計の結果を持つ長さ。
const baselineCacheTTL = 10 * time.Minute

type baselineCacheKey struct {
	project  int64
	from, to int64 // UnixNano（時間帯と単調時計の差で別のキーにならないように）
}

type baselineCacheEntry struct {
	rep *service.BaselineReport
	at  time.Time
}

// baselineCache はプロジェクトと期間ごとの集計の結果（メモリだけ。並行に安全）。失敗した結果は持たない。
type baselineCache struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[baselineCacheKey]baselineCacheEntry
	// computed は集計を実際に回した回数（テストが保持の効き目を数える）
	computed atomic.Int64
}

func newBaselineCache(now func() time.Time) *baselineCache {
	if now == nil {
		now = time.Now
	}
	return &baselineCache{now: now, entries: map[baselineCacheKey]baselineCacheEntry{}}
}

// get は保持が期限内ならそれを返し、無ければ compute で集計して持つ。返す結果は呼ぶ側で書き換えない。
func (c *baselineCache) get(projectID int64, from, to time.Time, compute func() (*service.BaselineReport, error)) (*service.BaselineReport, error) {
	key := baselineCacheKey{projectID, from.UnixNano(), to.UnixNano()}
	now := c.now()
	c.mu.Lock()
	e, ok := c.entries[key]
	c.mu.Unlock()
	if ok && !now.Before(e.at) && now.Sub(e.at) < baselineCacheTTL {
		return e.rep, nil
	}
	c.computed.Add(1)
	rep, err := compute()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, old := range c.entries { // 期限切れを捨てる（週が変わると古い期間のキーは二度と読まれない）
		if now.Sub(old.at) >= baselineCacheTTL || now.Before(old.at) {
			delete(c.entries, k)
		}
	}
	c.entries[key] = baselineCacheEntry{rep: rep, at: now}
	return rep, nil
}

// cachedBaseline は既定の期間（直近の完了した 4 週）の基準値を保持を通して返す。
func (s *Server) cachedBaseline(ctx context.Context, pr store.Project) (rep *service.BaselineReport, from, to time.Time, err error) {
	loc := s.svc.Loc
	_, to = service.BaselineDefaultPeriod(s.svc.Now().UTC(), loc)
	from = service.BaselineFromBefore(to, loc)
	rep, err = s.baselineCache.get(pr.ID, from, to, func() (*service.BaselineReport, error) {
		return s.svc.BaselineReport(ctx, s.db, pr, from, to)
	})
	return rep, from, to, err
}
