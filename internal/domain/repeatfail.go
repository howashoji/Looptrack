package domain

// 同じ検証コマンドの連続失敗の知らせ（DESIGN.md §9-3-4「同じ失敗の繰り返し」）。
// AI が同じコマンドの同じ失敗に直しを重ね続けるのを、回数で見つけて人に諮るよう促す。拒否はしない。
// 数えるのは通常の verify の記録（kind verify。MCP の自己申告も含む）だけで、着手時の赤（verify_red）は数えない。
// 鍵はコマンドの文字列で、出力と終了コードは比べない（所要時間やアドレスの揺れで別物と判定され、黙って数え落とすため）。
// 本文のハッシュでは区切らない（受け入れ条件を直しても同じ失敗は同じ失敗）。区切るのは ok と In Review への遷移だけ。

// DefaultRepeatFailThreshold は verify.repeat_fail_threshold を省略したときのしきい値。
const DefaultRepeatFailThreshold = 3

// MaxRepeatFailThreshold はしきい値の上限で、判定のために読む記録の件数の上限（store.RepeatEvents）も同じ数にする。
// 記録はイシューごとに増え続けるので、verify のたびに全部を読まないよう上限を置く。知らせは助言なので、
// 上限より古い記録を数えないことで回数が少なめに出ても害は小さい。しきい値を上限より大きくすると決して届かないので拒否する。
const MaxRepeatFailThreshold = 200

// RepeatEvent は判定に使う記録 1 件（issue_events を古い順に並べて渡す）。
// Kind は issue_events の kind（verify / verify_red / status）。To は status のときの遷移先。
type RepeatEvent struct {
	Kind    string
	To      string
	Results []VerifyRunResult
}

// RepeatFailure はしきい値に達したコマンドと、その連続失敗の回数。
type RepeatFailure struct {
	Command string
	Count   int
}

// RepeatFailThreshold はしきい値（verify.repeat_fail_threshold。省略時は DefaultRepeatFailThreshold）。
// ルールを何も設定していないプロジェクトにも既定で効く。
func (r *Rules) RepeatFailThreshold() int {
	if r == nil || r.Verify == nil || r.Verify.RepeatFailThreshold == nil {
		return DefaultRepeatFailThreshold
	}
	return *r.Verify.RepeatFailThreshold
}

// RepeatFailures は、events の最後の verify の記録（いま記録したもの）で失敗したコマンドのうち、
// 連続失敗の回数が threshold 以上のものを、その記録に初めて出た順で返す。
// 回数の数え方: kind verify の記録 1 件ごとに、コマンドの成否を runOutcomes で 1 つに決め、失敗なら 1 足し、成功なら 0 に戻す。
// skipped だけのコマンドは連続を切らず数えもしない。kind verify_red は数えない。kind status で In Review になったら全部 0 に戻す。
func RepeatFailures(events []RepeatEvent, threshold int) []RepeatFailure {
	last := -1
	for i, e := range events {
		if e.Kind == "verify" {
			last = i
		}
	}
	if last < 0 {
		return nil
	}
	streak := map[string]int{}
	for _, e := range events[:last+1] {
		switch {
		case e.Kind == "status" && e.To == "In Review":
			streak = map[string]int{}
		case e.Kind == "verify":
			_, outcome := runOutcomes(e.Results)
			for c, failed := range outcome {
				if failed {
					streak[c]++
				} else {
					streak[c] = 0
				}
			}
		}
	}
	var out []RepeatFailure
	order, outcome := runOutcomes(events[last].Results)
	for _, c := range order {
		if failed, ok := outcome[c]; ok && failed && streak[c] >= threshold {
			out = append(out, RepeatFailure{Command: c, Count: streak[c]})
		}
	}
	return out
}

// runOutcomes は 1 つの記録の中でコマンドごとの成否を 1 つに決める（同じコマンドが 2 行以上あっても行の並び順に依らない）。
// fail か timeout が 1 行でもあれば失敗（true）、失敗が無く ok が 1 行でもあれば成功（false）、skipped だけなら値を持たない。
// order はコマンドが記録に初めて出た順。
func runOutcomes(results []VerifyRunResult) (order []string, outcome map[string]bool) {
	outcome = map[string]bool{}
	seen := map[string]bool{}
	for _, r := range results {
		if !seen[r.Command] {
			seen[r.Command] = true
			order = append(order, r.Command)
		}
		switch {
		case RedStatus(r.Status):
			outcome[r.Command] = true
		case r.Status == "ok":
			if _, ok := outcome[r.Command]; !ok {
				outcome[r.Command] = false
			}
		}
	}
	return order, outcome
}
