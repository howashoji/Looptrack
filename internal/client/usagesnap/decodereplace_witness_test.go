package usagesnap

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/howashoji/looptrack/internal/client/verify"
)

// usagesnap の decodeReplace（共通の部品に寄せたもの）が、寄せる前の usagesnap の実装と verify.DecodeReplace の
// どちらとも同じ置き換えをすることを固定する。寄せる前の実装はここに写して残す（寄せた側と比べるだけでは両辺が同じ関数になる）。
func TestDecodeReplaceMatchesVerify(t *testing.T) {
	edge := [][]byte{
		nil, {}, []byte("abc"), []byte("日本語"),
		{0xC0}, {0xC1, 0x80}, {0xC2}, {0xC2, 0x41}, {0xDF, 0xBF}, {0xDF, 0xC0},
		{0xE0, 0x80}, {0xE0, 0xA0}, {0xE0, 0xA0, 0x80}, {0xE0, 0xA0, 0x41},
		{0xED, 0xA0, 0x80}, {0xED, 0x9F, 0xBF}, {0xED, 0xA0},
		{0xE1, 0x80}, {0xE1, 0x80, 0x41}, {0xEF, 0xBF}, {0xEF, 0xBF, 0xBD},
		{0xF0, 0x80}, {0xF0, 0x90}, {0xF0, 0x90, 0x80}, {0xF0, 0x90, 0x80, 0x80},
		{0xF4, 0x8F, 0xBF}, {0xF4, 0x90, 0x80, 0x80}, {0xF1, 0x80, 0x80}, {0xF3, 0xBF, 0xBF, 0x41},
		{0xF5, 0x80, 0x80, 0x80}, {0xF8, 0x88, 0x80, 0x80, 0x80}, {0xFE}, {0xFF}, {0x80}, {0xBF, 0x41},
		{'a', 0xE3, 0x81, 'b'}, {0xE3, 0x81}, {0xE3},
	}
	check := func(b []byte) {
		t.Helper()
		got := decodeReplace(b)
		if want := legacyDecodeReplace(b); got != want {
			t.Fatalf("% x: decodeReplace=%q 寄せる前の実装=%q", b, got, want)
		}
		if want := verify.DecodeReplace(b); got != want {
			t.Fatalf("% x: decodeReplace=%q verify.DecodeReplace=%q", b, got, want)
		}
	}
	for _, b := range edge {
		check(b)
	}
	rng := rand.New(rand.NewSource(829))
	pool := []byte{0x00, 0x41, 0x7F, 0x80, 0x8F, 0x90, 0x9F, 0xA0, 0xBF, 0xC0, 0xC1, 0xC2, 0xDF, 0xE0, 0xE1, 0xEC, 0xED, 0xEE, 0xEF, 0xF0, 0xF1, 0xF3, 0xF4, 0xF5, 0xFF}
	for i := 0; i < 200000; i++ {
		b := make([]byte, rng.Intn(12))
		for j := range b {
			if rng.Intn(4) == 0 {
				b[j] = byte(rng.Intn(256))
			} else {
				b[j] = pool[rng.Intn(len(pool))]
			}
		}
		check(b)
	}
}

// legacyDecodeReplace は寄せる前の usagesnap の decodeReplace の写し（bytes.decode("utf-8", "replace")）。
func legacyDecodeReplace(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	sb.Grow(len(b))
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			sb.WriteByte(c)
			i++
			continue
		}
		r, size := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || size > 1 {
			sb.Write(b[i : i+size])
			i += size
			continue
		}
		// 不正な列: 先頭バイトから続く正しい途中までを 1 つの U+FFFD にする（Unicode の maximal subpart）
		n, lo, hi := 0, byte(0x80), byte(0xBF)
		switch {
		case c >= 0xC2 && c <= 0xDF:
			n = 1
		case c == 0xE0:
			n, lo = 2, 0xA0
		case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
			n = 2
		case c == 0xED:
			n, hi = 2, 0x9F
		case c == 0xF0:
			n, lo = 3, 0x90
		case c >= 0xF1 && c <= 0xF3:
			n = 3
		case c == 0xF4:
			n, hi = 3, 0x8F
		}
		j := i + 1
		for k := 0; k < n && j < len(b); k++ {
			x := b[j]
			if k == 0 {
				if x < lo || x > hi {
					break
				}
			} else if x < 0x80 || x > 0xBF {
				break
			}
			j++
		}
		sb.WriteRune(utf8.RuneError)
		i = j
	}
	return sb.String()
}
