package loop

// pre-compact-instructions・session-start-compact（Claude Code のコンパクションの前後）。
//
// コンパクションの要約は、決めた命名や捨てた案のような細部を落とす。引き継ぎの更新を求める Stop の鮮度ガードは
// ターンの終わりにしか働かず、ターンの途中で起きるコンパクションには間に合わない。そこで前後で 1 本ずつ足す。
//
//   - pre-compact-instructions（PreCompact）: 標準出力が要約の作り方への指示になる（Claude Code の文書）ので、
//     着手中のイシューの ID・決めたこと・捨てた案を要約に残すよう指示する。コンパクションは止めない（差し戻さない）。
//     着手中のイシューを取れなくても、ID を除いた同じ指示を出す。
//   - session-start-compact（SessionStart・source が compact）: コンパクションの後に発火する SessionStart で、
//     このセッションが着手中のイシューの ID・題・受け入れ条件を入れ直す。引き継ぎの新しい節は、同じ SessionStart に配線した
//     session-start-memories が compact でも入れるので、ここでは重ねない。source が compact でないときは何もしない
//     （配線の matcher が compact を選ぶが、matcher を持たない AI（Copilot）や配線の誤りでも既存の注入を変えないため）。
//
// 着手中のイシューは `looptrack issue summary` の in_progress のうち own_session が付いたもの（鮮度ガードと同じ判定）。
// サーバに届かない・遅いときは、注入を諦めて短い案内だけを出す（fail-open。コンパクションと再開は止めない）。

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

const (
	compactFetchTimeout  = 4 * time.Second // summary 1 回の打ち切り（持ち時間の残りの範囲で）
	compactShowTimeout   = 3 * time.Second // イシュー 1 件の本文の取得の打ち切り（持ち時間の残りの範囲で）
	compactMinStep       = 300 * time.Millisecond
	compactMaxIssues     = 3    // 本文まで入れるイシューの数
	compactCriteriaChars = 1500 // 1 件の受け入れ条件の上限（文字数）
	compactBodyChars     = 600  // 受け入れ条件の節が無いときに入れる本文の先頭の上限
)

// compactBudget は session-start-compact 全体の持ち時間。hook の打ち切り（loop.go の登録表の 9 秒）を超えると
// hookio.Run が結果を捨てて何も出さず、踏んだ人が気づけない。そこで打ち切りより短く切り、取れた分だけを必ず出す
// （summary で ID と題を取れていれば、受け入れ条件が間に合わなくても ID と題は出る）。テストが短くする。
var compactBudget = 6 * time.Second

// stepLimit は ctx の残りの範囲での 1 手の打ち切り（max 以内。残りが compactMinStep に満たなければ ok=false）。
func stepLimit(ctx context.Context, max time.Duration) (time.Duration, bool) {
	d, has := ctx.Deadline()
	if !has {
		return max, true
	}
	left := time.Until(d)
	if left < compactMinStep {
		return 0, false
	}
	if left < max {
		return left, true
	}
	return max, true
}

// ownInProgress はこのセッションが着手中のイシュー（id と題）。取得できなかったときは ok が false。
func ownInProgress(ctx context.Context, ev hookio.Event, e *Env, r string) (ids, titles []string, ok bool) {
	sid := digestSessionID(ev, e)
	if sid == "" {
		return nil, nil, false
	}
	limit, ok := stepLimit(ctx, compactFetchTimeout)
	if !ok {
		return nil, nil, false
	}
	doc, _, _ := fetchSummary(ctx, ev, e, r, sid, limit)
	if doc == nil {
		return nil, nil, false
	}
	items, _ := doc["in_progress"].([]any)
	for _, x := range items {
		it, _ := x.(map[string]any)
		if own, _ := it["own_session"].(bool); !own {
			continue
		}
		id := toStr(it["id"])
		if id == "" {
			continue
		}
		ids = append(ids, id)
		titles = append(titles, toStr(it["title"]))
	}
	return ids, titles, true
}

// PreCompactInstructions はコンパクションの要約に残すものを指示する。
func PreCompactInstructions(ctx context.Context, ev hookio.Event) (hookio.Result, error) {
	e := envFrom(ctx)
	r := root(ev, e)
	ids, _, _ := ownInProgress(ctx, ev, e, r)
	lang := e.lang()
	if len(ids) == 0 {
		return hookio.Result{Context: i18n.T(lang, "loop.compact.pre.no_issues"), Kind: "compact: pre"}, nil
	}
	return hookio.Result{Context: i18n.T(lang, "loop.compact.pre.with_issues", "ids", strings.Join(ids, ", ")), Kind: "compact: pre"}, nil
}

// SessionStartCompact はコンパクションの後に、着手中のイシューの受け入れ条件を入れ直す。
func SessionStartCompact(ctx context.Context, ev hookio.Event) (hookio.Result, error) {
	if ev.Source != "compact" {
		return hookio.Result{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, compactBudget)
	defer cancel()
	e := envFrom(ctx)
	r := root(ev, e)
	lang := e.lang()
	ids, titles, ok := ownInProgress(ctx, ev, e, r)
	bar := strings.Repeat("=", 64)
	out := []string{bar, i18n.T(lang, "loop.compact.start.header"), bar}
	switch {
	case !ok:
		out = append(out, i18n.T(lang, "loop.compact.start.unknown"))
	case len(ids) == 0:
		out = append(out, i18n.T(lang, "loop.compact.start.none"))
	default:
		for i, id := range ids {
			out = append(out, i18n.T(lang, "loop.compact.start.issue", "id", id, "title", titles[i]))
			if i >= compactMaxIssues {
				out = append(out, i18n.T(lang, "loop.compact.start.more", "id", id))
				continue
			}
			out = append(out, criteriaOf(ctx, ev, e, r, id))
		}
	}
	out = append(out, i18n.T(lang, "loop.compact.start.footer"), bar)
	return hookio.Result{Context: strings.Join(out, "\n"), Kind: "compact: start"}, nil
}

// criteriaOf はイシューの受け入れ条件（本文の「受け入れ条件」の節）の文。節が無ければ本文の先頭を入れる。取れなければ読み直しの案内。
func criteriaOf(ctx context.Context, ev hookio.Event, e *Env, r, id string) string {
	lang := e.lang()
	name, pre, ok := issueCLI(e, r)
	if !ok {
		return i18n.T(lang, "loop.compact.start.reread", "id", id)
	}
	limit, okLimit := stepLimit(ctx, compactShowTimeout)
	if !okLimit {
		return i18n.T(lang, "loop.compact.start.reread", "id", id)
	}
	c, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	raw, rc, err := e.run(c, e.Getwd(), []string{"CLAUDE_PROJECT_DIR=" + r, "LOOPTRACK_TIMEOUT=3"}, name, append(pre, "show", id, "--json")...)
	if err != nil || rc != 0 {
		return i18n.T(lang, "loop.compact.start.reread", "id", id)
	}
	body := bodyOfShow(raw)
	if body == "" {
		return i18n.T(lang, "loop.compact.start.reread", "id", id)
	}
	if sec := section(body, "受け入れ条件", "Acceptance"); sec != "" {
		return i18n.T(lang, "loop.compact.start.criteria", "text", clip(sec, compactCriteriaChars))
	}
	return i18n.T(lang, "loop.compact.start.nocriteria", "id", id, "text", clip(body, compactBodyChars))
}

// section は `## ` の見出しに keys のどれかを含む節の本文（見出しの行を除く。次の `## ` まで）。無ければ ""。
func section(body string, keys ...string) string {
	lines := strings.Split(body, "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, "## ") {
			continue
		}
		for _, k := range keys {
			if strings.Contains(l, k) {
				return strings.TrimSpace(strings.Join(lines[i+1:sectionEnd(lines, i)], "\n"))
			}
		}
	}
	return ""
}

// clip は s を max 文字に切る（切ったら末尾に … を付ける）。
func clip(s string, max int) string {
	if runeLen(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "…"
}

// bodyOfShow は `issue show --json` の応答の本文（body）。読めなければ ""。
func bodyOfShow(raw []byte) string {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return ""
	}
	return strings.TrimSpace(toStr(doc["body"]))
}
