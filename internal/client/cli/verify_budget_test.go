//go:build unix

package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// verify の記録の応答に budget_notice（トークンの上限を超えたイシューの知らせ）があれば、通常の記録でも
// 着手時の赤（--expect-fail）でも、記録の行の後に 1 行出す。無ければ出さない（古いサーバ・上限の内）。
// 実物のシェルを起こすので unix だけ。
func TestVerifyPrintsBudgetNotice(t *testing.T) {
	const notice = `注意: DEMO-0001 はトークンの上限を超えています（入力換算で 4,200,000・上限 3,000,000・超過 1,200,000）。` +
		`続けるかを人に諮るなら次を実行してください: looptrack issue status DEMO-0001 \"In Review\"`
	serve := func(t *testing.T, withNotice bool) *httptest.Server {
		extra := ""
		if withNotice {
			extra = `,"budget_notice":"` + notice + `"`
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodGet {
				io.WriteString(w, `{"id":"DEMO-0001","commands":["true","false"],"body_sha256":"abc","current":true,"last":null}`)
				return
			}
			w.WriteHeader(http.StatusCreated)
			if strings.HasSuffix(r.URL.Path, "/verify/red") {
				io.WriteString(w, `{"message":"着手時の赤を記録: DEMO-0001"`+extra+`}`)
				return
			}
			io.WriteString(w, `{"message":"verify を記録: DEMO-0001"`+extra+`}`)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	envOf := func(srv *httptest.Server) map[string]string {
		return map[string]string{"LOOPTRACK_API_URL": srv.URL + "/im", "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "imp_lt", "LOOPTRACK_LANG": "ja"}
	}
	want := strings.ReplaceAll(notice, `\"`, `"`)

	for _, c := range []struct {
		name, recorded string
		args           []string
	}{
		{"通常の記録", "verify を記録: DEMO-0001", []string{"verify", "DEMO-0001"}},
		{"着手時の赤", "着手時の赤を記録: DEMO-0001", []string{"verify", "DEMO-0001", "--expect-fail"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, stdout, stderr := run(t, envOf(serve(t, true)), c.args...)
			i, j := strings.Index(stdout, c.recorded), strings.Index(stdout, want)
			if i < 0 || j < 0 || j < i {
				t.Fatalf("記録の行の後に知らせが無い:\n%s\n%s", stdout, stderr)
			}
			// 対照: 応答に budget_notice が無ければ、その行は出ない
			_, stdout, _ = run(t, envOf(serve(t, false)), c.args...)
			if !strings.Contains(stdout, c.recorded) || strings.Contains(stdout, "トークンの上限") {
				t.Errorf("知らせの無い応答で行が出た（または記録の行が無い）:\n%s", stdout)
			}
		})
	}
}
