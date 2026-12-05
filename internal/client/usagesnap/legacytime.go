package usagesnap

import (
	"math"
	"strings"
	"time"
)

// ---------------------------------------------------------------- 時刻（精度はマイクロ秒）

// isoTime は ISO 8601 の日時を読む（末尾の "Z" は "+00:00" とみなす）。タイムゾーンの無い形は現地時刻とみなす
// （以前の CLI（1.0.0 より前）がタイムゾーンの無い日時を現地として扱ったときと同じ）。読めなければ ok = false。
func isoTime(ts string) (time.Time, bool) {
	if ts == "" {
		return time.Time{}, false
	}
	return fromISOFormat(strings.ReplaceAll(ts, "Z", "+00:00"))
}

// fromISOFormat は以前の CLI（1.0.0 より前）の日時の読み方と同じ規則で読む。
func fromISOFormat(s string) (time.Time, bool) {
	if len(s) < 7 {
		return time.Time{}, false
	}
	// 区切り（11 文字目）が ASCII でなければ C 実装は置き換えて読むが、ここでは読まない（実物に無い形）
	b := []byte(s)
	sep := isoSeparator(b)
	if sep < 0 || sep > len(b) {
		return time.Time{}, false
	}
	year, month, day, ok := isoDate(b[:sep])
	if !ok {
		return time.Time{}, false
	}
	var hh, mm, ss, us, tzSec, tzUS int
	aware := false
	if len(b) > sep {
		var rv int
		hh, mm, ss, us, tzSec, tzUS, rv = isoTimePart(b[sep+1:])
		if rv < 0 {
			return time.Time{}, false
		}
		aware = rv == 1
	}
	if year < 1 || year > 9999 || month < 1 || month > 12 || day < 1 || day > daysIn(year, month) ||
		hh > 23 || mm > 59 || ss > 59 {
		return time.Time{}, false
	}
	if !aware {
		return time.Date(year, time.Month(month), day, hh, mm, ss, us*1000, time.Local), true
	}
	off := time.Duration(tzSec)*time.Second + time.Duration(tzUS)*time.Microsecond
	if off <= -24*time.Hour || off >= 24*time.Hour {
		return time.Time{}, false
	}
	return time.Date(year, time.Month(month), day, hh, mm, ss, us*1000, time.UTC).Add(-off), true
}

func daysIn(y, m int) int {
	return time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func at(b []byte, i int) byte {
	if i < len(b) && i >= 0 {
		return b[i]
	}
	return 0
}

// parseDigits は C の parse_digits（n 桁ちょうど。足りなければ失敗）。
func parseDigits(b []byte, p, n int) (int, int, bool) {
	v := 0
	for k := 0; k < n; k++ {
		c := at(b, p+k)
		if !isDigit(c) {
			return 0, p, false
		}
		v = v*10 + int(c-'0')
	}
	return v, p + n, true
}

func isoSeparator(b []byte) int {
	n := len(b)
	if n == 7 {
		return 7
	}
	if b[4] == '-' {
		if b[5] == 'W' {
			if n > 8 && b[8] == '-' {
				if n == 9 {
					return -1
				}
				if n > 10 && isDigit(b[10]) {
					return 8
				}
				return 10
			}
			return 8
		}
		return 10
	}
	if b[4] == 'W' {
		idx := 7
		for idx < n && isDigit(b[idx]) {
			idx++
		}
		if idx < 9 {
			return idx
		}
		if idx%2 == 0 {
			return 7
		}
		return 8
	}
	return 8
}

func isoDate(b []byte) (y, m, d int, ok bool) {
	p := 0
	if y, p, ok = parseDigits(b, p, 4); !ok {
		return
	}
	useSep := at(b, p) == '-'
	if useSep {
		p++
	}
	if at(b, p) == 'W' {
		p++
		var week, wd int
		if week, p, ok = parseDigits(b, p, 2); !ok {
			return
		}
		if p < len(b) {
			if useSep {
				if at(b, p) != '-' {
					return 0, 0, 0, false
				}
				p++
			}
			if wd, _, ok = parseDigits(b, p, 1); !ok {
				return
			}
		} else {
			wd = 1
		}
		return isoWeekToDate(y, week, wd)
	}
	if m, p, ok = parseDigits(b, p, 2); !ok {
		return
	}
	if useSep {
		if at(b, p) != '-' {
			return 0, 0, 0, false
		}
		p++
	}
	if d, _, ok = parseDigits(b, p, 2); !ok {
		return
	}
	return y, m, d, true
}

func isoWeekToDate(year, week, day int) (int, int, int, bool) {
	if year < 1 || year > 9999 || day < 1 || day > 7 {
		return 0, 0, 0, false
	}
	jan4 := time.Date(year, 1, 4, 0, 0, 0, 0, time.UTC)
	wd := int(jan4.Weekday()+6) % 7 // 月曜 = 0
	monday1 := jan4.AddDate(0, 0, -wd)
	if week < 1 || week > 53 {
		return 0, 0, 0, false
	}
	if week == 53 {
		first := int(time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).Weekday()) // 日曜 = 0
		leap := daysIn(year, 2) == 29
		if !(first == 4 || (first == 3 && leap)) {
			return 0, 0, 0, false
		}
	}
	t := monday1.AddDate(0, 0, (week-1)*7+day-1)
	return t.Year(), int(t.Month()), t.Day(), true
}

// hhmmss は C の parse_hh_mm_ss_ff。rv: 0 = 終わりまで読んだ、1 = 残りがある、負 = 失敗。
func hhmmss(b []byte, end int) (hh, mm, ss, us, rv int) {
	vals := [3]int{}
	p := 0
	hasSep := true
	for i := 0; i < 3; i++ {
		v, np, ok := parseDigits(b, p, 2)
		if !ok {
			return 0, 0, 0, 0, -3
		}
		vals[i] = v
		p = np
		c := at(b, p)
		p++
		if i == 0 {
			hasSep = c == ':'
		}
		if p >= end {
			r := 0
			if c != 0 {
				r = 1
			}
			return vals[0], vals[1], vals[2], 0, r
		} else if hasSep && c == ':' {
			continue
		} else if c == '.' || c == ',' {
			break
		} else if !hasSep {
			p--
		} else {
			return 0, 0, 0, 0, -4
		}
	}
	remain := end - p
	toParse := remain
	if remain >= 6 {
		toParse = 6
	}
	v, np, ok := parseDigits(b, p, toParse)
	if !ok || toParse <= 0 { // ここに来るとき残りは 1 文字以上ある
		return 0, 0, 0, 0, -3
	}
	corr := []int{100000, 10000, 1000, 100, 10}
	if toParse < 6 {
		v *= corr[toParse-1]
	}
	p = np
	for isDigit(at(b, p)) {
		p++
	}
	r := 0
	if at(b, p) != 0 {
		r = 1
	}
	return vals[0], vals[1], vals[2], v, r
}

// isoTimePart は C の parse_isoformat_time。rv: 0 = タイムゾーンなし、1 = あり、負 = 失敗。
func isoTimePart(b []byte) (hh, mm, ss, us, tzSec, tzUS, rv int) {
	tz := 0
	for {
		c := at(b, tz)
		if c == 'Z' || c == '+' || c == '-' {
			break
		}
		tz++
		if tz >= len(b) {
			break
		}
	}
	var r int
	hh, mm, ss, us, r = hhmmss(b, tz)
	if r < 0 {
		return 0, 0, 0, 0, 0, 0, r
	}
	if tz >= len(b) {
		if r == 1 {
			return 0, 0, 0, 0, 0, 0, -5
		}
		return hh, mm, ss, us, 0, 0, 0
	}
	if b[tz] == 'Z' {
		if tz+1 < len(b) {
			return 0, 0, 0, 0, 0, 0, -5
		}
		return hh, mm, ss, us, 0, 0, 1
	}
	sign := 1
	if b[tz] == '-' {
		sign = -1
	}
	rest := b[tz+1:]
	th, tm, ts, tus, r2 := hhmmss(rest, len(rest))
	if r2 != 0 {
		return 0, 0, 0, 0, 0, 0, -5
	}
	return hh, mm, ss, us, sign * (th*3600 + tm*60 + ts), sign * tus, 1
}

// utcString は _utc(dt): UTC の "%Y-%m-%dT%H:%M:%S.%fZ"。
func utcString(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000000Z")
}

// seconds は (b - a).total_seconds()（マイクロ秒単位の差を 1e6 で割る）。
func seconds(a, b time.Time) float64 {
	return float64(b.Sub(a).Microseconds()) / 1e6
}

// truncUS は日時の精度（マイクロ秒）に切り詰める。
func truncUS(t time.Time) time.Time { return t.Truncate(time.Microsecond) }

// fromTimestamp は UNIX 時刻（秒）から UTC の日時を作る（マイクロ秒は半分を偶数へ丸める）。範囲外は ok = false。
func fromTimestamp(x float64) (time.Time, bool) {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return time.Time{}, false
	}
	ip, fp := math.Modf(x)
	fp = math.RoundToEven(fp * 1e6)
	if fp >= 1e6 {
		fp -= 1e6
		ip += 1
	} else if fp < 0 {
		fp += 1e6
		ip -= 1
	}
	// 日時として扱える範囲（1..9999 年）
	if ip < -62135596800 || ip > 253402300799 {
		return time.Time{}, false
	}
	return time.Unix(int64(ip), int64(fp)*1000).UTC(), true
}
