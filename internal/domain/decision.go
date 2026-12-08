package domain

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/howashoji/looptrack/internal/i18n"
)

// 判断の依頼（AI のセッションが利用者に判断か承認を求める）の項目の検査と、出来事からいまの状態を引く規則。
// 権限・届け先・保存は service（decisions.go）が持ち、ここは入力だけで決まるものを置く。

// 依頼の種類。
const (
	DecisionKindDecision = "decision"
	DecisionKindApproval = "approval"
)

// DecisionKinds は依頼の種類に書ける値。
var DecisionKinds = []string{DecisionKindDecision, DecisionKindApproval}

// 承認する段（工程の段階のどこを承認する依頼か。表の CHECK と同じ値）。空は段を持たない依頼。
const (
	DecisionStageNone     = ""
	DecisionStageSolution = "solution"
	DecisionStageDesign   = "design"
	DecisionStagePlan     = "plan"
)

// DecisionStages は段に書ける値（空を含む）。
var DecisionStages = []string{DecisionStageNone, DecisionStageSolution, DecisionStageDesign, DecisionStagePlan}

// 答えが無いまま期限を過ぎたときの扱い。wait は待ち続け、recommended は推奨の選択肢で進む。
const (
	DecisionOnTimeoutWait        = "wait"
	DecisionOnTimeoutRecommended = "recommended"
)

// DecisionOnTimeouts は答えが無いときの扱いに書ける値。
var DecisionOnTimeouts = []string{DecisionOnTimeoutWait, DecisionOnTimeoutRecommended}

// 項目の上限。根拠は連絡の本文と同じ 4 KiB にそろえる（どちらも相手の文脈に入る文のため）。
const (
	MaxDecisionQuestionBytes  = 500
	MaxDecisionOptionBytes    = 200
	MinDecisionOptions        = 2
	MaxDecisionOptions        = 5
	MaxDecisionRationaleBytes = 4 * 1024
)

// 依頼のいまの状態（出来事と読む時点の時刻から引く。表の行は書き換えない）。
const (
	DecisionStatePending   = "pending"
	DecisionStateAnswered  = "answered"
	DecisionStateWithdrawn = "withdrawn"
	DecisionStateExpired   = "expired"
)

// 出来事の種類（表の CHECK と同じ値）。
const (
	DecisionActionAnswer   = "answer"
	DecisionActionWithdraw = "withdraw"
)

// DecisionInput は依頼の項目。選択肢と推奨の番号は 1 から数える（人が「1 番」と読む番号に合わせる）。
type DecisionInput struct {
	Kind        string
	Question    string
	Options     []string
	Recommended int
	Rationale   string
	// Issue は止めているイシューの ID（必須）
	Issue     string
	OnTimeout string
	// ExpiresAt は期限（無ければゼロ値）。OnTimeout が recommended なら必須
	ExpiresAt time.Time
	// Stage は承認する段（DecisionStages のどれか。空は段を持たない）
	Stage string
	// ApproveChoice は承認に当たる選択肢の番号（無ければ nil）。kind approval で必須、decision では渡せない
	// （回答の番号と比べて承認かを決めるので、承認の意味を持たない decision に付くと読み手が取り違える）
	ApproveChoice *int
}

// DecisionError は項目の誤り。Field は誤りのある項目の名前で、Secret は秘密らしい文字列に当たったか
// （service が拒否の種類を分けるのに使う）。文面は ID を持つ error として包む。
type DecisionError struct {
	Field  string
	Secret bool
	err    error
}

func (e *DecisionError) Error() string { return e.err.Error() }

// Unwrap は ID を持つ文面を返す（i18n.Text が訳す）。
func (e *DecisionError) Unwrap() error { return e.err }

// decisionText は検査する文の項目（名前・値・上限のバイト数）。
type decisionText struct {
	field string
	v     string
	max   int
}

func decisionErr(field string, err error) *DecisionError {
	return &DecisionError{Field: field, err: err}
}

// Validate は項目を検査する。最初に見つけた誤りを返す。秘密の検査の理由には行番号と規則の語だけを載せ、値は載せない。
func (in DecisionInput) Validate() error {
	if !contains(DecisionKinds, in.Kind) {
		return decisionErr("kind", i18n.Errorf("domain.decision.err.kind", "values", strings.Join(DecisionKinds, " / ")))
	}
	if strings.TrimSpace(in.Issue) == "" {
		return decisionErr("issue", i18n.Errorf("domain.decision.err.issue"))
	}
	if n := len(in.Options); n < MinDecisionOptions || n > MaxDecisionOptions {
		return decisionErr("options", i18n.Errorf("domain.decision.err.options_count", "count", n, "min", MinDecisionOptions, "max", MaxDecisionOptions))
	}
	texts := []decisionText{{"question", in.Question, MaxDecisionQuestionBytes}}
	for i, o := range in.Options {
		field := "options[" + strconv.Itoa(i+1) + "]"
		// 選択肢は 1 行に限る（番号を振って並べる 1 行の項目で、2 行目があると読み手がどこまでが選択肢か分からなくなる）。
		// 問いと根拠は複数行を許す
		if strings.ContainsAny(o, "\r\n") {
			return decisionErr(field, i18n.Errorf("domain.decision.err.option_newline", "field", field))
		}
		texts = append(texts, decisionText{field, o, MaxDecisionOptionBytes})
	}
	texts = append(texts, decisionText{"rationale", in.Rationale, MaxDecisionRationaleBytes})
	for _, t := range texts {
		if !utf8.ValidString(t.v) {
			return decisionErr(t.field, i18n.Errorf("domain.decision.err.encoding", "field", t.field))
		}
		if strings.TrimSpace(t.v) == "" {
			return decisionErr(t.field, i18n.Errorf("domain.decision.err.empty", "field", t.field))
		}
		if len(t.v) > t.max {
			return decisionErr(t.field, i18n.Errorf("domain.decision.err.too_large", "field", t.field, "bytes", len(t.v), "max", t.max))
		}
		if f, ok := FindSecret(t.v); ok {
			e := decisionErr(t.field, i18n.Errorf("domain.decision.err.secret", "field", t.field, "line", f.Line, "label", f.Label))
			e.Secret = true
			return e
		}
	}
	if in.Recommended < 1 || in.Recommended > len(in.Options) {
		return decisionErr("recommended", i18n.Errorf("domain.decision.err.recommended", "value", in.Recommended, "max", len(in.Options)))
	}
	if !contains(DecisionOnTimeouts, in.OnTimeout) {
		return decisionErr("on_timeout", i18n.Errorf("domain.decision.err.on_timeout", "values", strings.Join(DecisionOnTimeouts, " / ")))
	}
	if in.OnTimeout == DecisionOnTimeoutRecommended && in.ExpiresAt.IsZero() {
		return decisionErr("expires_at", i18n.Errorf("domain.decision.err.expires_required"))
	}
	if !contains(DecisionStages, in.Stage) {
		return decisionErr("stage", i18n.Errorf("domain.decision.err.stage", "values", strings.Join(DecisionStages[1:], " / ")))
	}
	switch {
	case in.Kind == DecisionKindApproval && in.ApproveChoice == nil:
		return decisionErr("approve_choice", i18n.Errorf("domain.decision.err.approve_choice_required"))
	case in.Kind == DecisionKindApproval && (*in.ApproveChoice < 1 || *in.ApproveChoice > len(in.Options)):
		return decisionErr("approve_choice", i18n.Errorf("domain.decision.err.approve_choice", "value", *in.ApproveChoice, "max", len(in.Options)))
	case in.Kind != DecisionKindApproval && in.ApproveChoice != nil:
		return decisionErr("approve_choice", i18n.Errorf("domain.decision.err.approve_choice_decision", "kind", in.Kind))
	}
	return nil
}

// DecisionState は依頼のいまの状態を返す。action は出来事の種類（無ければ空）、expiresAt は期限（無ければゼロ値）。
// 出来事が無く期限を過ぎていれば期限切れ（期限ちょうどの時刻からを過ぎたと数える）。
func DecisionState(action string, expiresAt, now time.Time) string {
	switch action {
	case DecisionActionAnswer:
		return DecisionStateAnswered
	case DecisionActionWithdraw:
		return DecisionStateWithdrawn
	}
	if !expiresAt.IsZero() && !now.Before(expiresAt) {
		return DecisionStateExpired
	}
	return DecisionStatePending
}

// 経路 prompt の印。AI は質問のツール（Claude Code の AskUserQuestion）の問いの文をこの印とコロンで始め、PostToolUse の hook は
// 先頭の印から答えた依頼を決める（DecisionPromptMarkID）。印の語は日本語と英語のどちらでも読む（問いの言語と hook の言語が
// ずれても取りこぼさない）。

// DecisionPromptMark は依頼 id の印（日本語は「判断 #12」、英語は「Decision #12」）。
func DecisionPromptMark(lang i18n.Lang, id int64) string {
	if lang == i18n.EN {
		return "Decision #" + strconv.FormatInt(id, 10)
	}
	return "判断 #" + strconv.FormatInt(id, 10)
}

// 回答として扱う問いの決まった形。先頭に印とコロンを置き、続けて依頼の問いの 1 行目をそのまま書く
// （例「判断 #12: どちらの案で進めますか」）。印を含むだけの問い（「判断 #12 を取り下げますか」）は依頼への答えではないので
// この形に当たらない。承認する設計の要約や文書のパスは、この後ろ（次の行など）に書ける。
// 空白には全角の空白（U+3000）も数える。日本語の入力でコロンの後に全角の空白を打っても拒まないため。
var decisionPromptHeadRe = regexp.MustCompile(`^[\s\x{3000}]*(?i:判断|decision)[\s\x{3000}]*#(\d{1,18})[\s\x{3000}]*[:：][\s\x{3000}]*`)

// DecisionPromptHead は依頼 id の問いの文の書き出し（印・コロン・依頼の問いの 1 行目）。AI はこれで問いの文を始める。
func DecisionPromptHead(lang i18n.Lang, id int64, question string) string {
	return DecisionPromptMark(lang, id) + ": " + decisionPromptFirstLine(question)
}

// DecisionPromptQuestionOK は質問のツールの問いの文が、依頼 id（問い question）から作った決まった形かを返す。
// 印は日英どちらの語でも読む。印のすぐ後ろにコロンが無い・ID が違う・依頼の問いの 1 行目で続かないものは偽。
func DecisionPromptQuestionOK(text string, id int64, question string) bool {
	m := decisionPromptHeadRe.FindStringSubmatchIndex(text)
	if m == nil {
		return false
	}
	got, err := strconv.ParseInt(text[m[2]:m[3]], 10, 64)
	if err != nil || got != id {
		return false
	}
	first := decisionPromptFirstLine(question)
	return first != "" && strings.HasPrefix(text[m[1]:], first)
}

// decisionPromptFirstLine は依頼の問いの 1 行目（前後の空白を除く）。問いが長くても 1 行目で依頼と結べば足りる。
func decisionPromptFirstLine(question string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(question), "\n")
	return strings.TrimSpace(first)
}

// DecisionPromptMarkID は問いの文の先頭の印（decisionPromptHeadRe の形。印・ID・コロン）から依頼の ID を読む。
// 文の途中に出てくる印は読まない。別の依頼を話題にしただけの問い（「判断 #23 も記録済みです。どれを指していますか」）の答えを
// その依頼に送ると、サーバに拒まれて答える必要の無い依頼へ利用者を案内してしまうため。先頭に印の無い問いは偽。
func DecisionPromptMarkID(text string) (int64, bool) {
	m := decisionPromptHeadRe.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// 決まった形に近いが外れた問いの形。先頭の印の後ろに、ID の並び（「・#49・#50」「, #49」）か括弧の注記（「（ABC-0123 p.1）」）か
// その両方を挟んでから、コロンが来るもの（「判断 #45（ABC-0123 p.1）: …」「判断 #48・#49・#50（…）: …」）。AI が依頼に答えさせる
// つもりで書き出しを崩した形なので、hook は回答として扱わずに、記録しなかったことと正しい書き出しを AI に返す。
// コロンまでを求めるのは、先頭の印に続けて文が始まる問い（「判断 #23 も記録済みです」「判断 #48 と #49 の違いは何ですか」）を
// 拾わないため。こうした問いは依頼への答えではなく、拾うと答えの済んだ依頼にまで尋ね直しを促してしまう。
var (
	decisionPromptMarkHeadRe = regexp.MustCompile(`^[\s\x{3000}]*(?i:判断|decision)[\s\x{3000}]*#(\d{1,18})`)
	decisionPromptAnnotRe    = regexp.MustCompile(`^[\s\x{3000}]*[（(\[【][^）)\]】\n]*[）)\]】]`)
	decisionPromptColonRe    = regexp.MustCompile(`^[\s\x{3000}]*[:：]`)
	decisionPromptMoreIDRe   = regexp.MustCompile(`^[\s\x{3000}]*(?:[・、,，/／&＆]|と|(?i:and))[\s\x{3000}]*(?:(?i:判断|decision)[\s\x{3000}]*)?#(\d{1,18})`)
)

// DecisionPromptNearMissIDs は、先頭に印があるのに決まった形（decisionPromptHeadRe）でない問いのうち、依頼に答えさせるつもりで
// 書き出しを崩した形（印の後ろに ID の並びか括弧の注記を挟んでからコロン）から、印の ID を並びの順に返す。
// 決まった形の問いと、それ以外の問いは nil。
func DecisionPromptNearMissIDs(text string) []int64 {
	if decisionPromptHeadRe.MatchString(text) {
		return nil
	}
	m := decisionPromptMarkHeadRe.FindStringSubmatchIndex(text)
	if m == nil {
		return nil
	}
	ids := []int64{}
	add := func(s string) {
		if id, err := strconv.ParseInt(s, 10, 64); err == nil && id > 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	add(text[m[2]:m[3]])
	rest := text[m[1]:]
	more := false
	for {
		n := decisionPromptMoreIDRe.FindStringSubmatchIndex(rest)
		if n == nil {
			break
		}
		more = true
		add(rest[n[2]:n[3]])
		rest = rest[n[1]:]
	}
	annot := false
	if n := decisionPromptAnnotRe.FindStringIndex(rest); n != nil {
		annot = true
		rest = rest[n[1]:]
	}
	if (!more && !annot) || !decisionPromptColonRe.MatchString(rest) {
		return nil
	}
	if len(ids) == 0 {
		return nil
	}
	return ids
}
