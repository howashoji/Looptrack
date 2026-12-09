package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
)

// 判断の依頼の REST と MCP。項目の検査・権限・回答の経路・状態・届け先は service（decisions.go）にあり、
// ここでは HTTP と MCP の形だけを決める。
//
//	POST /api/v1/projects/{slug}/decisions                 出す（{issue, kind, stage, question, options, recommended, approve_choice, rationale, on_timeout,
//	                                                       expires_at, answerer, machine_label}。expires_at は RFC3339）
//	GET  /api/v1/projects/{slug}/decisions?limit=N         一覧（参加者なら読める）
//	GET  /api/v1/projects/{slug}/decisions/pending?limit=N 要求のセッションが出した依頼のうち、まだ届けていない回答と期限切れ（読むだけ）
//	POST /api/v1/projects/{slug}/decisions/deliver?limit=N 届け。届いた記録を先に付け、この要求で記録できたものだけを返す
//	                                                       （text は hook が注入する文。届けるものが無ければ空）
//	GET  /api/v1/projects/{slug}/decisions/{id}            1 件（receipts に届いた記録。読んでも記録は残さない）
//	POST /api/v1/projects/{slug}/decisions/{id}/withdraw   取り下げ（{note, machine_label}。依頼者本人だけ）
//	POST /api/v1/projects/{slug}/decisions/{id}/answer     回答（{choice, note, machine_label}）。service が経路 web と prompt だけを通し、
//	                                                       この経路は prompt にならないので、画面のセッション（Cookie と X-CSRF-Token）からしか通らない
//	POST /api/v1/projects/{slug}/decisions/{id}/prompt-answer
//	                                                       質問のツールで利用者が選んだ答え（{option, machine_label}）。hook がトークンで送る。
//	                                                       経路 prompt で記録し、依頼を出したセッション・回答者本人・選択肢の文字列の一致は service が見る
//
// 出したときの応答（REST の prompt_howto と MCP の結果）には、AI の質問のツールで決まった書き出しの問いで尋ねる手順を添える（decisionPromptHowto）。
// MCP は出す・一覧・1 件・取り下げの 4 つだけを持つ。回答は人の経路に残すので作らない。届けは hook の経路（deliver）で、
// MCP では decision_status が依頼者のセッションから呼ばれたときに同じ届いた記録を残す。hook の無い AI に届けるため、
// next・set_status の応答にも未届の回答と期限切れを添える（mcpDecisionDelivery）。deliver と添え書きは同じ service.DeliverDecisions を
// 通り、記録を先に付けてから返す。読み取り専用の project_summary は件数だけを出し、記録を残さない（mcpDecisionCounts）。

// decisionEventJSON は回答か取り下げの出来事。
type decisionEventJSON struct {
	Action       string `json:"action"`
	Choice       *int64 `json:"choice,omitempty"`
	Note         string `json:"note,omitempty"`
	User         string `json:"user"`
	MachineLabel string `json:"machine_label,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	Via          string `json:"via"`
	CreatedAt    string `json:"created_at"`
}

// decisionJSON は依頼 1 件の、読む時点の状態。
type decisionJSON struct {
	ID               int64              `json:"id"`
	Issue            string             `json:"issue"`
	Kind             string             `json:"kind"`
	Stage            string             `json:"stage"`
	Question         string             `json:"question"`
	Options          []string           `json:"options"`
	Recommended      int64              `json:"recommended"`
	ApproveChoice    *int64             `json:"approve_choice"`
	Rationale        string             `json:"rationale,omitempty"`
	OnTimeout        string             `json:"on_timeout"`
	ExpiresAt        string             `json:"expires_at,omitempty"`
	Answerer         string             `json:"answerer"`
	Requester        string             `json:"requester"`
	RequesterMachine string             `json:"requester_machine,omitempty"`
	RequesterSession string             `json:"requester_session,omitempty"`
	Via              string             `json:"via"`
	CreatedAt        string             `json:"created_at"`
	State            string             `json:"state"`
	Event            *decisionEventJSON `json:"event,omitempty"`
	// Receipts は 1 件を読む経路（GET の 1 件と decision_status）だけが載せる届いた記録（届いていなければ空の配列）
	Receipts *[]decisionReceiptJSON `json:"receipts,omitempty"`
}

// decisionReceiptJSON は届いた記録 1 件（kind は deliver か expire）。
type decisionReceiptJSON struct {
	SessionID string `json:"session_id"`
	Kind      string `json:"kind"`
	CreatedAt string `json:"created_at"`
}

func toDecisionJSON(d service.Decision) decisionJSON {
	r := d.Request
	opts := r.Options
	if opts == nil {
		opts = []string{}
	}
	j := decisionJSON{ID: r.ID, Issue: r.IssueDisplay, Kind: r.Kind, Stage: r.Stage, Question: r.Question, Options: opts, Recommended: r.Recommended,
		Rationale: r.Rationale, OnTimeout: r.OnTimeout, ExpiresAt: timelinePostTime(r.ExpiresAt), Answerer: r.AnswererLogin, Requester: r.RequesterLogin,
		RequesterMachine: r.RequesterMachine, RequesterSession: r.RequesterSession, Via: r.Via, CreatedAt: timelinePostTime(r.CreatedAt), State: d.State}
	if r.HasApproveChoice {
		c := r.ApproveChoice
		j.ApproveChoice = &c
	}
	if e := r.Event; e != nil {
		ev := &decisionEventJSON{Action: e.Action, Note: e.Note, User: e.ActorLogin, MachineLabel: e.ActorMachine, SessionID: e.ActorSession, Via: e.Via,
			CreatedAt: timelinePostTime(e.CreatedAt)}
		if e.HasChoice {
			c := e.Choice
			ev.Choice = &c
		}
		j.Event = ev
	}
	if d.Receipts != nil {
		rs := make([]decisionReceiptJSON, 0, len(d.Receipts))
		for _, rc := range d.Receipts {
			rs = append(rs, decisionReceiptJSON{SessionID: rc.SessionID, Kind: rc.Kind, CreatedAt: timelinePostTime(rc.CreatedAt)})
		}
		j.Receipts = &rs
	}
	return j
}

func decisionsJSON(list []service.Decision) []decisionJSON {
	out := make([]decisionJSON, 0, len(list))
	for _, d := range list {
		out = append(out, toDecisionJSON(d))
	}
	return out
}

// decisionAskRequest は出す要求の本文（REST）。
type decisionAskRequest struct {
	Issue       string   `json:"issue"`
	Kind        string   `json:"kind,omitempty"`
	Stage       string   `json:"stage,omitempty"`
	Question    string   `json:"question"`
	Options     []string `json:"options"`
	Recommended int      `json:"recommended"`
	// ApproveChoice は承認に当たる選択肢の番号（省くと nil。0 も「渡した」として domain の検査に回す）
	ApproveChoice *int   `json:"approve_choice,omitempty"`
	Rationale     string `json:"rationale,omitempty"`
	OnTimeout     string `json:"on_timeout,omitempty"`
	ExpiresAt     string `json:"expires_at,omitempty"`
	Answerer      string `json:"answerer,omitempty"`
	MachineLabel  string `json:"machine_label,omitempty"`
}

// decisionExpiresAt は expires_at（RFC3339。空なら期限なし）を読む。読めなければ Invalid の誤り（文面は lang）を返す。
func decisionExpiresAt(lang i18n.Lang, v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, &service.Error{Kind: service.Invalid, Code: "invalid_argument",
			Message: i18n.T(lang, "server.api.err.decision_expires_at", "value", strconv.Quote(v))}
	}
	return t.UTC(), nil
}

func (in decisionAskRequest) input(lang i18n.Lang, slug string) (service.DecisionAskInput, error) {
	exp, err := decisionExpiresAt(lang, in.ExpiresAt)
	if err != nil {
		return service.DecisionAskInput{}, err
	}
	return service.DecisionAskInput{Project: slug, Issue: in.Issue, Kind: in.Kind, Question: in.Question, Options: in.Options, Recommended: in.Recommended,
		Rationale: in.Rationale, OnTimeout: in.OnTimeout, ExpiresAt: exp, Answerer: in.Answerer, MachineLabel: in.MachineLabel,
		Stage: in.Stage, ApproveChoice: in.ApproveChoice}, nil
}

// decisionID は経路の {id} を読む（読めなければ 400 を書いて false）。
func decisionID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_argument", i18n.T(reqLang(r), "server.api.err.decision_id"))
		return 0, false
	}
	return id, true
}

// notifyLinkBase は判断の依頼の知らせに付ける画面のリンクの基点。設定の公開の URL（LOOPTRACK_PUBLIC_URL）があるときだけ返し、
// 無ければ空（リンクを付けない）。要求の Host や X-Forwarded-Host から作ると、依頼を出す側が回答者のチャットに
// 任意のドメインのリンクを送れてしまうため、要求の値は使わない。
func (s *Server) notifyLinkBase() string {
	base := strings.TrimRight(strings.TrimSpace(s.cfg.PublicURL), "/")
	if base == "" {
		return ""
	}
	return base + s.cfg.BasePath
}

// apiAskDecision は POST /projects/{slug}/decisions。
func (s *Server) apiAskDecision(w http.ResponseWriter, r *http.Request) {
	var req decisionAskRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	in, err := req.input(reqLang(r), r.PathValue("slug"))
	if err == nil {
		in.LinkBase = s.notifyLinkBase()
		var d *service.Decision
		if d, err = s.svc.AskDecision(r.Context(), actor(r), in); err == nil {
			writeJSON(w, http.StatusCreated, map[string]any{"decision": toDecisionJSON(*d), "prompt_howto": decisionPromptHowto(reqLang(r), *d)})
			return
		}
	}
	s.serviceError(w, r, err)
}

// apiListDecisions は GET /projects/{slug}/decisions。
func (s *Server) apiListDecisions(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.svc.ListDecisions(r.Context(), actor(r), r.PathValue("slug"), max(limit, 0))
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decisions": decisionsJSON(list), "count": len(list)})
}

// apiDecisionPending は GET /projects/{slug}/decisions/pending。読むだけで届いた記録を付けない（届けではないので注入の文も返さない）。
// 届けは POST …/decisions/deliver を使う。
func (s *Server) apiDecisionPending(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	p, err := s.svc.PendingDecisions(r.Context(), actor(r), r.PathValue("slug"), max(limit, 0))
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"answers": decisionsJSON(p.Answers), "expired": decisionsJSON(p.Expired)})
}

// apiDecisionDeliver は POST /projects/{slug}/decisions/deliver?limit=N。届いた記録を先に付け、この要求で新しく記録できた
// 回答と期限切れと、その注入の文を返す（service.DeliverDecisions）。hook が使う。
func (s *Server) apiDecisionDeliver(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	p, err := s.svc.DeliverDecisions(r.Context(), actor(r), r.PathValue("slug"), max(limit, 0))
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"answers": decisionsJSON(p.Answers), "expired": decisionsJSON(p.Expired),
		"text": decisionDeliveryText(reqLang(r), p, s.svc.Loc)})
}

// apiGetDecision は GET /projects/{slug}/decisions/{id}。
func (s *Server) apiGetDecision(w http.ResponseWriter, r *http.Request) {
	id, ok := decisionID(w, r)
	if !ok {
		return
	}
	d, err := s.svc.GetDecision(r.Context(), actor(r), r.PathValue("slug"), id)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decision": toDecisionJSON(*d)})
}

// decisionWriteRequest は取り下げと回答の本文（どちらも任意の項目だけ）。
type decisionWriteRequest struct {
	Choice       int    `json:"choice,omitempty"`
	Note         string `json:"note,omitempty"`
	MachineLabel string `json:"machine_label,omitempty"`
}

// apiWithdrawDecision は POST /projects/{slug}/decisions/{id}/withdraw。
func (s *Server) apiWithdrawDecision(w http.ResponseWriter, r *http.Request) {
	s.decisionWrite(w, r, func(ctx context.Context, a service.Actor, slug string, id int64, req decisionWriteRequest) (*service.Decision, error) {
		return s.svc.WithdrawDecision(ctx, a, service.DecisionWithdrawInput{Project: slug, ID: id, Note: req.Note, MachineLabel: req.MachineLabel})
	})
}

// apiAnswerDecision は POST /projects/{slug}/decisions/{id}/answer。
func (s *Server) apiAnswerDecision(w http.ResponseWriter, r *http.Request) {
	s.decisionWrite(w, r, func(ctx context.Context, a service.Actor, slug string, id int64, req decisionWriteRequest) (*service.Decision, error) {
		return s.svc.AnswerDecision(ctx, a, service.DecisionAnswerInput{Project: slug, ID: id, Choice: req.Choice, Note: req.Note, MachineLabel: req.MachineLabel})
	})
}

// decisionPromptAnswerRequest は経路 prompt の回答の本文（option は利用者が選んだ選択肢の文字列）。
type decisionPromptAnswerRequest struct {
	Option string `json:"option"`
	// Question は利用者に示した問いの文、MultiSelect はその問いが複数選択だったか（判定は service）
	Question     string `json:"question"`
	MultiSelect  bool   `json:"multi_select,omitempty"`
	MachineLabel string `json:"machine_label,omitempty"`
}

// apiPromptAnswerDecision は POST /projects/{slug}/decisions/{id}/prompt-answer。トークンの要求だけを受け、経路を prompt にして
// service に渡す（画面のセッションは /answer を使う）。セッション ID は X-Looptrack-Session（actor が読む）。
func (s *Server) apiPromptAnswerDecision(w http.ResponseWriter, r *http.Request) {
	if p := principalFrom(r.Context()); p == nil || p.Via != "api" {
		writeError(w, http.StatusForbidden, "decision_prompt_token_only", i18n.T(reqLang(r), "server.api.err.decision_prompt_token_only"))
		return
	}
	id, ok := decisionID(w, r)
	if !ok {
		return
	}
	var req decisionPromptAnswerRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	a := actor(r)
	a.Via = service.DecisionViaPrompt
	d, err := s.svc.AnswerDecision(r.Context(), a, service.DecisionAnswerInput{Project: r.PathValue("slug"), ID: id, Option: req.Option,
		Question: req.Question, MultiSelect: req.MultiSelect, MachineLabel: req.MachineLabel})
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decision": toDecisionJSON(*d)})
}

// decisionPromptCheckRequest は経路 prompt の問いを利用者に見せる前に照合する要求の本文（options は質問のツールに並べる選択肢の label）。
type decisionPromptCheckRequest struct {
	Question     string   `json:"question"`
	Options      []string `json:"options,omitempty"`
	MultiSelect  bool     `json:"multi_select,omitempty"`
	MachineLabel string   `json:"machine_label,omitempty"`
}

// apiPromptCheckDecision は POST /projects/{slug}/decisions/{id}/prompt-check。経路 prompt の回答と同じ判定（service.AnswerDecision の
// CheckOnly）で問いと選択肢を照合し、何も記録しない。PreToolUse の hook が、ずれた問いを利用者に見せる前に止めるために使う。
func (s *Server) apiPromptCheckDecision(w http.ResponseWriter, r *http.Request) {
	if p := principalFrom(r.Context()); p == nil || p.Via != "api" {
		writeError(w, http.StatusForbidden, "decision_prompt_token_only", i18n.T(reqLang(r), "server.api.err.decision_prompt_token_only"))
		return
	}
	id, ok := decisionID(w, r)
	if !ok {
		return
	}
	var req decisionPromptCheckRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	a := actor(r)
	a.Via = service.DecisionViaPrompt
	d, err := s.svc.AnswerDecision(r.Context(), a, service.DecisionAnswerInput{Project: r.PathValue("slug"), ID: id, CheckOnly: true,
		Options: req.Options, Question: req.Question, MultiSelect: req.MultiSelect, MachineLabel: req.MachineLabel})
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decision": toDecisionJSON(*d)})
}

// decisionPromptHowto は依頼を出した AI への案内。質問のツールの問いを決まった書き出し（印・コロン・依頼の問いの 1 行目）で始め、
// 承認する中身を問いに含めて尋ねる手順（文面は lang）。プロンプトの答えを記録できない依頼（service.DecisionPromptAnswerable）には、
// 記録できない理由と Web の受信箱から答えてもらう案内を返す。
func decisionPromptHowto(lang i18n.Lang, d service.Decision) string {
	if !d.PromptAnswerable {
		return i18n.T(lang, "server.decision.prompt_howto_inbox", "id", d.Request.ID)
	}
	return i18n.T(lang, "server.decision.prompt_howto", "head", domain.DecisionPromptHead(lang, d.Request.ID, d.Request.Question))
}

// decisionWrite は 1 件への書き込み（取り下げ・回答）の共通部分。本文は任意。
func (s *Server) decisionWrite(w http.ResponseWriter, r *http.Request,
	fn func(ctx context.Context, a service.Actor, slug string, id int64, req decisionWriteRequest) (*service.Decision, error)) {
	id, ok := decisionID(w, r)
	if !ok {
		return
	}
	var req decisionWriteRequest
	if r.ContentLength != 0 && !decodeJSON(w, r, &req) {
		return
	}
	d, err := fn(r.Context(), actor(r), r.PathValue("slug"), id, req)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decision": toDecisionJSON(*d)})
}

// decisionBlock は MCP の結果に出す 1 件（見出し・引用の問い・選択肢・出来事）。利用者が書いた文（問い・選択肢・回答と取り下げに
// 添えた文）はすべて引用で出し、地の文にはサーバが決める値（ID・状態・login・番号・時刻）だけを置く。
func decisionBlock(lang i18n.Lang, d service.Decision, loc *time.Location) string {
	r := d.Request
	lines := []string{i18n.T(lang, "server.mcp.decision.heading", "id", r.ID, "state", d.State, "issue", r.IssueDisplay,
		"answerer", r.AnswererLogin, "requester", r.RequesterLogin), quoteBody(r.Question)}
	for i, o := range r.Options {
		lines = append(lines, quoteBody(strconv.Itoa(i+1)+". "+o))
	}
	lines = append(lines, i18n.T(lang, "server.mcp.decision.recommended", "n", r.Recommended))
	if !r.ExpiresAt.IsZero() {
		lines = append(lines, i18n.T(lang, "server.mcp.decision.expires", "at", r.ExpiresAt.In(loc).Format("2006-01-02 15:04"), "on_timeout", r.OnTimeout))
	}
	switch e := r.Event; {
	case e != nil && e.Action == domain.DecisionActionAnswer:
		choice := "-"
		if e.HasChoice {
			choice = strconv.FormatInt(e.Choice, 10)
		}
		lines = append(lines, i18n.T(lang, "server.mcp.decision.answered", "choice", choice, "user", e.ActorLogin))
		if strings.TrimSpace(e.Note) != "" {
			lines = append(lines, quoteBody(e.Note))
		}
	case e != nil && e.Action == domain.DecisionActionWithdraw:
		lines = append(lines, i18n.T(lang, "server.mcp.decision.withdrawn_by", "user", e.ActorLogin))
		if strings.TrimSpace(e.Note) != "" {
			lines = append(lines, quoteBody(e.Note))
		}
	case d.State == domain.DecisionStateExpired:
		lines = append(lines, i18n.T(lang, "server.mcp.decision.expired", "on_timeout", r.OnTimeout))
	}
	return strings.Join(lines, "\n")
}

// decisionDeliveryText は届ける回答と期限切れの文（hook の注入と MCP の応答で同じ）。届けるものが無ければ空。
// 回答は選ばれた選択肢を、答えの無いときの扱いが recommended の期限切れは推奨の選択肢を、引用で添える。
func decisionDeliveryText(lang i18n.Lang, p *service.DecisionPending, loc *time.Location) string {
	if p == nil || len(p.Answers)+len(p.Expired) == 0 {
		return ""
	}
	blocks := []string{i18n.T(lang, "server.decision.delivery.heading", "answers", len(p.Answers), "expired", len(p.Expired)) + "\n" +
		i18n.T(lang, "server.decision.delivery.once")}
	for _, d := range p.Answers {
		b := decisionBlock(lang, d, loc)
		if e := d.Request.Event; e != nil && e.HasChoice && e.Choice >= 1 && int(e.Choice) <= len(d.Request.Options) {
			b += "\n" + i18n.T(lang, "server.decision.delivery.chosen", "n", e.Choice) + "\n" + quoteBody(d.Request.Options[e.Choice-1])
		} else {
			b += "\n" + i18n.T(lang, "server.decision.delivery.note_only")
		}
		blocks = append(blocks, b)
	}
	for _, d := range p.Expired {
		b := decisionBlock(lang, d, loc)
		r := d.Request
		if r.OnTimeout == domain.DecisionOnTimeoutRecommended && r.Recommended >= 1 && int(r.Recommended) <= len(r.Options) {
			b += "\n" + i18n.T(lang, "server.decision.delivery.proceed_recommended", "n", r.Recommended) + "\n" + quoteBody(r.Options[r.Recommended-1])
		} else {
			b += "\n" + i18n.T(lang, "server.decision.delivery.keep_waiting")
		}
		blocks = append(blocks, b)
	}
	return strings.Join(blocks, "\n\n")
}

// mcpDecisionDelivery は MCP の応答に添える未届の回答と期限切れ（文と構造化の値）を返す。届いた記録は返す前に付いている
// （service.DeliverDecisions）。届けるものが無い・確かめられないときは空で、応答はこの変更の前と同じ形になる。
func (s *Server) mcpDecisionDelivery(ctx context.Context, lang i18n.Lang, a service.Actor, slug string) (string, map[string]any) {
	p, err := s.svc.DeliverDecisions(ctx, a, slug, 0)
	if err != nil {
		s.cfg.Logger.Warn("decision delivery", "project", slug, "err", err)
		return "", nil
	}
	text := decisionDeliveryText(lang, p, s.svc.Loc)
	if text == "" {
		return "", nil
	}
	return text, map[string]any{"answers": decisionsJSON(p.Answers), "expired": decisionsJSON(p.Expired)}
}

// mcpDecisionCounts は project_summary に出す未届の回答と期限切れの件数を返す（届いた記録は残さない）。
// どちらも 0 件・確かめられないときは nil で、応答は件数を出す前と同じ形になる。
func (s *Server) mcpDecisionCounts(ctx context.Context, a service.Actor, slug string) map[string]any {
	n, err := s.svc.CountPendingDecisions(ctx, a, slug)
	if err != nil {
		s.cfg.Logger.Warn("decision counts", "project", slug, "err", err)
		return nil
	}
	if n.Answers == 0 && n.Expired == 0 {
		return nil
	}
	return map[string]any{"answers": n.Answers, "expired": n.Expired}
}

type (
	decisionIDArg struct {
		projectArg
		ID int64 `json:"id" jsonschema:"server.mcp.arg.decision.id"`
	}
	askDecisionIn struct {
		projectArg
		Issue         string   `json:"issue" jsonschema:"server.mcp.arg.decision.issue"`
		Kind          string   `json:"kind,omitempty" jsonschema:"server.mcp.arg.decision.kind"`
		Stage         string   `json:"stage,omitempty" jsonschema:"server.mcp.arg.decision.stage"`
		Question      string   `json:"question" jsonschema:"server.mcp.arg.decision.question"`
		Options       []string `json:"options" jsonschema:"server.mcp.arg.decision.options"`
		Recommended   int      `json:"recommended" jsonschema:"server.mcp.arg.decision.recommended"`
		ApproveChoice *int     `json:"approve_choice,omitempty" jsonschema:"server.mcp.arg.decision.approve_choice"`
		Rationale     string   `json:"rationale,omitempty" jsonschema:"server.mcp.arg.decision.rationale"`
		OnTimeout     string   `json:"on_timeout" jsonschema:"server.mcp.arg.decision.on_timeout"`
		ExpiresAt     string   `json:"expires_at,omitempty" jsonschema:"server.mcp.arg.decision.expires_at"`
		Answerer      string   `json:"answerer,omitempty" jsonschema:"server.mcp.arg.decision.answerer"`
		MachineLabel  string   `json:"machine_label,omitempty" jsonschema:"server.mcp.arg.decision.machine_label"`
	}
	listDecisionsIn struct {
		projectArg
		Limit int `json:"limit,omitempty" jsonschema:"server.mcp.arg.decision.limit"`
	}
	withdrawDecisionIn struct {
		decisionIDArg
		Note         string `json:"note,omitempty" jsonschema:"server.mcp.arg.decision.note"`
		MachineLabel string `json:"machine_label,omitempty" jsonschema:"server.mcp.arg.decision.machine_label"`
	}
)

func (s *Server) addDecisionMCPTools(srv *mcp.Server, lang i18n.Lang, ro *mcp.ToolAnnotations) {
	notDestructive := false

	addTool(srv, lang, &mcp.Tool{Name: "decision_ask", Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive},
		Description: i18n.T(lang, "server.mcp.tool.decision_ask")},
		func(ctx context.Context, req *mcp.CallToolRequest, in askDecisionIn) (*mcp.CallToolResult, any, error) {
			c, slug, err := s.mcpTimelinePostCall(ctx, req, in.Project, "decision_ask")
			if err != nil {
				return nil, nil, err
			}
			ask := decisionAskRequest{Issue: in.Issue, Kind: in.Kind, Stage: in.Stage, Question: in.Question, Options: in.Options, Recommended: in.Recommended,
				ApproveChoice: in.ApproveChoice, Rationale: in.Rationale, OnTimeout: in.OnTimeout, ExpiresAt: in.ExpiresAt, Answerer: in.Answerer,
				MachineLabel: in.MachineLabel}
			sin, err := ask.input(c.lang, slug)
			if err != nil {
				return nil, nil, s.toolError(c.lang, "decision_ask", err)
			}
			sin.LinkBase = s.notifyLinkBase()
			d, err := s.svc.AskDecision(ctx, c.actor, sin)
			if err != nil {
				return nil, nil, s.toolError(c.lang, "decision_ask", err)
			}
			return result(i18n.T(c.lang, "server.mcp.decision.asked", "id", d.Request.ID)+"\n"+decisionBlock(c.lang, *d, s.svc.Loc)+
				"\n\n"+decisionPromptHowto(c.lang, *d),
				map[string]any{"decision": toDecisionJSON(*d)}), nil, nil
		})

	addTool(srv, lang, &mcp.Tool{Name: "decision_list", Annotations: ro, Description: i18n.T(lang, "server.mcp.tool.decision_list")},
		func(ctx context.Context, req *mcp.CallToolRequest, in listDecisionsIn) (*mcp.CallToolResult, any, error) {
			c, slug, err := s.mcpTimelinePostCall(ctx, req, in.Project, "decision_list")
			if err != nil {
				return nil, nil, err
			}
			list, err := s.svc.ListDecisions(ctx, c.actor, slug, max(in.Limit, 0))
			if err != nil {
				return nil, nil, s.toolError(c.lang, "decision_list", err)
			}
			text := i18n.T(c.lang, "server.mcp.decision.none", "project", slug)
			if len(list) > 0 {
				blocks := make([]string, 0, len(list))
				for _, d := range list {
					blocks = append(blocks, decisionBlock(c.lang, d, s.svc.Loc))
				}
				text = i18n.T(c.lang, "server.mcp.decision.quote_note") + "\n\n" + strings.Join(blocks, "\n\n")
			}
			return result(text, map[string]any{"decisions": decisionsJSON(list), "count": len(list)}), nil, nil
		})

	addTool(srv, lang, &mcp.Tool{Name: "decision_status", Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive},
		Description: i18n.T(lang, "server.mcp.tool.decision_status")},
		func(ctx context.Context, req *mcp.CallToolRequest, in decisionIDArg) (*mcp.CallToolResult, any, error) {
			c, slug, err := s.mcpTimelinePostCall(ctx, req, in.Project, "decision_status")
			if err != nil {
				return nil, nil, err
			}
			// 依頼者のセッションが回答か期限切れを読んだら、hook の届けと同じ記録を残す（種類の選び方は service の ReadDecision）
			d, recorded, err := s.svc.ReadDecision(ctx, c.actor, slug, in.ID)
			if err != nil {
				return nil, nil, s.toolError(c.lang, "decision_status", err)
			}
			text := i18n.T(c.lang, "server.mcp.decision.quote_note") + "\n\n" + decisionBlock(c.lang, *d, s.svc.Loc)
			return result(text, map[string]any{"decision": toDecisionJSON(*d), "recorded": recorded}), nil, nil
		})

	addTool(srv, lang, &mcp.Tool{Name: "decision_withdraw", Annotations: &mcp.ToolAnnotations{DestructiveHint: &notDestructive},
		Description: i18n.T(lang, "server.mcp.tool.decision_withdraw")},
		func(ctx context.Context, req *mcp.CallToolRequest, in withdrawDecisionIn) (*mcp.CallToolResult, any, error) {
			c, slug, err := s.mcpTimelinePostCall(ctx, req, in.Project, "decision_withdraw")
			if err != nil {
				return nil, nil, err
			}
			d, err := s.svc.WithdrawDecision(ctx, c.actor, service.DecisionWithdrawInput{Project: slug, ID: in.ID, Note: in.Note, MachineLabel: in.MachineLabel})
			if err != nil {
				return nil, nil, s.toolError(c.lang, "decision_withdraw", err)
			}
			return result(i18n.T(c.lang, "server.mcp.decision.withdrawn", "id", d.Request.ID), map[string]any{"decision": toDecisionJSON(*d)}), nil, nil
		})
}
