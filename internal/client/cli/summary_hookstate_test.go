package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
)

// TestSummaryWritesHookState は、セッションの分かる summary が hook の読む写しを書き、--json に irreversible_commands を
// 通すこと。対照として、セッションの分からない summary は写しを書かないこと、欄の無い古いサーバでは --json に
// irreversible_commands が出ないことを同じテストで見る。
func TestSummaryWritesHookState(t *testing.T) {
	body := `{"in_progress":[{"id":"DEMO-0001","own_session":true,"change_scope":{"touch":["a/**"],"avoid":[]}},{"id":"DEMO-0002"}],` +
		`"in_review":[],"ready":[],"ready_total":0,"counts":{"open":0,"open_bugs":0},` +
		`"irreversible_commands":[{"pattern":"^deploy\\b","decision":"deny","message":"m"}]}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/projects/demo/summary") {
			_, _ = io.WriteString(w, body)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer ts.Close()

	// 対照: セッションが分からなければ書かない
	m := installReportEnv(t, ts.URL)
	if code, _, stderr := run(t, m, "summary", "--json"); code != 0 {
		t.Fatalf("summary: %d %q", code, stderr)
	}
	if _, known := hookstate.Rules(env.FromMap(m)); known {
		t.Error("セッションの分からない summary が写しを書いています")
	}

	m["LOOPTRACK_SESSION_ID"] = "sess-1"
	code, stdout, stderr := run(t, m, "summary", "--json")
	if code != 0 {
		t.Fatalf("summary: %d %q", code, stderr)
	}
	if !strings.Contains(stdout, `"irreversible_commands"`) || !strings.Contains(stdout, `"change_scope"`) {
		t.Errorf("--json に irreversible_commands と change_scope が出ること: %s", stdout)
	}
	e := env.FromMap(m)
	if rules, known := hookstate.Rules(e); !known || len(rules) != 1 || rules[0].Decision != "deny" {
		t.Errorf("ルールの写し: %v %+v", known, rules)
	}
	sc, ok := hookstate.SessionScope(e, "sess-1")
	if !ok || len(sc.Issues) != 1 || sc.Issues[0].ID != "DEMO-0001" || sc.Issues[0].ChangeScope == nil {
		t.Errorf("セッションの写し: %v %+v", ok, sc)
	}

	// 古いサーバ: 欄が無ければ --json に出さない
	body = `{"in_progress":[],"in_review":[],"ready":[],"ready_total":0,"counts":{"open":0,"open_bugs":0}}`
	_, stdout, _ = run(t, m, "summary", "--json")
	if strings.Contains(stdout, "irreversible_commands") {
		t.Errorf("欄の無いサーバで irreversible_commands が出ています: %s", stdout)
	}
	if rules, known := hookstate.Rules(e); !known || len(rules) != 1 {
		t.Errorf("欄の無い応答でルールの写しが変わりました: %v %+v", known, rules)
	}
}
