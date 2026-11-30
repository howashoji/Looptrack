package domain

import (
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// NoCommandsEvidenceNotice: 検証コマンドの無い bug を添付も verify の記録も無いまま In Review か Done にするときだけ注意を返す。
// 「出ない」側は、同じ表の「出る」側の基点から 1 項目だけ変えたもので見る。
func TestNoCommandsEvidenceNotice(t *testing.T) {
	base := NoCommandsEvidenceCheck{ID: "ABC-0123", Type: "bug", To: "In Review"}
	for _, to := range []string{"In Review", "Done"} {
		c := base
		c.To = to
		ja, en := NoCommandsEvidenceNotice(i18n.JA, c), NoCommandsEvidenceNotice(i18n.EN, c)
		if !strings.HasPrefix(ja, "注意: ABC-0123（bug）を "+to+" にしましたが") || !strings.Contains(ja, "looptrack issue attach ABC-0123") {
			t.Errorf("%s の注意（ja）: %q", to, ja)
		}
		if !strings.HasPrefix(en, "Note: ABC-0123 (bug) is now "+to) || !strings.Contains(en, "looptrack issue verify ABC-0123 --attach-output") {
			t.Errorf("%s の注意（en）: %q", to, en)
		}
	}
	for name, mod := range map[string]func(*NoCommandsEvidenceCheck){
		"添付あり":         func(c *NoCommandsEvidenceCheck) { c.HasAttachment = true },
		"verify の記録あり": func(c *NoCommandsEvidenceCheck) { c.HasVerify = true },
		"節あり":          func(c *NoCommandsEvidenceCheck) { c.HasCommands = true },
		"task":         func(c *NoCommandsEvidenceCheck) { c.Type = "task" },
		"In Progress":  func(c *NoCommandsEvidenceCheck) { c.To = "In Progress" },
		"Canceled":     func(c *NoCommandsEvidenceCheck) { c.To = "Canceled" },
	} {
		c := base
		mod(&c)
		if got := NoCommandsEvidenceNotice(i18n.JA, c); got != "" {
			t.Errorf("%s で注意が出た: %q", name, got)
		}
	}
}
