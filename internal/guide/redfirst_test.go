package guide

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// verify.require_red_first の説明が文で出ること（省略時の型・指定した型）。キーが無ければこれまでの文面のまま。
func TestDescribeRulesVerifyRedFirst(t *testing.T) {
	for _, tc := range []struct {
		raw        string
		want, deny []string
	}{
		{`{"verify":{"require_red_first":true}}`, []string{"型 bug / test のイシュー", "--expect-fail"}, []string{"設定: ", "全件成功でなければ"}},
		{`{"verify":{"require_red_first":true,"red_first_types":["task"]}}`, []string{"型 task のイシュー"}, nil},
		{`{"verify":{"require_on_close":true,"require_red_first":true}}`, []string{"全件成功でなければ", "--expect-fail"}, nil},
		{`{"verify":{"require_on_close":true}}`, []string{"全件成功でなければ"}, []string{"--expect-fail"}},
	} {
		rules := DescribeRules(i18n.JA, json.RawMessage(tc.raw))
		if len(rules) != 1 {
			t.Fatalf("%s: %+v", tc.raw, rules)
		}
		for _, w := range tc.want {
			if !strings.Contains(rules[0].Description, w) {
				t.Errorf("%s: %q を含まない: %s", tc.raw, w, rules[0].Description)
			}
		}
		for _, w := range tc.deny {
			if strings.Contains(rules[0].Description, w) {
				t.Errorf("%s: %q を含む: %s", tc.raw, w, rules[0].Description)
			}
		}
	}
}
