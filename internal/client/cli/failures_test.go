package cli

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// 合成の記録の行（実際の手元の記録は使わない）。
const (
	failLineDenyIn  = `{"ts":"2026-11-10T09:00:00+09:00","hook":"pre-tool-git-guard","event":"PreToolUse","decision":"deny","session":"s-1","kind":"git-guard: reset_hard"}`
	failLineAskIn   = `{"ts":"2026-11-11T09:00:00+09:00","hook":"pre-tool-secrets-guard","event":"PreToolUse","decision":"ask","session":"s-1","kind":"secrets: show .env"}`
	failLineAskIn2  = `{"ts":"2026-11-12T23:59:00+09:00","hook":"pre-tool-secrets-guard","event":"PreToolUse","decision":"ask"}`
	failLineBlockIn = `{"ts":"2026-11-12T00:00:00+09:00","hook":"stop-handoff-freshness","event":"Stop","decision":"block"}`
	failLineBefore  = `{"ts":"2026-10-31T23:59:59+09:00","hook":"pre-tool-git-guard","event":"PreToolUse","decision":"deny"}`
	failLineAfter   = `{"ts":"2026-11-13T00:00:00+09:00","hook":"pre-tool-git-guard","event":"PreToolUse","decision":"deny"}`
)

var failJST = time.FixedZone("JST", 9*3600)

func writeFailLog(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	s := strings.Join(lines, "\n")
	if s != "" {
		s += "\n"
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestTallyHookLogCountsByHookAndDecision は、記録の行を hook ごと・判定ごとに数え、期間の両端の日を含み、
// 期間外の行は数えず、回した <名前>.1 も読むこと。壊れた行（JSON でない・hook や decision が無い・時刻が読めない）は
// 飛ばして件数に出すこと。
func TestTallyHookLogCountsByHookAndDecision(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hook-log.jsonl")
	writeFailLog(t, path+".1", failLineBefore, failLineDenyIn)
	writeFailLog(t, path, failLineAskIn, "{not json", `{"ts":"2026-11-11T00:00:00Z","decision":"deny"}`,
		`{"ts":"yesterday","hook":"h","decision":"deny"}`, failLineAskIn2, failLineBlockIn, failLineAfter, "")
	got := tallyHookLog([]string{path, path}, "2026-11-01", "2026-11-12", failJST)
	if len(got.Files) != 2 {
		t.Errorf("読んだファイル %v（本体と .1 の 2 つ。同じパスを 2 回渡しても 1 回だけ読む）", got.Files)
	}
	if got.Valid != 6 || got.Counted != 4 || got.Outside != 2 || got.Skipped != 3 {
		t.Errorf("valid %d counted %d outside %d skipped %d, want 6 4 2 3", got.Valid, got.Counted, got.Outside, got.Skipped)
	}
	want := map[string]map[string]int{
		"pre-tool-git-guard":     {"deny": 1},
		"pre-tool-secrets-guard": {"ask": 2},
		"stop-handoff-freshness": {"block": 1},
	}
	for h, m := range want {
		for d, n := range m {
			if got.Counts[h][d] != n {
				t.Errorf("%s %s = %d, want %d", h, d, got.Counts[h][d], n)
			}
		}
	}
	if len(got.Counts) != len(want) {
		t.Errorf("hook の数 %d: %v", len(got.Counts), got.Counts)
	}
	// 期間の日付は手元の時間帯で決める（UTC で見ると 11-12 の 23:59 JST は 11-12、00:00 JST の 11-13 は 11-12 の UTC）
	utc := tallyHookLog([]string{path}, "2026-11-13", "2026-11-13", time.UTC)
	if utc.Counted != 0 {
		t.Errorf("UTC で 11-13 に当たる行は無いはず: %d", utc.Counted)
	}
	jst := tallyHookLog([]string{path}, "2026-11-13", "2026-11-13", failJST)
	if jst.Counted != 1 {
		t.Errorf("JST で 11-13 に当たる行は 1 つ（対照）: %d", jst.Counted)
	}
}

// TestFailuresTextGuidesWhenNoRecord は、記録が無い・空・壊れた行しか無いときに 0 件と入れ方を出すこと。
// 対照として、記録があるときは入れ方を出さず表を出すことを同じテストで見る。
func TestFailuresTextGuidesWhenNoRecord(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "none", "hook-log.jsonl")
	empty := filepath.Join(dir, "empty", "hook-log.jsonl")
	writeFailLog(t, empty)
	broken := filepath.Join(dir, "broken", "hook-log.jsonl")
	writeFailLog(t, broken, "{not json", "")
	recorded := filepath.Join(dir, "rec", "hook-log.jsonl")
	writeFailLog(t, recorded, failLineDenyIn)
	bugs := &bugTally{Counts: map[string]int{}}

	for _, lang := range []i18n.Lang{i18n.JA, i18n.EN} {
		none := i18n.T(lang, "cli.failures.hooks.none")
		how := i18n.T(lang, "cli.failures.hooks.how", "env", hookio.HookLogEnv, "paths", missing)
		for name, p := range map[string]string{"無い": missing, "空": empty, "壊れた行だけ": broken} {
			h := tallyHookLog([]string{p}, "2026-11-01", "2026-11-30", failJST)
			text := strings.Join(failuresText(lang, "2026-11-01", "2026-11-30", []string{p}, h, bugs, nil), "\n")
			if !strings.Contains(text, none) {
				t.Errorf("%s %s: 0 件の文が無い:\n%s", lang, name, text)
			}
			if !strings.Contains(text, hookio.HookLogEnv+"=0") || !strings.Contains(text, hookio.HookLogEnv+"=1") || !strings.Contains(text, p) {
				t.Errorf("%s %s: 入れ方（環境変数と置き場）が無い:\n%s", lang, name, text)
			}
			if strings.Contains(text, "HOOK ") {
				t.Errorf("%s %s: 空の表を出した:\n%s", lang, name, text)
			}
		}
		if !strings.Contains(how, hookio.HookLogEnv) {
			t.Fatalf("前提が崩れています（入れ方の文面に環境変数が無い）: %q", how)
		}
		// 対照: 記録がある
		h := tallyHookLog([]string{recorded}, "2026-11-01", "2026-11-30", failJST)
		text := strings.Join(failuresText(lang, "2026-11-01", "2026-11-30", []string{recorded}, h, bugs, nil), "\n")
		if strings.Contains(text, none) || strings.Contains(text, hookio.HookLogEnv) {
			t.Errorf("%s 記録があるのに入れ方を出した:\n%s", lang, text)
		}
		if !strings.Contains(text, "HOOK ") || !strings.Contains(text, "pre-tool-git-guard") ||
			!strings.Contains(text, i18n.T(lang, "cli.failures.hooks.count", "count", 1, "files", 1)) {
			t.Errorf("%s 記録があるのに表が無い:\n%s", lang, text)
		}
		// 記録はあるが期間内は 0 件: 0 件と期間外の件数を出す（入れ方は出さない。記録は入っているため）
		h = tallyHookLog([]string{recorded}, "2026-12-01", "2026-12-31", failJST)
		text = strings.Join(failuresText(lang, "2026-12-01", "2026-12-31", []string{recorded}, h, bugs, nil), "\n")
		if !strings.Contains(text, i18n.T(lang, "cli.failures.hooks.out_of_range", "count", 1)) || strings.Contains(text, hookio.HookLogEnv) {
			t.Errorf("%s 期間外だけ:\n%s", lang, text)
		}
	}
}

// TestFailuresTextReportsSkippedLines は、壊れた行を飛ばしたときに飛ばした行数を出すこと（対照: 壊れた行が無ければ出さない）。
func TestFailuresTextReportsSkippedLines(t *testing.T) {
	dir := t.TempDir()
	withBroken := filepath.Join(dir, "a", "hook-log.jsonl")
	writeFailLog(t, withBroken, failLineDenyIn, "{not json", `{"hook":"x"}`)
	clean := filepath.Join(dir, "b", "hook-log.jsonl")
	writeFailLog(t, clean, failLineDenyIn)
	bugs := &bugTally{Counts: map[string]int{}}
	h := tallyHookLog([]string{withBroken}, "2026-11-01", "2026-11-30", failJST)
	text := strings.Join(failuresText(i18n.JA, "2026-11-01", "2026-11-30", nil, h, bugs, nil), "\n")
	if !strings.Contains(text, "記録の壊れた行を 2 行飛ばしました") {
		t.Errorf("飛ばした行数が無い:\n%s", text)
	}
	h = tallyHookLog([]string{clean}, "2026-11-01", "2026-11-30", failJST)
	text = strings.Join(failuresText(i18n.JA, "2026-11-01", "2026-11-30", nil, h, bugs, nil), "\n")
	if strings.Contains(text, "飛ばしました") {
		t.Errorf("壊れた行が無いのに出した:\n%s", text)
	}
}

// TestFailuresTextShowsOnlyCounts は、出力が数だけで、記録の kind・セッションを出さないこと
// （対照: 入力の記録にはそれらが入っている）。
func TestFailuresTextShowsOnlyCounts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hook-log.jsonl")
	writeFailLog(t, path, failLineDenyIn, failLineAskIn)
	b, _ := os.ReadFile(path)
	for _, s := range []string{"reset_hard", "show .env", `"s-1"`} {
		if !strings.Contains(string(b), s) {
			t.Fatalf("前提が崩れています（入力に %q が無い）", s)
		}
	}
	h := tallyHookLog([]string{path}, "2026-11-01", "2026-11-30", failJST)
	text := strings.Join(failuresText(i18n.JA, "2026-11-01", "2026-11-30", []string{path}, h, &bugTally{Counts: map[string]int{}}, nil), "\n")
	js := jsonorder.Indent(failuresJSON("2026-11-01", "2026-11-30", []string{path}, h, nil, nil), 2)
	for _, out := range []string{text, js} {
		for _, leak := range []string{"reset_hard", "show .env", "s-1", "PreToolUse"} {
			if strings.Contains(out, leak) {
				t.Errorf("出力に %q が出た:\n%s", leak, out)
			}
		}
	}
}

// hasRow は、空白で区切った語がちょうど fields の並びになる行が text にあるか。
func hasRow(text string, fields ...string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.Join(strings.Fields(l), " ") == strings.Join(fields, " ") {
			return true
		}
	}
	return false
}

func bugItem(id, typ, created string, labels ...string) *jsonorder.Object {
	ls := make([]any, len(labels))
	for i, l := range labels {
		ls[i] = l
	}
	return jsonorder.NewObject().Set("id", id).Set("type", typ).Set("created", created).Set("labels", ls)
}

// TestTallyBugsByElement は、期間内に起票した bug を要素のラベルごとに数え、ラベルの無いものを別に数えること。
// bug でないもの・期間外のものは数えない。固定の 7 語に無い harness: の語も別の行として数える。
func TestTallyBugsByElement(t *testing.T) {
	items := []*jsonorder.Object{
		bugItem("X-1", "bug", "2026-11-01 00:10", "harness:sensor"),
		bugItem("X-2", "bug", "2026-11-30 23:59", "harness:sensor", "harness:state", "cli"),
		bugItem("X-3", "bug", "2026-11-15 10:00", "cli"),
		bugItem("X-4", "bug", "2026-11-15 10:00", "harness:typo"),
		bugItem("X-5", "task", "2026-11-15 10:00", "harness:contract"),
		bugItem("X-6", "bug", "2026-10-31 23:59", "harness:contract"),
		bugItem("X-7", "bug", "2026-12-01 00:00", "harness:contract"),
	}
	got := tallyBugs(items, "2026-11-01", "2026-11-30", failJST, failJST)
	if got.Total != 4 || got.Unlabeled != 1 {
		t.Errorf("total %d unlabeled %d, want 4 1", got.Total, got.Unlabeled)
	}
	for l, n := range map[string]int{"harness:sensor": 2, "harness:state": 1, "harness:typo": 1, "harness:contract": 0} {
		if got.Counts[l] != n {
			t.Errorf("%s = %d, want %d", l, got.Counts[l], n)
		}
	}
	labels := got.labels()
	if len(labels) != len(HarnessLabels)+1 || labels[len(labels)-1] != "harness:typo" {
		t.Errorf("行の並び %v（固定の 7 語の後にほかの語）", labels)
	}
	text := strings.Join(failuresText(i18n.JA, "2026-11-01", "2026-11-30", nil, hookTally{}, &got, nil), "\n")
	if !strings.Contains(text, "要素ごとの bug: 期間内に起票した 4 件") {
		t.Errorf("件数の行が無い:\n%s", text)
	}
	for _, row := range [][2]string{{"harness:sensor", "2"}, {"harness:wall", "0"}, {"harness:typo", "1"}, {"(要素のラベルなし)", "1"}} {
		if !hasRow(text, row[0], row[1]) {
			t.Errorf("行 %v が無い:\n%s", row, text)
		}
	}
}

// TestFailuresPeriod は、期間の既定（今日までの --days 日）と、指定の誤りを止めること。
func TestFailuresPeriod(t *testing.T) {
	now := time.Date(2026, 11, 29, 1, 0, 0, 0, time.UTC) // JST では 11-29 10:00
	parse := func(args ...string) (*Values, error) {
		vals, _, err := Parse(IssueCommand(i18n.JA), "looptrack issue", append([]string{"failures"}, args...))
		return vals, err
	}
	cases := []struct {
		args     []string
		from, to string
		errID    string
	}{
		{nil, "2026-10-31", "2026-11-29", ""},
		{[]string{"--days", "1"}, "2026-11-29", "2026-11-29", ""},
		{[]string{"--to", "2026-11-10", "--days", "10"}, "2026-11-01", "2026-11-10", ""},
		{[]string{"--from", "2026-11-01", "--to", "2026-11-05"}, "2026-11-01", "2026-11-05", ""},
		{[]string{"--from", "2026/11/01"}, "", "", "--from"},
		{[]string{"--to", "11-05"}, "", "", "--to"},
		{[]string{"--days", "0"}, "", "", "--days"},
		{[]string{"--from", "2026-11-10", "--to", "2026-11-01"}, "", "", "2026-11-10"},
		// --from と --days の併用は誤り（既定の 30 日と同じ値でも誤り）。対照は上の --from だけ・--days だけの行
		{[]string{"--from", "2026-11-01", "--days", "5"}, "", "", "同時に指定できません"},
		{[]string{"--days", "30", "--from", "2026-11-01"}, "", "", "同時に指定できません"},
		{[]string{"--days", "-3"}, "", "", "--days"},
		{[]string{"--from", "2026-11-20"}, "2026-11-20", "2026-11-29", ""},
	}
	for _, c := range cases {
		v, err := parse(c.args...)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		from, to, err := failuresPeriod(v, now, failJST)
		if c.errID != "" {
			if err == nil || !strings.Contains(i18n.Text(i18n.JA, err), c.errID) {
				t.Errorf("%v: 止まらない・文面が違う: %v", c.args, err)
			}
			continue
		}
		if err != nil || from != c.from || to != c.to {
			t.Errorf("%v: %s %s %v, want %s %s", c.args, from, to, err, c.from, c.to)
		}
	}
}

// TestFailuresCommand は、looptrack issue failures が手元の記録とサーバの bug の一覧（既存の API）を 1 つの出力にまとめること。
// サーバに届かないときは hook の集計だけを出し、bug の件数が取れなかったことを 1 行で出して 0 で終わること。
func TestFailuresCommand(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, "/projects/demo/issues") {
			writeJSONResp(w, 404, map[string]any{"error": map[string]any{"code": "unknown_api", "message": r.URL.Path}})
			return
		}
		gotQuery = r.URL.RawQuery
		today := time.Now().Format(time.DateOnly) + " 09:00"
		writeJSONResp(w, 200, map[string]any{"items": []any{
			map[string]any{"id": "X-1", "type": "bug", "created": today, "labels": []any{"harness:map"}},
			map[string]any{"id": "X-2", "type": "bug", "created": today, "labels": []any{}},
		}})
	}))
	defer srv.Close()
	logPath := filepath.Join(t.TempDir(), "hook-log.jsonl")
	writeFailLog(t, logPath, `{"ts":"`+time.Now().Format(time.RFC3339)+`","hook":"pre-tool-git-guard","event":"PreToolUse","decision":"deny"}`)

	code, out, errs := run(t, map[string]string{"LOOPTRACK_API_URL": srv.URL, "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "lt_test"},
		"failures", "--log", logPath)
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	if !strings.Contains(gotQuery, "type=bug") || !strings.Contains(gotQuery, "all=1") {
		t.Errorf("一覧の絞り込み: %q", gotQuery)
	}
	for _, want := range []string{"hook の判定: 1 件", "要素ごとの bug: 期間内に起票した 2 件"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q が無い:\n%s", want, out)
		}
	}
	for _, row := range [][]string{{"pre-tool-git-guard", "1", "0", "0", "0", "0"}, {"harness:map", "1"}, {"(要素のラベルなし)", "1"}} {
		if !hasRow(out, row...) {
			t.Errorf("行 %v が無い:\n%s", row, out)
		}
	}

	// サーバに届かない（閉じたサーバ）: hook の集計は出し、bug は取れなかった旨を 1 行
	srv.Close()
	code, out, errs = run(t, map[string]string{"LOOPTRACK_API_URL": srv.URL, "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "lt_test"},
		"failures", "--log", logPath)
	if code != 0 {
		t.Fatalf("届かないとき exit %d: %s %s", code, out, errs)
	}
	if !strings.Contains(out, "pre-tool-git-guard") || !strings.Contains(out, "bug の件数は取れませんでした") || strings.Contains(out, "harness:map") {
		t.Errorf("届かないとき:\n%s", out)
	}
	n := 0
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "bug の件数は取れませんでした") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("取れなかった旨は 1 行: %d\n%s", n, out)
	}

	// --json も数だけ（届かないときは bugs が null・bugs_error に理由）
	code, out, _ = run(t, map[string]string{"LOOPTRACK_API_URL": srv.URL, "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "lt_test"},
		"failures", "--log", logPath, "--json")
	if code != 0 || !strings.Contains(out, `"bugs": null`) || !strings.Contains(out, `"deny": 1`) {
		t.Errorf("--json: %d\n%s", code, out)
	}
}

// TestTallyBugsServerTimezone は、bug の created をサーバの時間帯の時刻として読み、手元の時間帯の日付に直して期間と比べること。
// 対照: サーバと手元が同じ時間帯なら created の日付のまま比べる。
func TestTallyBugsServerTimezone(t *testing.T) {
	items := []*jsonorder.Object{
		bugItem("X-1", "bug", "2026-10-31 20:00", "harness:map"), // UTC の 20:00 は JST の 11-01 05:00
		bugItem("X-2", "bug", "2026-11-30 16:00", "harness:map"), // UTC の 16:00 は JST の 12-01 01:00
		bugItem("X-3", "bug", "2026-11-15", "harness:map"),       // 時刻の無い値は先頭 10 文字の日付
	}
	got := tallyBugs(items, "2026-11-01", "2026-11-30", time.UTC, failJST)
	if got.Total != 2 || got.Counts["harness:map"] != 2 {
		t.Errorf("サーバが UTC・手元が JST: total %d map %d, want 2 2（X-1 と X-3）", got.Total, got.Counts["harness:map"])
	}
	same := tallyBugs(items, "2026-11-01", "2026-11-30", failJST, failJST)
	if same.Total != 2 {
		t.Errorf("同じ時間帯（対照）: total %d, want 2（X-2 と X-3）", same.Total)
	}
	if day := bugDay("2026-10-31 20:00", time.UTC, failJST); day != "2026-11-01" {
		t.Errorf("bugDay = %s, want 2026-11-01", day)
	}
}

// TestFailuresJSONShape は、--json の bugs_error がいつも出て取れたときは空の文字列であること、hook ごとの counts に
// deny・ask・block・error・timeout が 0 でも出ること。表にも error と timeout の列がいつも出ること。
// 対照: 取れなかったときは bugs が null で bugs_error に理由が入り、回数の無い panic は counts に出ない。
func TestFailuresJSONShape(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hook-log.jsonl")
	writeFailLog(t, path, failLineDenyIn)
	h := tallyHookLog([]string{path}, "2026-11-01", "2026-11-30", failJST)
	bugs := &bugTally{Counts: map[string]int{}}
	ok := jsonorder.Indent(failuresJSON("2026-11-01", "2026-11-30", []string{path}, h, bugs, nil), 2)
	if !strings.Contains(ok, `"bugs_error": ""`) || strings.Contains(ok, `"bugs": null`) {
		t.Errorf("取れたとき:\n%s", ok)
	}
	for _, d := range []string{"deny\": 1", "ask\": 0", "block\": 0", "error\": 0", "timeout\": 0"} {
		if !strings.Contains(ok, `"`+d) {
			t.Errorf("counts に %q が無い:\n%s", d, ok)
		}
	}
	if strings.Contains(ok, `"panic"`) || strings.Contains(ok, `"pass"`) {
		t.Errorf("回数の無い列が counts に出た:\n%s", ok)
	}
	ng := jsonorder.Indent(failuresJSON("2026-11-01", "2026-11-30", []string{path}, h, nil, errors.New("届かない\n詳細")), 2)
	if !strings.Contains(ng, `"bugs": null`) || !strings.Contains(ng, `"bugs_error": "届かない"`) {
		t.Errorf("取れなかったとき:\n%s", ng)
	}
	text := strings.Join(failuresText(i18n.JA, "2026-11-01", "2026-11-30", []string{path}, h, bugs, nil), "\n")
	if !hasRow(text, "HOOK", "DENY", "ASK", "BLOCK", "ERROR", "TIMEOUT") || !hasRow(text, "pre-tool-git-guard", "1", "0", "0", "0", "0") {
		t.Errorf("表の列:\n%s", text)
	}
}

// TestFailuresFromAndDaysExitCode は、--from と --days を両方渡すと誤りの文面を出して 0 以外で終わること。
// 対照: --from だけなら 0 で終わる。
func TestFailuresFromAndDaysExitCode(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "hook-log.jsonl")
	writeFailLog(t, logPath, failLineDenyIn)
	env := map[string]string{"LOOPTRACK_API_URL": "http://127.0.0.1:1", "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "lt_test"}
	code, out, errs := run(t, env, "failures", "--log", logPath, "--from", "2026-11-01", "--days", "5")
	if code == 0 || !strings.Contains(errs, i18n.T(i18n.JA, "cli.err.failures.from_and_days")) {
		t.Errorf("併用で止まらない: exit %d\n%s\n%s", code, out, errs)
	}
	code, out, errs = run(t, env, "failures", "--log", logPath, "--from", "2026-11-01")
	if code != 0 {
		t.Errorf("--from だけで止まった（対照）: exit %d\n%s\n%s", code, out, errs)
	}
}

// TestTallyHookLogReadsErrorFileAndOldForm は、集計が main の記録と error・timeout の別のファイル（それぞれの .1 も）の
// 両方を数えることと、更新の前の形（main に error が混ざっている）もそのまま数えることを確かめる。
// 対照として、別のファイルを読まなければ error と timeout は 0 になる（読む側を外すと落ちる）。
func TestTallyHookLogReadsErrorFileAndOldForm(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "hook-log.jsonl")
	errs := hookio.ErrorLogPath(main)
	line := func(hook, dec string) string {
		return `{"ts":"2026-11-10T12:00:00+09:00","hook":"` + hook + `","event":"e","decision":"` + dec + `"}`
	}
	writeFailLog(t, main+".1", line("g", "ask"), line("old", "error")) // 更新の前の形: main に error が混ざる
	writeFailLog(t, main, line("g", "deny"))
	writeFailLog(t, errs+".1", line("sum", "error"))
	writeFailLog(t, errs, line("sum", "error"), line("sum", "timeout"))
	got := tallyHookLog([]string{main}, "2026-11-01", "2026-11-30", failJST)
	if len(got.Files) != 4 || got.Counted != 6 {
		t.Fatalf("files %v counted %d, want 4 files and 6 lines", got.Files, got.Counted)
	}
	want := map[string]map[string]int{"g": {"ask": 1, "deny": 1}, "old": {"error": 1}, "sum": {"error": 2, "timeout": 1}}
	for h, m := range want {
		for d, n := range m {
			if got.Counts[h][d] != n {
				t.Errorf("%s %s = %d, want %d", h, d, got.Counts[h][d], n)
			}
		}
	}
	// 同じ置き場を別の書き方で 2 回渡しても二重に数えない
	if again := tallyHookLog([]string{main, main}, "2026-11-01", "2026-11-30", failJST); again.Counted != 6 {
		t.Errorf("同じパスを 2 回渡して %d 行", again.Counted)
	}
	// 対照: error と timeout の別のファイルを置かない同じ main だけの置き場では、sum の error と timeout は 0 になる
	// （別のファイルを読む処理を外すと、上の 6 行の数え方が落ちることの裏返し）
	bare := filepath.Join(dir, "bare", "hook-log.jsonl")
	writeFailLog(t, bare+".1", line("g", "ask"), line("old", "error"))
	writeFailLog(t, bare, line("g", "deny"))
	if b := tallyHookLog([]string{bare}, "2026-11-01", "2026-11-30", failJST); b.Counted != 3 || b.Counts["sum"]["error"] != 0 || b.Counts["sum"]["timeout"] != 0 {
		t.Errorf("別のファイルが無い置き場: counted %d %v", b.Counted, b.Counts)
	}
	// 対照: error の別のファイルが無い（古い形だけ）なら、main の中の error は数える
	only := filepath.Join(dir, "old", "hook-log.jsonl")
	writeFailLog(t, only, line("old", "error"), line("g", "deny"))
	if o := tallyHookLog([]string{only}, "2026-11-01", "2026-11-30", failJST); o.Counted != 2 || o.Counts["old"]["error"] != 1 {
		t.Errorf("古い形: %v", o.Counts)
	}
}
