package cli

import (
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
)

// usage report --json に、レポートの期間に起票した bug を「欠けていた要素」で数えた結果を足す。
// 数えるのは手元で、サーバの集計の API もスキーマも変えない（bug はサーバの既存の一覧を読むだけ）。
// looptrack report pdf はこの項目から表を作る。取れなかったときも集計の出力は止めず、理由を項目に残す。

// ReportBugsKey は集計 JSON に足す項目の名前（looptrack report pdf の数表の名前と同じ）。
const ReportBugsKey = "bugs_by_harness"

// reportMinute は created（サーバの時間帯の「YYYY-MM-DD HH:MM」）と比べる時刻の形。
const reportMinute = "2006-01-02 15:04"

// addReportBugs は集計の応答（オブジェクト）に bug の件数の項目を足す。オブジェクトでなければ何もしない。
func (c *Ctx) addReportBugs(res any) {
	rep, ok := res.(*jsonorder.Object)
	if !ok {
		return
	}
	rep.Set(ReportBugsKey, c.reportBugs(rep))
}

func (c *Ctx) reportBugs(rep *jsonorder.Object) *jsonorder.Object {
	from, to, err := reportBugPeriod(rep)
	if err != nil {
		return jsonorder.NewObject().Set("error", firstLine(err))
	}
	// 一覧の時間帯は使わない。期間も created も集計の時間帯（サーバの現地時刻）で、分の単位のまま比べる
	items, _, err := c.fetchBugs()
	if err != nil {
		return jsonorder.NewObject().Set("error", firstLine(err))
	}
	return reportBugsJSON(from, to, countBugs(items, func(created string) bool {
		return createdInPeriod(created, from, to)
	}))
}

// reportBugPeriod は bug を数える期間 [from, upper)（RFC 3339）を、集計の時間帯（timezone）の「YYYY-MM-DD HH:MM」にする。
// 上限は集計の data_end（無い古い集計は to）。次の前回以降のレポートは台帳の data_end から始まるので、
// to が未来（期間の指定・依頼）でも data_end で切らないと、境目の後の bug が 2 つのレポートに入る。
// 秒の端数は分に切り捨てる。from も同じ data_end の切り捨てになるので、data_end と同じ分の bug は次のレポートにだけ入る。
// from が null（最初のデータから）なら from は ""。時間帯が無い・読めない古い集計は Asia/Tokyo とみなす（PDF と同じ）。
func reportBugPeriod(rep *jsonorder.Object) (from, to string, err error) {
	loc := reportLoc(rep.String("timezone"))
	parse := func(key string) (string, error) {
		v, _ := rep.Get(key)
		s := strings.TrimSpace(jsonorder.Str(v))
		if v == nil || s == "" {
			return "", nil
		}
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return "", i18n.Errorf("cli.err.usage_bugs_period", "key", key, "value", s)
		}
		return t.In(loc).Format(reportMinute), nil
	}
	if from, err = parse("from"); err != nil {
		return "", "", err
	}
	if to, err = parse("data_end"); err != nil {
		return "", "", err
	}
	if to == "" {
		if to, err = parse("to"); err != nil {
			return "", "", err
		}
	}
	if to == "" {
		return "", "", i18n.Errorf("cli.err.usage_bugs_period", "key", "to", "value", "")
	}
	return from, to, nil
}

func reportLoc(name string) *time.Location {
	if name = strings.TrimSpace(name); name != "" {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	if loc, err := time.LoadLocation(domain.DefaultTimezone); err == nil {
		return loc
	}
	return time.FixedZone("JST", 9*3600)
}

// createdInPeriod は created（「YYYY-MM-DD HH:MM」）が [from, to) に入るか。分の単位で比べる。
// to に前のレポートの data_end、from に次のレポートの起点（同じ data_end）が入るので、境目の分の bug は片方にだけ入る。
func createdInPeriod(created, from, to string) bool {
	c := strings.Replace(strings.TrimSpace(created), "T", " ", 1)
	if len(c) < len(reportMinute) {
		return false
	}
	c = c[:len(reportMinute)]
	return (from == "" || c >= from) && c < to
}

// reportBugsJSON は集計 JSON に載せる形（数だけ。イシューの ID・タイトルは載せない）。
// labels は行の並び（固定の 7 語・ほかの要素のラベル）を保つため配列にする。読む側は並びを持たずに済む。
func reportBugsJSON(from, to string, b bugTally) *jsonorder.Object {
	labels := []any{}
	for _, l := range b.labels() {
		labels = append(labels, jsonorder.NewObject().Set("label", l).Set("count", b.Counts[l]))
	}
	var f any
	if from != "" {
		f = from
	}
	return jsonorder.NewObject().Set("from", f).Set("to", to).
		Set("count", b.Total).Set("labels", labels).Set("unlabeled", b.Unlabeled)
}
