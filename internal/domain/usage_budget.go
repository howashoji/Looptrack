package domain

import (
	"math"
	"strconv"
	"strings"

	"github.com/howashoji/looptrack/internal/i18n"
)

// イシューごとのトークンの上限（DESIGN.md §9-1 の usage.budget・§9-5「入力換算と上限」）。
//
// 4 種類のトークンは単価が違うので、そのまま足すとキャッシュ読取ばかりの作業が大きく見える。
// そこで種類ごとの重みを掛けて「入力に換算した数」にしてから上限と比べる。重みはモデルをまたいで共通で、
// 既定は公開の価格表の比（出力 5 倍・キャッシュ作成 1.25 倍・キャッシュ読取 0.1 倍）。
// キャッシュ読取の比はモデルによって 0.05 倍のものもあるが、既定は重いほう（上限に早く届く側）に置いた。
// 記録はキャッシュ作成の 5 分と 1 時間を分けずに足しているので、作成の重みは 1 つだけ持つ。
//
// 上限は知らせるだけで、状態の変更を拒まない。親イシューに子の合計を寄せることもしない
// （上限は 1 件のイシューに直接付いた消費だけで見る）。

// 重みの既定値。
const (
	DefaultWeightInput       = 1.0
	DefaultWeightOutput      = 5.0
	DefaultWeightCacheCreate = 1.25
	DefaultWeightCacheRead   = 0.1
)

// UsageBudgetDefaultKey は usage.budget の、型ごとの上限が無いときに使う既定のキー。
const UsageBudgetDefaultKey = "default"

// MaxUsageWeight は usage.weights に書ける重みの上限。価格の比なら 2 桁で足りるので、
// 桁あふれしない余裕を見て 1000 倍で切る（換算の側でも飽和させる。Weigh）。
const MaxUsageWeight = 1000.0

// UsageWeightsRule は usage.weights。書かなかった種類は既定値のまま。
type UsageWeightsRule struct {
	Input       *float64 `json:"input,omitempty"`
	Output      *float64 `json:"output,omitempty"`
	CacheCreate *float64 `json:"cache_create,omitempty"`
	CacheRead   *float64 `json:"cache_read,omitempty"`
}

// UsageWeights は換算に使う重み（既定値で埋めたもの）。
type UsageWeights struct {
	Input       float64 `json:"input"`
	Output      float64 `json:"output"`
	CacheCreate float64 `json:"cache_create"`
	CacheRead   float64 `json:"cache_read"`
}

// DefaultUsageWeights は既定の重み。
func DefaultUsageWeights() UsageWeights {
	return UsageWeights{Input: DefaultWeightInput, Output: DefaultWeightOutput, CacheCreate: DefaultWeightCacheCreate, CacheRead: DefaultWeightCacheRead}
}

// UsageTokens は換算に渡す 4 種類のトークン数（本体・サブエージェントなど、足し合わせる単位ごとに 1 つ）。
type UsageTokens struct {
	Input, CacheCreate, CacheRead, Output int64
}

// Weigh は渡した分を全部足して入力に換算する（小数は四捨五入）。int64 に収まらない値は最大値に飽和させる。
// 桁あふれで負の数になると上限を超えていても知らせが出なくなるので、足し算も浮動小数で行う。
func (w UsageWeights) Weigh(parts ...UsageTokens) int64 {
	var v float64
	for _, t := range parts {
		v += float64(t.Input)*w.Input + float64(t.CacheCreate)*w.CacheCreate + float64(t.CacheRead)*w.CacheRead + float64(t.Output)*w.Output
	}
	switch {
	case math.IsNaN(v) || v <= 0:
		return 0
	case v >= math.MaxInt64: // float64(math.MaxInt64) は 2^63 に丸まるので、ここで切れば変換はあふれない
		return math.MaxInt64
	}
	return int64(math.Round(v))
}

// UsageWeights はこのプロジェクトの重み。ルールが無い・usage.weights が無いプロジェクトは既定値。
func (r *Rules) UsageWeights() UsageWeights {
	w := DefaultUsageWeights()
	if r == nil || r.Usage == nil || r.Usage.Weights == nil {
		return w
	}
	f := r.Usage.Weights
	for _, p := range []struct {
		src *float64
		dst *float64
	}{{f.Input, &w.Input}, {f.Output, &w.Output}, {f.CacheCreate, &w.CacheCreate}, {f.CacheRead, &w.CacheRead}} {
		if p.src != nil {
			*p.dst = *p.src
		}
	}
	return w
}

// UsageBudget は型 issueType のイシュー 1 件あたりの上限（入力換算）。型のキーがあればそれ、
// 無ければ default。どちらも無い・0 なら上限なし（0 を返す）。
func (r *Rules) UsageBudget(issueType string) int64 {
	v, _ := r.UsageBudgetOf(issueType)
	return v
}

// UsageBudgetOf は UsageBudget に、その上限を決めたキー（型か default）を添えたもの。上限が無ければ (0, "")。
func (r *Rules) UsageBudgetOf(issueType string) (int64, string) {
	if r == nil || r.Usage == nil || len(r.Usage.Budget) == 0 {
		return 0, ""
	}
	key := UsageBudgetDefaultKey
	if _, ok := r.Usage.Budget[issueType]; ok {
		key = issueType
	}
	if v := r.Usage.Budget[key]; v > 0 {
		return v, key
	}
	return 0, ""
}

// checkUsageBudget は usage.budget と usage.weights の検査（ParseRules から呼ぶ）。
// 数でない値は JSON の解釈で拒まれる（budget は整数、weights は数）。ここでは負の値と未知のキーを拒む。
func checkUsageBudget(f *UsageRule) error {
	for k, v := range f.Budget {
		if k != UsageBudgetDefaultKey && !contains(Types, k) {
			return i18n.Errorf("domain.rules.err.budget_key", "value", strconv.Quote(k),
				"keys", UsageBudgetDefaultKey+" / "+strings.Join(Types, " / "))
		}
		if v < 0 {
			return i18n.Errorf("domain.rules.err.negative", "name", "usage.budget."+k, "value", v)
		}
	}
	if w := f.Weights; w != nil {
		for _, p := range []struct {
			name string
			v    *float64
		}{{"input", w.Input}, {"output", w.Output}, {"cache_create", w.CacheCreate}, {"cache_read", w.CacheRead}} {
			if p.v == nil {
				continue
			}
			if *p.v < 0 {
				return i18n.Errorf("domain.rules.err.negative", "name", "usage.weights."+p.name, "value", strconv.FormatFloat(*p.v, 'g', -1, 64))
			}
			if *p.v > MaxUsageWeight {
				return i18n.Errorf("domain.rules.err.too_large", "name", "usage.weights."+p.name, "value", strconv.FormatFloat(*p.v, 'g', -1, 64),
					"max", strconv.FormatFloat(MaxUsageWeight, 'g', -1, 64))
			}
		}
	}
	return nil
}

// InReviewCommand は、人に諮るためにイシューを In Review にするコマンド。
func InReviewCommand(id string) string {
	return "looptrack issue status " + id + ` "In Review"`
}

// UsageBudgetCheck は上限を超えたかの判定の入力。Weighted はそのイシューに直接付いた消費の入力換算。
type UsageBudgetCheck struct {
	ID       string
	Type     string
	Weighted int64
}

// UsageBudgetNotice は、上限を超えたイシューの応答に載せる 1 行（止めない）。上限が無い・超えていなければ空。
// 上限ちょうどは超えていないものとする。
func (r *Rules) UsageBudgetNotice(lang i18n.Lang, c UsageBudgetCheck) string {
	limit := r.UsageBudget(c.Type)
	if limit <= 0 || c.Weighted <= limit {
		return ""
	}
	return i18n.T(lang, "domain.rules.usage_budget_exceeded", "id", c.ID, "used", Comma(c.Weighted), "budget", Comma(limit),
		"over", Comma(c.Weighted-limit), "command", InReviewCommand(c.ID))
}

// Comma は整数を 3 桁ごとのカンマ区切りにする（1234567 → 1,234,567）。サーバの表示（server の num）もこれを使う。
// CLI の comma は JSON の値（小数・指数を含む数の綴り）を受けるので、整数だけのこちらには寄せていない。
func Comma(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	var b strings.Builder
	for i, ch := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}
