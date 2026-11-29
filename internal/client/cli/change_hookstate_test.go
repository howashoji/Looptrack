package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
)

// TestNextAndStatusTouchChanged は、next（dry_run でないもの）と status・close が成功したあとに「着手中のものが変わった」印を
// 打ち、hook の変更範囲の写しを古い扱いにすること。対照として、next --dry-run と失敗した status は印を打たないことを同じテストで見る。
func TestNextAndStatusTouchChanged(t *testing.T) {
	statusCode := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/projects/demo/next"):
			_, _ = io.WriteString(w, `{"action":"none","text":"着手可能なイシューはありません"}`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/status"):
			w.WriteHeader(statusCode)
			if statusCode != http.StatusOK {
				_, _ = io.WriteString(w, `{"error":"not_found","message":"無い"}`)
				return
			}
			_, _ = io.WriteString(w, `{"messages":["DEMO-0001: Todo → Done"],"issue":{"id":"DEMO-0001"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not_found","message":"無い"}`)
		}
	}))
	defer ts.Close()

	m := installReportEnv(t, ts.URL)
	e := env.FromMap(m)
	const sid = "sess-1"
	fresh := func(t *testing.T) {
		t.Helper()
		time.Sleep(20 * time.Millisecond) // 更新時刻の比べ合いが同じ時刻にならないように
		o, err := jsonorder.DecodeObject([]byte(`{"in_progress":[{"id":"DEMO-0001","own_session":true}]}`))
		if err != nil {
			t.Fatal(err)
		}
		hookstate.SaveFromSummary(e, sid, o)
		if hookstate.Stale(e, sid) {
			t.Fatal("書いたばかりの写しが古い扱いです（前提が崩れています）")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, c := range []struct {
		name  string
		args  []string
		code  int
		stale bool
	}{
		{"next は印を打つ", []string{"next"}, 0, true},
		{"next --dry-run は打たない", []string{"next", "--dry-run"}, 0, false},
		{"status は印を打つ", []string{"status", "DEMO-0001", "Done"}, 0, true},
		{"close は印を打つ", []string{"close", "DEMO-0001"}, 0, true},
	} {
		fresh(t)
		if code, _, stderr := run(t, m, c.args...); code != c.code {
			t.Fatalf("%s: 終了コード %d %q", c.name, code, stderr)
		}
		if got := hookstate.Stale(e, sid); got != c.stale {
			t.Errorf("%s: 写しが古い扱い = %v、期待 %v", c.name, got, c.stale)
		}
	}
	// 失敗した status は印を打たない
	statusCode = http.StatusNotFound
	fresh(t)
	if code, _, _ := run(t, m, "status", "DEMO-0001", "Done"); code == 0 {
		t.Fatal("失敗するはずの status が通りました（前提が崩れています）")
	}
	if hookstate.Stale(e, sid) {
		t.Error("失敗した status が印を打ちました")
	}
}
