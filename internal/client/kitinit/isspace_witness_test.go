package kitinit

import (
	"testing"
	"unicode"

	"github.com/howashoji/looptrack/internal/client/hook/hookcmd"
)

// legacyIsSpaceRune は寄せる前の isSpaceRune の写し。hookcmd.IsSpace と全 rune で同じ答えを返すことを固定する。
func legacyIsSpaceRune(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', 0x1c, 0x1d, 0x1e, 0x1f, ' ', 0x85, 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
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
