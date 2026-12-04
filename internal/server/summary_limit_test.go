package server

import (
	"fmt"
	"testing"

	"github.com/howashoji/looptrack/internal/service"
)

// TestSummaryLimitRESTAndMCP は summary の着手可能の件数の既定と上限が REST と MCP で同じ（service.SummaryLimit）ことを確かめる。
// 上限に届く数のイシューは作らず、既定（10）を超える 12 件で既定と明示の指定を見る。上限の丸めは service のテストが固定する。
func TestSummaryLimitRESTAndMCP(t *testing.T) {
	l := newLoopsEnv(t)
	const total = service.DefaultSummaryLimit + 2
	for i := range total {
		l.create(fmt.Sprintf("着手可能 %d", i), nil)
	}
	rest := func(query string) int {
		t.Helper()
		var sum struct {
			Ready      []issueJSON `json:"ready"`
			ReadyTotal int         `json:"ready_total"`
		}
		l.ed.json(200, "GET", "/projects/"+l.pr.Slug+"/summary"+query, nil, &sum)
		if sum.ReadyTotal != total {
			t.Fatalf("前提が崩れています: ready_total %d（期待は %d）", sum.ReadyTotal, total)
		}
		return len(sum.Ready)
	}
	for query, want := range map[string]int{
		"":             service.DefaultSummaryLimit, // 指定なし
		"?limit=x":     service.DefaultSummaryLimit, // 数として読めない
		"?limit=-1":    service.DefaultSummaryLimit,
		"?limit=0":     0,
		"?limit=11":    11,
		"?limit=10000": total, // 上限に丸めても件数は総数まで
	} {
		if got := rest(query); got != want {
			t.Errorf("REST summary%s の ready が %d 件（期待は %d）", query, got, want)
		}
	}

	m := l.e.mcpAs(l.ed.token, map[string]string{"X-Looptrack-Project": l.pr.Slug})
	for _, c := range []struct {
		args map[string]any
		want int
	}{
		{map[string]any{}, service.DefaultSummaryLimit},
		{map[string]any{"limit": 0}, service.DefaultSummaryLimit}, // 省略と区別できない
		{map[string]any{"limit": 11}, 11},
		{map[string]any{"limit": 10000}, total},
	} {
		_, data := m.call("project_summary", c.args, false)
		if got, _ := data["ready"].([]any); len(got) != c.want {
			t.Errorf("MCP project_summary %v の ready が %d 件（期待は %d）", c.args, len(got), c.want)
		}
	}
}
