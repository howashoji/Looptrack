package domain

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/howashoji/looptrack/internal/i18n"
)

// プロジェクト別ルール（DESIGN.md §9-1）。projects.rules の JSON を解釈して判定する。
// ルールはデータで持ち、コードにプロジェクト固有の分岐を入れない。メッセージは rules の message テンプレートで
// 上書きでき、{id} {status} {hit} {bugs} {count} を置き換える。

// Rules は 1 プロジェクトのルール。nil のルールは無効。
type Rules struct {
	ForbidStatus          *ForbidStatusRule    `json:"forbid_status,omitempty"`
	RequireCommentBefore  *RequireCommentRule  `json:"require_comment_before,omitempty"`
	DoneRequiresKeyword   *KeywordRule         `json:"done_requires_keyword,omitempty"`
	ForbidCheckboxPattern *CheckboxPatternRule `json:"forbid_checkbox_pattern,omitempty"`
	// ZeroBugGate は撤去したゼロバグゲート（2026-09-20）の名残。解釈も判定もしない。
	// ParseRules が DisallowUnknownFields を使うため、DB の projects.rules に古いキーが残っている
	// プロジェクトで全操作が落ちないよう、受け取って捨てるためだけに残す（後方互換）。
	ZeroBugGate *json.RawMessage `json:"zero_bug_gate,omitempty"`
	Usage       *UsageRule       `json:"usage,omitempty"`
	Verify      *VerifyRule      `json:"verify,omitempty"`
	// Acceptance は受け入れ条件の記入の必須化（acceptance.go）。
	Acceptance *AcceptanceRule `json:"acceptance,omitempty"`
	// Session はセッション要約（DESIGN.md §9-7）の扱い。
	Session *SessionRule `json:"session,omitempty"`
	// Comment はコメントの本文の扱い（秘密の検査。DESIGN.md §9-1）。
	Comment *CommentRule `json:"comment,omitempty"`
	// Irreversible は取り消せないコマンドの一覧。判定はサーバでなく kit/loop の PreToolUse hook が行い、
	// 値は summary の応答 irreversible_commands で hook に届く。
	Irreversible []IrreversibleRule `json:"irreversible,omitempty"`
	// Decision は判断の依頼（AI のセッションが利用者に判断を求める。decision.go）の扱い。
	Decision *DecisionRule `json:"decision,omitempty"`
	// Stages は工程の段階（証跡から読む時点で導く。stages.go）の扱い。
	Stages *StagesRule `json:"stages,omitempty"`
	// VCS は PR・CI・マージの事実の取り込み（手元の gh と git で読んだものを記録する。service の vcs_facts.go）の扱い。
	VCS *VCSRule `json:"vcs,omitempty"`
	// Gates は工程の型ごとのゲート（Done に段の証跡を求める。gates.go）の扱い。
	Gates *GatesRule `json:"gates,omitempty"`
}

// VCSRule は PR・CI・マージの事実の扱い。Facts が true のプロジェクトでだけ事実を送れて読める（既定は false）。
// 既定を切にするのは、手元の hook が gh を呼んで事実を送る動きをプロジェクトごとに選んで入れるため。
type VCSRule struct {
	Facts bool `json:"facts"`
}

// StagesRule は工程の段階の扱い。View が true のプロジェクトでだけ段階を読める（既定は false）。
// 既定を切にするのは、段階を見せる画面と経路をプロジェクトごとに選んで入れるため（既存の応答と区画は変えない）。
type StagesRule struct {
	View bool `json:"view"`
}

// DecisionRule は判断の依頼の扱い。Requests が true のプロジェクトでだけ依頼を出せる（既定は false）。
// 既定を切にするのは、AI に依頼を出させる案内の文をプロジェクトごとに切り替えるため（使えば効くだけの形にしない）。
type DecisionRule struct {
	Requests bool `json:"requests"`
}

// IrreversibleRule は取り消せないコマンドの 1 件。Pattern は単純コマンド（語を空白 1 つでつないだもの）に
// 錨なしで当てる正規表現で、位置は登録者が ^ で決める。Decision は "deny" か "ask"（空は deny。IrreversibleDecisionOf）。
// Message は止めたときに理由に添える文面（任意）。
type IrreversibleRule struct {
	Pattern  string `json:"pattern"`
	Decision string `json:"decision,omitempty"`
	Message  string `json:"message,omitempty"`
}

// 取り消せないコマンドのルールの上限（件数と、pattern・message の 1 件あたりの文字数）。
const (
	MaxIrreversibleRules = 50
	MaxIrreversibleLen   = 500
)

// IrreversibleDecisions は decision に書ける値（空は deny と同じ）。
var IrreversibleDecisions = []string{"ask", "deny"}

// CommentRule はコメントの本文の扱い。RejectSecret は、セッション要約でないコメント（状態の変更と同時のコメントを含む）の
// 本文が秘密の検査（FindSecret）に当たったときに拒むか。未設定（nil）は入（拒む）で、ルールを何も設定していない
// プロジェクトにも効く。false にしたプロジェクトでは保存して、応答に注記（行番号と規則の語）を付ける。
// セッション要約はこのルールに関わらず拒む（要約は AI が書くもので値を要しない。DESIGN.md §9-7）。
type CommentRule struct {
	RejectSecret *bool `json:"reject_secret,omitempty"`
}

// SessionRule はセッション要約の必須化（DESIGN.md §9-7「引き継ぎの鮮度ガード」）。DigestRequired が true なら、
// kit/loop の Stop hook（stop-handoff-freshness）が、引き継ぎの backend（LOOPTRACK_LOOP_HANDOFF_BACKEND）に関わらず
// 「このセッションが着手中のイシューに、作業の完了より新しい自分の要約があるか」も確かめる（backend issue と同じ判定）。
// サーバは状態の変更を拒まない（判定は hook。値は summary の応答 session_digest_required で hook に届く）。既定は false。
//
// Transcripts が true なら、利用者が会話記録をこのプロジェクトのサーバに置ける（DESIGN.md §2-5・§9-8）。既定は false で、
// 切のプロジェクトへの登録は 422 で拒む。hook の自動送信には、利用者の端末ごとのオプトイン（LOOPTRACK_SESSION_TRANSCRIPTS）も要る。
type SessionRule struct {
	DigestRequired bool `json:"digest_required"`
	Transcripts    bool `json:"transcripts"`
}

// VerifyRule は検証コマンドの記録の必須化（DESIGN.md §9-3-4）。RequireOnClose が true なら、
// 「## 検証コマンド」節を持つイシューを Statuses（既定 Done だけ）にするとき、直近の verify が現在の本文に対する
// 全件成功であることを求める（理由付きで上書き可）。経路（AI・人）を問わない。
// Message は 3 つの状態（記録なし・本文が変わった・失敗）で共通の上書き（{id} {status} {command} {state} {failed}）。
//
// RequireEvidence はエビデンスの網（CheckEvidence）の強さ。未設定（nil）は入で、ルールを何も設定していない
// プロジェクトにも効く。false にしたプロジェクトでは拒否の代わりに注意だけを返す。RequireOnClose とは独立に効く。
//
// RequireRedFirst は「先に赤・後に緑」の必須化（CheckRedFirst）。true なら、型が RedFirstTypes（省略時は bug と test）の
// イシューを Statuses にするとき、現在の節のコマンドのうち 1 行以上について、赤の記録（verify_red）が成功した verify より
// 前にあることを求める（理由付きで上書き可）。既定は false で、RequireOnClose とは独立に効く。
type VerifyRule struct {
	RequireOnClose  bool     `json:"require_on_close"`
	Statuses        []string `json:"statuses,omitempty"`
	Message         string   `json:"message,omitempty"`
	RequireEvidence *bool    `json:"require_evidence,omitempty"`
	RequireRedFirst bool     `json:"require_red_first,omitempty"`
	RedFirstTypes   []string `json:"red_first_types,omitempty"`
	// RepeatFailThreshold は同じコマンドの連続失敗を知らせるしきい値（RepeatFailures。省略時は DefaultRepeatFailThreshold）
	RepeatFailThreshold *int `json:"repeat_fail_threshold,omitempty"`
}

// UsageRule はトークン計測（DESIGN.md §9-5）の強さ。RequireOnClose が false（既定）なら警告だけで、
// true なら AI からの操作で Statuses（既定 Done / Canceled）にするとき、その会話のトークン情報が
// そのイシューに 1 件以上あることを求める（理由付きで上書き可）。
// CasePattern は案件ラベルの正規表現。レポートの案件別（by_case）で、区間の帰属先イシューのラベル、無ければ
// 会話のブランチ名から案件を決める。捕捉グループがあれば 1 番目、無ければ一致した部分が案件名。未設定なら全部「案件なし」。
// SendPrompts は人間の指示文の先頭 44 文字（区間の作業名 label）を送ってよいか（既定 false = 送らない）。
// CLI / フックは POST /usage の応答の send_prompts でこの値を知り、利用者の環境変数 LOOPTRACK_USAGE_SEND_PROMPTS=0 でも止められる
// （両方が許すときだけ送る）。サーバは false のプロジェクトに届いた label を保存しない。
type UsageRule struct {
	RequireOnClose bool     `json:"require_on_close"`
	Statuses       []string `json:"statuses,omitempty"`
	Message        string   `json:"message,omitempty"`
	CasePattern    string   `json:"case_pattern,omitempty"`
	SendPrompts    bool     `json:"send_prompts,omitempty"`
	// Budget はイシュー 1 件あたりのトークンの上限（入力換算）。キーは型（requirement など）か default。
	// 0 はその型に上限を付けない。Weights は換算の重み（書かなかった種類は既定値）。usage_budget.go
	Budget  map[string]int64  `json:"budget,omitempty"`
	Weights *UsageWeightsRule `json:"weights,omitempty"`

	caseRe *regexp.Regexp
}

// ForbidStatusRule は使わない状態への起票・遷移を拒否する。
type ForbidStatusRule struct { // 起票時も同じメッセージ（{id} は空）
	Statuses []string `json:"statuses"`
	Message  string   `json:"message,omitempty"`
}

// RequireCommentRule は、既存コメントが 0 件で同時コメントも無いまま Statuses へ進めるのを拒否する。
type RequireCommentRule struct {
	Statuses      []string `json:"statuses"`
	Message       string   `json:"message,omitempty"`
	CreateMessage string   `json:"create_message,omitempty"` // 起票時（{id} が無い）
}

// KeywordRule は、Statuses（既定 Done）へ進めるとき、コメント節か同時コメントに Keyword を含むことを求める。
type KeywordRule struct {
	Keyword       string   `json:"keyword"`
	Statuses      []string `json:"statuses,omitempty"`
	Message       string   `json:"message,omitempty"`
	CreateMessage string   `json:"create_message,omitempty"` // 起票時（{id} が無い）
}

// CheckboxPatternRule は、チェックボックスの区間に Env・Action・Ask がそろい Exempt が無い記述を拒否する。
type CheckboxPatternRule struct {
	Env     string `json:"env"`
	Action  string `json:"action"`
	Ask     string `json:"ask"`
	Exempt  string `json:"exempt,omitempty"`
	Message string `json:"message,omitempty"`

	env, action, ask, exempt *regexp.Regexp
}

// ParseRules は JSON を解釈して検査する。null・空は nil（ルールなし）。未知のキーは誤りにする
// （綴り間違いでルールが黙って無効になるのを防ぐ）。
func ParseRules(raw []byte) (*Rules, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var r Rules
	if err := dec.Decode(&r); err != nil {
		return nil, i18n.Wrapf(err, "domain.rules.err.json")
	}
	checkStatuses := func(name string, list []string, required bool) error {
		if required && len(list) == 0 {
			return i18n.Errorf("domain.rules.err.field_empty", "name", name+".statuses")
		}
		for _, s := range list {
			if !contains(Statuses, s) {
				return i18n.Errorf("domain.rules.err.not_a_status", "name", name+".statuses", "value", strconv.Quote(s), "statuses", strings.Join(Statuses, " / "))
			}
		}
		return nil
	}
	if f := r.ForbidStatus; f != nil {
		if err := checkStatuses("forbid_status", f.Statuses, true); err != nil {
			return nil, err
		}
	}
	if f := r.RequireCommentBefore; f != nil {
		if err := checkStatuses("require_comment_before", f.Statuses, true); err != nil {
			return nil, err
		}
	}
	if f := r.DoneRequiresKeyword; f != nil {
		if strings.TrimSpace(f.Keyword) == "" {
			return nil, i18n.Errorf("domain.rules.err.field_empty", "name", "done_requires_keyword.keyword")
		}
		if len(f.Statuses) == 0 {
			f.Statuses = []string{"Done"}
		}
		if err := checkStatuses("done_requires_keyword", f.Statuses, true); err != nil {
			return nil, err
		}
	}
	if f := r.ForbidCheckboxPattern; f != nil {
		for _, p := range []struct {
			name, src string
			dst       **regexp.Regexp
			required  bool
		}{{"env", f.Env, &f.env, true}, {"action", f.Action, &f.action, true}, {"ask", f.Ask, &f.ask, true}, {"exempt", f.Exempt, &f.exempt, false}} {
			if p.src == "" {
				if p.required {
					return nil, i18n.Errorf("domain.rules.err.field_empty", "name", "forbid_checkbox_pattern."+p.name)
				}
				continue
			}
			re, err := regexp.Compile(p.src)
			if err != nil {
				return nil, i18n.Wrapf(err, "domain.rules.err.bad_regexp", "name", "forbid_checkbox_pattern."+p.name)
			}
			*p.dst = re
		}
	}
	if f := r.Usage; f != nil {
		if len(f.Statuses) == 0 {
			f.Statuses = append([]string(nil), ClosedStatuses...)
		}
		if err := checkStatuses("usage", f.Statuses, true); err != nil {
			return nil, err
		}
		if strings.TrimSpace(f.CasePattern) != "" {
			re, err := regexp.Compile(f.CasePattern)
			if err != nil {
				return nil, i18n.Wrapf(err, "domain.rules.err.bad_regexp", "name", "usage.case_pattern")
			}
			if re.MatchString("") {
				return nil, i18n.Errorf("domain.rules.err.case_pattern_matches_empty", "pattern", f.CasePattern)
			}
			f.caseRe = re
		}
		if err := checkUsageBudget(f); err != nil {
			return nil, err
		}
	}
	if f := r.Verify; f != nil {
		if len(f.Statuses) == 0 {
			f.Statuses = []string{"Done"}
		}
		if err := checkStatuses("verify", f.Statuses, true); err != nil {
			return nil, err
		}
		for _, t := range f.RedFirstTypes {
			if !contains(Types, t) {
				return nil, i18n.Errorf("domain.rules.err.not_a_type", "name", "verify.red_first_types", "value", strconv.Quote(t), "types", strings.Join(Types, " / "))
			}
		}
		if n := f.RepeatFailThreshold; n != nil && *n < 1 { // 整数でない値は Decode が拒む
			return nil, i18n.Errorf("domain.rules.err.min_int", "name", "verify.repeat_fail_threshold", "min", 1, "value", *n)
		}
		if n := f.RepeatFailThreshold; n != nil && *n > MaxRepeatFailThreshold { // 読む記録の上限を超えると届かない
			return nil, i18n.Errorf("domain.rules.err.max_int", "name", "verify.repeat_fail_threshold", "max", MaxRepeatFailThreshold, "value", *n)
		}
	}
	if err := checkIrreversible(r.Irreversible); err != nil {
		return nil, err
	}
	if err := checkGates(r.Gates, r.VCSFactsEnabled(), r.DecisionRequestsEnabled()); err != nil {
		return nil, err
	}
	if f := r.Acceptance; f != nil {
		if len(f.Statuses) == 0 { // 既定は Done だけ（Canceled は受け入れ条件を満たさずに終わらせる状態なので見ない）
			f.Statuses = []string{"Done"}
		}
		if err := checkStatuses("acceptance", f.Statuses, true); err != nil {
			return nil, err
		}
	}
	return &r, nil
}

// checkIrreversible は取り消せないコマンドのルールを検査する（照合は hook が同じ正規表現で行う）。
// 空の文字列に当たる pattern は、すべてのコマンドを止めるので誤りにする。
func checkIrreversible(list []IrreversibleRule) error {
	if len(list) > MaxIrreversibleRules {
		return i18n.Errorf("domain.rules.err.too_large", "name", "irreversible", "value", len(list), "max", MaxIrreversibleRules)
	}
	for i := range list {
		f := &list[i]
		name := "irreversible[" + strconv.Itoa(i) + "]"
		if strings.TrimSpace(f.Pattern) == "" {
			return i18n.Errorf("domain.rules.err.field_empty", "name", name+".pattern")
		}
		for _, x := range []struct{ field, v string }{{"pattern", f.Pattern}, {"message", f.Message}} {
			if n := utf8.RuneCountInString(x.v); n > MaxIrreversibleLen {
				return i18n.Errorf("domain.rules.err.too_large", "name", name+"."+x.field, "value", n, "max", MaxIrreversibleLen)
			}
		}
		re, err := regexp.Compile(f.Pattern)
		if err != nil {
			return i18n.Wrapf(err, "domain.rules.err.bad_regexp", "name", name+".pattern")
		}
		if re.MatchString("") {
			return i18n.Errorf("domain.rules.err.irreversible_matches_empty", "name", name+".pattern", "pattern", f.Pattern)
		}
		if f.Decision != "" && !contains(IrreversibleDecisions, f.Decision) {
			return i18n.Errorf("domain.rules.err.not_a_decision", "name", name+".decision", "value", strconv.Quote(f.Decision), "decisions", strings.Join(IrreversibleDecisions, " / "))
		}
	}
	return nil
}

// IrreversibleCommands は取り消せないコマンドのルール（irreversible）。未設定なら nil。
func (r *Rules) IrreversibleCommands() []IrreversibleRule {
	if r == nil {
		return nil
	}
	return r.Irreversible
}

// EffectiveDecision は decision の既定を埋めた値（IrreversibleDecisionOf）。
func (f IrreversibleRule) EffectiveDecision() string { return IrreversibleDecisionOf(f.Decision) }

// IrreversibleDecisionOf は decision の値から実際の判定を決める（既定を決めるのはここだけ）。"ask" と明示したものだけが
// ask で、空（既定）は deny。サーバの検査を通らない値（壊れた写しなど）も止める側の deny に倒す。
// サーバ（summary が返す値）・hook（写しの判定）・guide（説明の文）がこれを呼ぶ。
func IrreversibleDecisionOf(d string) string {
	if d == "ask" {
		return "ask"
	}
	return "deny"
}

// CasePattern は案件ラベルの正規表現（usage.case_pattern）。未設定なら nil。
func (r *Rules) CasePattern() *regexp.Regexp {
	if r == nil || r.Usage == nil {
		return nil
	}
	return r.Usage.caseRe
}

// DigestRequired はセッション要約を必須にするプロジェクトか（session.digest_required）。未設定なら false。
func (r *Rules) DigestRequired() bool {
	return r != nil && r.Session != nil && r.Session.DigestRequired
}

// TranscriptsEnabled は会話記録の保存を許すプロジェクトか（session.transcripts）。未設定なら false。
func (r *Rules) TranscriptsEnabled() bool {
	return r != nil && r.Session != nil && r.Session.Transcripts
}

// DecisionRequestsEnabled は判断の依頼を出せるプロジェクトか（decision.requests）。未設定なら false。
func (r *Rules) DecisionRequestsEnabled() bool {
	return r != nil && r.Decision != nil && r.Decision.Requests
}

// StagesViewEnabled は工程の段階を読めるプロジェクトか（stages.view）。未設定なら false。
func (r *Rules) StagesViewEnabled() bool {
	return r != nil && r.Stages != nil && r.Stages.View
}

// VCSFactsEnabled は PR・CI・マージの事実を取り込むプロジェクトか（vcs.facts）。未設定なら false。
func (r *Rules) VCSFactsEnabled() bool {
	return r != nil && r.VCS != nil && r.VCS.Facts
}

// RejectCommentSecret は、秘密の検査に当たるコメントを拒むプロジェクトか（comment.reject_secret）。未設定は入。
// nil のルール（何も設定していないプロジェクト）でも true を返す。
func (r *Rules) RejectCommentSecret() bool {
	if r == nil || r.Comment == nil || r.Comment.RejectSecret == nil {
		return true
	}
	return *r.Comment.RejectSecret
}

// SendPrompts は指示文の作業名を送ってよいプロジェクトか（usage.send_prompts）。未設定なら false。
func (r *Rules) SendPrompts() bool {
	return r != nil && r.Usage != nil && r.Usage.SendPrompts
}

// Violation はルール違反。
//
// Msg が既定の文面の正本（表示側が Msg.In(lang) で利用者の言語にする）。プロジェクトが message を
// 設定している場合は、その文面が利用者（管理者）の書いたものなので**訳さず**、Msg は空にする。
// Message は判定を呼んだ側が渡した言語（要求の言語）で作る。設定された文面は Message にしか無いので、
// そこに埋める値（{id} の「新しいイシュー」・{state}）もこの言語で揃う。
type Violation struct {
	Rule        string
	Message     string
	Msg         i18n.Msg // 既定の文面の ID（設定された文面のときは ID が空）
	Overridable bool     // 理由付きで上書きできる（usage_required_on_close・verify_required_on_close・verify_evidence_required）
}

func (v *Violation) Error() string { return v.Message }

// violation は違反を作る。tmpl（プロジェクトが設定した文面）があればそれを置換して使い、
// 無ければ既定の文面 m を使う。
//
// lang は表示の言語。domain は言語を決めず、呼ぶ側（service。要求ごとの言語）から受け取る。
func violation(lang i18n.Lang, rule, tmpl string, vars map[string]string, m i18n.Msg) *Violation {
	if tmpl != "" {
		return &Violation{Rule: rule, Message: fill(tmpl, "", vars)}
	}
	return &Violation{Rule: rule, Message: m.In(lang), Msg: m}
}

// 以下の i18n.T(lang, …) は、**プロジェクトが設定した文面**（rules の message）に埋める値。
// 設定された文面そのものは訳さない（管理者が 1 つの言語で書いたもの）が、埋める値は要求の言語で作る
// （既定の文面と同じ言語。設定された文面には ID が無く、表示側で訳し直せないため、ここで決める）。
// ID はここで直接書く（ID を引数で受けるヘルパにすると、訳の抜けを見つける検査が ID を追えない）。

// Transition は状態の変更（起票を含む）の判定材料。
type Transition struct {
	ID         string
	Type       string
	From       string // 起票は空
	To         string
	Creating   bool
	Preamble   string   // コメント節の前置き（キーワードの検索対象。件数には数えない）
	Comments   []string // 既存コメントの本文
	NewComment string
}

// Override は上書きで通した違反。
type Override struct {
	Rule   string
	Reason string
}

func fill(tmpl, def string, vars map[string]string) string {
	if tmpl == "" {
		tmpl = def
	}
	for k, v := range vars {
		tmpl = strings.ReplaceAll(tmpl, "{"+k+"}", v)
	}
	return tmpl
}

// CheckTransition は状態変更を判定する。違反は hook と同じ順（使わない状態 → キーワード → コメント 0 件）で最初の 1 件を返す。
// lang は違反の文面の言語（以下の Check* も同じ）。
func (r *Rules) CheckTransition(lang i18n.Lang, t Transition) *Violation {
	if r == nil {
		return nil
	}
	vars := map[string]string{"id": t.ID, "status": t.To}
	creating := t.Creating && t.ID == ""
	if creating {
		vars["id"] = i18n.T(lang, "domain.rules.new_issue")
	}
	if f := r.ForbidStatus; f != nil && contains(f.Statuses, t.To) {
		if creating {
			return violation(lang, "forbid_status", f.Message, vars, i18n.M("domain.rules.forbid_status.create", "status", t.To))
		}
		return violation(lang, "forbid_status", f.Message, vars, i18n.M("domain.rules.forbid_status", "id", t.ID, "status", t.To))
	}
	if f := r.DoneRequiresKeyword; f != nil && contains(f.Statuses, t.To) {
		found := strings.Contains(t.NewComment, f.Keyword) || strings.Contains(t.Preamble, f.Keyword)
		for _, c := range t.Comments {
			found = found || strings.Contains(c, f.Keyword)
		}
		if !found {
			vars["keyword"] = f.Keyword
			if t.Creating {
				return violation(lang, "done_requires_keyword", f.CreateMessage, vars,
					i18n.M("domain.rules.done_requires_keyword.create", "status", t.To, "keyword", f.Keyword))
			}
			return violation(lang, "done_requires_keyword", f.Message, vars,
				i18n.M("domain.rules.done_requires_keyword", "id", vars["id"], "status", t.To, "keyword", f.Keyword))
		}
	}
	if f := r.RequireCommentBefore; f != nil && contains(f.Statuses, t.To) {
		if len(t.Comments) == 0 && strings.TrimSpace(t.NewComment) == "" {
			if t.Creating {
				return violation(lang, "require_comment_before", f.CreateMessage, vars,
					i18n.M("domain.rules.require_comment_before.create", "status", t.To))
			}
			return violation(lang, "require_comment_before", f.Message, vars,
				i18n.M("domain.rules.require_comment_before", "id", vars["id"], "status", t.To))
		}
	}
	return nil
}

// UsageAttachCommand は、今の会話のトークン情報をイシューに手動で付けるコマンド（looptrack issue usage attach）。
func UsageAttachCommand(id string) string {
	return "looptrack issue usage attach " + id
}

// UsageCheck はクローズ時のトークン情報の判定材料。
type UsageCheck struct {
	ID             string
	To             string
	Target         bool // AI からの操作（MCP か、セッション ID 付きの CLI）。人の操作は判定しない
	Attached       bool // その会話のスナップショットがそのイシューに 1 件以上ある
	OverrideReason string
}

// RequiresUsage は、To にするときトークン情報が必須か（usage.require_on_close）。
func (r *Rules) RequiresUsage(to string) bool {
	return r != nil && r.Usage != nil && r.Usage.RequireOnClose && contains(r.Usage.Statuses, to)
}

// CheckUsage はクローズ時のトークン情報の必須化（usage.require_on_close）を判定する。
// 必須でない（既定）ときは何も返さない（警告は応答に載せる。service.UsageNotice）。
func (r *Rules) CheckUsage(lang i18n.Lang, c UsageCheck) (*Override, *Violation) {
	if !r.RequiresUsage(c.To) || !c.Target || c.Attached {
		return nil, nil
	}
	if reason := strings.TrimSpace(c.OverrideReason); reason != "" {
		return &Override{Rule: "usage_required_on_close", Reason: reason}, nil
	}
	vars := map[string]string{"id": c.ID, "status": c.To, "command": UsageAttachCommand(c.ID)}
	v := violation(lang, "usage_required_on_close", r.Usage.Message, vars,
		i18n.M("domain.rules.usage_required_on_close", "id", c.ID, "status", c.To, "command", UsageAttachCommand(c.ID)))
	v.Overridable = true
	return nil, v
}

// 直近の verify の状態（VerifyCheck.State）。
const (
	VerifyNone    = "none"    // 記録なし
	VerifyStale   = "stale"   // 最後の verify の後に本文が変わった
	VerifyFailed  = "failed"  // 最後の verify に失敗がある
	VerifyCurrent = "current" // 現在の本文に対して全件成功
)

// VerifyCheck はクローズ時の検証コマンドの判定材料。
type VerifyCheck struct {
	ID             string
	To             string
	HasCommands    bool   // 本文に検証コマンドが 1 件以上ある
	State          string // VerifyNone / VerifyStale / VerifyFailed / VerifyCurrent
	Failed         int    // VerifyFailed のときの失敗件数
	Creating       bool   // 起票（ID はまだ無い）
	OverrideReason string
}

// RequiresVerify は、To にするとき verify の記録が必須か（verify.require_on_close）。
func (r *Rules) RequiresVerify(to string) bool {
	return r != nil && r.Verify != nil && r.Verify.RequireOnClose && contains(r.Verify.Statuses, to)
}

// CheckVerify は verify.require_on_close を判定する。節の無いイシュー・対象外の状態は何も返さない。
func (r *Rules) CheckVerify(lang i18n.Lang, c VerifyCheck) (*Override, *Violation) {
	if !r.RequiresVerify(c.To) || !c.HasCommands || c.State == VerifyCurrent {
		return nil, nil
	}
	if reason := strings.TrimSpace(c.OverrideReason); reason != "" {
		return &Override{Rule: "verify_required_on_close", Reason: reason}, nil
	}
	vars := map[string]string{"id": c.ID, "status": c.To, "command": VerifyCommand(c.ID), "failed": strconv.Itoa(c.Failed)}
	var m i18n.Msg
	switch {
	case c.Creating:
		vars["id"], vars["command"] = i18n.T(lang, "domain.rules.new_issue"), VerifyCommand("<ID>")
		vars["state"] = i18n.T(lang, "domain.rules.verify.state.none")
		m = i18n.M("domain.rules.verify_required_on_close.create", "status", c.To, "command", VerifyCommand("<ID>"))
	case c.State == VerifyStale:
		vars["state"] = i18n.T(lang, "domain.rules.verify.state.stale")
		m = i18n.M("domain.rules.verify_required_on_close.stale", "id", c.ID, "command", VerifyCommand(c.ID))
	case c.State == VerifyFailed:
		vars["state"] = i18n.T(lang, "domain.rules.verify.state.failed", "failed", c.Failed)
		m = i18n.M("domain.rules.verify_required_on_close.failed", "id", c.ID, "failed", c.Failed, "command", VerifyCommand(c.ID))
	default:
		vars["state"] = i18n.T(lang, "domain.rules.verify.state.none")
		m = i18n.M("domain.rules.verify_required_on_close.none", "id", c.ID, "command", VerifyCommand(c.ID))
	}
	v := violation(lang, "verify_required_on_close", r.Verify.Message, vars, m)
	v.Overridable = true
	return nil, v
}

// エビデンスの状態（EvidenceCheck.State）。
const (
	EvidenceNone    = "none"    // いまの本文に対する verify の記録が無い（記録なし・最後の記録の後に本文が変わった）
	EvidenceMissing = "missing" // いまの本文に対する最新の記録に添付が無い
	EvidencePresent = "present" // いまの本文に対する最新の記録に添付がある
)

// EvidenceCheck は Done にするときのエビデンスの判定材料。
type EvidenceCheck struct {
	ID             string
	To             string
	HasCommands    bool   // 本文に検証コマンドが 1 件以上ある
	State          string // EvidenceNone / EvidenceMissing / EvidencePresent
	Creating       bool   // 起票（ID はまだ無い）
	OverrideReason string
}

// RequiresEvidence はエビデンスの網で拒否するか（verify.require_evidence）。未設定は入。
// nil のルール（何も設定していないプロジェクト）でも true を返す。
func (r *Rules) RequiresEvidence() bool {
	if r == nil || r.Verify == nil || r.Verify.RequireEvidence == nil {
		return true
	}
	return *r.Verify.RequireEvidence
}

// CheckEvidence は、本文に検証コマンドがあるイシューを Done にするとき、いまの本文に対する最新の verify の記録に
// 添付（エビデンス）があるかを判定する。対象は Done だけ（Canceled は検証せずに終わらせる状態なので見ない）。
// verify.require_evidence が入（既定）なら理由付きで上書きできる違反を返し、上書きしたら Override を返す。
// 切なら止めずに注意の文面（notice。lang の言語）だけを返す。成否（失敗した記録か）は見ない（それは verify.require_on_close の役目）。
func (r *Rules) CheckEvidence(lang i18n.Lang, c EvidenceCheck) (override *Override, v *Violation, notice string) {
	if c.To != "Done" || !c.HasCommands || c.State == EvidencePresent {
		return nil, nil, ""
	}
	var m i18n.Msg
	switch {
	case c.Creating:
		m = i18n.M("domain.rules.verify_evidence_required.create", "status", c.To, "command", VerifyCommand("<ID>"))
	case c.State == EvidenceMissing:
		m = i18n.M("domain.rules.verify_evidence_required.missing", "id", c.ID, "command", VerifyCommand(c.ID))
	default:
		m = i18n.M("domain.rules.verify_evidence_required.none", "id", c.ID, "command", VerifyCommand(c.ID))
	}
	if !r.RequiresEvidence() {
		id, command := c.ID, VerifyCommand(c.ID)
		if c.Creating {
			id, command = i18n.T(lang, "domain.rules.new_issue"), VerifyCommand("<ID>")
		}
		if c.State == EvidenceMissing {
			return nil, nil, i18n.T(lang, "domain.rules.verify_evidence_notice.missing", "id", id, "command", command)
		}
		return nil, nil, i18n.T(lang, "domain.rules.verify_evidence_notice.none", "id", id, "command", command)
	}
	if reason := strings.TrimSpace(c.OverrideReason); reason != "" {
		return &Override{Rule: "verify_evidence_required", Reason: reason}, nil, ""
	}
	v = violation(lang, "verify_evidence_required", "", nil, m)
	v.Overridable = true
	return nil, v, ""
}

// NoCommandsEvidenceCheck は、本文に検証コマンドが無いイシューを In Review か Done にするときの判定材料。
type NoCommandsEvidenceCheck struct {
	ID            string
	Type          string
	To            string
	HasCommands   bool // 本文に検証コマンドが 1 件以上ある（あれば CheckEvidence の側で見る）
	HasAttachment bool // イシューに添付が 1 件以上ある
	HasVerify     bool // イシューに verify の記録（着手時の赤を含む）が 1 件以上ある
}

// NoCommandsEvidenceApplies は、検証コマンドの無いイシューのエビデンスの注意を判定する対象か（bug を In Review か Done にするとき）。
// 対象外なら添付と verify の記録を引かずに済む。
func NoCommandsEvidenceApplies(typ, to string) bool {
	return typ == "bug" && (to == "In Review" || to == "Done")
}

// NoCommandsEvidenceNotice は、検証コマンドが無い bug を In Review か Done にするとき、添付も verify の記録も
// 無ければ注意の文面（lang の言語）を返す。止めない（遷移も記録も Done の判定も変えない）。
// 節のあるイシューは CheckEvidence の関門が見るので、ここでは何も返さない。どちらか 1 つでもあれば空。
func NoCommandsEvidenceNotice(lang i18n.Lang, c NoCommandsEvidenceCheck) string {
	if !NoCommandsEvidenceApplies(c.Type, c.To) || c.HasCommands || c.HasAttachment || c.HasVerify {
		return ""
	}
	return i18n.T(lang, "domain.rules.no_commands_evidence_notice", "id", c.ID, "status", c.To, "command", VerifyCommand(c.ID))
}

var checkbox = regexp.MustCompile(`[-*]\s*\[[ xX]\]`)

// checkboxHits は text の中で規則に当たるチェックボックスの区間（前後の空白を除く）を返す。
// 区間は出現位置から次の改行または次のチェックボックスまで（--body は 1 行で渡ることがあるため）。
func (f *CheckboxPatternRule) checkboxHits(text string) []string {
	var out []string
	locs := checkbox.FindAllStringIndex(text, -1)
	for i, loc := range locs {
		end := len(text)
		if nl := strings.IndexByte(text[loc[0]:], '\n'); nl >= 0 {
			end = loc[0] + nl
		}
		if i+1 < len(locs) && locs[i+1][0] < end {
			end = locs[i+1][0]
		}
		seg := text[loc[0]:end]
		if f.exempt != nil && f.exempt.MatchString(seg) {
			continue
		}
		if f.env.MatchString(seg) && f.action.MatchString(seg) && f.ask.MatchString(seg) {
			out = append(out, strings.TrimSpace(seg))
		}
	}
	return out
}

// CheckText は新しく書く文章を判定する。before（変更前の文章）に既にある該当箇所は対象にしない
// （過去の記述を理由に、関係ない編集まで止めないため）。id が空なら起票（まだ ID が無い）。
func (r *Rules) CheckText(lang i18n.Lang, id, before, after string) *Violation {
	if r == nil || r.ForbidCheckboxPattern == nil {
		return nil
	}
	f := r.ForbidCheckboxPattern
	old := map[string]int{}
	for _, h := range f.checkboxHits(before) {
		old[h]++
	}
	for _, h := range f.checkboxHits(after) {
		if old[h] > 0 {
			old[h]--
			continue
		}
		hit := h
		if rs := []rune(hit); len(rs) > 140 {
			hit = string(rs[:140])
		}
		shown := id
		m := i18n.M("domain.rules.forbid_checkbox_pattern", "id", id, "hit", hit)
		if id == "" {
			shown = i18n.T(lang, "domain.rules.new_issue")
			m = i18n.M("domain.rules.forbid_checkbox_pattern.create", "hit", hit)
		}
		return violation(lang, "forbid_checkbox_pattern", f.Message, map[string]string{"id": shown, "hit": hit}, m)
	}
	return nil
}
