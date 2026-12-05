package server

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// --- 一覧

func sortArgs(w http.ResponseWriter, r *http.Request) (string, bool, bool) {
	q := r.URL.Query()
	key := q.Get("sort")
	if key == "" {
		key = "priority"
	}
	if err := domain.ValidateValue("--sort", key, domain.SortKeys); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_argument", i18n.Text(reqLang(r), err))
		return "", false, false
	}
	return key, queryBool(q.Get("reverse")), true
}

func queryBool(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// markOtherSession は進行中のイシューに「別のセッションが着手した」印と経過時間を付ける。
// 同じ作業ツリーで複数の AI のセッションが動くとき、着手済みのものを取りに行かせないために出す
// （経過時間は、渡したまま放置されたものに気づく手がかりにもなる）。器が違うだけの同じ人の別セッションも
// 「別のセッション」として扱う。セッション ID が分からない経路（画面・セッション ID を送らない AI）では何もしない。
// 着手のセッション ID は、MCP の着手を後から会話に結んだものならその値で比べる（service.StarterSession。見る側 me による）。
func markOtherSession(ctx context.Context, lang i18n.Lang, db *sql.DB, projectID int64, me service.Actor, items []issueJSON) {
	starters, err := store.InProgressStarters(ctx, db, projectID)
	if err != nil {
		return
	}
	st := map[string]store.Starter{}
	for _, x := range starters {
		st[x.DisplayID] = x
	}
	for i := range items {
		x, ok := st[items[i].ID]
		if !ok {
			continue
		}
		switch service.StartRelation(me, x) {
		case service.StartOther:
			items[i].OtherSession = true
		case service.StartOwn: // 比べられて同じ（このセッションが着手した）
			items[i].OwnSession = true
		case service.StartCrossPath: // 比べられない（CLI と MCP）。判定できないことを示す
			items[i].CrossPathSession = true
		}
		if !x.At.IsZero() {
			items[i].StartedAgo = reviewAge(lang, time.Since(x.At))
		}
	}
}

// markInProgress は summary の in_progress の項目に、別のセッションの印・変更範囲・最新のセッション要約を付ける
// （REST の summary と MCP の project_summary が同じ処理を通る）。
func (s *Server) markInProgress(ctx context.Context, lang i18n.Lang, pr store.Project, me service.Actor, rows []service.Issue, items []issueJSON) error {
	markOtherSession(ctx, lang, s.db, pr.ID, me, items)
	s.markChangeScope(ctx, rows, items)
	s.markGatePending(ctx, pr, items)
	return s.markDigests(ctx, lang, pr, me, items)
}

// markGatePending は要求のセッションが着手中の項目（own_session）に、ゲートが求める承認をまだ通っていない印を付ける。
// 読めなければ付けない（summary 全体は止めない。ログに残す。最後の判定は Done の遷移のゲートが行う）。
func (s *Server) markGatePending(ctx context.Context, pr store.Project, items []issueJSON) {
	var ids []string
	for _, it := range items {
		if it.OwnSession {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	pend, err := s.svc.GatePendings(ctx, pr, ids)
	if err != nil {
		s.cfg.Logger.Warn("gate pending", "err", err)
		return
	}
	for i := range items {
		if g, ok := pend[items[i].ID]; ok && items[i].OwnSession {
			items[i].GatePending = &gatePendingJSON{Flow: g.Flow, Stage: g.Stage}
		}
	}
}

// markChangeScope は要求のセッションが着手中の項目（own_session）に本文の変更範囲を付ける（節が無いものには付けない）。
// hook が読むのはこのセッションの着手中の範囲だけなので、ほかの項目の本文は読まない。markOtherSession の後に呼ぶ。
// 一覧の行は本文を持たないので、対象の項目だけ本文を読む。読めなければ付けない（summary 全体は止めない。ログに残す）。
func (s *Server) markChangeScope(ctx context.Context, rows []service.Issue, items []issueJSON) {
	byID := map[string]int64{}
	for i := range rows {
		byID[rows[i].Item.ID] = rows[i].Row.ID
	}
	for i := range items {
		if !items[i].OwnSession {
			continue
		}
		id, ok := byID[items[i].ID]
		if !ok {
			continue
		}
		doc, err := store.LoadDocument(ctx, s.db, id)
		if err != nil {
			s.cfg.Logger.Warn("change scope", "issue", items[i].ID, "err", err)
			continue
		}
		sc, _ := domain.ChangeScopeOf(doc.Doc.BodyMain)
		items[i].ChangeScope = changeScopeView(sc, nil)
	}
}

// markDigests は進行中のイシューに最新のセッション要約を付ける（service.LatestDigests。要約が無いものには付けない）。
func (s *Server) markDigests(ctx context.Context, lang i18n.Lang, pr store.Project, me service.Actor, items []issueJSON) error {
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	ds, err := s.svc.LatestDigests(ctx, me, pr, ids)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].LatestDigest = latestDigestView(lang, ds[items[i].ID])
	}
	return nil
}

// digestNotes は items のうち別のセッションの要約を持つものの注記を並べる（無ければ空）。
func digestNotes(lang i18n.Lang, items []issueJSON) string {
	var notes []string
	for _, it := range items {
		if n := digestOtherNote(lang, it.ID, it.LatestDigest); n != "" {
			notes = append(notes, n)
		}
	}
	return strings.Join(notes, "\n")
}

// startedIDs は pick に当たるイシューの ID を、着手からの経過（分かれば）を添えて並べる（着手中の注記の対象）。
func startedIDs(items []issueJSON, pick func(issueJSON) bool) []string {
	var ids []string
	for _, it := range items {
		if !pick(it) {
			continue
		}
		id := it.ID
		if it.StartedAgo != "" {
			id += "（" + it.StartedAgo + "）"
		}
		ids = append(ids, id)
	}
	return ids
}

// otherSessionNote は「別のセッションが着手中」の注記（対象が無ければ空）。
func otherSessionNote(lang i18n.Lang, items []issueJSON) string {
	ids := startedIDs(items, func(it issueJSON) bool { return it.OtherSession })
	if len(ids) == 0 {
		return ""
	}
	return i18n.T(lang, "server.api.issue.other_session_note", "ids", strings.Join(ids, "・"))
}

// crossPathNote は「別の経路で着手されている（同じセッションかは判定できない）」の注記（対象が無ければ空）。
func crossPathNote(lang i18n.Lang, items []issueJSON) string {
	ids := startedIDs(items, func(it issueJSON) bool { return it.CrossPathSession })
	if len(ids) == 0 {
		return ""
	}
	return i18n.T(lang, "server.api.issue.cross_path_note", "ids", strings.Join(ids, "・"))
}
