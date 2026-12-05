package usagesnap

// 以前の CLI（1.0.0 より前）と同じ結果にするための部品。ここがずれると会話 ID・区間・丸めが以前の CLI と変わり、
// サーバで二重計上や inconsistent になる。どれも以前の CLI の挙動に合わせ、差分テストで確かめている。

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/textenc"
)

// ---------------------------------------------------------------- 会話記録の読み方

// readLines はファイルを UTF-8 として読んで行に分ける（以前の CLI（1.0.0 より前）と同じ分け方）。
// 不正な UTF-8 は最大の部分列ごとに U+FFFD 1 つで置き換え、改行は \r\n・\r・\n のどれでも区切る。
// 返す行に改行は含めない（JSON として読んだ結果は変わらない）。
func readLines(path string) ([]string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, &os.PathError{Op: "open", Path: path, Err: errIsDir}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return splitUniversal(decodeReplace(b)), nil
}

type isDirError struct{}

func (isDirError) Error() string { return "is a directory" }

var errIsDir error = isDirError{}

// readFirstLine は f.readline()（先頭の 1 行。改行は含めない）。ファイル全体は読まない。
func readFirstLine(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", &os.PathError{Op: "open", Path: path, Err: errIsDir}
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var buf []byte
	chunk := make([]byte, 64*1024)
	for {
		n, err := f.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if i := bytes.IndexAny(buf, "\r\n"); i >= 0 {
			return decodeReplace(buf[:i]), nil
		}
		if err != nil {
			return decodeReplace(buf), nil
		}
	}
}

func splitUniversal(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\n':
			out = append(out, s[start:i])
			start = i + 1
		case '\r':
			out = append(out, s[start:i])
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// decodeReplace は bytes.decode("utf-8", "replace")。
func decodeReplace(b []byte) string { return textenc.DecodeReplace(b) }

// decodeLine は 1 行を JSON として読む。値は map[string]any・[]any・json.Number・string・bool・nil
// （重なったキーは後の値＝以前の CLI と同じ）。
func decodeLine(line string) (any, bool) {
	dec := json.NewDecoder(strings.NewReader(line))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, false
	}
	return v, true
}

// ---------------------------------------------------------------- JSON の値（オブジェクト / 配列 / 整数 / 実数 / 文字列）

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// get は v がオブジェクトならその key の値（オブジェクトでなければ nil）。
func get(v any, key string) any {
	if m := asMap(v); m != nil {
		return m[key]
	}
	return nil
}

func has(v any, key string) bool {
	m := asMap(v)
	if m == nil {
		return false
	}
	_, ok := m[key]
	return ok
}

// orMap は v のオブジェクト（オブジェクトでなければ空）。
func orMap(v any) map[string]any {
	if m := asMap(v); m != nil {
		return m
	}
	return map[string]any{}
}

// truthy は値の真偽（nil・false・""・0・空のオブジェクト/配列が偽。以前の CLI（1.0.0 より前）と同じ）。
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case json.Number:
		return numberNonZero(string(x))
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func numberNonZero(s string) bool {
	if isIntLiteral(s) {
		for _, c := range s {
			if c >= '1' && c <= '9' {
				return true
			}
		}
		return false
	}
	f, err := strconv.ParseFloat(s, 64)
	return err != nil || f != 0
}

// isIntLiteral は JSON の数が整数になる字面か（小数点・指数が無い）。
func isIntLiteral(s string) bool { return !strings.ContainsAny(s, ".eE") }

// toNum は整数（真偽値を除く）ならその値、他は 0。
func toNum(v any) int64 {
	n, ok := v.(json.Number)
	if !ok || !isIntLiteral(string(n)) {
		return 0
	}
	i, err := strconv.ParseInt(string(n), 10, 64)
	if err != nil {
		if strings.HasPrefix(string(n), "-") {
			return math.MinInt64
		}
		return math.MaxInt64
	}
	return i
}

// isIntValue は isinstance(v, int)（bool も int）。
func isIntValue(v any) bool {
	switch x := v.(type) {
	case bool:
		return true
	case json.Number:
		return isIntLiteral(string(x))
	}
	return false
}

// toStr は値を文字列にする（以前の CLI（1.0.0 より前）と同じ字面。nil は "None"、真偽は "True" / "False"）。
func toStr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case string:
		return x
	case json.Number:
		return jsonorder.FormatNumber(jsonorder.Number(x))
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// orStr は偽の値なら ""、他は toStr。
func orStr(v any) string {
	if !truthy(v) {
		return ""
	}
	return toStr(v)
}

// hashKey は辞書・集合のキーとしての同一性（型ごとに分ける。以前の CLI（1.0.0 より前）と同じ）。
func hashKey(v any) string {
	switch x := v.(type) {
	case nil:
		return "none"
	case string:
		return "s:" + x
	case json.Number:
		return "n:" + jsonorder.FormatNumber(jsonorder.Number(x))
	case bool:
		if x {
			return "n:1"
		}
		return "n:0"
	}
	b, _ := json.Marshal(v)
	return "j:" + string(b)
}

// ---------------------------------------------------------------- 文字列

// isSpaceRune は str.isspace() の 1 文字（re の \s と同じ）。
func isSpaceRune(r rune) bool {
	switch {
	case r == ' ', r >= '\t' && r <= '\r', r >= 0x1c && r <= 0x1f:
		return true
	case r < 0x80:
		return false
	}
	switch r {
	case 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

func trimSpace(s string) string { return strings.TrimFunc(s, isSpaceRune) }

// splitLines は行に分ける（区切りは捨てる。以前の CLI（1.0.0 より前）と同じ区切り）。
func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			out = append(out, s[start:i])
			if r == '\r' && i+1 < len(s) && s[i+1] == '\n' {
				size = 2
			}
			start = i + size
		}
		i += size
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// runeLen は len(str)（コードポイントの数）。
func runeLen(s string) int64 { return int64(utf8.RuneCountInString(s)) }

func runePrefix(s string, n int) string {
	i := 0
	for k := range s {
		if i == n {
			return s[:k]
		}
		i++
	}
	return s
}

// label は _label(text): 最初の空でない行から先頭の記号と空白を除いた先頭 44 文字。
func label(text string) string {
	for _, line := range splitLines(text) {
		s := strings.TrimLeftFunc(trimSpace(line), func(r rune) bool {
			return r == '-' || r == '*' || r == '#' || r == '>' || isSpaceRune(r)
		})
		if s != "" {
			return runePrefix(s, 44)
		}
	}
	return "(no text)"
}

var (
	autoRE = regexp.MustCompile(`利用制限に達し|利用上限に達し|^もう一度試す`)
	// EXCLUDE_RE の本体。以前の CLI（1.0.0 より前）の否定の後読み (?<![「『"“'`]) は RE2 に無いので excluded() で前の 1 文字を見る
	excludeBodyRE = regexp.MustCompile(`^(?:本|この)セッションは[^\n「」『』〜～]{0,15}レポートの?対象外`)
)

// excluded は EXCLUDE_RE.search(text) が当たるか（「」や引用符の直後は指示の引用なので拾わない）。
func excluded(text string) bool {
	for i := 0; i < len(text); i++ {
		if !strings.HasPrefix(text[i:], "本") && !strings.HasPrefix(text[i:], "この") {
			continue
		}
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:i])
			if strings.ContainsRune("「『\"“'`", prev) {
				continue
			}
		}
		if excludeBodyRE.MatchString(text[i:]) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- 数

// round1 は round(x, 1)（正しく丸めた 10 進・ちょうど半分は偶数へ）。
func round1(x float64) float64 {
	f, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 1, 64), 64)
	return f
}

// round0 は round(x)（int。ちょうど半分は偶数へ）。
func round0(x float64) int64 { return int64(math.RoundToEven(x)) }

// median は statistics.median。
func median(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// ---------------------------------------------------------------- パス

func pathSeps() string {
	if runtime.GOOS == "windows" {
		return `\/`
	}
	return "/"
}

// baseName はパスの末尾の要素（最後の区切りより後ろ）。
func baseName(p string) string {
	return p[strings.LastIndexAny(p, pathSeps())+1:]
}

// dirName はパスの親ディレクトリ（末尾の区切りを除く。"a.jsonl" は ""）。
func dirName(p string) string {
	head := p[:strings.LastIndexAny(p, pathSeps())+1]
	if head != "" && strings.Trim(head, pathSeps()) != "" {
		head = strings.TrimRight(head, pathSeps())
	}
	return head
}

// joinPath はパスをつなぐ（空の要素は区切りを足さない。絶対パスが来たらそこから）。
func joinPath(parts ...string) string {
	out := ""
	for _, p := range parts {
		switch {
		case filepath.IsAbs(p) || strings.HasPrefix(p, "/"):
			out = p
		case out == "" || strings.HasSuffix(out, "/") || strings.HasSuffix(out, string(filepath.Separator)):
			out += p
		default:
			out += string(filepath.Separator) + p
		}
	}
	return out
}

// realpath は symlink を解いた絶対パス（無いパスでもエラーにせず、たどれるところまで解く）。
func realpath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	dir, base := filepath.Split(abs)
	dir = filepath.Clean(dir)
	if dir == abs || base == "" {
		return abs
	}
	return filepath.Join(realpath(dir), base)
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func mtime(p string) float64 {
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	return float64(st.ModTime().UnixNano()) / 1e9
}

// globPaths は glob.glob（ワイルドカードの要素は "." で始まる名前に当たらない）。順は不定（呼び出し側が並べる）。
func globPaths(pattern string) []string {
	hits, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	pp := strings.Split(filepath.ToSlash(pattern), "/")
	var out []string
	for _, h := range hits {
		hp := strings.Split(filepath.ToSlash(h), "/")
		if len(hp) == len(pp) {
			hidden := false
			for i := range pp {
				if strings.ContainsAny(pp[i], "*?[") && !strings.HasPrefix(pp[i], ".") && strings.HasPrefix(hp[i], ".") {
					hidden = true
					break
				}
			}
			if hidden {
				continue
			}
		}
		out = append(out, h)
	}
	return out
}

// globRecursiveJSONL は dir の下（サブディレクトリも）の *.jsonl を名前順に返す。
// "." で始まるディレクトリ・ファイルは入れない。ディレクトリへの symlink はたどる（同じ実体は 1 回）。
func globRecursiveJSONL(dir string) []string {
	var out []string
	seen := map[string]bool{}
	var walk func(d string)
	walk = func(d string) {
		rp := realpath(d)
		if seen[rp] {
			return
		}
		seen[rp] = true
		ents, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, e := range ents {
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			p := joinPath(d, name)
			if strings.HasSuffix(name, ".jsonl") {
				out = append(out, p)
			}
			if isDir(p) {
				walk(p)
			}
		}
	}
	walk(dir)
	// glob は "dir/**/*.jsonl" を "dir/" + 相対パスで返す
	sort.Strings(out)
	return out
}
