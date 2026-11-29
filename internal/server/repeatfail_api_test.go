package server

import (
	"strconv"
	"strings"
	"testing"
)

// 同じ検証コマンドの連続失敗の知らせ（DESIGN.md §9-3-4「同じ失敗の繰り返し」）。
// 判定は service の 1 か所で、REST・MCP・CLI のどれも同じ数え方になることと、拒否ではないことを見る。

// repeatFailRecord は REST で verify を記録する（文面を見るので言語を日本語に固定する）。
func (v *verifyEnv) repeatFailRecord(id string, statuses ...string) map[string]any {
	v.t.Helper()
	p := v.plan(id)
	var out map[string]any
	v.ed.json(201, "POST", "/issues/"+id+"/verify", map[string]any{"body_sha256": p.BodySHA256, "results": results(p.Commands, statuses...),
		"host": "mac.local", "workspace": "/Users/x/im-wt"}, &out, "Accept-Language", "ja")
	return out
}

func repeatFailNoticeOf(out map[string]any) string {
	n, _ := out["repeat_notice"].(string)
	return n
}

func TestRepeatFailNoticeAPI(t *testing.T) {
	v := newVerifyEnv(t, "rf", `{"verify": {"require_evidence": false}}`)
	id := v.create("繰り返す失敗", verifyBody) // コマンドは go test ./... と make lint
	status := "looptrack issue status " + id + ` "In Review"`

	// 起きない側: 2 回目まではしきい値（既定 3）に届かず、応答に項目ごと出ない。応答の鍵もこれまでと同じ
	for i := 1; i <= 2; i++ {
		out := v.repeatFailRecord(id, "ok", "fail")
		if _, ok := out["repeat_notice"]; ok {
			t.Fatalf("%d 回目で知らせが出た: %v", i, out)
		}
		for k := range out {
			switch k {
			case "issue", "seq", "ok", "passed", "failed", "body_sha256", "comment", "message", "usage_notice":
			default:
				t.Errorf("%d 回目の応答に知らない鍵 %q", i, k)
			}
		}
	}
	// 起きる側: 3 回目でコマンドと回数と In Review のコマンドを含む知らせ。通るコマンド（go test）は並ばない
	n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail"))
	if !strings.Contains(n, "- `make lint`: 3 回続けて失敗") || !strings.Contains(n, status) || strings.Contains(n, "go test") {
		t.Errorf("3 回目の知らせ:\n%s", n)
	}
	// 拒否ではない: 記録は残り、Done の判定は変わらない（規則が無いので通る）
	if v.verifyEvents(id) != 3 {
		t.Errorf("記録の件数 %d", v.verifyEvents(id))
	}
	// timeout も失敗として数え、4 回目は 4 回と出す。複数のコマンドが当たれば全部並べる
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "fail", "timeout")); !strings.Contains(n, "- `make lint`: 4 回続けて失敗") || strings.Contains(n, "go test") {
		t.Errorf("4 回目:\n%s", n)
	}

	// 成功が 1 回挟まると戻る: ok の後の 2 回は出ず、3 回目で出る
	v.repeatFailRecord(id, "ok", "ok")
	for i := 1; i <= 2; i++ {
		if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); n != "" {
			t.Fatalf("成功の後の %d 回目で出た:\n%s", i, n)
		}
	}
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); !strings.Contains(n, "3 回続けて失敗") {
		t.Errorf("成功の後の 3 回目:\n%s", n)
	}

	// skipped は連続を切らず数えもしない
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "skipped")); n != "" {
		t.Errorf("skipped で出た:\n%s", n)
	}
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); !strings.Contains(n, "4 回続けて失敗") {
		t.Errorf("skipped を挟んだ後:\n%s", n)
	}

	// In Review になって戻った後は 0 から: 戻った後の 2 回は出ず、3 回目で出る
	v.ed.json(200, "POST", "/issues/"+id+"/status", map[string]any{"status": "In Review", "comment": "判断を仰ぐ"}, nil)
	v.ed.json(200, "POST", "/issues/"+id+"/status", map[string]any{"status": "In Progress"}, nil)
	for i := 1; i <= 2; i++ {
		if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); n != "" {
			t.Fatalf("In Review の後の %d 回目で出た:\n%s", i, n)
		}
	}
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); !strings.Contains(n, "3 回続けて失敗") {
		t.Errorf("In Review の後の 3 回目:\n%s", n)
	}

	// 本文を直しても戻らない（本文のハッシュでは区切らない）
	var d issueDetailJSON
	v.ed.json(200, "GET", "/issues/"+id, nil, &d)
	v.ed.json(200, "PATCH", "/issues/"+id, map[string]any{"markdown": strings.Replace(d.Markdown, "説明", "説明（直した）", 1)}, nil, "If-Match", strconv.Itoa(d.Version))
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); !strings.Contains(n, "4 回続けて失敗") {
		t.Errorf("本文を直した後:\n%s", n)
	}

	// 英語の利用者には英語で出す（言語を固定して見る）
	p := v.plan(id)
	var en map[string]any
	v.ed.json(201, "POST", "/issues/"+id+"/verify", map[string]any{"body_sha256": p.BodySHA256, "results": results(p.Commands, "ok", "fail")}, &en, "Accept-Language", "en")
	if n := repeatFailNoticeOf(en); !strings.Contains(n, "- `make lint`: failed 5 times in a row") || !strings.Contains(n, status) {
		t.Errorf("英語:\n%s", n)
	}
}

func TestRepeatFailNoticeRedNotCounted(t *testing.T) {
	v := newVerifyEnv(t, "rr", `{"verify": {"require_evidence": false}}`)
	id := v.createTyped("赤のあと", "bug", verifyBody)
	p := v.plan(id)
	red := map[string]any{"body_sha256": p.BodySHA256, "results": results(p.Commands, "ok", "fail")}
	// 着手時の赤を 3 回残しても数えず、赤の応答にも知らせは付かない
	for i := 0; i < 3; i++ {
		var out map[string]any
		v.ed.json(201, "POST", "/issues/"+id+"/verify/red", red, &out, "Accept-Language", "ja")
		if _, ok := out["repeat_notice"]; ok {
			t.Fatalf("赤の応答に知らせ: %v", out)
		}
	}
	// 対照: 赤の後の通常の失敗は 1 回目から数え、3 回目で出る
	for i := 1; i <= 2; i++ {
		if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); n != "" {
			t.Fatalf("赤の後の %d 回目で出た（赤を数えた）:\n%s", i, n)
		}
	}
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); !strings.Contains(n, "3 回続けて失敗") {
		t.Errorf("赤の後の 3 回目（前提が崩れています: 通常の失敗も数えていない）:\n%s", n)
	}
}

func TestRepeatFailNoticeThresholdRule(t *testing.T) {
	// しきい値を 2 にしたプロジェクトでは 2 回目で出る。1 回目は出ない
	v := newVerifyEnv(t, "rt", `{"verify": {"require_on_close": true, "require_evidence": false, "repeat_fail_threshold": 2}}`)
	id := v.create("しきい値 2", verifyBody)
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); n != "" {
		t.Fatalf("1 回目で出た:\n%s", n)
	}
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); !strings.Contains(n, "2 回続けて失敗") {
		t.Errorf("2 回目:\n%s", n)
	}
	// 知らせは Done の判定を変えない: 失敗の記録なので require_on_close が拒み、成功の記録の後は通る
	v.ed.rule("verify_required_on_close", "POST", "/issues/"+id+"/status", map[string]any{"status": "Done"})
	v.repeatFailRecord(id)
	v.ed.json(200, "POST", "/issues/"+id+"/status", map[string]any{"status": "Done"}, nil)
}

func TestRepeatFailNoticeMCP(t *testing.T) {
	v := newVerifyEnv(t, "rm", `{"verify": {"require_evidence": false}}`)
	id := v.create("MCP で繰り返す", verifyBody)
	p := v.plan(id)
	m := v.mcpAs(v.ed.token, map[string]string{"X-Looptrack-Project": "rm", "Accept-Language": "ja"})
	send := func(statuses ...string) (string, map[string]any) {
		t.Helper()
		return m.call("report_verify", map[string]any{"id": id, "body_sha256": p.BodySHA256, "results": results(p.Commands, statuses...)}, false)
	}
	// 起きない側: MCP の 1 回目と REST の 1 回目（経路を混ぜても同じ数え方）。2 回目までは項目も本文の行も無い
	text, data := send("ok", "fail")
	if _, ok := data["repeat_notice"]; ok || strings.Contains(text, "続けて失敗") {
		t.Fatalf("1 回目で出た:\n%s", text)
	}
	if n := repeatFailNoticeOf(v.repeatFailRecord(id, "ok", "fail")); n != "" {
		t.Fatalf("2 回目（REST）で出た:\n%s", n)
	}
	// 起きる側: 自己申告も数え、3 回目で項目と本文の末尾に同じ知らせ
	text, data = send("ok", "fail")
	n, _ := data["repeat_notice"].(string)
	if !strings.Contains(n, "- `make lint`: 3 回続けて失敗") || !strings.Contains(n, "looptrack issue status "+id+` "In Review"`) || !strings.Contains(text, n) {
		t.Errorf("MCP の 3 回目:\n%s\n%v", text, data)
	}
	// 赤の記録（expect_fail）には付けない
	_, data = m.call("report_verify", map[string]any{"id": id, "body_sha256": p.BodySHA256, "results": results(p.Commands, "ok", "fail"), "expect_fail": true}, false)
	if _, ok := data["repeat_notice"]; ok {
		t.Errorf("赤の応答に知らせ: %v", data)
	}
}

// CLI（looptrack issue verify）の経路: 記録の後の message の直後に知らせが出る。--json では応答の項目として出るだけ。
func TestRepeatFailNoticeCLI(t *testing.T) {
	v := newVerifyEnv(t, "rc", `{"verify": {"require_evidence": false}}`)
	dir := t.TempDir()
	run := func(args ...string) (string, int) {
		t.Helper()
		env := append(cliAPIEnv(v.srv.URL+"/im", v.pr.Slug, v.ed.token, dir), "CLAUDE_PROJECT_DIR="+dir, "LOOPTRACK_USAGE=0")
		r := runCLI(t, dir, env, "", append([]string{"issue"}, args...)...)
		return r.stdout + r.stderr, r.code
	}
	id := v.create("CLI で繰り返す", "説明\n\n## 検証コマンド\n\n```bash\ntrue\nexit 3\n```\n")
	for i := 1; i <= 2; i++ {
		out, code := run("verify", id)
		if code != 1 || strings.Contains(out, "続けて失敗") || !strings.Contains(out, "verify を記録: "+id) {
			t.Fatalf("%d 回目: code=%d\n%s", i, code, out)
		}
	}
	// 3 回目: 終了コードは失敗の 1 のまま（拒否ではない）。記録の行の直後に知らせ
	out, code := run("verify", id)
	want := "verify を記録: " + id + "\n" + id + " の検証コマンドで同じコマンドが続けて失敗しています。"
	if code != 1 || !strings.Contains(out, want) || !strings.Contains(out, "- `exit 3`: 3 回続けて失敗") || strings.Contains(out, "`true`") {
		t.Errorf("3 回目: code=%d\n%s", code, out)
	}
	// --json: 知らせの文を地の文に出さず、応答の項目として持つ
	out, _ = run("verify", id, "--json")
	if !strings.Contains(out, `"repeat_notice"`) || strings.Contains(out, "\n"+id+" の検証コマンドで") {
		t.Errorf("--json:\n%s", out)
	}
	if v.verifyEvents(id) != 4 {
		t.Errorf("記録の件数 %d", v.verifyEvents(id))
	}
}

// 予算の知らせ（budget_notice）と連続失敗の知らせが同じ応答に並ぶとき、REST・MCP・CLI のどれでも両方が崩れずに出る。
func TestRepeatFailNoticeWithBudgetNotice(t *testing.T) {
	v := newVerifyEnv(t, "rb", `{"usage": {"budget": {"default": 2000}}, "verify": {"require_evidence": false}}`)
	id := v.create("予算と繰り返し", "説明\n\n## 検証コマンド\n\n```bash\ntrue\nexit 3\n```\n")
	v.addUsage(id, "c-rb", budgetOver)
	budget := budgetNoticeWant(id, 2100, 100)
	p := v.plan(id)
	m := v.mcpAs(v.ed.token, map[string]string{"X-Looptrack-Project": "rb", "Accept-Language": "ja"})
	// 1 回目（REST）: 予算の知らせだけ（対照）
	out := v.repeatFailRecord(id, "ok", "fail")
	if out["budget_notice"] != budget || hasKey(out, "repeat_notice") {
		t.Fatalf("1 回目: %v", out)
	}
	// 2 回目（MCP）: まだ予算だけ
	if _, data := m.call("report_verify", map[string]any{"id": id, "body_sha256": p.BodySHA256, "results": results(p.Commands, "ok", "fail")}, false); hasKey(data, "repeat_notice") {
		t.Fatalf("2 回目で出た: %v", data)
	}
	// 3 回目（MCP）: 項目は両方。本文は予算・連続失敗の順に、それぞれ別の行で出る
	text, data := m.call("report_verify", map[string]any{"id": id, "body_sha256": p.BodySHA256, "results": results(p.Commands, "ok", "fail")}, false)
	repeat, _ := data["repeat_notice"].(string)
	if data["budget_notice"] != budget || !strings.Contains(repeat, "3 回続けて失敗") || !strings.Contains(text, budget+"\n"+repeat) {
		t.Errorf("MCP の 3 回目:\n%s\n%v", text, data)
	}
	// 4 回目（REST）: 両方の項目
	out = v.repeatFailRecord(id, "ok", "fail")
	if out["budget_notice"] != budget || !strings.Contains(repeatFailNoticeOf(out), "4 回続けて失敗") {
		t.Errorf("REST の 4 回目: %v", out)
	}
	// 5 回目（CLI）: 記録の行・予算の知らせ・連続失敗の知らせの順に、行を分けて出る
	dir := t.TempDir()
	env := append(cliAPIEnv(v.srv.URL+"/im", v.pr.Slug, v.ed.token, dir), "CLAUDE_PROJECT_DIR="+dir, "LOOPTRACK_USAGE=0")
	r := runCLI(t, dir, env, "", "issue", "verify", id)
	cli := r.stdout + r.stderr
	rec, bi, ri := strings.Index(cli, "verify を記録: "+id+"\n"), strings.Index(cli, budget+"\n"), strings.Index(cli, id+" の検証コマンドで同じコマンドが続けて失敗しています。")
	if r.code != 1 || rec < 0 || bi < rec || ri < bi || !strings.Contains(cli, "- `exit 3`: 5 回続けて失敗") {
		t.Errorf("CLI の 5 回目: code=%d 記録=%d 予算=%d 繰り返し=%d\n%s", r.code, rec, bi, ri, cli)
	}
}
