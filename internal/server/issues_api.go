package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// REST API（DESIGN.md §4）。CLI の各サブコマンドが使う。

const maxRequestBody = 2 << 20 // 最大のイシューは 83KB

type issueJSON struct {
	ID        string         `json:"id"`
	Project   string         `json:"project"`
	Title     string         `json:"title"`
	Type      string         `json:"type"`
	Status    string         `json:"status"`
	Priority  string         `json:"priority"`
	Parent    string         `json:"parent"`
	Labels    []string       `json:"labels"`
	BlockedBy []string       `json:"blocked_by"`
	Traces    []string       `json:"traces"`
	Refs      []string       `json:"refs"`
	Created   string         `json:"created"`
	Updated   string         `json:"updated"`
	Closed    bool           `json:"closed"`
	Version   int            `json:"version"`
	FileName  string         `json:"file_name"`
	Extra     map[string]any `json:"extra,omitempty"`
	// Assignee は担当者の login、AssigneeInactive は担当が今そのプロジェクトで変更できない印。
	// 未設定なら出さない（ファイルモードの --json と同じキーのまま）
	Assignee         string `json:"assignee,omitempty"`
	AssigneeInactive bool   `json:"assignee_inactive,omitempty"`
	// CrossPathSession は「別の経路（CLI / MCP）で In Progress にした」印。同じセッションかは判定できない
	// （サーバに CLI のセッション ID と MCP の接続 ID を結ぶ情報が無い）ので、黙って自分のものとして扱わず示す
	CrossPathSession bool `json:"cross_path_session,omitempty"`
	// OtherSession は「別のセッションがこのイシューを In Progress にした」印（summary の in_progress だけに付ける）。
	// 同じ作業ツリーで複数の AI のセッションが動くとき、着手済みのものを取りに行かせないため。
	OtherSession bool `json:"other_session,omitempty"`
	// OwnSession は「要求のセッションがこのイシューを In Progress にした」印（other_session の裏。比べられて同じときだけ付ける）。
	// 引き継ぎの鮮度ガード（backend issue）が「このセッションが着手中のイシュー」を選ぶのに使う。付かない項目は
	// 別のセッションか、比べられない（着手のセッション ID が分からない・経路が違う）もの
	OwnSession bool `json:"own_session,omitempty"`
	// StartedAgo は In Progress にしてから経った時間（"3時間" の形。同上）。長いものは放置の目印になる
	StartedAgo string `json:"started_ago,omitempty"`
	// FeedbackPending は未応答のフィードバックの件数（has_feedback の一覧だけに付ける）
	FeedbackPending int `json:"feedback_pending,omitempty"`
	// LatestDigest は最新のセッション要約（summary の in_progress だけに付ける。要約が無ければ出さない・DESIGN.md §9-7）
	LatestDigest *latestDigestJSON `json:"latest_digest,omitempty"`
	// ChangeScope は本文の「## 変更範囲」節（summary の in_progress だけに付ける。節が無ければ出さない）
	ChangeScope *changeScopeJSON `json:"change_scope,omitempty"`
	// GatePending は工程の型ごとのゲート（gates.enforce）が求める人の承認の段をまだ通っていない印（summary の in_progress の
	// own_session の項目だけに付ける。pre-tool-scope-guard が承認の前の編集を止める）
	GatePending *gatePendingJSON `json:"gate_pending,omitempty"`
}

// gatePendingJSON は承認の前の編集を止める材料（工程の型と承認の段）。
type gatePendingJSON struct {
	Flow  string `json:"flow"`
	Stage string `json:"stage"`
}

// latestDigestJSON は最新のセッション要約（service.LatestDigest）の応答の形（summary と next で共通）。
type latestDigestJSON struct {
	Excerpt      string `json:"excerpt"`
	MachineLabel string `json:"machine_label"`
	CreatedAt    string `json:"created_at"` // RFC 3339（UTC）
	// Age は作成からの経過（started_ago と同じ形。要求の言語）
	Age       string `json:"age"`
	SessionID string `json:"session_id"`
	// OtherSession は要求のセッション（X-Looptrack-Session）と比べられるときだけ出す（true = 別のセッション）
	OtherSession *bool `json:"other_session,omitempty"`
}

// latestDigestView は service.LatestDigest を応答の形にする（nil なら nil）。
func latestDigestView(lang i18n.Lang, d *service.LatestDigest) *latestDigestJSON {
	if d == nil {
		return nil
	}
	return &latestDigestJSON{Excerpt: d.Excerpt, MachineLabel: d.MachineLabel, CreatedAt: d.CreatedAt.UTC().Format(time.RFC3339),
		Age: reviewAge(lang, time.Since(d.CreatedAt)), SessionID: d.SessionID, OtherSession: d.OtherSession}
}

// digestOtherNote は、別のセッションが書いた最新の要約の注記（見出しの行と、字下げした抜粋。別のセッションのものでなければ空）。
// summary（REST の文面は CLI が作る。MCP）と next の文面で共通。
func digestOtherNote(lang i18n.Lang, id string, d *latestDigestJSON) string {
	if d == nil || d.OtherSession == nil || !*d.OtherSession {
		return ""
	}
	lines := []string{i18n.T(lang, "server.api.issue.digest_other", "id", id, "label", d.MachineLabel, "age", d.Age)}
	for _, l := range strings.Split(d.Excerpt, "\n") {
		if l != "" { // 空行は字下げしない（行末に空白を残さない）
			l = "  " + l
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, "\n")
}

type commentJSON struct {
	Seq     int    `json:"seq"`
	TS      string `json:"ts"`
	Content string `json:"content"`
}

type issueDetailJSON struct {
	issueJSON
	Body     string        `json:"body"`
	Preamble *string       `json:"preamble"`
	Comments []commentJSON `json:"comments"`
	Markdown string        `json:"markdown"`
	// UsageNotice は変更の応答だけに載る、トークン情報の付与の指示（service.UsageNotice）
	UsageNotice string `json:"usage_notice,omitempty"`
}

var knownKeys = map[string]bool{"id": true, "title": true, "type": true, "status": true, "priority": true, "parent": true,
	"labels": true, "blocked_by": true, "traces": true, "refs": true, "created": true, "updated": true, "assignee": true}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func toIssueJSON(it *service.Issue) issueJSON {
	x := it.Item
	out := issueJSON{ID: x.ID, Project: it.Project.Slug, Title: x.Title, Type: x.Type, Status: x.Status, Priority: x.Priority,
		Parent: x.Parent, Labels: nonNil(x.Labels), BlockedBy: nonNil(x.BlockedBy), Traces: nonNil(x.Traces), Refs: nonNil(x.Refs),
		Created: x.Created, Updated: x.Updated, Closed: x.IsClosed(), Version: it.Row.Version, FileName: it.Row.FileName,
		Assignee: it.Row.Assignee.Login, AssigneeInactive: it.Row.Assignee.Inactive}
	for _, f := range it.Row.Doc.Front {
		if knownKeys[f.Key] {
			continue
		}
		if out.Extra == nil {
			out.Extra = map[string]any{}
		}
		if f.IsList {
			out.Extra[f.Key] = nonNil(f.List)
		} else {
			out.Extra[f.Key] = f.Value
		}
	}
	return out
}

func toDetailJSON(it *service.Issue) issueDetailJSON {
	d := it.Row.Doc
	out := issueDetailJSON{issueJSON: toIssueJSON(it), Body: d.BodyMain, Preamble: d.Preamble, Comments: []commentJSON{}, Markdown: it.Markdown}
	for i, c := range d.Comments {
		out.Comments = append(out.Comments, commentJSON{Seq: i + 1, TS: c.TS, Content: c.Content})
	}
	return out
}

func itemsJSON(pr store.Project, rows []service.Issue, items []domain.Issue) []issueJSON {
	byID := map[string]*service.Issue{}
	for i := range rows {
		byID[rows[i].Item.ID] = &rows[i]
	}
	out := make([]issueJSON, 0, len(items))
	for _, it := range items {
		if row, ok := byID[it.ID]; ok {
			out = append(out, toIssueJSON(row))
		}
	}
	return out
}

func (s *Server) apiListIssues(w http.ResponseWriter, r *http.Request) {
	pr, _, ok := s.projectFor(w, r, r.PathValue("slug"))
	if !ok {
		return
	}
	key, reverse, ok := sortArgs(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	hasFeedback := queryBool(q.Get("has_feedback"))
	// 未応答のフィードバックで絞るときは既定でクローズ済みも含める（反応は Done の後に来る。DESIGN.md §9-3-6）
	f := domain.Filter{Status: q.Get("status"), Type: q.Get("type"), Label: q.Get("label"), Ref: q.Get("ref"), All: queryBool(q.Get("all")) || hasFeedback}
	if f.Status != "" {
		if err := domain.ValidateValue("--status", f.Status, domain.Statuses); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_argument", i18n.Text(reqLang(r), err))
			return
		}
	}
	set, rows, err := s.svc.ProjectIssues(r.Context(), pr)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	items := filterAssignee(itemsJSON(pr, rows, set.List(f, key, reverse)), q.Get("assignee"), principalFrom(r.Context()).User.Login)
	// 別のセッションが着手したものに印を付ける（空きを探す経路。summary と同じ判定。CLI が注記を出す）
	markOtherSession(r.Context(), reqLang(r), s.db, pr.ID, actor(r), items)
	if hasFeedback {
		n, _, err := s.pendingByIssue(r.Context(), pr)
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		items = withFeedbackPending(items, n, true)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items), "timezone": s.svc.Loc.String()})
}

// filterAssignee は一覧を担当で絞る。want は me・login・-（未設定）。空なら絞らない。
func filterAssignee(items []issueJSON, want, me string) []issueJSON {
	want = strings.TrimSpace(want)
	if want == "" {
		return items
	}
	switch strings.ToLower(want) {
	case "me":
		want = me
	case "-":
		want = ""
	}
	out := make([]issueJSON, 0, len(items))
	for _, it := range items {
		if it.Assignee == want {
			out = append(out, it)
		}
	}
	return out
}

func (s *Server) apiReady(w http.ResponseWriter, r *http.Request) {
	pr, _, ok := s.projectFor(w, r, r.PathValue("slug"))
	if !ok {
		return
	}
	key, reverse, ok := sortArgs(w, r)
	if !ok {
		return
	}
	set, rows, err := s.svc.ProjectIssues(r.Context(), pr)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	items := filterAssignee(itemsJSON(pr, rows, domain.SortIssues(set.Ready(), key, reverse)), r.URL.Query().Get("assignee"),
		principalFrom(r.Context()).User.Login)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "count": len(items), "timezone": s.svc.Loc.String()})
}

type issueRefJSON struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Type   string `json:"type"`
	Status string `json:"status"`
}

func refs(items []domain.Issue) []issueRefJSON {
	out := make([]issueRefJSON, 0, len(items))
	for _, it := range items {
		out = append(out, issueRefJSON{it.ID, it.Title, it.Type, it.Status})
	}
	return out
}

func (s *Server) apiMatrix(w http.ResponseWriter, r *http.Request) {
	pr, _, ok := s.projectFor(w, r, r.PathValue("slug"))
	if !ok {
		return
	}
	set, _, err := s.svc.ProjectIssues(r.Context(), pr)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if r.URL.Query().Get("format") == "md" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write([]byte(s.matrixMarkdown(set)))
		return
	}
	m := set.BuildMatrixData()
	type rowJSON struct {
		Requirement issueRefJSON   `json:"requirement"`
		Design      []issueRefJSON `json:"design"`
		Task        []issueRefJSON `json:"task"`
		Test        []issueRefJSON `json:"test"`
	}
	type orphanJSON struct {
		Target string   `json:"target"`
		From   []string `json:"from"`
	}
	rows := make([]rowJSON, 0, len(m.Rows))
	for _, row := range m.Rows {
		rows = append(rows, rowJSON{refs([]domain.Issue{row.Requirement})[0], refs(row.Design), refs(row.Task), refs(row.Test)})
	}
	orphans := make([]orphanJSON, 0, len(m.Orphans))
	for _, o := range m.Orphans {
		orphans = append(orphans, orphanJSON{o.Target, o.From})
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "untested": refs(m.Untested), "orphans": orphans,
		"requirements_ready": closablesJSON(reqLang(r), set.ClosableRequirements())})
}

// statusItems は状態が status のイシューを優先度の順に返す（summary とダッシュボードの画面で共用）。
func statusItems(pr store.Project, set *domain.Set, rows []service.Issue, status string) []issueJSON {
	return itemsJSON(pr, rows, set.List(domain.Filter{Status: status}, "priority", false))
}

// summaryUsageDays は summary に出す未付与の期間。
const summaryUsageDays = 7

func (s *Server) apiSummary(w http.ResponseWriter, r *http.Request) {
	pr, role, ok := s.projectFor(w, r, r.PathValue("slug"))
	if !ok {
		return
	}
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	limit := service.SummaryLimit(n, err == nil)
	set, rows, err := s.svc.ProjectIssues(r.Context(), pr)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	requests, err := s.requestList(r.Context(), reqLang(r), pr, false) // 未完了のレポート作成依頼
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	ready, closable := set.Ready(), set.ClosableRequirements()
	byStatus := func(status string) []issueJSON { return statusItems(pr, set, rows, status) }
	// 呼び出した利用者の AI 操作のうち、直近 7 日でトークン情報が付いていないもの（次のセッションで回収させる）
	missing, err := s.usageCoverage(r.Context(), pr, principalFrom(r.Context()).User.ID, summaryUsageDays)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	// ② 人の判断待ち（滞留）・③ 外からの反応（未応答のフィードバック）。
	inReview, fb, cnt, err := s.loopLayers(r.Context(), reqLang(r), pr, rows, byStatus("In Review"), counts(set), limit)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	inProgress := byStatus("In Progress")
	if err := s.markInProgress(r.Context(), reqLang(r), pr, actor(r), rows, inProgress); err != nil {
		s.internalError(w, r, err)
		return
	}
	leases, err := s.svc.ProjectLeases(r.Context(), pr) // 今取られている占有（§9-9）
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	others, err := s.svc.OtherPresence(r.Context(), actor(r), pr) // 動いているほかのセッション（§9-9）
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	res := map[string]any{
		"leases":          leasesJSON(leases),
		"active_sessions": presencesJSON(others),
		"usage_missing": map[string]any{"count": missing.Missing, "issues": missing.Issues, "days": missing.Days,
			"command": missing.Command, "message": usageMissingText(reqLang(r), missing)},
		"project": summaryOf(pr, role),
		"counts":  cnt,
		// unread_messages はこの要求のセッションの未読の連絡の件数（DESIGN.md §9-9）
		"unread_messages": s.unreadMessages(r.Context(), actor(r), pr.Slug),
		// timeline はこの要求のセッションに効くタイムラインの件数（有効・未了解・待機。DESIGN.md §9-9）
		"timeline":    timelineCountsJSON(s.timelineCounts(r.Context(), actor(r), pr.Slug)),
		"in_progress": inProgress,
		"in_review":   inReview,
		"feedback":    fb,
		"ready":       itemsJSON(pr, rows, ready[:min(limit, len(ready))]),
		"ready_total": len(ready),
		// ① の末尾: 下位がすべて完了した開いている要件（上位 limit 件と総数）
		"requirements_ready":       closablesJSON(reqLang(r), closable[:min(limit, len(closable))]),
		"requirements_ready_total": len(closable),
		"usage_requests":           requests,
		// timezone は時刻の時間帯（IANA 名）。応答の時刻を描く CLI がこれで描く（台帳・レポートと同じ形）。
		"timezone": s.svc.Loc.String(),
		// session_digest_required はプロジェクト別ルール session.digest_required（既定 false）。引き継ぎの鮮度ガード（Stop hook）が
		// この応答 1 本で、着手中のイシューの要約と一緒に読む（ルールのためだけに別の要求を足さない。DESIGN.md §9-7）
		"session_digest_required": service.SessionDigestRequired(pr),
		// session_transcripts はプロジェクト別ルール session.transcripts（既定 false）。CLI の summary が、ルールが切であることを
		// 1 行で知らせるのに使う（会話記録は端末の設定だけでは送られない）
		"session_transcripts": service.SessionTranscriptsEnabled(pr),
	}
	// irreversible_commands はプロジェクト別ルール irreversible（未設定は空の並び）。kit/loop の git ガード（PreToolUse hook）が
	// summary の写しから読み、当たる Bash のコマンドを止めるか確かめる（判定は hook。サーバは拒まない）。
	// ルールを読めないときは欄を返さない（CLI は欄が無ければ手元の写しに触らない）
	if cmds, ok := service.IrreversibleCommands(pr); ok {
		res["irreversible_commands"] = cmds
	}
	// vcs_facts はプロジェクト別ルール vcs.facts。入のときだけ返す（既定の切では応答を変えない）。kit/loop の hook が summary の写しから読み、
	// 入のプロジェクトでだけ `looptrack vcs sync` の子を起こす（欄が無ければ切。経路を持たない古いサーバも同じ扱いになる）
	if service.VCSFactsEnabled(pr) {
		res["vcs_facts"] = true
	}
	writeJSON(w, http.StatusOK, res)
}

// unreadMessages は summary に添える未読の連絡の件数。数えられなくても summary 全体は止めない（0 にしてログに残す）。
func (s *Server) unreadMessages(ctx context.Context, a service.Actor, slug string) int {
	n, err := s.svc.UnreadMessages(ctx, a, slug)
	if err != nil {
		s.cfg.Logger.Warn("unread messages", "project", slug, "err", err)
		return 0
	}
	return n
}

// --- 起票・参照・変更

type createRequest struct {
	Title     string   `json:"title"`
	Type      string   `json:"type"`
	Status    string   `json:"status"`
	Priority  string   `json:"priority"`
	Parent    string   `json:"parent"`
	Labels    []string `json:"labels"`
	BlockedBy []string `json:"blocked_by"`
	Traces    []string `json:"traces"`
	Refs      []string `json:"refs"`
	Body      string   `json:"body"`
	// OverrideReason は上書き可能なルール違反（usage・verify の require_on_close）を理由付きで通す。理由はイベントに残る
	OverrideReason string `json:"override_reason"`
	// Assignee は担当者（me / login）
	Assignee string `json:"assignee"`
}

func (s *Server) apiCreateIssue(w http.ResponseWriter, r *http.Request) {
	pr, role, ok := s.projectFor(w, r, r.PathValue("slug"))
	if !ok {
		return
	}
	if !canWrite(role) {
		lang := reqLang(r)
		s.serviceError(w, r, forbidden(lang, pr.Slug, i18n.T(lang, "server.api.err.what_create")))
		return
	}
	var req createRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	a := actor(r)
	it, err := s.svc.Create(r.Context(), a, pr, service.CreateInput{Title: req.Title, Type: req.Type, Status: req.Status,
		Priority: req.Priority, Parent: req.Parent, Labels: req.Labels, BlockedBy: req.BlockedBy, Traces: req.Traces, Refs: req.Refs, Body: req.Body, OverrideReason: req.OverrideReason, Assignee: req.Assignee}, reqLang(r))
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	dir := "open"
	if it.Closed() {
		dir = "closed"
	}
	w.Header().Set("Location", s.cfg.BasePath+"/api/v1/issues/"+it.Item.ID)
	w.Header().Set("ETag", etag(it.Row.Version))
	body := map[string]any{"issue": toDetailJSON(it), "path": dir + "/" + it.Row.FileName}
	if n := s.usageNotice(r.Context(), reqLang(r), a, pr, it, false); n != "" {
		body["usage_notice"] = n
	}
	writeJSON(w, http.StatusCreated, body)
}

func etag(version int) string { return `"` + strconv.Itoa(version) + `"` }

func (s *Server) apiIssue(w http.ResponseWriter, r *http.Request) {
	pr, row, ok := s.issueFor(w, r, false)
	if !ok {
		return
	}
	it, err := s.svc.Detail(r.Context(), pr, row.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(it.Row.Version))
	if r.URL.Query().Get("format") == "md" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write([]byte(it.Markdown))
		return
	}
	writeJSON(w, http.StatusOK, toDetailJSON(it))
}

type commentRequest struct {
	Text *string `json:"text"`
	// Attachments はコメントに付ける、そのイシューの添付の ID（POST …/attachments の応答の id）。省略できる
	Attachments []int64 `json:"attachments"`
	// PathHints はセッション要約の本文の端末のパスを置き換える手がかり（DESIGN.md §9-7。roots・home・machine_local）。
	// 省略できる。セッション要約でないコメントでは見ない
	PathHints *service.PathHints `json:"path_hints"`
}

func (s *Server) apiComment(w http.ResponseWriter, r *http.Request) {
	pr, row, ok := s.issueFor(w, r, true)
	if !ok {
		return
	}
	var req commentRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Text == nil {
		writeError(w, http.StatusBadRequest, "invalid_argument", i18n.T(reqLang(r), "server.api.err.comment_text_required"))
		return
	}
	a := actor(r)
	it, err := s.svc.AddComment(r.Context(), a, pr, row.ID, service.CommentInput{Text: *req.Text, Attachments: req.Attachments, PathHints: req.PathHints})
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(it.Row.Version))
	body := map[string]any{"issue": toIssueJSON(it), "seq": len(it.Row.Doc.Comments), "message": i18n.T(reqLang(r), "server.api.issue.comment_added", "id", it.Item.ID)}
	if it.SecretNotice != "" { // 秘密の検査に当たったまま保存した注記（comment.reject_secret を切にしたプロジェクト。CLI と Web が出す）
		body["secret_notice"] = it.SecretNotice
	}
	if n := s.usageNotice(r.Context(), reqLang(r), a, pr, it, false); n != "" {
		body["usage_notice"] = n
	}
	writeJSON(w, http.StatusCreated, body)
}

type statusRequest struct {
	Status         *string `json:"status"`
	Comment        string  `json:"comment"`
	OverrideReason string  `json:"override_reason"`
	Assignee       string  `json:"assignee"` // 担当者の指定（me / login / -）
}

func (s *Server) apiStatus(w http.ResponseWriter, r *http.Request) {
	pr, row, ok := s.issueFor(w, r, true)
	if !ok {
		return
	}
	var req statusRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status == nil {
		writeError(w, http.StatusBadRequest, "invalid_argument", i18n.T(reqLang(r), "server.api.err.status_required"))
		return
	}
	a := actor(r)
	res, err := s.svc.SetStatusAssign(r.Context(), a, pr, row.ID, *req.Status, req.Comment, req.OverrideReason, req.Assignee)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	it := res.Issue
	w.Header().Set("ETag", etag(it.Row.Version))
	body := map[string]any{"issue": toIssueJSON(it), "from": res.From, "to": it.Item.Status}
	if res.AcceptanceNotice != "" { // Web は messages を出さないので、この欄を状態の変更フォームの下に出す
		body["acceptance_notice"] = res.AcceptanceNotice
	}
	if res.EvidenceNotice != "" { // エビデンスの無い Done の注意（verify.require_evidence を切にしたプロジェクト）。Web は上と同じ位置に出す
		body["evidence_notice"] = res.EvidenceNotice
	}
	if res.SecretNotice != "" { // 同時のコメントが秘密の検査に当たったまま保存した注記（comment.reject_secret が切）。Web は上と同じ位置に出す
		body["secret_notice"] = res.SecretNotice
	}
	if res.BudgetNotice != "" { // トークンの上限（usage.budget）を超えたイシューの知らせ。Web は上と同じ位置に出す
		body["budget_notice"] = res.BudgetNotice
	}
	// 下位の最後の 1 件を閉じたら要件の検証と close を促す。messages に入れるので古い CLI でも表示される
	body["messages"] = withStartHolds(withClosable(reqLang(r), statusMessages(reqLang(r), res), body, s.closedRequirements(r.Context(), pr, res)),
		body, s.statusHolds(r.Context(), reqLang(r), a, pr, res))
	if statusFeedApplies(res) { // 未読と未了解は構造化の値だけ（messages に足さず、位置も進めない。timeline_read_api.go）
		if f := s.timelineStartFeed(r.Context(), a, pr.Slug); f != nil {
			body["timeline"] = timelineFeedJSON(f)
		}
	}
	if n := s.usageNotice(r.Context(), reqLang(r), a, pr, it, it.Closed() && res.From != it.Item.Status); n != "" {
		body["usage_notice"] = n
	}
	writeJSON(w, http.StatusOK, body)
}

type patchRequest struct {
	Title     *string   `json:"title"`
	Type      *string   `json:"type"`
	Priority  *string   `json:"priority"`
	Parent    *string   `json:"parent"`
	Labels    *[]string `json:"labels"`
	BlockedBy *[]string `json:"blocked_by"`
	Traces    *[]string `json:"traces"`
	Refs      *[]string `json:"refs"`
	Markdown  *string   `json:"markdown"`
	Status    *string   `json:"status"`
	// OverrideReason は担当が他人のイシューを編集する理由（担当は替えない）
	OverrideReason string `json:"override_reason"`
}

// ifMatch は If-Match の版番号を読む（"3" / 3 / W/"3"）。無ければ 0。
func ifMatch(r *http.Request) (int, bool) {
	v := strings.TrimSpace(r.Header.Get("If-Match"))
	if v == "" {
		return 0, true
	}
	v = strings.Trim(strings.TrimPrefix(v, "W/"), `"`)
	n, err := strconv.Atoi(v)
	return n, err == nil && n > 0
}

func (s *Server) apiUpdateIssue(w http.ResponseWriter, r *http.Request) {
	pr, row, ok := s.issueFor(w, r, true)
	if !ok {
		return
	}
	version, ok := ifMatch(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_argument", i18n.T(reqLang(r), "server.api.err.if_match"))
		return
	}
	var req patchRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Status != nil {
		writeError(w, http.StatusUnprocessableEntity, "use_status_endpoint", i18n.T(reqLang(r), "server.api.err.use_status_endpoint"))
		return
	}
	a := actor(r)
	it, err := s.svc.Update(r.Context(), a, pr, row.ID, version, service.Patch{Title: req.Title, Type: req.Type, Priority: req.Priority,
		Parent: req.Parent, Labels: req.Labels, BlockedBy: req.BlockedBy, Traces: req.Traces, Refs: req.Refs, Markdown: req.Markdown,
		OverrideReason: req.OverrideReason})
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(it.Row.Version))
	d := toDetailJSON(it)
	d.UsageNotice = s.usageNotice(r.Context(), reqLang(r), a, pr, it, false)
	writeJSON(w, http.StatusOK, d)
}

// statusMessages は状態変更の CLI の出力行。担当を明示で変えた・引き継いだときはその行も足す
// （In Progress で未設定の担当を本人にした R1 は出さない。従来の出力のまま）。
func statusMessages(lang i18n.Lang, res *service.StatusResult) []string {
	it := res.Issue
	messages := []string{it.Item.ID + ": " + res.From + " → " + it.Item.Status}
	if res.AssigneeChanged && !res.AssigneeAuto {
		messages = append(messages, (&service.AssignResult{Issue: it, From: res.AssigneeFrom, To: it.Row.Assignee.Login, Changed: true}).Message(lang))
	}
	if res.CommentAdded { // コメントを作ったかは service が決める（空白だけのコメントは作らない）
		messages = append(messages, i18n.T(lang, "server.api.issue.comment_added", "id", it.Item.ID))
	}
	// 受け入れ条件が雛形のままの着手の注意（service が判定。REST の messages と MCP の本文で同じ行）
	if res.AcceptanceNotice != "" {
		messages = append(messages, res.AcceptanceNotice)
	}
	// エビデンスの無い Done の注意（service が判定。同じく REST の messages と MCP の本文で同じ行）
	if res.EvidenceNotice != "" {
		messages = append(messages, res.EvidenceNotice)
	}
	// 同時のコメントが秘密の検査に当たったまま保存した注記（comment.reject_secret が切。service が判定）
	if res.SecretNotice != "" {
		messages = append(messages, res.SecretNotice)
	}
	// トークンの上限（usage.budget）を超えたイシューの知らせ（service が判定。止めない）
	if res.BudgetNotice != "" {
		messages = append(messages, res.BudgetNotice)
	}
	return messages
}

type assignRequest struct {
	Assignee       *string `json:"assignee"`
	OverrideReason string  `json:"override_reason"`
}

// apiAssign は POST /issues/{id}/assign（担当者の変更）。
func (s *Server) apiAssign(w http.ResponseWriter, r *http.Request) {
	pr, row, ok := s.issueFor(w, r, true)
	if !ok {
		return
	}
	var req assignRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Assignee == nil {
		writeError(w, http.StatusBadRequest, "invalid_argument", i18n.T(reqLang(r), "server.api.err.assignee_required"))
		return
	}
	res, err := s.svc.Assign(r.Context(), actor(r), pr, row.ID, *req.Assignee, req.OverrideReason)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	w.Header().Set("ETag", etag(res.Issue.Row.Version))
	writeJSON(w, http.StatusOK, map[string]any{"issue": toIssueJSON(res.Issue), "from": res.From, "to": res.To, "changed": res.Changed,
		"message": res.Message(reqLang(r))})
}

// --- 鮮度ガード

type activityJSON struct {
	ID          string  `json:"id"`
	Project     string  `json:"project"`
	Title       string  `json:"title"`
	Status      string  `json:"status"`
	Closed      bool    `json:"closed"`
	LastAt      string  `json:"last_at"`
	LastEpoch   float64 `json:"last_epoch"`
	LastKind    string  `json:"last_kind"`
	LastVia     string  `json:"last_via"`
	EventsSince int     `json:"events_since"`
}

// toActivityJSON は鮮度の問い合わせの結果を応答の形に写す（REST と MCP で同じ）。
func toActivityJSON(items []service.IssueActivityItem) []activityJSON {
	out := make([]activityJSON, 0, len(items))
	for _, a := range items {
		out = append(out, activityJSON{ID: a.DisplayID, Project: a.Project, Title: a.Title, Status: a.Status,
			Closed: domain.Issue{Status: a.Status}.IsClosed(), LastAt: a.LastAt.UTC().Format(time.RFC3339Nano),
			LastEpoch: float64(a.LastAt.UnixNano()) / 1e9, LastKind: a.LastKind, LastVia: a.LastVia, EventsSince: a.Since})
	}
	return out
}

// apiActivity は ID ごとの最終更新イベントを返す（?ids=A,B&since=<UNIX 秒・小数可>）。見つからない・権限の無い ID は含めない。
func (s *Server) apiActivity(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var ids []string
	for _, id := range strings.Split(q.Get("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || len(ids) > service.MaxActivityIDs {
		writeError(w, http.StatusBadRequest, "invalid_argument", i18n.T(reqLang(r), "server.api.err.ids_required"))
		return
	}
	since := time.Unix(0, 0)
	if v := q.Get("since"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			writeError(w, http.StatusBadRequest, "invalid_argument", i18n.T(reqLang(r), "server.api.err.since_invalid"))
			return
		}
		since = time.Unix(0, int64(f*1e9))
	}
	acts, err := s.svc.IssueActivity(r.Context(), principalFrom(r.Context()).User, ids, since)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	out := toActivityJSON(acts)
	now := s.cfg.Now()
	// timezone は時刻の時間帯（IANA 名）。last_epoch を描く CLI がこれで時刻を描く（台帳・レポートと同じ形）。
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "now_epoch": float64(now.UnixNano()) / 1e9,
		"timezone": s.svc.Loc.String()})
}
