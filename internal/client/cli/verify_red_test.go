//go:build unix

package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/verify"
	"github.com/howashoji/looptrack/internal/i18n"
)

// --expect-fail（着手時の赤）。赤は POST /issues/<id>/verify/red に送り、通常の POST …/verify には送らない。
// 経路を知らない古いサーバ（404 unknown_api）では何も記録せずに exit 1 で止まり、通常の記録に落ちない。
// 実物のシェルを起こすので unix だけ。
func TestVerifyExpectFail(t *testing.T) {
	type posts struct{ red, plain []map[string]any }
	serve := func(t *testing.T, commands string, oldServer bool) (*httptest.Server, *posts) {
		p := &posts{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				io.WriteString(w, `{"id":"DEMO-0001","commands":`+commands+`,"body_sha256":"abc","current":true,"last":null}`)
				return
			}
			var body map[string]any
			raw, _ := io.ReadAll(r.Body)
			json.Unmarshal(raw, &body)
			switch {
			case strings.HasSuffix(r.URL.Path, "/verify/red"):
				p.red = append(p.red, body)
				if oldServer {
					w.WriteHeader(http.StatusNotFound)
					io.WriteString(w, `{"error":{"code":"unknown_api","message":"API がありません"}}`)
					return
				}
				w.WriteHeader(http.StatusCreated)
				io.WriteString(w, `{"message":"着手時の赤を記録: DEMO-0001"}`)
			case strings.HasSuffix(r.URL.Path, "/verify"):
				p.plain = append(p.plain, body)
				w.WriteHeader(http.StatusCreated)
				io.WriteString(w, `{"message":"verify を記録: DEMO-0001"}`)
			default:
				io.WriteString(w, `{}`)
			}
		}))
		t.Cleanup(srv.Close)
		return srv, p
	}
	envOf := func(srv *httptest.Server) map[string]string {
		return map[string]string{"LOOPTRACK_API_URL": srv.URL + "/im", "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "imp_lt", "LOOPTRACK_LANG": "ja"}
	}

	t.Run("1 行が失敗すれば赤を 1 件送って 0", func(t *testing.T) {
		srv, p := serve(t, `["true","false"]`, false)
		code, stdout, stderr := run(t, envOf(srv), "verify", "DEMO-0001", "--expect-fail")
		if code != 0 || len(p.red) != 1 || len(p.plain) != 0 {
			t.Fatalf("exit %d・赤 %d・通常 %d\n%s\n%s", code, len(p.red), len(p.plain), stdout, stderr)
		}
		rs, _ := p.red[0]["results"].([]any)
		if len(rs) != 2 || rs[1].(map[string]any)["command"] != "false" || rs[1].(map[string]any)["status"] != "fail" || p.red[0]["body_sha256"] != "abc" {
			t.Errorf("送った本文: %v", p.red[0])
		}
		if _, ok := p.red[0]["attachments"]; ok {
			t.Errorf("赤に attachments が付いた: %v", p.red[0])
		}
		if !strings.Contains(stdout, "着手時の赤を記録: DEMO-0001") || !strings.Contains(stdout, "2 件中 1 件が失敗") {
			t.Errorf("stdout:\n%s", stdout)
		}
	})
	t.Run("全部成功なら何も送らず 3", func(t *testing.T) {
		srv, p := serve(t, `["true"]`, false)
		code, stdout, _ := run(t, envOf(srv), "verify", "DEMO-0001", "--expect-fail")
		if code != ExitVerifyAllPassed || len(p.red) != 0 || len(p.plain) != 0 {
			t.Fatalf("exit %d・赤 %d・通常 %d\n%s", code, len(p.red), len(p.plain), stdout)
		}
		if !strings.Contains(stdout, "着手時の赤は記録していません") {
			t.Errorf("理由を出していない:\n%s", stdout)
		}
	})
	t.Run("節が無ければ何も送らず 2", func(t *testing.T) {
		srv, p := serve(t, `[]`, false)
		code, stdout, _ := run(t, envOf(srv), "verify", "DEMO-0001", "--expect-fail")
		if code != 2 || len(p.red) != 0 || len(p.plain) != 0 {
			t.Fatalf("exit %d・赤 %d・通常 %d\n%s", code, len(p.red), len(p.plain), stdout)
		}
	})
	t.Run("古いサーバでは通常の記録に落ちずに 1", func(t *testing.T) {
		srv, p := serve(t, `["false"]`, true)
		code, stdout, stderr := run(t, envOf(srv), "verify", "DEMO-0001", "--expect-fail")
		if code != 1 || len(p.red) != 1 || len(p.plain) != 0 {
			t.Fatalf("exit %d・赤 %d・通常 %d\n%s\n%s", code, len(p.red), len(p.plain), stdout, stderr)
		}
		if !strings.Contains(stderr, "着手時の赤の記録（--expect-fail）に対応していません") {
			t.Errorf("stderr:\n%s", stderr)
		}
	})
	t.Run("対照: --expect-fail なしは通常の経路", func(t *testing.T) {
		srv, p := serve(t, `["true","false"]`, false)
		code, stdout, _ := run(t, envOf(srv), "verify", "DEMO-0001")
		if code != 1 || len(p.red) != 0 || len(p.plain) != 1 {
			t.Fatalf("exit %d・赤 %d・通常 %d\n%s", code, len(p.red), len(p.plain), stdout)
		}
	})
	t.Run("読むだけ・添付とは組めない", func(t *testing.T) {
		srv, p := serve(t, `["false"]`, false)
		for _, extra := range [][]string{{"--list"}, {"--last"}, {"--attach-output"}} {
			code, _, stderr := run(t, envOf(srv), append([]string{"verify", "DEMO-0001", "--expect-fail"}, extra...)...)
			if code == 0 || !strings.Contains(stderr, "--expect-fail は") {
				t.Errorf("%v: exit %d %s", extra, code, stderr)
			}
		}
		if len(p.red)+len(p.plain) != 0 {
			t.Errorf("組めない指定で送った")
		}
	})
}

// 失敗が 0 行でも ok と skipped が混ざるとき（全体の上限で後ろを飛ばした）は「全部成功」ではない。
// 文面は「失敗したものがありません」の意味で、日英とも嘘にならないこと。対照は skipped の無い全部成功。
func TestVerifyExpectFailNoFailureWording(t *testing.T) {
	for _, c := range []struct {
		lang       i18n.Lang
		want, deny string
	}{
		{i18n.JA, "失敗（fail か timeout）したものがありません", "全部成功"},
		{i18n.EN, "None of the verify commands of DEMO-0001 failed", "Every verify command"},
	} {
		for _, results := range [][]verify.Result{
			{{Command: "true", Status: verify.StatusOK}, verify.Skipped("make b")},
			{{Command: "true", Status: verify.StatusOK}},
		} {
			var out bytes.Buffer
			ctx := &Ctx{IO: IO{Stdout: &out, Stderr: &out}, Lang: c.lang}
			err := ctx.recordVerifyRed(nil, "DEMO-0001", "abc", t.TempDir(), results, false)
			if e, ok := err.(*Exit); !ok || e.Code != ExitVerifyAllPassed {
				t.Fatalf("%s: err = %v", c.lang, err)
			}
			if !strings.Contains(out.String(), c.want) || strings.Contains(out.String(), c.deny) {
				t.Errorf("%s: 文面 %q", c.lang, out.String())
			}
		}
	}
}
