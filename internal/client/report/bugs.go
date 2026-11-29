package report

import (
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/reporttable"
)

// bugsTable は「欠けていた要素ごとの bug」の表を集計 JSON の bugs_by_harness から作る。
// 項目はサーバではなく looptrack issue usage report --json が手元で足すので、無いこともある。
// 無い・取れなかったときは行の無い表と、表の代わりに出す文（msg）を返す。0 件のときも要素の行を 0 で出す。
func bugsTable(lang i18n.Lang, report any) (t *reporttable.Table, msg string) {
	cols := []string{i18n.T(lang, "report.col.harness"), i18n.T(lang, "report.col.bugs")}
	empty := func(m string) (*reporttable.Table, string) {
		return table(cols, nil, 1, 1, []int{0}, []string{m}), m
	}
	if !has(report, BugsTable) {
		return empty(i18n.T(lang, "report.body.bugs_missing"))
	}
	b := get(report, BugsTable)
	if _, ok := b.(obj); !ok {
		return empty(i18n.T(lang, "report.body.bugs_unavailable", "reason", "-"))
	}
	if has(b, "error") || !has(b, "count") {
		return empty(i18n.T(lang, "report.body.bugs_unavailable", "reason", str(or(get(b, "error"), "-"))))
	}
	var rows [][]any
	for _, l := range list(get(b, "labels")) {
		rows = append(rows, []any{sget(l, "label"), Num(get(l, "count"))})
	}
	rows = append(rows, []any{i18n.T(lang, "report.row.bugs_unlabeled"), Num(get(b, "unlabeled"))})
	from := sget(b, "from")
	if from == "" {
		from = i18n.T(lang, "report.meta.period_start_all")
	}
	note := i18n.T(lang, "report.note.bugs_by_harness", "count", Num(get(b, "count")),
		"from", from, "to", sget(b, "to"), "tz", tzOf(report).label(lang))
	return table(cols, rows, 1, 1, []int{0}, []string{note}), ""
}
