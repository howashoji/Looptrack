package cli

import (
	"math/rand"
	"strings"
	"testing"
)

// splitLinesKeepOld は直す前の実装の写し。正しい UTF-8 で出力が変わらないことの比較に使う。
func splitLinesKeepOld(s string) []string {
	var out []string
	start := 0
	rs := []rune(s)
	pos := 0
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		size := len(string(r))
		end := pos + size
		isBreak := false
		switch r {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			isBreak = true
		case '\r':
			isBreak = true
			if i+1 < len(rs) && rs[i+1] == '\n' {
				i++
				end++
			}
		}
		pos = end
		if isBreak {
			out = append(out, s[start:end])
			start = end
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func TestSplitLinesKeepInvalidUTF8(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"単独の 0x85 は区切りでない", "a\x85b\n", []string{"a\x85b\n"}},
		{"単独の 0xff を行の途中に", "a\xffb\nc", []string{"a\xffb\n", "c"}},
		{"末尾の 0xff", "abc\n\xff", []string{"abc\n", "\xff"}},
		{"末尾の 0x85", "abc\x85", []string{"abc\x85"}},
		{"正しい複数バイト文字と混在", "あ\x85い\xff\nう\xe3\x81", []string{"あ\x85い\xff\n", "う\xe3\x81"}},
		{"C2 85 は区切り", "a\u0085b\x85c", []string{"a\u0085", "b\x85c"}},
		{"不正なバイトの後の \\r\\n", "a\xff\r\nb", []string{"a\xff\r\n", "b"}},
		{"0xff だけ", "\xff\xff", []string{"\xff\xff"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := splitLinesKeep(c.in)
			if strings.Join(got, "") != c.in {
				t.Fatalf("つなぐと元に戻らない: %q から %q", c.in, got)
			}
			if len(got) != len(c.want) {
				t.Fatalf("got %q want %q", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Fatalf("got %q want %q", got, c.want)
				}
			}
		})
	}
}

func TestSplitLinesKeepInvalidUTF8Random(t *testing.T) {
	rng := rand.New(rand.NewSource(827))
	const n = 20000
	for k := 0; k < n; k++ {
		b := make([]byte, rng.Intn(24))
		for i := range b {
			b[i] = byte(rng.Intn(256))
		}
		s := string(b)
		got := splitLinesKeep(s)
		if strings.Join(got, "") != s {
			t.Fatalf("つなぐと元に戻らない: %q から %q", s, got)
		}
	}
}

// 正しい UTF-8 では、直す前の実装と同じ分け方になる（代表の入力と、乱数 20000 件）。
func TestSplitLinesKeepValidUTF8Unchanged(t *testing.T) {
	alphabet := []string{"a", "b", "あ", "😀", "\n", "\r", "\r\n", "\v", "\f", "\x1c", "\x1d", "\x1e", "\u0085", " ", " ", " ", " "}
	rng := rand.New(rand.NewSource(8270))
	check := func(s string) {
		t.Helper()
		got, want := splitLinesKeep(s), splitLinesKeepOld(s)
		if len(got) != len(want) {
			t.Fatalf("%q: got %q want %q", s, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%q: got %q want %q", s, got, want)
			}
		}
	}
	for _, s := range []string{"", "a", "a\n", "a\r\nb\rc\nd", "\r", "\r\r\n", "x\u0085y z ", "\x1c\x1d\x1e", "あ\nい\r\nう😀\n"} {
		check(s)
	}
	for k := 0; k < 20000; k++ {
		var sb strings.Builder
		for i, m := 0, rng.Intn(16); i < m; i++ {
			sb.WriteString(alphabet[rng.Intn(len(alphabet))])
		}
		check(sb.String())
	}
}
