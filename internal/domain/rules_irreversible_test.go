package domain

import (
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// irreversible（取り消せないコマンド）の検査。誤りの形を拒み、正しい形は通ることを同じテストで見る。
func TestParseRulesIrreversible(t *testing.T) {
	for in, want := range map[string]string{
		`{"irreversible":[{"pattern":"("}]}`:                                                          "irreversible[0].pattern の正規表現が不正",
		`{"irreversible":[{"pattern":""}]}`:                                                           "irreversible[0].pattern が空",
		`{"irreversible":[{"pattern":"  "}]}`:                                                         "irreversible[0].pattern が空",
		`{"irreversible":[{"pattern":"a*"}]}`:                                                         "空の文字列にも一致",
		`{"irreversible":[{"pattern":"^x"},{"pattern":"(?:)"}]}`:                                      "irreversible[1].pattern",
		`{"irreversible":[{"pattern":"^x","decision":"block"}]}`:                                      `irreversible[0].decision の "block"`,
		`{"irreversible":[{"pattern":"^x","decision":"DENY"}]}`:                                       "ask / deny",
		`{"irreversible":[{"pattern":"^x","decison":"deny"}]}`:                                        "unknown field",
		`{"irreversible":{"pattern":"^x"}}`:                                                           "解釈できません",
		`{"irreversible":[{"pattern":"^` + strings.Repeat("a", 501) + `"}]}`:                          "irreversible[0].pattern が大きすぎます",
		`{"irreversible":[{"pattern":"^x","message":"` + strings.Repeat("あ", 501) + `"}]}`:            "irreversible[0].message が大きすぎます",
		`{"irreversible":[` + strings.TrimSuffix(strings.Repeat(`{"pattern":"^x"},`, 51), ",") + `]}`: "irreversible が大きすぎます（51。上限は 50）",
	} {
		if _, err := ParseRules([]byte(in)); err == nil || !strings.Contains(i18n.Text(i18n.JA, err), want) {
			t.Errorf("%.80s: err = %v, want %q", in, i18n.Text(i18n.JA, err), want)
		}
	}
	// 対照: 正しい形は通る。上限ちょうども通る
	for _, in := range []string{
		`{"irreversible":[{"pattern":"^deploy/deploy\\.sh\\b","decision":"deny","message":"m"},{"pattern":"^gh release create\\b"}]}`,
		`{"irreversible":[{"pattern":"^x","decision":"ask"}]}`,
		`{"irreversible":[]}`,
		`{"irreversible":[{"pattern":"^` + strings.Repeat("a", 499) + `"}]}`,
		`{"irreversible":[` + strings.TrimSuffix(strings.Repeat(`{"pattern":"^x"},`, 50), ",") + `]}`,
	} {
		if _, err := ParseRules([]byte(in)); err != nil {
			t.Errorf("%.80s: 通るはず: %v", in, i18n.Text(i18n.JA, err))
		}
	}
	// decision を書かない型は deny、"ask" は ask、"deny" は deny（既定は deny。対で確かめる）
	r, err := ParseRules([]byte(`{"irreversible":[{"pattern":"^a"},{"pattern":"^b","decision":"ask"},{"pattern":"^c","decision":"deny"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := r.IrreversibleCommands()
	if len(got) != 3 || got[0].EffectiveDecision() != "deny" || got[1].EffectiveDecision() != "ask" || got[2].EffectiveDecision() != "deny" {
		t.Errorf("IrreversibleCommands: %+v", got)
	}
	for d, want := range map[string]string{"": "deny", "ask": "ask", "deny": "deny", "block": "deny"} {
		if g := IrreversibleDecisionOf(d); g != want {
			t.Errorf("IrreversibleDecisionOf(%q) = %q want %q", d, g, want)
		}
	}
	var none *Rules
	if none.IrreversibleCommands() != nil {
		t.Error("ルールなしで irreversible が返った")
	}
}
