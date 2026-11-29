package domain

import (
	"path"
	"regexp"
	"strings"

	"github.com/howashoji/looptrack/internal/i18n"
)

// 変更範囲（本文の「## 変更範囲」節。英語の別名 ## Change scope）。
// 節の中の「触る:」「触らない:」の行（英語の別名 touch: / do not touch:）に、イシューが触るパスと触らないパスを書く。
//
//	## 変更範囲
//	- 触る: `internal/domain/**`, internal/service/date*.go
//	- 触らない: internal/store/migrations/**
//
// 区切りは「,」と「、」。語を囲むバッククォートは外す。コードブロックの中の行は読まない。
// 読める語が 1 つも無い節は「節が無い」と同じに扱う（ChangeScopeOf が nil を返す）。
// hook（pre-tool-scope-guard）が、着手中のイシューの範囲の外のファイルの編集を利用者に確認する。
// 例は testdata/changescope.json（changescope_test.go が読む）。

// ChangeScope はイシューの変更範囲。Touch が空なら「触る」の指定は無い（触らないものだけを決めた）。
type ChangeScope struct {
	Touch []string `json:"touch"`
	Avoid []string `json:"avoid"`
}

var (
	// scopeLine は節の 1 行（箇条の印は任意）。ラベルは ASCII の大小を問わない。コロンは半角と全角
	scopeLine = regexp.MustCompile(`^(?:[-*+]|[0-9]+\.)?[ \t]*(` + scopeAvoidLabel + `|` + scopeTouchLabel +
		`|[Dd][Oo][ \t]+[Nn][Oo][Tt][ \t]+[Tt][Oo][Uu][Cc][Hh]|[Tt][Oo][Uu][Cc][Hh])[ \t]*(?::|\x{FF1A})(.*)$`)
	scopeSep = regexp.MustCompile(`[,、]`)
)

// ChangeScopeOf は本文の変更範囲の節を読む。節が無いか、読める語が 1 つも無ければ nil。
// problems は読めなかった語の理由（語は捨てて残りを使う）。
func ChangeScopeOf(body string) (*ChangeScope, []i18n.Msg) {
	lines, found := SectionLines(body, ScopeHeading)
	if !found {
		return nil, nil
	}
	sc := &ChangeScope{Touch: []string{}, Avoid: []string{}}
	var problems []i18n.Msg
	var fs fenceState
	for _, line := range lines {
		inCode := fs.marker != ""
		if fs.step(line) || inCode {
			continue
		}
		m := scopeLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		avoid := m[1] == scopeAvoidLabel || (m[1] != scopeTouchLabel && len(m[1]) > len("touch"))
		for _, w := range scopeSep.Split(m[2], -1) {
			w = strings.TrimSpace(strings.Trim(strings.TrimSpace(w), "`"))
			if w == "" || w == scopeNoneLabel || strings.EqualFold(w, "none") {
				continue // 空の指定
			}
			if strings.ContainsAny(w, " \t\u3000（）") {
				// 行の後ろの注記（「internal/** （相談）」「internal/**（相談）」）を黙って型にしない。理由は next の応答で見える。
				// 半角の括弧は空白が無ければパスとして読む（app/(admin)/** のようなディレクトリ名が実在する）
				problems = append(problems, i18n.M("domain.changescope.err.not_a_path", "pattern", w))
				continue
			}
			if msg, bad := validScopePattern(w); bad {
				problems = append(problems, msg)
				continue
			}
			w = normScopePattern(w)
			if avoid {
				sc.Avoid = append(sc.Avoid, w)
			} else {
				sc.Touch = append(sc.Touch, w)
			}
		}
	}
	if len(sc.Touch) == 0 && len(sc.Avoid) == 0 {
		return nil, problems
	}
	return sc, problems
}

// normScopePattern は語の先頭の `./` と `/` を外す（基準は作業ツリーの最上位）。
func normScopePattern(p string) string {
	p = strings.TrimSpace(p)
	for {
		switch {
		case strings.HasPrefix(p, "./"):
			p = p[2:]
		case strings.HasPrefix(p, "/"):
			p = p[1:]
		default:
			return p
		}
	}
}

// ValidScopePattern は変更範囲の語として読めるかを確かめる（読めなければ理由の文面を持つ誤り）。
func ValidScopePattern(p string) error {
	if msg, bad := validScopePattern(p); bad {
		return &i18n.Error{Msg: msg}
	}
	return nil
}

func validScopePattern(p string) (i18n.Msg, bool) {
	n := strings.TrimSuffix(normScopePattern(p), "/")
	if n == "" {
		return i18n.M("domain.changescope.err.empty", "pattern", p), true
	}
	for _, seg := range strings.Split(n, "/") {
		if seg == ".." {
			return i18n.M("domain.changescope.err.dotdot", "pattern", p), true
		}
		if seg == "" {
			return i18n.M("domain.changescope.err.bad_pattern", "pattern", p), true
		}
		// ** は段まるごとのときだけ意味を持つ。ほかの文字と混ざる語（**(相談)・a**・**b）は、空白なしで付いた注記か
		// 書き誤りで、そのまま型にすると思いがけない名前にしか当たらずに黙って効かなくなる
		if seg != "**" && strings.Contains(seg, "**") {
			return i18n.M("domain.changescope.err.double_star", "pattern", p), true
		}
		if _, err := path.Match(seg, ""); err != nil {
			return i18n.M("domain.changescope.err.bad_pattern", "pattern", p), true
		}
	}
	return i18n.Msg{}, false
}

// MatchScope は作業ツリーの最上位からの相対パス rel（区切りは /）が、変更範囲の語 pattern に当たるか。
//   - `**` は 0 段以上、`*`・`?`・`[…]` は 1 段の中（path.Match で照合する）
//   - ワイルドカードの無い語と `/` で終わる語は、そのパスと配下に段の単位で当たる
//   - fold が真なら英字の大小を区別しない（大小を区別しないファイルシステム）
func MatchScope(pattern, rel string, fold bool) bool {
	if _, bad := validScopePattern(pattern); bad {
		return false
	}
	p := normScopePattern(pattern)
	rel = strings.TrimPrefix(strings.ReplaceAll(rel, `\`, "/"), "./")
	if rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") {
		return false
	}
	if fold {
		p, rel = strings.ToLower(p), strings.ToLower(rel)
	}
	dirOnly := strings.HasSuffix(p, "/")
	p = strings.TrimSuffix(p, "/")
	ps, rs := strings.Split(p, "/"), strings.Split(rel, "/")
	if dirOnly || !strings.ContainsAny(p, "*?[") {
		ps = append(ps, "**") // そのパスと配下
	} else if literalPrefix(ps, rs) {
		return true // 型の段が字面のまま最後まで同じ（app/[id] のディレクトリ名）: ワイルドカードの無い語と同じく配下にも当てる
	}
	return matchSegs(ps, rs)
}

// literalPrefix は、型の段 ps がパスの段 rs の先頭と字面のままそろって同じか。
func literalPrefix(ps, rs []string) bool {
	if len(rs) < len(ps) {
		return false
	}
	for i := range ps {
		if ps[i] != rs[i] {
			return false
		}
	}
	return true
}

// matchSegs は段の並びの照合（`**` は 0 段以上）。
func matchSegs(ps, rs []string) bool {
	for len(ps) > 0 {
		if ps[0] == "**" {
			for len(ps) > 1 && ps[1] == "**" {
				ps = ps[1:]
			}
			if len(ps) == 1 {
				return true
			}
			for i := 0; i <= len(rs); i++ {
				if matchSegs(ps[1:], rs[i:]) {
					return true
				}
			}
			return false
		}
		if len(rs) == 0 {
			return false
		}
		// 段がそのまま同じならワイルドカードとして読まずに当てる（app/[id] のような角括弧のディレクトリ名は、
		// path.Match では文字の集合になって当たらない）
		if ps[0] != rs[0] {
			if ok, err := path.Match(ps[0], rs[0]); err != nil || !ok {
				return false
			}
		}
		ps, rs = ps[1:], rs[1:]
	}
	return len(rs) == 0
}
