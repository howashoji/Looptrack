package service

import (
	"context"
	"sort"
	"time"

	"github.com/howashoji/looptrack/internal/store"
)

// MaxActivityIDs は 1 回の鮮度の問い合わせで渡せる ID の数の上限（REST の /activity と MCP の issue_activity で同じ）。
// 範囲の外の誤りの文面は経路ごとに違うので、検査は呼ぶ側に置く。
const MaxActivityIDs = 200

// IssueActivityItem は鮮度の問い合わせの 1 件（最終更新のイベントと、イシューのプロジェクトの slug）。
type IssueActivityItem struct {
	store.Activity
	Project string
}

// IssueActivity は ID ごとの最終更新のイベントを ID の順で返す（since はこれより後のイベントの数え始め）。
// 見つからない ID と、利用者が閲覧できないプロジェクトのイシューは含めない。
func (s *Service) IssueActivity(ctx context.Context, u store.User, ids []string, since time.Time) ([]IssueActivityItem, error) {
	projects, _, err := store.AccessibleProjects(ctx, s.DB, u)
	if err != nil {
		return nil, err
	}
	slugs := map[int64]string{}
	for _, pr := range projects {
		slugs[pr.ID] = pr.Slug
	}
	acts, err := store.IssueActivity(ctx, s.DB, ids, since.UTC())
	if err != nil {
		return nil, err
	}
	out := []IssueActivityItem{}
	for _, a := range acts {
		if slug, ok := slugs[a.ProjectID]; ok {
			out = append(out, IssueActivityItem{Activity: a, Project: slug})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DisplayID < out[j].DisplayID })
	return out, nil
}
