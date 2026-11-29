package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/jsonorder"
)

// TestCreatedInPeriod は、集計の期間 [from, to) に入る bug を分の単位で選ぶこと（始まりを含み、終わりを含まない）。
// 「入らない」の確認には、同じ並びに「入る」側の対照を置く。
func TestCreatedInPeriod(t *testing.T) {
	cases := []struct {
		created, from, to string
		want              bool
	}{
		{"2026-11-01 09:00", "2026-11-01 09:00", "2026-12-01 09:00", true},  // 始まりの分は入る
		{"2026-11-01 08:59", "2026-11-01 09:00", "2026-12-01 09:00", false}, // 期間の前
		{"2026-12-01 08:59", "2026-11-01 09:00", "2026-12-01 09:00", true},  // 終わりの直前は入る
		{"2026-12-01 09:00", "2026-11-01 09:00", "2026-12-01 09:00", false}, // 終わりの分は次の期間
		{"2020-01-01 00:00", "", "2026-12-01 09:00", true},                  // from が無ければ最初から
		{"2026-11-15T10:00", "2026-11-01 09:00", "2026-12-01 09:00", true},  // T 区切りも読む
		{"2026-11-15", "2026-11-01 09:00", "2026-12-01 09:00", false},       // 時刻の無い値は数えない
		{"", "", "2026-12-01 09:00", false},
	}
	for _, c := range cases {
		if got := createdInPeriod(c.created, c.from, c.to); got != c.want {
			t.Errorf("createdInPeriod(%q, %q, %q) = %v, want %v", c.created, c.from, c.to, got, c.want)
		}
	}
}

// TestReportBugPeriod は、集計の from / to（RFC 3339・UTC）を集計の時間帯の時刻にすること。
// 時間帯が無い古い集計は日本時間、from が null なら最初から、to が読めなければ誤りにする。
func TestReportBugPeriod(t *testing.T) {
	obj := func(s string) *jsonorder.Object {
		o, err := jsonorder.DecodeObject([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	from, to, err := reportBugPeriod(obj(`{"from":"2026-10-31T15:00:00Z","to":"2026-11-30T15:00:00Z"}`))
	if err != nil || from != "2026-11-01 00:00" || to != "2026-12-01 00:00" {
		t.Errorf("日本時間: %q %q %v", from, to, err)
	}
	from, to, err = reportBugPeriod(obj(`{"from":null,"to":"2026-11-30T15:00:00Z","timezone":"UTC"}`))
	if err != nil || from != "" || to != "2026-11-30 15:00" {
		t.Errorf("UTC・from なし: %q %q %v", from, to, err)
	}
	if _, _, err = reportBugPeriod(obj(`{"from":null,"to":"later"}`)); err == nil {
		t.Errorf("読めない to で止まらない")
	}
}

// TestUsageReportJSONAddsBugs は、usage report --json がサーバの集計に要素ごとの bug の件数を足すこと。
// 期間の外の bug と bug でないものは数えず、ラベルの無い bug は unlabeled に数える。
// bug の一覧が取れないときは集計の出力を止めず、bugs_by_harness に理由だけを残して 0 で終わる。
func TestUsageReportJSONAddsBugs(t *testing.T) {
	failIssues := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/projects/demo/usage/report"):
			writeJSONResp(w, 200, map[string]any{"project": "demo", "from": "2026-10-31T15:00:00Z", "to": "2026-11-30T15:00:00Z",
				"timezone": "Asia/Tokyo", "total_tokens": 42, "by_issue": []any{}})
		case strings.HasSuffix(r.URL.Path, "/projects/demo/issues") && !failIssues:
			if r.URL.Query().Get("type") != "bug" || r.URL.Query().Get("all") != "1" {
				t.Errorf("一覧の絞り込み: %q", r.URL.RawQuery)
			}
			writeJSONResp(w, 200, map[string]any{"items": []any{
				map[string]any{"id": "X-1", "type": "bug", "created": "2026-11-01 00:00", "labels": []any{"harness:map"}},
				map[string]any{"id": "X-2", "type": "bug", "created": "2026-11-20 12:00", "labels": []any{}},
				map[string]any{"id": "X-3", "type": "bug", "created": "2026-10-31 23:59", "labels": []any{"harness:wall"}},
				map[string]any{"id": "X-4", "type": "bug", "created": "2026-12-01 00:00", "labels": []any{"harness:wall"}},
				map[string]any{"id": "X-5", "type": "task", "created": "2026-11-20 12:00", "labels": []any{"harness:wall"}},
			}})
		default:
			writeJSONResp(w, 500, map[string]any{"error": map[string]any{"code": "internal", "message": "壊れています"}})
		}
	}))
	defer srv.Close()
	envs := map[string]string{"LOOPTRACK_API_URL": srv.URL, "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "lt_test"}

	code, out, errs := run(t, envs, "usage", "report", "--from", "2026-11-01", "--to", "2026-11-30", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	o, err := jsonorder.DecodeObject([]byte(out))
	if err != nil {
		t.Fatalf("JSON でない: %v\n%s", err, out)
	}
	b := o.Object(ReportBugsKey)
	if b == nil {
		t.Fatalf("bugs_by_harness が無い:\n%s", out)
	}
	if n, _ := jsonorder.Int(bugsGet(t, b, "count")); n != 2 {
		t.Errorf("count = %d, want 2（期間内の bug だけ）:\n%s", n, out)
	}
	if n, _ := jsonorder.Int(bugsGet(t, b, "unlabeled")); n != 1 {
		t.Errorf("unlabeled = %d, want 1:\n%s", n, out)
	}
	counts := map[string]int64{}
	var order []string
	for _, l := range bugsGet(t, b, "labels").([]any) {
		lo := l.(*jsonorder.Object)
		n, _ := jsonorder.Int(bugsGet(t, lo, "count"))
		counts[lo.String("label")] = n
		order = append(order, lo.String("label"))
	}
	// 期間内の harness:map は数え（対照）、期間外と bug でない harness:wall は数えない
	if counts["harness:map"] != 1 || counts["harness:wall"] != 0 {
		t.Errorf("要素ごと: %v", counts)
	}
	if strings.Join(order, ",") != strings.Join(HarnessLabels, ",") {
		t.Errorf("行の並び %v（固定の 7 語の並び）", order)
	}
	if o.String("project") != "demo" {
		t.Errorf("サーバの集計がそのまま残っていない:\n%s", out)
	}

	// 一覧が取れない: 集計は出し、理由だけを残す
	failIssues = true
	code, out, errs = run(t, envs, "usage", "report", "--from", "2026-11-01", "--to", "2026-11-30", "--json")
	if code != 0 {
		t.Fatalf("取れないとき exit %d: %s %s", code, out, errs)
	}
	o, err = jsonorder.DecodeObject([]byte(out))
	if err != nil {
		t.Fatalf("JSON でない: %v\n%s", err, out)
	}
	b = o.Object(ReportBugsKey)
	if b == nil || !strings.Contains(b.String("error"), "壊れています") || b.Has("count") {
		t.Errorf("取れないとき:\n%s", out)
	}
	if n, _ := jsonorder.Int(bugsGet(t, o, "total_tokens")); n != 42 {
		t.Errorf("集計が出ていない:\n%s", out)
	}
}

func bugsGet(t *testing.T, o *jsonorder.Object, key string) any {
	t.Helper()
	v, ok := o.Get(key)
	if !ok {
		t.Fatalf("%s が無い", key)
	}
	return v
}

// TestReportBugsBoundaryOnce は、前回以降のレポートを続けて作ったとき、境目の bug がちょうど 1 つのレポートにだけ入ること。
// レポート 1 は to が未来（期間の指定）なので data_end（今）で切れ、レポート 2 は台帳の data_end から始まる。
// data_end の秒の端数は分に切り捨てて比べ、data_end と同じ分に起票した bug は次のレポートに入れる。
// 「両方に入らない」と「どちらにも入らない」の両方向を、境目の前後の分の bug で対にして確かめる。
func TestReportBugsBoundaryOnce(t *testing.T) {
	obj := func(s string) *jsonorder.Object {
		o, err := jsonorder.DecodeObject([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	// 日本時間: レポート 1 は 〜 12-01 00:00（data_end 11-29 10:30:20）、レポート 2 は 11-29 10:30:20 〜 12-01 00:00（data_end 11-30 09:00）
	rep1 := obj(`{"from":"2026-10-31T15:00:00Z","to":"2026-11-30T15:00:00Z","data_end":"2026-11-29T01:30:20Z","timezone":"Asia/Tokyo"}`)
	rep2 := obj(`{"from":"2026-11-29T01:30:20Z","to":"2026-11-30T15:00:00Z","data_end":"2026-11-30T00:00:00Z","timezone":"Asia/Tokyo"}`)
	f1, u1, err1 := reportBugPeriod(rep1)
	f2, u2, err2 := reportBugPeriod(rep2)
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	for _, c := range []struct{ created, want string }{
		{"2026-11-29 10:29", "1"}, // data_end の前の分はレポート 1 だけ
		{"2026-11-29 10:30", "2"}, // data_end と同じ分（10:30:20 の切り捨て）は次のレポートだけ
		{"2026-11-29 10:31", "2"}, // data_end の後はレポート 2 だけ（to が未来でもレポート 1 には入れない）
		{"2026-11-30 08:59", "2"},
		{"2026-11-30 09:00", "-"}, // レポート 2 の data_end の分は、まだどちらにも入らない（その次のレポートに入る）
	} {
		in1, in2 := createdInPeriod(c.created, f1, u1), createdInPeriod(c.created, f2, u2)
		got := "-"
		switch {
		case in1 && in2:
			got = "両方"
		case in1:
			got = "1"
		case in2:
			got = "2"
		}
		if got != c.want {
			t.Errorf("%s: 入ったレポート %s, want %s（レポート 1 は %s〜%s、2 は %s〜%s）", c.created, got, c.want, f1, u1, f2, u2)
		}
	}
	if u1 != "2026-11-29 10:30" || u2 != "2026-11-30 09:00" {
		t.Errorf("上限は data_end の分: %q %q", u1, u2)
	}
	// data_end が無い古い集計は to を上限にする
	if _, u, err := reportBugPeriod(obj(`{"from":null,"to":"2026-11-30T15:00:00Z"}`)); err != nil || u != "2026-12-01 00:00" {
		t.Errorf("data_end なし: %q %v", u, err)
	}
}
