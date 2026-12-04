package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
)

// 判断の依頼の必須の項目が欠けた入力は、REST でも MCP でも同じ domain の文面で拒まれる。
// 期待する文面は domain.DecisionInput.Validate が返す実物から日本語で取る（経路ごとに文面を書き写さない）。
func TestDecisionRequiredFieldsRejectedOnBothPaths(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "decreq", true)
	ed := timelinePostMember(t, e, pr, "decreq-ed", "editor", "s1")
	ed.json(http.StatusCreated, "POST", "/projects/decreq/issues", map[string]any{"title": "止められているイシュー"}, nil)
	m := e.mcpAs(ed.token, map[string]string{"X-Looptrack-Project": "decreq", "X-Looptrack-Session": "s1"})
	base := "/projects/decreq/decisions"

	// domain に渡す値は、REST と MCP が service を通して Validate に渡す値と同じ形にする（kind と on_timeout は service が trim する）
	toInput := func(b map[string]any) domain.DecisionInput {
		in := domain.DecisionInput{Kind: "decision"}
		if v, ok := b["kind"].(string); ok {
			in.Kind = strings.TrimSpace(v)
		}
		in.Issue, _ = b["issue"].(string)
		in.Question, _ = b["question"].(string)
		in.Options, _ = b["options"].([]string)
		in.Recommended, _ = b["recommended"].(int)
		in.Rationale, _ = b["rationale"].(string)
		ot, _ := b["on_timeout"].(string)
		in.OnTimeout = strings.TrimSpace(ot)
		if s, ok := b["expires_at"].(string); ok {
			ts, err := time.Parse(time.RFC3339, s)
			if err != nil {
				t.Fatal(err)
			}
			in.ExpiresAt = ts
		}
		return in
	}

	cases := []struct {
		name string
		edit func(b map[string]any)
	}{
		{"kind が決まった値でない", func(b map[string]any) { b["kind"] = "bogus" }},
		{"止めているイシューが空", func(b map[string]any) { b["issue"] = "" }},
		{"止めているイシューが空白だけ", func(b map[string]any) { b["issue"] = "  " }},
		{"選択肢が 1 個", func(b map[string]any) { b["options"] = []string{"案 A"} }},
		{"選択肢が 0 個", func(b map[string]any) { b["options"] = []string{} }},
		{"選択肢が 6 個", func(b map[string]any) { b["options"] = []string{"1", "2", "3", "4", "5", "6"} }},
		{"問いが空", func(b map[string]any) { b["question"] = "" }},
		{"問いが空白だけ", func(b map[string]any) { b["question"] = " \n " }},
		{"選択肢の 1 つが空", func(b map[string]any) { b["options"] = []string{"案 A", ""} }},
		{"根拠が空", func(b map[string]any) { b["rationale"] = "" }},
		{"推奨が 0（未指定）", func(b map[string]any) { b["recommended"] = 0 }},
		{"推奨が選択肢の数を超える", func(b map[string]any) { b["recommended"] = 3 }},
		{"答えが無いときの扱いが空", func(b map[string]any) { b["on_timeout"] = "" }},
		{"答えが無いときの扱いが決まった値でない", func(b map[string]any) { b["on_timeout"] = "ignore" }},
		{"推奨で進むのに期限が無い", func(b map[string]any) { b["on_timeout"] = "recommended" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b := decisionAskBody("DECREQ-0001")
			c.edit(b)
			verr := toInput(b).Validate()
			if verr == nil {
				t.Fatalf("前提が崩れています: domain が拒む入力のはずが Validate が通した: %v", b)
			}
			want := i18n.Text(i18n.JA, verr)
			if want == "" || want == verr.Error() {
				t.Fatalf("前提が崩れています: domain の文面が日本語に直っていない: %q", want)
			}

			// REST: 400 と invalid_argument、文面に domain のメッセージ
			er := ed.fail(http.StatusBadRequest, "POST", base, b, "Accept-Language", "ja")
			if er.Error.Code != "invalid_argument" || !strings.Contains(er.Error.Message, want) {
				t.Errorf("REST: code=%q message=%q, want code=invalid_argument に %q を含む", er.Error.Code, er.Error.Message, want)
			}
			// MCP: ツールのエラーで、文面に同じ domain のメッセージ
			text, _ := m.call("decision_ask", b, true)
			if !strings.Contains(text, want) {
				t.Errorf("MCP: %q に %q が無い", text, want)
			}
		})
	}

	// 対照: 欠けていない入力は両方の経路で通る。通らなければ、上の拒否は何も証明しない
	t.Run("対照", func(t *testing.T) {
		b := decisionAskBody("DECREQ-0001")
		if err := toInput(b).Validate(); err != nil {
			t.Fatalf("前提が崩れています: 欠けていない入力を domain が拒んだ: %v", i18n.Text(i18n.JA, err))
		}
		if code, _, body := ed.do("POST", base, b); code != http.StatusCreated {
			t.Fatalf("前提が崩れています: 欠けていない入力が REST で通らない: %d %s", code, body)
		}
		text, _ := m.call("decision_ask", b, false)
		if !strings.Contains(text, "判断の依頼を出しました") {
			t.Fatalf("前提が崩れています: 欠けていない入力が MCP で通らない: %s", text)
		}
	})
}
