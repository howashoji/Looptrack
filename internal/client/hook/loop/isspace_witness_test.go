package loop

import (
	"testing"
	"unicode"

	"github.com/howashoji/looptrack/internal/client/hook/hookcmd"
)

// legacyIsSpaceRune は寄せる前の isSpaceRune の写し。hookcmd.IsSpace と全 rune で同じ答えを返すことを固定する。
func legacyIsSpaceRune(r rune) bool {
	return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f)
}

func TestIsSpaceRuneMatchesHookcmd(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		want := legacyIsSpaceRune(r)
		if got := hookcmd.IsSpace(r); got != want {
			t.Fatalf("U+%04X: hookcmd.IsSpace=%v（寄せる前の実装は %v）", r, got, want)
		}
		if got := isSpaceRune(r); got != want {
			t.Fatalf("U+%04X: isSpaceRune=%v（寄せる前の実装は %v）", r, got, want)
		}
	}
}
