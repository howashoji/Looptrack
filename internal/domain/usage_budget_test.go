package domain

import (
	"math"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

func TestParseRulesUsageBudget(t *testing.T) {
	ok := []string{
		`{"usage": {"budget": {"default": 3000000, "epic": 0}}}`,
		`{"usage": {"budget": {"bug": 100}, "weights": {"cache_read": 0.05}}}`,
		`{"usage": {"weights": {"input": 1, "output": 5, "cache_create": 1.25, "cache_read": 0}}}`,
	}
	for _, src := range ok {
		if _, err := ParseRules([]byte(src)); err != nil {
			t.Errorf("%s: 通るはずが拒否された: %v", src, err)
		}
	}
	bad := map[string]string{
		`{"usage": {"budget": {"default": "3000000"}}}`:   "domain.rules.err.json",     // 数でない
		`{"usage": {"budget": {"default": 1.5}}}`:         "domain.rules.err.json",     // 整数でない
		`{"usage": {"budget": {"default": -1}}}`:          "domain.rules.err.negative", // 負
		`{"usage": {"budget": {"story": 10}}}`:            "domain.rules.err.budget_key",
		`{"usage": {"weights": {"output": -5}}}`:          "domain.rules.err.negative",
		`{"usage": {"weights": {"output": "5"}}}`:         "domain.rules.err.json",
		`{"usage": {"weights": {"reasoning": 1}}}`:        "domain.rules.err.json", // 未知のキー
		`{"usage": {"budget": {"default": 1, "x": 2}}}`:   "domain.rules.err.budget_key",
		`{"usage": {"budget": {"task": -100, "bug": 1}}}`: "domain.rules.err.negative",
	}
	for src, id := range bad {
		_, err := ParseRules([]byte(src))
		if err == nil {
			t.Errorf("%s: 拒否されるはずが通った", src)
			continue
		}
		if got := err.Error(); got != id {
			t.Errorf("%s: 理由の ID が %q（期待 %q）: %v", src, got, id, err)
		}
	}
}

func TestUsageWeightsAndBudget(t *testing.T) {
	var none *Rules
	if w := none.UsageWeights(); w != DefaultUsageWeights() {
		t.Fatalf("ルールの無いプロジェクトの重みが既定値でない: %+v", w)
	}
	// 既定の重み: 入力 1・出力 5・キャッシュ作成 1.25・キャッシュ読取 0.1
	if got := DefaultUsageWeights().Weigh(UsageTokens{Input: 1000, CacheCreate: 400, CacheRead: 10000, Output: 200}); got != 1000+500+1000+1000 {
		t.Fatalf("換算が違う: %d", got)
	}
	r, err := ParseRules([]byte(`{"usage": {"budget": {"default": 3000000, "epic": 0, "bug": 500}, "weights": {"cache_read": 0.05}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if w := r.UsageWeights(); w.CacheRead != 0.05 || w.Output != DefaultWeightOutput || w.Input != DefaultWeightInput || w.CacheCreate != DefaultWeightCacheCreate {
		t.Fatalf("書いた種類だけ上書きされていない: %+v", w)
	}
	for _, c := range []struct {
		typ  string
		want int64
		key  string
	}{{"task", 3000000, "default"}, {"bug", 500, "bug"}, {"epic", 0, ""}} {
		if v, k := r.UsageBudgetOf(c.typ); v != c.want || k != c.key {
			t.Errorf("%s: 上限 %d（%q）・期待 %d（%q）", c.typ, v, k, c.want, c.key)
		}
	}
}

func TestUsageBudgetNotice(t *testing.T) {
	r, err := ParseRules([]byte(`{"usage": {"budget": {"default": 3000000, "epic": 0}}}`))
	if err != nil {
		t.Fatal(err)
	}
	// 対照: 超えたイシューでは知らせが出る（出ない側の確認が空振りでないことを示す）
	got := r.UsageBudgetNotice(i18n.JA, UsageBudgetCheck{ID: "ABC-0001", Type: "task", Weighted: 4200000})
	for _, want := range []string{"ABC-0001", "4,200,000", "3,000,000", "1,200,000", `looptrack issue status ABC-0001 "In Review"`} {
		if !strings.Contains(got, want) {
			t.Errorf("知らせに %q が無い: %q", want, got)
		}
	}
	if en := r.UsageBudgetNotice(i18n.EN, UsageBudgetCheck{ID: "ABC-0001", Type: "task", Weighted: 4200000}); !strings.Contains(en, "budget") {
		t.Errorf("英語の知らせが英語でない: %q", en)
	}
	for _, c := range []UsageBudgetCheck{
		{ID: "ABC-0001", Type: "task", Weighted: 3000000}, // 上限ちょうどは超えていない
		{ID: "ABC-0001", Type: "task", Weighted: 10},
		{ID: "ABC-0002", Type: "epic", Weighted: 99000000}, // 0 はその型に上限を付けない
	} {
		if n := r.UsageBudgetNotice(i18n.JA, c); n != "" {
			t.Errorf("%+v: 知らせが出ないはずが出た: %q", c, n)
		}
	}
	if n := (*Rules)(nil).UsageBudgetNotice(i18n.JA, UsageBudgetCheck{ID: "ABC-0001", Type: "task", Weighted: 1 << 40}); n != "" {
		t.Errorf("上限の無いプロジェクトで知らせが出た: %q", n)
	}
}

func TestComma(t *testing.T) {
	for in, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 1234567: "1,234,567", -1234: "-1,234"} {
		if got := Comma(in); got != want {
			t.Errorf("Comma(%d) = %q（期待 %q）", in, got, want)
		}
	}
}

// 桁あふれ: 換算が int64 に収まらないときは最大値に飽和させ、上限を超えたことを知らせる
// （あふれて負の数になると、上限を超えていても知らせが黙って消える）。
func TestUsageWeighSaturates(t *testing.T) {
	r, err := ParseRules([]byte(`{"usage": {"budget": {"default": 3000000}, "weights": {"output": 1000}}}`))
	if err != nil {
		t.Fatal(err)
	}
	huge := UsageTokens{Output: math.MaxInt64 / 2}
	got := r.UsageWeights().Weigh(huge, huge)
	if got != math.MaxInt64 {
		t.Fatalf("飽和していない: %d", got)
	}
	if n := r.UsageBudgetNotice(i18n.JA, UsageBudgetCheck{ID: "ABC-0001", Type: "task", Weighted: got}); !strings.Contains(n, "ABC-0001") {
		t.Fatalf("あふれる消費で知らせが出ない: %q", n)
	}
	// 対照: 収まる範囲では四捨五入した値そのもの
	if v := DefaultUsageWeights().Weigh(UsageTokens{CacheRead: 15}); v != 2 {
		t.Fatalf("収まる値の換算が違う: %d", v)
	}
	if v := DefaultUsageWeights().Weigh(); v != 0 {
		t.Fatalf("空の換算が 0 でない: %d", v)
	}
}
