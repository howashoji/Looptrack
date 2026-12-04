package service

import "testing"

// TestSummaryLimit は summary の件数の既定と上限を固定する（REST と MCP が同じ関数を使う）。
func TestSummaryLimit(t *testing.T) {
	if DefaultSummaryLimit != 10 || MaxSummaryLimit != 100 {
		t.Fatalf("既定 %d・上限 %d（期待は 10・100）", DefaultSummaryLimit, MaxSummaryLimit)
	}
	cases := []struct {
		n     int
		given bool
		want  int
	}{
		{0, false, 10},
		{7, false, 10},
		{-1, true, 10},
		{0, true, 0},
		{1, true, 1},
		{100, true, 100},
		{101, true, 100},
		{100000, true, 100},
	}
	for _, c := range cases {
		if got := SummaryLimit(c.n, c.given); got != c.want {
			t.Errorf("SummaryLimit(%d, %v) = %d（期待は %d）", c.n, c.given, got, c.want)
		}
	}
}
