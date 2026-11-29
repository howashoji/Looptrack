package guide

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// verify.repeat_fail_threshold を設定したときだけ説明の文が出る。キーを省略したときの文面はこれまでと同じ。
func TestDescribeRulesVerifyRepeatFailThreshold(t *testing.T) {
	one := func(lang i18n.Lang, raw string) string {
		t.Helper()
		rules := DescribeRules(lang, json.RawMessage(raw))
		if len(rules) != 1 {
			t.Fatalf("%s: %+v", raw, rules)
		}
		return rules[0].Description
	}
	// 起きる側: キーだけを設定したプロジェクトでも JSON のままではなく説明の文が出る
	if d := one(i18n.JA, `{"verify":{"repeat_fail_threshold":5}}`); !strings.Contains(d, "5 回続けて失敗すると") || strings.Contains(d, "設定: ") {
		t.Errorf("ja: %s", d)
	}
	if d := one(i18n.EN, `{"verify":{"repeat_fail_threshold":5}}`); !strings.Contains(d, "fails 5 times in a row") || strings.Contains(d, `"repeat_fail_threshold"`) {
		t.Errorf("en: %s", d)
	}
	// ほかのキーと並べたときは区切りでつなぐ
	both := one(i18n.JA, `{"verify":{"require_on_close":true,"repeat_fail_threshold":2}}`)
	if want := i18n.T(i18n.JA, "guide.rule.verify", "statuses", "Done") + i18n.T(i18n.JA, "guide.rule.sep"); !strings.HasPrefix(both, want) || !strings.Contains(both, "2 回続けて") {
		t.Errorf("並べたとき: %s", both)
	}
	// 起きない側: キーを省略したときは変更の前と同じ文面（説明の文は足さない）
	if d := one(i18n.JA, `{"verify":{"require_on_close":true}}`); d != i18n.T(i18n.JA, "guide.rule.verify", "statuses", "Done") {
		t.Errorf("キーなし: %s", d)
	}
	if d := one(i18n.JA, `{"verify":{"require_evidence":false}}`); d != i18n.T(i18n.JA, "guide.rule.raw", "json", `{"require_evidence":false}`) || strings.Contains(d, "続けて失敗") {
		t.Errorf("キーなし（ほかのキーだけ）: %s", d)
	}
	if DescribeRules(i18n.JA, nil) != nil {
		t.Error("ルールなしで説明が出た")
	}
}
