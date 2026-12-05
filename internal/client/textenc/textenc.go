// Package textenc は、利用者が手元で作ったテキスト（JSON など）の BOM と UTF-16 を UTF-8 に揃える。
//
// Windows の PowerShell 5.1 は `>`・Out-File で UTF-16LE（BOM 付き）のファイルを書き、メモ帳などは UTF-8 に BOM を付ける。
// `looptrack issue usage report --json > r.json` のように作ったファイルを `--from-report r.json` で読むと、
// JSON として読めずに止まる。読む側で BOM を見て揃える（BOM の無い UTF-16 は推測しない）。
package textenc

import (
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Decode は b の先頭の BOM を見て UTF-8 にする。
//
//   - EF BB BF（UTF-8 の BOM）: 外す
//   - FF FE（UTF-16LE）・FE FF（UTF-16BE）: UTF-8 に直す（対になっていない代理は U+FFFD）
//   - それ以外: そのまま
func Decode(b []byte) []byte {
	switch {
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		return b[3:]
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		return fromUTF16(b[2:], false)
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		return fromUTF16(b[2:], true)
	}
	return b
}

func fromUTF16(b []byte, bigEndian bool) []byte {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		if bigEndian {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		} else {
			u = append(u, uint16(b[i+1])<<8|uint16(b[i]))
		}
	}
	out := make([]byte, 0, len(u)*2)
	for _, r := range utf16.Decode(u) {
		out = utf8.AppendRune(out, r)
	}
	if len(b)%2 == 1 { // 半端な 1 バイト
		out = utf8.AppendRune(out, utf8.RuneError)
	}
	return out
}

// DecodeReplace は bytes.decode("utf-8", errors="replace") と同じ置き換えをする。
// 不正な並びは「正しい並びの最長の先頭部分」ごとに 1 つの U+FFFD にする（Go の strings.ToValidUTF8 は連続した不正を 1 つにまとめ、
// utf8.DecodeRune は 1 バイトずつ置き換えるので、どちらとも違う）。
func DecodeReplace(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	sb.Grow(len(b) + 16)
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r != utf8.RuneError || n > 1 {
			sb.Write(b[:n])
			b = b[n:]
			continue
		}
		sb.WriteRune(utf8.RuneError)
		b = b[maximalSubpart(b):]
	}
	return sb.String()
}

// maximalSubpart は b の先頭の不正な並びの長さ（1 以上。Unicode の「maximal subpart」）。
func maximalSubpart(b []byte) int {
	c := b[0]
	var need int
	lo, hi := byte(0x80), byte(0xBF) // 2 バイト目の範囲
	switch {
	case c >= 0xC2 && c <= 0xDF:
		need = 1
	case c == 0xE0:
		need, lo = 2, 0xA0
	case c == 0xED:
		need, hi = 2, 0x9F
	case c >= 0xE1 && c <= 0xEF:
		need = 2
	case c == 0xF0:
		need, lo = 3, 0x90
	case c == 0xF4:
		need, hi = 3, 0x8F
	case c >= 0xF1 && c <= 0xF3:
		need = 3
	default:
		return 1
	}
	n := 1
	for k := 0; k < need && n < len(b); k++ {
		if k > 0 {
			lo, hi = 0x80, 0xBF
		}
		if b[n] < lo || b[n] > hi {
			break
		}
		n++
	}
	return n
}
