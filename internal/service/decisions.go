package service

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/mdformat"
	"github.com/howashoji/looptrack/internal/store"
)

// 判断の依頼。AI のセッションが利用者に判断か承認を求め、回答が届くまでを記録する。規則（項目の検査は domain・
// 権限・回答の経路・状態・届け先）はこのファイルの 1 か所に置き、REST・MCP・CLI・Web はここの関数を呼ぶ。
//
// 表は 3 つとも追記専用（依頼・出来事・届いた記録）。いまの状態は出来事から引き、期限切れは読む時点で判定する（行は書き換えない）。
// 出来事は依頼ごとに 1 行までで、回答と取り下げが競っても先に入った 1 行だけが残る（2 行目は一意の索引で拒まれ Conflict にする）。
//
// 出せるのは、プロジェクト別ルール decision.requests が入のプロジェクトの editor 以上。回答者は editor 以上の参加者で、
// 省けば依頼者本人。回答は回答者の本人だけが行える。経路は Web と prompt の 2 つだけで、CLI・MCP・API の通常の経路からは受けない
// （AI が自分で答えて進むのを防ぐため）。prompt は AI の質問のツールで利用者が選んだ答えを hook が送る経路で、依頼を出したのと
// 同じセッションから、依頼の選択肢と同じ文字列で送られたときだけ通す。hook は AI と同じトークンで送るので、AI が API を直接
// 叩けば作れる。止めるのはうっかりの水準（docs/server/DESIGN.md の判断の依頼の節）。
// 回答は同じ取引で止めているイシューに「判断:」のコメントを足す。コメントが拒まれたら出来事も残さない。
//
// 届けは依頼を出したセッションに、まだ届けていない回答と期限切れを返す。届いた記録は種類ごとに分けて持つので、
// 期限切れを届けた後に来た回答はもう一度届く。届けは decision.requests が入のプロジェクトだけで行う（切なら空を返す）。
// 経路は hook（POST …/decisions/deliver）と MCP の next・set_status の添え書きの 2 つで、どちらも DeliverDecisions を通る。
// DeliverDecisions は記録を先に付け、新しく付けられたものだけを返す。記録は (依頼・利用者・セッション・種類) ごとに 1 行なので、
// 同じセッションの経路が重なっても同じものを届けるのは片方だけになる。引き換えに、記録の後で届ける側が落ちると届かないまま
// 記録が残る（decision_status と GET …/decisions/{id} で読み直せる）。
//
// 人のターミナルから読むだけの経路（CLI の decision show が使う GetDecision）と、MCP の project_summary が件数だけを出す
// CountPendingDecisions は記録を残さない（project_summary は読み取り専用のツールなので、届けは next・set_status・decision_status に限る）。

// defaultDecisionLimit・maxDecisionLimit は一覧と届けの件数の既定と上限。
const (
	defaultDecisionLimit = 50
	maxDecisionLimit     = 200
)

// MaxDecisionNoteBytes は回答に添える文の上限（バイト）。連絡の本文と同じにそろえる（どちらも相手の AI の文脈に入るため）。
const MaxDecisionNoteBytes = MaxMessageBytes

// DecisionAskInput は判断の依頼を出す入力。選択肢と推奨の番号は 1 から数える。
type DecisionAskInput struct {
	Project string
	// Issue は止めているイシューの ID（必須）
	Issue string
	// Kind は decision か approval（空なら decision）
	Kind        string
	Question    string
	Options     []string
	Recommended int
	Rationale   string
	// OnTimeout は答えが無いまま期限を過ぎたときの扱い（wait / recommended）
	OnTimeout string
	// ExpiresAt は期限（無ければゼロ値。OnTimeout が recommended なら必須）
	ExpiresAt time.Time
	// Answerer は回答者の login（me は自分。空なら依頼者本人）
	Answerer string
	// MachineLabel は出した端末のラベル
	MachineLabel string
	// Stage は承認する段（solution / design / plan。空なら段を持たない）
	Stage string
	// ApproveChoice は承認に当たる選択肢の番号（1 から。無ければ nil）。kind approval で必須、decision では渡せない
	ApproveChoice *int
	// LinkBase は回答者への知らせに付ける受信箱のリンクの基点（https://host/looptrack。空ならリンクを付けない）。
	// 公開の URL は要求ごとに決まるので、ハンドラが渡す
	LinkBase string
}

// DecisionAnswerInput は回答の入力。Choice は選んだ選択肢の番号（1 から）。選択肢に無い答えは Choice を 0 にして Note だけで返す。
// 経路 prompt では Choice を使わず、Option（利用者が選んだ選択肢の文字列）から番号を決める。
type DecisionAnswerInput struct {
	Project string
	ID      int64
	Choice  int
	Option  string
	// Question は経路 prompt で利用者に示した問いの文（domain.DecisionPromptQuestionOK の形のときだけ回答として扱う）
	Question string
	// MultiSelect は経路 prompt の問いが複数選択だったか（判断の依頼は単一の選択なので、複数選択の答えは記録しない）
	MultiSelect bool
	// CheckOnly は経路 prompt の問いを、利用者に見せる前に照合するだけの要求（記録しない）。Option は見ず、
	// 代わりに Options（質問のツールに並べる選択肢の label）を 1 つずつ promptChoice で照合する。
	// 照合は回答と同じこの関数の判定を通すので、答えた後の拒否と見せる前の拒否が食い違わない
	CheckOnly    bool
	Options      []string
	Note         string
	MachineLabel string
}

// DecisionViaPrompt は AI の質問のツールで利用者が答え、hook が送った回答の経路。
const DecisionViaPrompt = "prompt"

// promptRecommendedMark は質問のツール（Claude Code の AskUserQuestion）が推奨の選択肢の label の末尾に付ける印。
const promptRecommendedMark = " (Recommended)"

// promptChoice は経路 prompt の回答の選択肢の番号。依頼の選択肢のどれかと文字列がそのまま一致したときだけ返す
// （選択肢に無い答え・複数の選択は記録しない）。そのままでは一致せず、末尾が推奨の印（promptRecommendedMark）のときだけ、
// 印を 1 つ外して同じく完全一致で見直す。AI は質問のツールの作法で推奨の選択肢に印を付けがちで、印の付いた label は
// 利用者が選んだ選択肢そのものだから。外すのは大小も空白も印と同じ形だけで、印を含む選択肢の文字列はそのまま一致が先に当たる。
func promptChoice(r store.DecisionRequest, option string) (int, bool) {
	if option == "" {
		return 0, false
	}
	if c, ok := exactChoice(r.Options, option); ok {
		return c, true
	}
	if base, ok := strings.CutSuffix(option, promptRecommendedMark); ok && base != "" {
		return exactChoice(r.Options, base)
	}
	return 0, false
}

// exactChoice は options のうち option と文字列がそのまま一致する選択肢の番号（1 始まり）。
func exactChoice(options []string, option string) (int, bool) {
	for i, o := range options {
		if o == option {
			return i + 1, true
		}
	}
	return 0, false
}

// DecisionWithdrawInput は取り下げの入力。
type DecisionWithdrawInput struct {
	Project      string
	ID           int64
	Note         string
	MachineLabel string
}

// Decision は依頼 1 件と、読んだ時点の状態（domain.DecisionState*）。
type Decision struct {
	Request store.DecisionRequest
	State   string
	// Receipts は届いた記録（1 件を読む GetDecision・ReadDecision だけが埋める。一覧と届けでは nil）
	Receipts []store.DecisionRequestReceipt
	// PromptAnswerable は、依頼を出したセッションがプロンプト（質問のツールと hook）の答えを記録できるか
	// （AskDecision だけが埋める。ほかの読み出しでは偽）。偽なら依頼の応答の案内は Web の受信箱にする。
	PromptAnswerable bool
}

// DecisionPromptAnswerable は、a が出した依頼にプロンプトで答えて記録できるか。経路 prompt の答えは依頼者のセッションと
// 同じセッション ID のときだけ記録する（AnswerDecision）。hook が送るのは会話のセッション ID なので、依頼者のセッションが
// 器の ID（SessionKindHost）だと一致しない。器の ID を答えの側でも受けると、同じ窓の別の会話の答えまで記録できてしまうので
// 通す側は広げず、案内を Web の受信箱に替える。
func DecisionPromptAnswerable(a Actor) bool {
	return a.SessionKind != SessionKindHost
}

// DecisionPending は依頼を出したセッションへの届け。Answers は回答、Expired は答えが無いまま期限を過ぎたもの。
type DecisionPending struct {
	Answers []Decision
	Expired []Decision
}

// DecisionReceipt は届いた記録 1 件の指定（Kind は store.DecisionReceiptDeliver か store.DecisionReceiptExpire）。
type DecisionReceipt struct {
	ID   int64
	Kind string
}

func (s *Service) decisionOf(r store.DecisionRequest) Decision {
	action := ""
	if r.Event != nil {
		action = r.Event.Action
	}
	return Decision{Request: r, State: domain.DecisionState(action, r.ExpiresAt, s.Now())}
}

func decisionLimit(n int) int {
	if n <= 0 {
		n = defaultDecisionLimit
	}
	return min(n, maxDecisionLimit)
}

// decisionAudit は端末のラベルとセッション ID（相手の画面と AI の文脈に出る値）を確かめ、整えたラベルを返す。
func decisionAudit(a Actor, machineLabel string) (string, error) {
	label, err := cleanTranscriptLabel("machine_label", machineLabel)
	if err != nil {
		return "", err
	}
	if err := checkMessageText("machine_label", label); err != nil {
		return "", err
	}
	if err := checkMessageText("session", a.SessionID); err != nil {
		return "", err
	}
	return label, nil
}

// checkDecisionNote は回答・取り下げに添える文を確かめる（空でよい。改行とタブのほかの制御文字・上限・秘密を拒む）。
// コメントの秘密の検査は comment.reject_secret を切にしたプロジェクトでは通すが、添える文は出来事の行にも残るので、ここで必ず拒む。
func checkDecisionNote(note string) error {
	bad := func(r rune) bool { return messageBadRune(r) && r != '\n' && r != '\t' }
	if !utf8.ValidString(note) || strings.ContainsFunc(strings.ReplaceAll(note, "\r\n", "\n"), bad) {
		return errm(Invalid, "invalid_argument", i18n.M("service.err.decision.note_encoding"))
	}
	if len(note) > MaxDecisionNoteBytes {
		return errm(Rejected, "decision_note_too_large", i18n.M("service.err.decision.note_too_large", "bytes", len(note), "max", MaxDecisionNoteBytes))
	}
	if f, ok := domain.FindSecret(note); ok {
		return errm(Rejected, "decision_secret", i18n.M("service.err.decision.note_secret", "line", f.Line, "label", f.Label))
	}
	return nil
}

// decisionAnswerer は回答者を引く。無い利用者・無効の利用者・editor 以上の参加者でない利用者を同じ理由で拒む（利用者の有無を探られないため）。
func (s *Service) decisionAnswerer(ctx context.Context, me store.User, p store.Project, login string) (store.User, error) {
	login = strings.TrimSpace(login)
	if login == "" || login == "me" || login == me.Login {
		return me, nil
	}
	reject := errm(Invalid, "decision_answerer", i18n.M("service.err.decision.answerer", "slug", p.Slug))
	u, err := store.UserByLogin(ctx, s.DB, login)
	if errors.Is(err, store.ErrNotFound) {
		return u, reject
	}
	if err != nil {
		return u, err
	}
	if u.Disabled {
		return u, reject
	}
	// 参加者だけを見る（参加していない管理者は回答者にしない）
	role, err := store.MemberRole(ctx, s.DB, p.ID, u.ID)
	if err != nil {
		return u, err
	}
	if !canSendMessage(role) {
		return u, reject
	}
	return u, nil
}

// AskDecision は判断の依頼を出す。止めているセッションと届け先は Actor のセッション、経路は Actor の経路になる。
func (s *Service) AskDecision(ctx context.Context, a Actor, in DecisionAskInput) (*Decision, error) {
	if strings.TrimSpace(in.Kind) == "" {
		in.Kind = domain.DecisionKindDecision
	}
	din := domain.DecisionInput{Kind: strings.TrimSpace(in.Kind), Question: in.Question, Options: in.Options, Recommended: in.Recommended,
		Rationale: in.Rationale, Issue: in.Issue, OnTimeout: strings.TrimSpace(in.OnTimeout), ExpiresAt: in.ExpiresAt,
		Stage: strings.TrimSpace(in.Stage), ApproveChoice: in.ApproveChoice}
	if err := din.Validate(); err != nil {
		var de *domain.DecisionError
		if errors.As(err, &de) && de.Secret {
			return nil, erri(Rejected, "decision_secret", err)
		}
		return nil, erri(Invalid, "invalid_argument", err)
	}
	// 期限は読む時点の時刻より後に限る（出した瞬間に期限切れになる依頼は作らない）
	if !in.ExpiresAt.IsZero() && !in.ExpiresAt.After(s.Now()) {
		return nil, errm(Invalid, "invalid_argument", i18n.M("service.err.decision.expires_past"))
	}
	label, err := decisionAudit(a, in.MachineLabel)
	if err != nil {
		return nil, err
	}
	u, p, role, err := s.memoryAccess(ctx, a, strings.TrimSpace(in.Project))
	if err != nil {
		return nil, err
	}
	if !canSendMessage(role) {
		return nil, errm(Forbidden, "forbidden", i18n.M("service.err.decision.forbidden", "slug", p.Slug))
	}
	if err := checkProjectActive(ctx, s.DB, p); err != nil {
		return nil, err
	}
	rules, err := rulesOf(p)
	if err != nil {
		return nil, err
	}
	if !rules.DecisionRequestsEnabled() {
		return nil, errm(Rejected, "decision_requests_off", i18n.M("service.err.decision.off", "slug", p.Slug, "key", "decision.requests"))
	}
	row, err := s.Locate(ctx, strings.TrimSpace(in.Issue), p.ID)
	if err != nil {
		return nil, err
	}
	issue, err := s.Detail(ctx, p, row.ID)
	if err != nil {
		return nil, err
	}
	if slices.Contains(domain.ClosedStatuses, issue.Item.Status) {
		return nil, errm(Rejected, "decision_issue_closed", i18n.M("service.err.decision.issue_closed", "id", row.DisplayID, "status", issue.Item.Status))
	}
	answerer, err := s.decisionAnswerer(ctx, u, p, in.Answerer)
	if err != nil {
		return nil, err
	}
	r := store.DecisionRequest{ProjectID: p.ID, IssueID: row.ID, IssueDisplay: row.DisplayID, Kind: din.Kind, Question: in.Question,
		Options: in.Options, Recommended: int64(in.Recommended), Rationale: in.Rationale, BlockingSession: a.SessionID, OnTimeout: din.OnTimeout,
		ExpiresAt: in.ExpiresAt, AnswererUserID: answerer.ID, AnswererLogin: answerer.Login, RequesterUserID: u.ID, RequesterLogin: u.Login,
		RequesterMachine: label, RequesterSession: a.SessionID, TokenID: a.TokenID, Via: a.Via, CreatedAt: s.Now(), Stage: din.Stage}
	if in.ApproveChoice != nil {
		r.ApproveChoice, r.HasApproveChoice = int64(*in.ApproveChoice), true
	}
	if r.Via == "" {
		r.Via = "api"
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := checkProjectActive(ctx, tx, p); err != nil {
			return err
		}
		id, err := store.InsertDecisionRequest(ctx, tx, r)
		r.ID = id
		return err
	})
	if err != nil {
		return nil, err
	}
	// 知らせは記録の後で送る。送り先が無い・遅い・落ちていても依頼は記録済みで、ここでは待たない（notify_webhook.go）
	s.notifyDecision(ctx, answerer, r, p.Slug, in.LinkBase)
	d := s.decisionOf(r)
	d.PromptAnswerable = DecisionPromptAnswerable(a)
	return &d, nil
}

// decisionByID はプロジェクトの依頼 1 件を引く（無ければ 404）。
func (s *Service) decisionByID(ctx context.Context, p store.Project, id int64) (store.DecisionRequest, error) {
	r, err := store.DecisionRequestByID(ctx, s.DB, p.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		return r, errm(NotFound, "not_found", i18n.M("service.err.decision.not_found", "id", id))
	}
	return r, err
}

// decisionClosed は出来事が既にある依頼への Conflict。
func decisionClosed(r store.DecisionRequest) *Error {
	return errm(Conflict, "decision_closed", i18n.M("service.err.decision.closed", "id", r.ID, "action", r.Event.Action))
}

// WithdrawDecision は依頼を取り下げる。依頼者本人だけが行える。回答か取り下げが既にあれば Conflict。
func (s *Service) WithdrawDecision(ctx context.Context, a Actor, in DecisionWithdrawInput) (*Decision, error) {
	if err := checkDecisionNote(in.Note); err != nil {
		return nil, err
	}
	label, err := decisionAudit(a, in.MachineLabel)
	if err != nil {
		return nil, err
	}
	u, p, role, err := s.memoryAccess(ctx, a, strings.TrimSpace(in.Project))
	if err != nil {
		return nil, err
	}
	// 役割は操作した時点で見る（依頼の後に viewer に下げられた依頼者は取り下げられない）
	if !canSendMessage(role) {
		return nil, errm(Forbidden, "forbidden", i18n.M("service.err.decision.forbidden", "slug", p.Slug))
	}
	r, err := s.decisionByID(ctx, p, in.ID)
	if err != nil {
		return nil, err
	}
	if r.RequesterUserID != u.ID {
		return nil, errm(Forbidden, "forbidden", i18n.M("service.err.decision.not_requester", "id", r.ID))
	}
	if r.Event != nil {
		return nil, decisionClosed(r)
	}
	e := store.DecisionRequestEvent{RequestID: r.ID, ProjectID: p.ID, Action: store.DecisionActionWithdraw, Note: in.Note, ActorUserID: u.ID,
		ActorLogin: u.Login, ActorMachine: label, ActorSession: a.SessionID, TokenID: a.TokenID, Via: a.Via, CreatedAt: s.Now()}
	if e.Via == "" {
		e.Via = "api"
	}
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		if err := checkProjectActive(ctx, tx, p); err != nil {
			return err
		}
		id, err := store.InsertDecisionRequestEvent(ctx, tx, e)
		// 競った回答か取り下げが先に入ったときの Conflict。テストは置かない（判定が外れても 500 でうるさく落ちるので、踏んだ人がその場で気づける）
		if store.IsDuplicateKey(err) {
			return errm(Conflict, "decision_closed", i18n.M("service.err.decision.closed_race", "id", r.ID))
		}
		e.ID = id
		return err
	})
	if err != nil {
		return nil, err
	}
	r.Event = &e
	d := s.decisionOf(r)
	return &d, nil
}

// decisionComment は回答のコメントの本文（先頭は「判断:」。英語なら Decision:。どちらも domain.LeadWord が判断と読む）。
// 文言は回答した利用者の言語で作る（コメントは DB に残る文面なので、書いた人の言語にする）。
func decisionComment(lang i18n.Lang, r store.DecisionRequest, choice int, note string) string {
	var text string
	if choice > 0 {
		text = i18n.T(lang, "service.decision.comment.choice", "id", r.ID, "choice", choice, "option", r.Options[choice-1],
			"question", r.Question)
	} else {
		text = i18n.T(lang, "service.decision.comment.note_only", "id", r.ID, "question", r.Question)
	}
	if strings.TrimSpace(note) != "" {
		text += "\n\n" + note
	}
	return text
}

// decisionCommentPrompt は経路 prompt の回答のコメントに、経路が分かる 1 行を足す（「判断:」の行は先頭のまま）。
func decisionCommentPrompt(lang i18n.Lang, text string) string {
	head, rest, _ := strings.Cut(text, "\n")
	head += "\n" + i18n.T(lang, "service.decision.comment.via_prompt")
	if rest != "" {
		head += "\n" + rest
	}
	return head
}

// AnswerDecision は依頼に答える。経路は Web か prompt で、回答者の本人だけが行える。回答の出来事と止めているイシューへの「判断:」の
// コメントを同じ取引で入れる（コメントが拒まれたら出来事も残らない）。期限を過ぎた依頼にも答えられる。
// prompt は依頼を出したセッションからだけ受け、選択肢の番号は in.Option の文字列から決める（in.Choice は使わない）。
func (s *Service) AnswerDecision(ctx context.Context, a Actor, in DecisionAnswerInput) (*Decision, error) {
	prompt := a.Via == DecisionViaPrompt
	if a.Via != "web" && !prompt {
		return nil, errm(Forbidden, "decision_answer_web_only", i18n.M("service.err.decision.answer_web_only"))
	}
	if in.CheckOnly && !prompt {
		return nil, errm(Invalid, "invalid_argument", i18n.M("service.err.decision.answer_web_only"))
	}
	if prompt {
		in.Choice = 0
		if strings.TrimSpace(a.SessionID) == "" {
			return nil, errm(Forbidden, "decision_prompt_session", i18n.M("service.err.decision.prompt_no_session"))
		}
		if in.Option == "" && !in.CheckOnly {
			return nil, errm(Invalid, "decision_prompt_option", i18n.M("service.err.decision.prompt_option_empty"))
		}
		// 複数選択の答えは label をカンマでつなぐので、選択肢の文字列に「A, B」があると一致しうる。単一の選択の問いだけを受ける
		if in.MultiSelect {
			return nil, errm(Invalid, "decision_prompt_multi", i18n.M("service.err.decision.prompt_multi", "id", in.ID))
		}
	}
	if err := checkDecisionNote(in.Note); err != nil {
		return nil, err
	}
	if !prompt && in.Choice == 0 && strings.TrimSpace(in.Note) == "" {
		return nil, errm(Invalid, "invalid_argument", i18n.M("service.err.decision.answer_empty"))
	}
	label, err := decisionAudit(a, in.MachineLabel)
	if err != nil {
		return nil, err
	}
	u, p, role, err := s.memoryAccess(ctx, a, strings.TrimSpace(in.Project))
	if err != nil {
		return nil, err
	}
	// 役割は操作した時点で見る（依頼の後に viewer に下げられた回答者は答えられない。viewer はコメントを書けないため）
	if !canSendMessage(role) {
		return nil, errm(Forbidden, "forbidden", i18n.M("service.err.decision.answer_forbidden", "slug", p.Slug))
	}
	r, err := s.decisionByID(ctx, p, in.ID)
	if err != nil {
		return nil, err
	}
	if r.AnswererUserID != u.ID {
		return nil, errm(Forbidden, "forbidden", i18n.M("service.err.decision.not_answerer", "id", r.ID))
	}
	if prompt {
		// 依頼を出したセッションの質問への答えだけを受ける（別のセッションが同じトークンで送った答えは記録しない）
		if r.RequesterSession == "" || r.RequesterSession != a.SessionID {
			return nil, errm(Forbidden, "decision_prompt_session", i18n.M("service.err.decision.prompt_session", "id", r.ID))
		}
		// 答えの済んだ依頼・取り下げた依頼は、問いの形より先に閉じていると返す。形の拒否は書き出しを直して尋ね直すよう案内するので、
		// 閉じた依頼に返すと AI に答えの済んだ承認を尋ね直させてしまう
		if r.Event != nil {
			return nil, decisionClosed(r)
		}
		// 依頼から作った形の問いへの答えだけを受ける（印を含むだけの別の問いの答えが、選択肢と同じ文字列でも記録されないように）
		if !domain.DecisionPromptQuestionOK(in.Question, r.ID, r.Question) {
			return nil, errm(Invalid, "decision_prompt_question", i18n.M("service.err.decision.prompt_question", "id", r.ID,
				"head", domain.DecisionPromptHead(a.Lang, r.ID, r.Question)))
		}
		if in.CheckOnly {
			// 並べる選択肢の label は、どれを選ばれても記録できる文字列でなければならない（質問のツールが足す「その他」の自由記述は
			// label に入らないので見ない）
			for _, o := range in.Options {
				if _, ok := promptChoice(r, o); !ok {
					return nil, errm(Invalid, "decision_prompt_option", i18n.M("service.err.decision.prompt_option_label", "id", r.ID,
						"label", o, "options", strings.Join(r.Options, " / ")))
				}
			}
			d := s.decisionOf(r)
			return &d, nil
		}
		c, ok := promptChoice(r, in.Option)
		if !ok {
			return nil, errm(Invalid, "decision_prompt_option", i18n.M("service.err.decision.prompt_option", "id", r.ID))
		}
		in.Choice = c
	}
	if in.Choice < 0 || in.Choice > len(r.Options) {
		return nil, errm(Invalid, "invalid_argument", i18n.M("service.err.decision.choice", "value", in.Choice, "max", len(r.Options)))
	}
	if r.Event != nil {
		return nil, decisionClosed(r)
	}
	rules, err := rulesOf(p)
	if err != nil {
		return nil, err
	}
	e := store.DecisionRequestEvent{RequestID: r.ID, ProjectID: p.ID, Action: store.DecisionActionAnswer, Choice: int64(in.Choice),
		HasChoice: in.Choice > 0, Note: in.Note, ActorUserID: u.ID, ActorLogin: u.Login, ActorMachine: label, ActorSession: a.SessionID,
		TokenID: a.TokenID, Via: a.Via, CreatedAt: s.Now()}
	text := decisionComment(a.Lang, r, in.Choice, in.Note)
	// コメントとイシューの出来事の経路は、要求の経路（prompt は hook がトークンで送る API）で残す。経路 prompt は判断の依頼の
	// 出来事にだけ残し、コメントには経路が分かる文を足す（イシューの出来事とコメントの表の経路の制約は変えない）
	ca := a
	if prompt {
		ca.Via = "api"
		text = decisionCommentPrompt(a.Lang, text)
	}
	_, err = s.mutate(ctx, ca, p, r.IssueID, 0, func(tx *sql.Tx, doc *mdformat.Document, it domain.Issue, now string) (change, error) {
		// 出来事を先に入れる。2 行目は一意の索引で拒まれるので、競った回答と取り下げのどちらかだけが残る。
		// この Conflict の経路にはテストを置かない。判定が外れても 500 でうるさく落ちるので、踏んだ人がその場で気づける
		id, err := store.InsertDecisionRequestEvent(ctx, tx, e)
		if store.IsDuplicateKey(err) {
			return change{}, errm(Conflict, "decision_closed", i18n.M("service.err.decision.closed_race", "id", r.ID))
		}
		if err != nil {
			return change{}, err
		}
		e.ID = id
		// コメントの検査は AddComment と同じ関数を通す。拒まれたら取引ごと取り消すので、上の出来事の行も残らない
		detail, _, err := appendComment(ctx, tx, doc, it, now, r.IssueID, text, nil, commentOpts{Rules: rules, Lang: a.Lang})
		if err != nil {
			return change{}, err
		}
		detail["kind"] = domain.LeadDecision
		detail["decision_request"] = r.ID
		if prompt {
			detail["decision_via"] = DecisionViaPrompt
		}
		return change{kind: "comment", detail: detail}, nil
	})
	if err != nil {
		return nil, err
	}
	r.Event = &e
	d := s.decisionOf(r)
	return &d, nil
}

// GetDecision は依頼 1 件を読んだ時点の状態つきで返す（プロジェクトの参加者なら読める）。
func (s *Service) GetDecision(ctx context.Context, a Actor, slug string, id int64) (*Decision, error) {
	_, p, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return nil, err
	}
	r, err := s.decisionByID(ctx, p, id)
	if err != nil {
		return nil, err
	}
	d := s.decisionOf(r)
	if d.Receipts, err = store.DecisionRequestReceipts(ctx, s.DB, r.ID); err != nil {
		return nil, err
	}
	return &d, nil
}

// ReadDecision は依頼 1 件を読み、読んだのが届け先（依頼者のセッション）なら届いた記録を付けて、新しく付けた件数を返す。
// 回答済みなら deliver、期限切れなら expire を付ける（hook の届けと同じ記録。次の届けで同じものを入れ直さない）。
// 待ち・取り下げは何も付けず、届け先でない読み手の記録は MarkDecisionsDelivered が黙って飛ばす。MCP の decision_status が使う。
func (s *Service) ReadDecision(ctx context.Context, a Actor, slug string, id int64) (*Decision, int64, error) {
	d, err := s.GetDecision(ctx, a, slug, id)
	if err != nil {
		return nil, 0, err
	}
	kind := ""
	switch d.State {
	case domain.DecisionStateAnswered:
		kind = store.DecisionReceiptDeliver
	case domain.DecisionStateExpired:
		kind = store.DecisionReceiptExpire
	}
	if kind == "" {
		return d, 0, nil
	}
	n, err := s.MarkDecisionsDelivered(ctx, a, slug, []DecisionReceipt{{ID: d.Request.ID, Kind: kind}})
	if err != nil {
		return nil, 0, err
	}
	if n > 0 { // 付けた記録も結果の receipts に入れる
		if d.Receipts, err = store.DecisionRequestReceipts(ctx, s.DB, d.Request.ID); err != nil {
			return nil, 0, err
		}
	}
	return d, n, nil
}

// ListDecisions はプロジェクトの依頼を id の順に、読んだ時点の状態つきで limit 件まで返す（0 なら既定。上限で丸める）。
func (s *Service) ListDecisions(ctx context.Context, a Actor, slug string, limit int) ([]Decision, error) {
	_, p, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return nil, err
	}
	rows, err := store.ListDecisionRequests(ctx, s.DB, p.ID, false, decisionLimit(limit))
	if err != nil {
		return nil, err
	}
	out := make([]Decision, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.decisionOf(r))
	}
	return out, nil
}

// PendingDecisions は Actor のセッションが出した依頼のうち、まだ届けていない回答と期限切れを返す（届いた記録は付けない）。
// 届け先は依頼を出したセッション（セッションの無い依頼は、セッションの無い読み手）。decision.requests が切のプロジェクトでは空を返す。
func (s *Service) PendingDecisions(ctx context.Context, a Actor, slug string, limit int) (*DecisionPending, error) {
	u, p, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return nil, err
	}
	rules, err := rulesOf(p)
	if err != nil {
		return nil, err
	}
	if !rules.DecisionRequestsEnabled() {
		return &DecisionPending{Answers: []Decision{}, Expired: []Decision{}}, nil
	}
	limit = decisionLimit(limit)
	answers, err := store.DecisionAnswersToDeliver(ctx, s.DB, p.ID, u.ID, a.SessionID, limit)
	if err != nil {
		return nil, err
	}
	expired, err := store.DecisionExpiriesToDeliver(ctx, s.DB, p.ID, u.ID, a.SessionID, s.Now(), limit)
	if err != nil {
		return nil, err
	}
	out := &DecisionPending{Answers: []Decision{}, Expired: []Decision{}}
	for _, r := range answers {
		out.Answers = append(out.Answers, s.decisionOf(r))
	}
	for _, r := range expired {
		out.Expired = append(out.Expired, s.decisionOf(r))
	}
	return out, nil
}

// MarkDecisionsDelivered は Actor のセッションに届いた記録を付け、新しく付けた件数を返す。届け先でない依頼と、
// 種類に合わない状態の依頼（回答の無い deliver・期限切れでない expire）は黙って飛ばす（MarkMessagesRead と同じ）。
func (s *Service) MarkDecisionsDelivered(ctx context.Context, a Actor, slug string, receipts []DecisionReceipt) (int64, error) {
	if len(receipts) > maxDecisionLimit {
		return 0, errm(Invalid, "invalid_argument", i18n.M("service.err.decision.too_many_receipts", "max", maxDecisionLimit))
	}
	u, p, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return 0, err
	}
	now := s.Now()
	byKind := map[string][]store.DecisionRequestReceipt{}
	for _, rc := range receipts {
		if rc.Kind != store.DecisionReceiptDeliver && rc.Kind != store.DecisionReceiptExpire {
			return 0, errm(Invalid, "invalid_argument", i18n.M("service.err.decision.receipt_kind", "value", strconv.Quote(rc.Kind)))
		}
		r, err := store.DecisionRequestByID(ctx, s.DB, p.ID, rc.ID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return 0, err
		}
		if r.RequesterUserID != u.ID || r.RequesterSession != a.SessionID {
			continue
		}
		state := s.decisionOf(r).State
		if (rc.Kind == store.DecisionReceiptDeliver && state != domain.DecisionStateAnswered) ||
			(rc.Kind == store.DecisionReceiptExpire && state != domain.DecisionStateExpired) {
			continue
		}
		byKind[rc.Kind] = append(byKind[rc.Kind], store.DecisionRequestReceipt{RequestID: r.ID, UserID: u.ID, SessionID: a.SessionID, CreatedAt: now})
	}
	var n int64
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		n = 0
		for _, kind := range []string{store.DecisionReceiptDeliver, store.DecisionReceiptExpire} {
			k, err := store.InsertDecisionRequestReceipts(ctx, tx, kind, byKind[kind])
			if err != nil {
				return err
			}
			n += k
		}
		return nil
	})
	return n, err
}

// DecisionCounts は届けを待っている件数（Answers は回答、Expired は答えが無いまま期限を過ぎたもの）。種類ごとに上限の件数で丸める。
type DecisionCounts struct {
	Answers int
	Expired int
}

// CountPendingDecisions は Actor のセッションに未届の回答と期限切れの件数を返し、届いた記録は付けない。
// 読み取り専用の経路（MCP の project_summary）が使う。中身は返さないので、受け取るのは DeliverDecisions か hook の経路になる。
func (s *Service) CountPendingDecisions(ctx context.Context, a Actor, slug string) (DecisionCounts, error) {
	p, err := s.PendingDecisions(ctx, a, slug, maxDecisionLimit)
	if err != nil {
		return DecisionCounts{}, err
	}
	return DecisionCounts{Answers: len(p.Answers), Expired: len(p.Expired)}, nil
}

// DeliverDecisions は Actor のセッションに未届の回答と期限切れを limit 件まで（0 なら既定。上限で丸める）選び、
// 届いた記録（回答は deliver・期限切れは expire）を先に付けて、この呼び出しで新しく記録できたものだけを返す。
// hook の届け（POST …/decisions/deliver）と MCP の next・set_status の添え書きはこの関数だけを通る。
// 記録は 1 件ずつ主キーの重複で取り合う（INSERT IGNORE の行数が 1 のものだけが自分の分）。同じセッションの経路が重なっても、
// 取引の分離の水準に頼らずに同じ依頼を返すのは片方だけになる。記録の途中で失敗したら誤りを返し、それまでに付けた記録は残る
// （届かないまま「届いた」と残るが、decision_status と GET …/decisions/{id} で読み直せる）。
func (s *Service) DeliverDecisions(ctx context.Context, a Actor, slug string, limit int) (*DecisionPending, error) {
	p, err := s.PendingDecisions(ctx, a, slug, limit)
	if err != nil {
		return nil, err
	}
	out := &DecisionPending{Answers: []Decision{}, Expired: []Decision{}}
	if len(p.Answers)+len(p.Expired) == 0 {
		return out, nil
	}
	if s.DecisionsRead != nil {
		s.DecisionsRead()
	}
	u, _, _, err := s.memoryAccess(ctx, a, strings.TrimSpace(slug))
	if err != nil {
		return nil, err
	}
	claim := func(d Decision, kind string) (bool, error) {
		n, err := store.InsertDecisionRequestReceipts(ctx, s.DB, kind, []store.DecisionRequestReceipt{
			{RequestID: d.Request.ID, UserID: u.ID, SessionID: a.SessionID, CreatedAt: s.Now()}})
		return n == 1, err
	}
	for _, d := range p.Answers {
		ok, err := claim(d, store.DecisionReceiptDeliver)
		if err != nil {
			return nil, err
		}
		if ok {
			out.Answers = append(out.Answers, d)
		}
	}
	for _, d := range p.Expired {
		ok, err := claim(d, store.DecisionReceiptExpire)
		if err != nil {
			return nil, err
		}
		if ok {
			out.Expired = append(out.Expired, d)
		}
	}
	return out, nil
}
