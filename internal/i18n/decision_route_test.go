package i18n

import (
	"strings"
	"testing"
)

// 判断の依頼にはプロンプト（質問のツールと hook）でも Web の受信箱でも答えられる。利用者に見える案内が片方の経路だけを書くと、
// AI がそれを読んで利用者に「Web で承認してください」と求めてしまう。案内のキーは両方の経路を名指しする。
func TestDecisionRouteTextsNamePromptAndInbox(t *testing.T) {
	keys := []string{
		"domain.rules.gate_step.approval",
		"service.feature.decision_requests.note",
		"cli.cmd.decision.root.desc",
		"guide.rule.decision.requests",
	}
	want := map[Lang][]string{
		JA: {"質問のツール", "Web の受信箱"},
		EN: {"question tool", "web inbox"},
	}
	for lang, words := range want {
		for _, k := range keys {
			if !Has(lang, k) {
				t.Errorf("%s: キー %s がありません（前提が崩れています）", lang, k)
				continue
			}
			s := T(lang, k, "stage", "design", "id", "ABC-0123")
			for _, w := range words {
				if !strings.Contains(s, w) {
					t.Errorf("%s %s が %q を含みません: %s", lang, k, w, s)
				}
			}
		}
	}
}
