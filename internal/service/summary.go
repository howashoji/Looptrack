package service

// summary の一覧（着手可能の上位・下位がすべて完了した要件・判断待ちの上位）に出す件数の規則。
// REST の GET /projects/{slug}/summary と MCP の project_summary で同じ値を使う。

const (
	// DefaultSummaryLimit は件数を指定しないときの件数。
	DefaultSummaryLimit = 10
	// MaxSummaryLimit は件数の上限。超える指定は上限に丸める。
	MaxSummaryLimit = 100
)

// SummaryLimit は指定された件数 n を summary に使う件数に直す。given が false（指定が無い・数として読めない）か
// n が負なら既定の件数、上限を超えるなら上限にする。0 は 0 件のまま返す。
func SummaryLimit(n int, given bool) int {
	switch {
	case !given || n < 0:
		return DefaultSummaryLimit
	case n > MaxSummaryLimit:
		return MaxSummaryLimit
	}
	return n
}
