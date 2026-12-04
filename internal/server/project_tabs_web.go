package server

import (
	"context"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// プロジェクトの画面（ボード・ダッシュボード・判断の受信箱）の上に並べるタブ（テンプレートは layout.html の project_tabs）。
// 受信箱のタブの件数は、受信箱に並ぶ回答待ちの依頼の数（自分が答えるものとほかの人が答えるものの合計）。
// どの依頼を受信箱に並べるかは service.DecisionInbox が決め、ここは数えるだけにする。

// タブの名前（テンプレートの .Tab の値）。
const (
	tabBoard     = "board"
	tabDashboard = "dashboard"
	tabDecisions = "decisions"
)

// setProjectTabs は data にタブの値を足す。box が nil（受信箱を読めなかった）なら件数を 0 にする。
func setProjectTabs(data map[string]any, tab string, box *service.DecisionInbox) {
	n := 0
	if box != nil {
		n = len(box.Mine) + len(box.Others)
	}
	data["Tab"], data["DecisionsPending"] = tab, n
}

// boardDecisionJSON はボードの画面に埋め込む回答待ちの依頼 1 件（イシュー詳細が問いと受信箱へのリンクを出すのに使う）。
type boardDecisionJSON struct {
	ID       int64  `json:"id"`
	Issue    string `json:"issue"`
	Kind     string `json:"kind"`
	Question string `json:"question"`
	Expired  bool   `json:"expired"`
}

// boardDecisions はボードの画面に渡す受信箱を読む。読めなくてもボードは出すので、失敗はログに残して nil を返す。
func (s *Server) boardDecisions(ctx context.Context, lang i18n.Lang, u store.User, pr store.Project) (*service.DecisionInbox, []boardDecisionJSON) {
	box, err := s.svc.DecisionInbox(ctx, service.Actor{UserID: u.ID, Via: "web", Lang: lang}, pr.Slug)
	if err != nil {
		s.cfg.Logger.Warn("board decisions", "project", pr.Slug, "err", err)
		return nil, []boardDecisionJSON{}
	}
	out := make([]boardDecisionJSON, 0, len(box.Mine)+len(box.Others))
	for _, list := range [][]service.DecisionInboxItem{box.Mine, box.Others} {
		for _, it := range list {
			out = append(out, boardDecisionJSON{ID: it.Request.ID, Issue: it.Request.IssueDisplay, Kind: it.Request.Kind,
				Question: it.Request.Question, Expired: it.State == domain.DecisionStateExpired})
		}
	}
	return box, out
}
