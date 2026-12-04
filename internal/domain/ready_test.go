package domain

import (
	"reflect"
	"testing"
)

// In Review（人の判断待ち）は着手可能に数えない。同じイシューが「人の判断待ち」と「着手可能」の
// 両方に並ばないようにするため。Todo が出る側の対照と、Backlog は着手可能に残ることも同じテストで確かめる。
func TestReadyExcludesInReview(t *testing.T) {
	iss := func(id, status string, blockedBy ...string) Issue {
		return Issue{ID: id, Type: "task", Status: status, Priority: "P1", Title: "t" + id, BlockedBy: blockedBy}
	}
	set := NewSet([]Issue{
		iss("T-1", "Todo"),
		iss("T-2", "In Review"),
		iss("T-3", "Backlog"),
		iss("T-4", "In Progress"),
		iss("T-5", "Done"),
		iss("T-6", "Todo", "T-2"), // In Review は未クローズなので、待つ側は着手可能にならない
	})
	got := ids(set.Ready())
	if want := []string{"T-1", "T-3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Ready = %v, want %v", got, want)
	}
	for _, c := range []struct {
		id   string
		want bool
	}{{"T-1", true}, {"T-2", false}, {"T-3", true}, {"T-4", false}, {"T-5", false}, {"T-6", false}} {
		it, _ := set.Get(c.id)
		if got := set.IsReady(it); got != c.want {
			t.Errorf("IsReady(%s %q) = %v, want %v", c.id, it.Status, got, c.want)
		}
	}
}
