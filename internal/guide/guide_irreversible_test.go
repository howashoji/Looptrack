package guide

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// irreversible が日英の文で出ること。decision ごとの語と例外の変数を含み、空の並びは設定の JSON のまま出る。
func TestDescribeRulesIrreversible(t *testing.T) {
	// decision を書かない型は deny（既定）として、"ask" は確認として説明する
	raw := `{"irreversible":[{"pattern":"^deploy/deploy\\.sh\\b"},{"pattern":"^gh release create\\b","decision":"ask"}]}`
	for _, tc := range []struct {
		lang i18n.Lang
		want []string
	}{
		{i18n.JA, []string{"`^deploy/deploy\\.sh\\b`（止める）", "`^gh release create\\b`（確認する）", "LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW", "bypass permissions"}},
		{i18n.EN, []string{"`^deploy/deploy\\.sh\\b` (stop)", "`^gh release create\\b` (confirm)", "LOOPTRACK_LOOP_IRREVERSIBLE_ALLOW", "bypass permissions"}},
	} {
		rules := DescribeRules(tc.lang, json.RawMessage(raw))
		if len(rules) != 1 || rules[0].Name != "irreversible" {
			t.Fatalf("規則が 1 件でない: %+v", rules)
		}
		for _, w := range tc.want {
			if !strings.Contains(rules[0].Description, w) {
				t.Errorf("%v: %q を含まない: %s", tc.lang, w, rules[0].Description)
			}
		}
	}
	// 対照: 空の並びは説明にせず、設定の JSON のまま出す
	if rules := DescribeRules(i18n.JA, json.RawMessage(`{"irreversible":[]}`)); len(rules) != 1 || !strings.HasPrefix(rules[0].Description, "設定: ") {
		t.Errorf("空の並び: %+v", rules)
	}
}
