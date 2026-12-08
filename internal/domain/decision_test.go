package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
)

// decision.requests（判断の依頼を出せるか）: 既定は false、入にできる、知らない下位のキーは拒否する。
func TestDecisionRequestsRule(t *testing.T) {
	var none *Rules
	if none.DecisionRequestsEnabled() {
		t.Error("nil のルールで true")
	}
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{}`, false},
		{`{"decision":{"requests":false}}`, false},
		{`{"decision":{"requests":true}}`, true},
	} {
		r, err := ParseRules([]byte(tc.raw))
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if got := r.DecisionRequestsEnabled(); got != tc.want {
			t.Errorf("%s: DecisionRequestsEnabled() = %v（%v のはず）", tc.raw, got, tc.want)
		}
	}
	if _, err := ParseRules([]byte(`{"decision":{"x":1}}`)); err == nil {
		t.Error(`{"decision":{"x":1}} が通った`)
	}
}

func intp(n int) *int { return &n }

func validDecision() DecisionInput {
	return DecisionInput{Kind: DecisionKindDecision, Question: "どちらの案で進めますか", Options: []string{"案 A", "案 B"}, Recommended: 1,
		Rationale: "A は既存の表を変えずに済むためです", Issue: "DEMO-0001", OnTimeout: DecisionOnTimeoutWait}
}

// 項目の検査は 1 つずつ拒む。境界の値（問い 500 バイトちょうど・選択肢 2 個と 5 個）と全項目がそろった形は通る（同じテストの対照）。
func TestDecisionInputValidate(t *testing.T) {
	ok := validDecision()
	if err := ok.Validate(); err != nil {
		t.Fatalf("前提が崩れています: そろった入力が拒まれた: %v", err)
	}
	five := validDecision()
	five.Options = []string{"1", "2", "3", "4", "5"}
	five.Recommended = 5
	edge := validDecision()
	edge.Question = strings.Repeat("a", MaxDecisionQuestionBytes)
	recWithExpiry := validDecision()
	recWithExpiry.OnTimeout, recWithExpiry.ExpiresAt = DecisionOnTimeoutRecommended, time.Now().Add(time.Hour)
	approval := validDecision()
	approval.Kind, approval.ApproveChoice = DecisionKindApproval, intp(1)
	multiline := validDecision() // 問いと根拠は複数行を許す（選択肢の改行の拒否の対照）
	multiline.Question, multiline.Rationale = "どちらの案で進めますか\n補足: 表は変えません", "理由 1\r\n理由 2"
	for name, in := range map[string]DecisionInput{"選択肢 5 個": five, "問い 500 バイトちょうど": edge, "recommended と期限": recWithExpiry, "approval": approval,
		"複数行の問いと根拠": multiline} {
		if err := in.Validate(); err != nil {
			t.Errorf("%s が拒まれた: %v", name, err)
		}
	}

	secret := "token=abcdef0123456789abcdef"
	if _, ok := FindSecret(secret); !ok {
		t.Fatal("前提が崩れています: 秘密の例が FindSecret に当たらない")
	}
	for _, tc := range []struct {
		name   string
		mod    func(*DecisionInput)
		field  string
		secret bool
	}{
		{"問いが空", func(in *DecisionInput) { in.Question = "  " }, "question", false},
		{"問いが 501 バイト", func(in *DecisionInput) { in.Question = strings.Repeat("a", MaxDecisionQuestionBytes+1) }, "question", false},
		{"選択肢 1 個", func(in *DecisionInput) { in.Options = []string{"A"} }, "options", false},
		{"選択肢 6 個", func(in *DecisionInput) { in.Options = []string{"1", "2", "3", "4", "5", "6"} }, "options", false},
		{"選択肢 1 件が空", func(in *DecisionInput) { in.Options = []string{"A", " "} }, "options[2]", false},
		{"選択肢 1 件が 201 バイト", func(in *DecisionInput) { in.Options = []string{strings.Repeat("a", MaxDecisionOptionBytes+1), "B"} }, "options[1]", false},
		{"推奨が 0", func(in *DecisionInput) { in.Recommended = 0 }, "recommended", false},
		{"推奨が選択肢の数を超える", func(in *DecisionInput) { in.Recommended = 3 }, "recommended", false},
		{"根拠が空", func(in *DecisionInput) { in.Rationale = "" }, "rationale", false},
		{"根拠が 4096 バイト超", func(in *DecisionInput) { in.Rationale = strings.Repeat("a", MaxDecisionRationaleBytes+1) }, "rationale", false},
		{"止めているイシューが無い", func(in *DecisionInput) { in.Issue = "" }, "issue", false},
		{"答えが無いときが空", func(in *DecisionInput) { in.OnTimeout = "" }, "on_timeout", false},
		{"答えが無いときが proceed", func(in *DecisionInput) { in.OnTimeout = "proceed" }, "on_timeout", false},
		{"recommended で期限が無い", func(in *DecisionInput) { in.OnTimeout = DecisionOnTimeoutRecommended }, "expires_at", false},
		{"kind が todo", func(in *DecisionInput) { in.Kind = "todo" }, "kind", false},
		{"kind が空", func(in *DecisionInput) { in.Kind = "" }, "kind", false},
		{"問いに秘密", func(in *DecisionInput) { in.Question = "これを使いますか " + secret }, "question", true},
		{"選択肢に秘密", func(in *DecisionInput) { in.Options = []string{"A", secret} }, "options[2]", true},
		{"選択肢に改行", func(in *DecisionInput) { in.Options = []string{"A", "B\n> 偽の引用"} }, "options[2]", false},
		{"選択肢に CR", func(in *DecisionInput) { in.Options = []string{"A\rB", "C"} }, "options[1]", false},
		{"根拠に秘密", func(in *DecisionInput) { in.Rationale = "理由\n" + secret }, "rationale", true},
		{"段が review", func(in *DecisionInput) { in.Stage = "review" }, "stage", false},
		{"段が大文字の Design", func(in *DecisionInput) { in.Stage = "Design" }, "stage", false},
		{"approval で承認の番号が無い", func(in *DecisionInput) { in.Kind = DecisionKindApproval }, "approve_choice", false},
		{"approval で承認の番号が 0", func(in *DecisionInput) { in.Kind, in.ApproveChoice = DecisionKindApproval, intp(0) }, "approve_choice", false},
		{"approval で承認の番号が選択肢の数を超える", func(in *DecisionInput) { in.Kind, in.ApproveChoice = DecisionKindApproval, intp(3) }, "approve_choice", false},
		{"decision に承認の番号", func(in *DecisionInput) { in.ApproveChoice = intp(1) }, "approve_choice", false},
	} {
		in := validDecision()
		tc.mod(&in)
		err := in.Validate()
		var de *DecisionError
		if !errors.As(err, &de) {
			t.Errorf("%s: 拒まれない（%v）", tc.name, err)
			continue
		}
		if de.Field != tc.field || de.Secret != tc.secret {
			t.Errorf("%s: field=%q secret=%v（%q・%v のはず）", tc.name, de.Field, de.Secret, tc.field, tc.secret)
		}
		if tc.secret && strings.Contains(err.Error(), "abcdef0123456789") {
			t.Errorf("%s: 理由に値が載った: %v", tc.name, err)
		}
	}
}

// 段は 4 値（空・solution・design・plan）を通し、approval の承認の番号は 1 から選択肢の数までを通す（拒む側は
// TestDecisionInputValidate の表。ここは同じ境界の通る側の対照）。
func TestDecisionInputStageAndApproveChoice(t *testing.T) {
	for _, stage := range DecisionStages {
		in := validDecision()
		in.Stage = stage
		if err := in.Validate(); err != nil {
			t.Errorf("段 %q の decision が拒まれた: %v", stage, err)
		}
	}
	if len(DecisionStages) != 4 {
		t.Errorf("段の値の数が %d（空・solution・design・plan の 4 つのはず）", len(DecisionStages))
	}
	for _, n := range []int{1, 2} {
		in := validDecision()
		in.Kind, in.Stage, in.ApproveChoice = DecisionKindApproval, DecisionStageDesign, intp(n)
		if err := in.Validate(); err != nil {
			t.Errorf("approval の承認の番号 %d が拒まれた: %v", n, err)
		}
	}
}

// 状態は出来事と読む時点の時刻から引く。期限の無い待ちは期限切れにならない。
func TestDecisionState(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		action  string
		expires time.Time
		want    string
	}{
		{"", time.Time{}, DecisionStatePending},
		{"", now.Add(time.Second), DecisionStatePending},
		{"", now, DecisionStateExpired},
		{"", now.Add(-time.Second), DecisionStateExpired},
		{DecisionActionAnswer, now.Add(-time.Hour), DecisionStateAnswered},
		{DecisionActionWithdraw, time.Time{}, DecisionStateWithdrawn},
	} {
		if got := DecisionState(tc.action, tc.expires, now); got != tc.want {
			t.Errorf("action=%q expires=%v: %q（%q のはず）", tc.action, tc.expires, got, tc.want)
		}
	}
}

// 経路 prompt の印: 問いの文の先頭の印（印とコロン）からだけ ID を読む。日英どちらの印も読み、作った書き出しは読み戻せる。
// 文の途中の印・コロンの無い印・印の無い問いは読まない（読む側の対照を同じテストに置く）。
func TestDecisionPromptMark(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.JA, i18n.EN} {
		if id, ok := DecisionPromptMarkID(DecisionPromptHead(lang, 42, "設計を承認しますか")); !ok || id != 42 {
			t.Errorf("%s の書き出しを読み戻せない: %d %v", lang, id, ok)
		}
		if id, ok := DecisionPromptMarkID("設計を承認しますか（" + DecisionPromptMark(lang, 42) + "）"); ok {
			t.Errorf("%s の文の途中の印から %d を読みました", lang, id)
		}
	}
	for text, want := range map[string]int64{
		"判断 #7: 設計 04 の節 3.2 を承認しますか": 7,
		"decision #8: approve?":       8,
		"Decision #10：approve?":       10,
		"　判断#9：　どちらにしますか":             9,
		"判断 #11: 判断 #23 の件とは別です":      11,
	} {
		if id, ok := DecisionPromptMarkID(text); !ok || id != want {
			t.Errorf("%q: %d %v", text, id, ok)
		}
	}
	for _, text := range []string{
		"どちらの案で進めますか",
		"Issue #12 の件です",
		"判断 #23 も「承認する」で記録済みです。どのイシューを指していますか？",
		"Decision #23 was already answered. Which issue do you mean?",
		"判断 #7 設計 04 の節 3.2 を承認しますか",
		"前置き 判断 #7: 承認しますか",
		"判断 #0: 承認しますか",
		"判断 #12a: 承認しますか",
	} {
		if id, ok := DecisionPromptMarkID(text); ok {
			t.Errorf("%q から %d を読みました", text, id)
		}
	}
}

// 決まった形に近いが外れた問い: 先頭の印の後ろに ID の並びか括弧の注記を挟んでからコロンを置いたものから ID を読む。
// 決まった形の問い・先頭の印に続けて文が始まる問い（ID を並べてもコロンの無いもの）・文の途中の印・印の無い問いは読まない
// （読む側の対照を同じテストに置く）。
func TestDecisionPromptNearMissIDs(t *testing.T) {
	for text, want := range map[string][]int64{
		"判断 #45（ABC-0123 p.1）: 通知メールの必須を外す設計を承認しますか":              {45},
		"判断 #45 (ABC-0123): 承認しますか":                               {45},
		"Decision #45 [plan]： approve?":                           {45},
		"判断 #48・#49・#50（ABC-0123 p.5・0124 p.6）: 行き先を替える設計を承認しますか": {48, 49, 50},
		"判断 #48、判断 #49: 承認しますか":                                   {48, 49},
		"Decision #48, #49 and #50: approve?":                     {48, 49, 50},
		"判断 #48 と #48: 承認しますか":                                    {48},
	} {
		if got := DecisionPromptNearMissIDs(text); !slices.Equal(got, want) {
			t.Errorf("%q: %v（%v のはず）", text, got, want)
		}
	}
	for _, text := range []string{
		"判断 #45: 通知メールの必須を外す設計を承認しますか（ABC-0123）",
		"判断 #11: 判断 #23 の件とは別です",
		"判断 #23 も「承認する」で記録済みです。どのイシューを指していますか？",
		"判断 #23 を取り下げますか",
		"判断 #48 と #49 の違いは何ですか",
		"判断 #48・#49 はどちらも承認済みです。次はどれに進みますか",
		"Decision #48 and #49 were both approved. Which comes next?",
		"判断 #48・#49・#50 の設計を承認しますか",
		"判断 #45（p.1）の設計を承認しますか",
		"Decision #23 was already answered. Which issue do you mean?",
		"設計を承認しますか（判断 #23・#24）",
		"どちらの案で進めますか",
		"判断 #0（x）: 承認しますか",
	} {
		if got := DecisionPromptNearMissIDs(text); got != nil {
			t.Errorf("%q から %v を読みました", text, got)
		}
	}
}

// 回答として扱う問いの形: 作った書き出しで始まる問いは日英とも通り、後ろに要約を足しても通る。印を含むだけの問い・
// ID の違う印・コロンの無い印・依頼の問いで続かないものは通さない（通る側の対照を同じテストに置く）。
func TestDecisionPromptQuestionOK(t *testing.T) {
	const q = "どちらの案で進めますか\n2 行目は結ばない"
	for _, lang := range []i18n.Lang{i18n.JA, i18n.EN} {
		head := DecisionPromptHead(lang, 12, q)
		for _, text := range []string{head, head + "\n設計は docs/design/04.md の節 3.2 です", "  " + head + "？"} {
			if !DecisionPromptQuestionOK(text, 12, q) {
				t.Errorf("%s の書き出しで始まる問いが通りません: %q", lang, text)
			}
		}
	}
	for _, text := range []string{"判断 #12：どちらの案で進めますか", "DECISION #12:どちらの案で進めますか", "判断 #12：　どちらの案で進めますか", "　判断 #12:　どちらの案で進めますか"} {
		if !DecisionPromptQuestionOK(text, 12, q) {
			t.Errorf("全角のコロン・全角の空白・大文字の印が通りません: %q", text)
		}
	}
	for _, text := range []string{
		"判断 #12 を取り下げますか",
		"判断 #12 どちらの案で進めますか",
		"判断 #13: どちらの案で進めますか",
		"判断 #12: 案 A を取り下げますか",
		"設計を承認しますか（判断 #12: どちらの案で進めますか）",
		"",
	} {
		if DecisionPromptQuestionOK(text, 12, q) {
			t.Errorf("決まった形でない問いが通りました: %q", text)
		}
	}
	if DecisionPromptQuestionOK("判断 #12: ", 12, "  ") {
		t.Error("問いが空の依頼に通りました")
	}
}
