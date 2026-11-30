package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// looptrack issue failures: 失敗を「欠けていた要素」で数え、hook の判定の記録と合わせて 1 つの出力にする。
// 集計は手元だけで行い、サーバへは何も送らない（bug の件数はサーバの既存の一覧を読むだけ）。

// HarnessLabels は bug に付ける「欠けていた要素」のラベル（英語の固定の語。並びは出力の並び）。
var HarnessLabels = []string{
	"harness:contract", "harness:map", "harness:tool", "harness:state", "harness:sensor", "harness:exit", "harness:wall",
}

// harnessPrefix は要素のラベルの接頭辞（固定の語に無いものも、この接頭辞なら要素のラベルとして別に数える）。
const harnessPrefix = "harness:"

// HookLogCandidates は hook の判定の記録の置き場の候補（cmd/looptrack が hook と同じ解決を登録する。
// cli から hook の loop を import すると循環するため）。nil なら --log の指定だけを読む。
var HookLogCandidates func(root string, getenv hookio.Getenv) []string

// decisionOrder は表の列の並び（記録の decision の語。知らない語は後ろに名前の順で足す）。
var decisionOrder = []string{
	hookio.DecisionDeny, hookio.DecisionAsk, hookio.DecisionBlock, hookio.DecisionError, hookio.DecisionTimeout,
	hookio.DecisionPanic, hookio.DecisionUpdate, hookio.DecisionContext, hookio.DecisionSystem, hookio.DecisionPass,
}

// alwaysColumns は表と --json の counts にいつも出す判定の列（hook が既定で記録する判定。panic は回数があるときだけ出す）。
var alwaysColumns = []string{
	hookio.DecisionDeny, hookio.DecisionAsk, hookio.DecisionBlock, hookio.DecisionError, hookio.DecisionTimeout,
}

// hookTally は hook の判定の記録を数えた結果（数だけを持つ。コマンド・理由・セッションは持たない）。
type hookTally struct {
	Files   []string                  // 読めた記録のファイル
	Valid   int                       // 読めた行（期間の内外を問わない）
	Counted int                       // 期間内の行
	Outside int                       // 期間外の行
	Skipped int                       // 壊れていて飛ばした行
	Counts  map[string]map[string]int // hook → decision → 回数（期間内）
}

// hookLogLine は記録の 1 行のうち、集計に使う項目だけ。
type hookLogLine struct {
	TS       string `json:"ts"`
	Hook     string `json:"hook"`
	Decision string `json:"decision"`
}

// tallyHookLog は paths の記録と、error・timeout を分けて書く隣の記録（hookio.ErrorLogPath）を、
// それぞれ回した <名前>.1 も含めて読み、期間 [from, to]（loc の日付・両端を含む）で数える。
// 無いファイルは飛ばす。JSON として読めない行・hook か decision が無い行・時刻が読めない行は Skipped に数える。
func tallyHookLog(paths []string, from, to string, loc *time.Location) hookTally {
	t := hookTally{Counts: map[string]map[string]int{}}
	seen := map[string]bool{}
	for _, base := range paths {
		if base == "" {
			continue
		}
		eb := hookio.ErrorLogPath(base)
		for _, p := range []string{base + ".1", base, eb + ".1", eb} {
			if p == "" || seen[p] {
				continue
			}
			seen[p] = true
			f, err := os.Open(p)
			if err != nil {
				continue
			}
			t.Files = append(t.Files, p)
			t.read(f, from, to, loc)
			_ = f.Close()
		}
	}
	return t
}

func (t *hookTally) read(r io.Reader, from, to string, loc *time.Location) {
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadString('\n')
		if s := strings.TrimSpace(line); s != "" {
			t.add(s, from, to, loc)
		}
		if err != nil {
			return
		}
	}
}

func (t *hookTally) add(s, from, to string, loc *time.Location) {
	var l hookLogLine
	if err := json.Unmarshal([]byte(s), &l); err != nil || l.Hook == "" || l.Decision == "" {
		t.Skipped++
		return
	}
	ts, err := time.Parse(time.RFC3339, l.TS)
	if err != nil {
		t.Skipped++
		return
	}
	t.Valid++
	day := ts.In(loc).Format(time.DateOnly)
	if day < from || day > to {
		t.Outside++
		return
	}
	t.Counted++
	m := t.Counts[l.Hook]
	if m == nil {
		m = map[string]int{}
		t.Counts[l.Hook] = m
	}
	m[l.Decision]++
}

// columns は表に出す判定の列（alwaysColumns はいつも出す。ほかは期間内に 1 回でもあったものだけ）。
func (t hookTally) columns() []string {
	used := map[string]bool{}
	for _, d := range alwaysColumns {
		used[d] = true
	}
	for _, m := range t.Counts {
		for d := range m {
			used[d] = true
		}
	}
	var cols []string
	known := map[string]bool{}
	for _, d := range decisionOrder {
		known[d] = true
		if used[d] {
			cols = append(cols, d)
		}
	}
	var extra []string
	for d := range used {
		if !known[d] {
			extra = append(extra, d)
		}
	}
	sort.Strings(extra)
	return append(cols, extra...)
}

// hooks は hook の名前（期間内の回数の多い順・同数は名前の順）。
func (t hookTally) hooks() []string {
	total := map[string]int{}
	var names []string
	for h, m := range t.Counts {
		names = append(names, h)
		for _, n := range m {
			total[h] += n
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if total[names[i]] != total[names[j]] {
			return total[names[i]] > total[names[j]]
		}
		return names[i] < names[j]
	})
	return names
}

// bugTally は期間内に起票した bug を要素のラベルで数えた結果。
type bugTally struct {
	Total     int
	Counts    map[string]int // 要素のラベル → 件数（固定の 7 語と、接頭辞の合うほかの語）
	Unlabeled int            // 要素のラベルが 1 つも無い bug
}

// tallyBugs は一覧の項目（type が bug のもの）を、作成日が [from, to] のものだけ数える。
// created はサーバの時間帯（serverLoc。一覧の応答の timezone）の時刻なので、local（期間を決めた時間帯）の日付に直して比べる。
// 時刻として読めない値は先頭 10 文字をそのまま日付とみなす。1 件の bug に要素のラベルが 2 つあれば、両方に 1 ずつ数える。
func tallyBugs(items []*jsonorder.Object, from, to string, serverLoc, local *time.Location) bugTally {
	return countBugs(items, func(created string) bool {
		if len(created) < len(time.DateOnly) {
			return false
		}
		day := bugDay(created, serverLoc, local)
		return day >= from && day <= to
	})
}

// countBugs は一覧の項目（type が bug のもの）のうち、作成日時（サーバの created の文字列）が in に当たるものを
// 要素のラベルで数える。期間の決め方だけを呼ぶ側に任せ、数え方は issue failures とトークンレポートで同じにする。
func countBugs(items []*jsonorder.Object, in func(created string) bool) bugTally {
	b := bugTally{Counts: map[string]int{}}
	for _, it := range items {
		if getStr(it, "type", "") != "bug" {
			continue
		}
		if !in(getStr(it, "created", "")) {
			continue
		}
		b.Total++
		labeled := false
		for _, l := range strList(it, "labels") {
			if strings.HasPrefix(l, harnessPrefix) {
				b.Counts[l]++
				labeled = true
			}
		}
		if !labeled {
			b.Unlabeled++
		}
	}
	return b
}

// bugDay は created（サーバの時間帯の「YYYY-MM-DD HH:MM」など）を local の日付にする。
func bugDay(created string, serverLoc, local *time.Location) string {
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02 15:04:05", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, created, serverLoc); err == nil {
			return t.In(local).Format(time.DateOnly)
		}
	}
	return created[:len(time.DateOnly)]
}

// labels は出力の行の並び（固定の 7 語をいつも出し、ほかの要素のラベルは名前の順で後ろに足す）。
func (b bugTally) labels() []string {
	out := append([]string(nil), HarnessLabels...)
	fixed := map[string]bool{}
	for _, l := range HarnessLabels {
		fixed[l] = true
	}
	var extra []string
	for l := range b.Counts {
		if !fixed[l] {
			extra = append(extra, l)
		}
	}
	sort.Strings(extra)
	return append(out, extra...)
}

// failuresDefaultDays は --from も --days も無いときの期間の日数。
const failuresDefaultDays = 30

// failuresPeriod は --from・--to・--days から期間（loc の日付・両端を含む）を決める。
// --from と --days は同時に指定できない（どちらで期間を決めたかが出力から分からなくなるため）。
func failuresPeriod(v *Values, now time.Time, loc *time.Location) (from, to string, err error) {
	if v.IsSet("date_from") && v.IsSet("days") {
		return "", "", i18n.Errorf("cli.err.failures.from_and_days")
	}
	to = now.In(loc).Format(time.DateOnly)
	if s := strings.TrimSpace(v.Str("date_to")); s != "" {
		if _, err := time.ParseInLocation(time.DateOnly, s, loc); err != nil {
			return "", "", i18n.Errorf("cli.err.failures.date", "flag", "--to", "value", s)
		}
		to = s
	}
	if s := strings.TrimSpace(v.Str("date_from")); s != "" {
		if _, err := time.ParseInLocation(time.DateOnly, s, loc); err != nil {
			return "", "", i18n.Errorf("cli.err.failures.date", "flag", "--from", "value", s)
		}
		from = s
	} else {
		days := int64(failuresDefaultDays)
		if v.IsSet("days") {
			days = v.Int("days")
		}
		if days < 1 {
			return "", "", i18n.Errorf("cli.err.failures.days")
		}
		end, _ := time.ParseInLocation(time.DateOnly, to, loc)
		from = end.AddDate(0, 0, -int(days-1)).Format(time.DateOnly)
	}
	if from > to {
		return "", "", i18n.Errorf("cli.err.failures.range", "from", from, "to", to)
	}
	return from, to, nil
}

// failuresLogPaths は読む記録のファイル（--log があればそれだけ、無ければ hook と同じ置き場の候補）。
func (c *Ctx) failuresLogPaths(v *Values) []string {
	if logs := v.List("log"); len(logs) > 0 {
		return logs
	}
	if HookLogCandidates == nil {
		return nil
	}
	return HookLogCandidates(c.Root, c.Env.Get)
}

// fetchBugs はサーバの既存の一覧（type=bug・クローズ済みを含む）を読む。新しい API は使わない（古いサーバでも動く）。
// 2 つ目の戻りは created の時間帯（応答の timezone。無い古いサーバは serverTZ の既定）。
func (c *Ctx) fetchBugs() ([]*jsonorder.Object, *time.Location, error) {
	cl, err := c.RequireAPI("")
	if err != nil {
		return nil, nil, err
	}
	q := query{}
	q.add("type", "bug")
	q.add("all", "1")
	path, err := c.ProjectPath("/issues?" + q.encode())
	if err != nil {
		return nil, nil, err
	}
	res, err := c.getObject(cl, path)
	if err != nil {
		return nil, nil, err
	}
	items, err := mustObjects(res, "items")
	loc, _ := serverTZ(c.Lang, res)
	return items, loc, err
}

// firstLine は誤りの文面の 1 行目（設定の案内のような複数行の誤りを 1 行に収める）。
func firstLine(err error) string {
	s, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
	return s
}

// cmdFailures は looptrack issue failures。
func cmdFailures(c *Ctx, v *Values) error {
	loc := time.Local
	from, to, err := failuresPeriod(v, time.Now(), loc)
	if err != nil {
		return err
	}
	paths := c.failuresLogPaths(v)
	hooks := tallyHookLog(paths, from, to, loc)
	items, serverLoc, bugErr := c.fetchBugs()
	var bugs *bugTally
	if bugErr == nil {
		b := tallyBugs(items, from, to, serverLoc, loc)
		bugs = &b
	}
	if v.Bool("json") {
		c.PrintJSON(failuresJSON(from, to, paths, hooks, bugs, bugErr))
		return nil
	}
	for _, l := range failuresText(c.Lang, from, to, paths, hooks, bugs, bugErr) {
		c.Println(l)
	}
	return nil
}

// failuresText は表示用の行（数だけを出す。記録の kind・セッション・コマンドは出さない）。
func failuresText(lang i18n.Lang, from, to string, paths []string, h hookTally, bugs *bugTally, bugErr error) []string {
	out := []string{i18n.T(lang, "cli.failures.period", "from", from, "to", to), ""}
	switch {
	case h.Valid == 0:
		// 記録が無い・空（壊れた行しか無いときも同じ）。黙って空の表を出さず、0 件と入れ方を出す
		where := strings.Join(paths, i18n.T(lang, "cli.sep.list"))
		if where == "" {
			where = "-"
		}
		out = append(out, i18n.T(lang, "cli.failures.hooks.none"),
			i18n.T(lang, "cli.failures.hooks.how", "env", hookio.HookLogEnv, "paths", where),
			i18n.T(lang, "cli.failures.hooks.how_pass", "env", hookio.HookLogEnv))
	case h.Counted == 0:
		out = append(out, i18n.T(lang, "cli.failures.hooks.out_of_range", "count", h.Outside))
	default:
		out = append(out, i18n.T(lang, "cli.failures.hooks.count", "count", h.Counted, "files", len(h.Files)))
		out = append(out, hookTable(h)...)
	}
	if h.Skipped > 0 {
		out = append(out, i18n.T(lang, "cli.failures.hooks.skipped", "count", h.Skipped))
	}
	out = append(out, "")
	if bugs == nil {
		reason := "-"
		if bugErr != nil {
			reason = firstLine(bugErr)
		}
		return append(out, i18n.T(lang, "cli.failures.bugs.unavailable", "reason", reason))
	}
	out = append(out, i18n.T(lang, "cli.failures.bugs.count", "count", bugs.Total))
	unlabeled := i18n.T(lang, "cli.failures.bugs.unlabeled")
	w := len("LABEL")
	for _, l := range bugs.labels() {
		w = max(w, runeLen(l))
	}
	w = max(w, runeLen(unlabeled))
	out = append(out, fmt.Sprintf("%-*s %5s", w, "LABEL", "BUGS"))
	for _, l := range bugs.labels() {
		out = append(out, fmt.Sprintf("%-*s %5d", w, l, bugs.Counts[l]))
	}
	pad := w - runeLen(unlabeled)
	return append(out, unlabeled+strings.Repeat(" ", pad)+fmt.Sprintf(" %5d", bugs.Unlabeled))
}

// hookTable は hook ごと・判定ごとの回数の表。
func hookTable(h hookTally) []string {
	cols := h.columns()
	names := h.hooks()
	w := len("HOOK")
	for _, n := range names {
		w = max(w, runeLen(n))
	}
	head := fmt.Sprintf("%-*s", w, "HOOK")
	for _, d := range cols {
		head += fmt.Sprintf(" %7s", strings.ToUpper(d))
	}
	out := []string{head}
	for _, n := range names {
		row := fmt.Sprintf("%-*s", w, n)
		for _, d := range cols {
			row += fmt.Sprintf(" %7d", h.Counts[n][d])
		}
		out = append(out, row)
	}
	return out
}

// failuresJSON は --json の形（数だけを持つ）。
func failuresJSON(from, to string, paths []string, h hookTally, bugs *bugTally, bugErr error) *jsonorder.Object {
	counts := jsonorder.NewObject()
	for _, n := range h.hooks() {
		row := jsonorder.NewObject()
		for _, d := range h.columns() {
			if k := h.Counts[n][d]; k > 0 || slices.Contains(alwaysColumns, d) {
				row.Set(d, k)
			}
		}
		counts.Set(n, row)
	}
	files := append([]string{}, h.Files...)
	candidates := append([]string{}, paths...)
	hooks := jsonorder.NewObject().
		Set("recorded", h.Valid > 0).
		Set("env", hookio.HookLogEnv).
		Set("paths", candidates).
		Set("files", files).
		Set("count", h.Counted).
		Set("outside", h.Outside).
		Set("skipped", h.Skipped).
		Set("counts", counts)
	out := jsonorder.NewObject().Set("from", from).Set("to", to).Set("hooks", hooks)
	msg := "" // bugs_error はいつも出す（取れたときは空の文字列）
	if bugErr != nil {
		msg = firstLine(bugErr)
	}
	if bugs == nil {
		return out.Set("bugs", nil).Set("bugs_error", msg)
	}
	labels := jsonorder.NewObject()
	for _, l := range bugs.labels() {
		labels.Set(l, bugs.Counts[l])
	}
	return out.Set("bugs", jsonorder.NewObject().Set("count", bugs.Total).Set("labels", labels).Set("unlabeled", bugs.Unlabeled)).
		Set("bugs_error", msg)
}
