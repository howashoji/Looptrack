//go:build !windows

package hookstate

import (
	"os"
	"syscall"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// FIFO の写しは開かずに EN に落ちる（開くと書き手が来るまで戻らず、hook の持ち時間を越える）。
func TestStoredLangRejectsFIFO(t *testing.T) {
	e := langEnv(t, map[string]string{"LOOPTRACK_API_URL": serverA})
	p := putLang(t, e, serverA, "ja\n")
	if got := quickLang(t, e); got != i18n.JA {
		t.Fatalf("前提が崩れています: 通常の写しの ja が効かない（%q）", got)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skipf("FIFO を作れない: %v", err)
	}
	if got := quickLang(t, e); got != i18n.EN {
		t.Errorf("FIFO の写しで EN にならない（%q）", got)
	}
}
