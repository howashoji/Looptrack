package server

import (
	"html"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
)

// 在席の画面とダッシュボードのセッションの区画に、作業中・返答待ち・停止が文字で出ること。状態の規則は service（SessionStates）にあり、
// ここでは 2 つの画面が同じ一覧を表示の形にすることと、言語ごとの文面を見る。言語は Accept-Language で固定する。
func TestPresenceStatesOnPages(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "pwb", true)
	wait := timelinePostMember(t, e, pr, "pwb-wait", "editor", "s-wait")
	stop := timelinePostMember(t, e, pr, "pwb-stop", "viewer", "s-stop")
	work := timelinePostMember(t, e, pr, "pwb-work", "editor", "s-work")
	conn := timelinePostMember(t, e, pr, "pwb-conn", "editor", "mcp-conn:pw")
	wait.json(http.StatusCreated, "POST", "/projects/pwb/issues", map[string]any{"title": "止められているイシュー"}, nil)

	cl, _, _ := e.boardSession("pwb-stop", "pwb-stop-password-1", "pwb") // 時計を固定する前に入る（登録の手順は今の時計を使う）
	start := e.clock.Now().Add(time.Hour).Truncate(time.Minute)
	e.setClock(start)
	beat := func(c *apiClient, label string) {
		t.Helper()
		c.json(http.StatusOK, "POST", "/projects/pwb/presence", map[string]any{"agent": "claude-code", "machine_label": label, "branch": "main"}, nil)
	}
	beat(stop, "box-stop")
	beat(wait, "box-wait")
	// 返答待ち: 期限の無い依頼を 2 件。在席の行が無いセッション（MCP の接続 ID）も依頼を 1 件出す
	wait.json(http.StatusCreated, "POST", "/projects/pwb/decisions", decisionAskBody("PWB-0001"), nil)
	wait.json(http.StatusCreated, "POST", "/projects/pwb/decisions", decisionAskBody("PWB-0001"), nil)
	conn.json(http.StatusCreated, "POST", "/projects/pwb/decisions", decisionAskBody("PWB-0001"), nil)
	// 16 分後: s-stop は 15 分を超えて停止、s-work はいま送ったので作業中、s-wait は在席の時刻に関わらず返答待ち
	e.setClock(start.Add(16 * time.Minute))
	beat(work, "box-work")

	for _, lang := range []i18n.Lang{"ja", "en"} {
		other := i18n.Lang("en")
		if lang == "en" {
			other = "ja"
		}
		want := map[string]struct{ state, text string }{
			"s-wait":      {"waiting", i18n.T(lang, "server.web.presence.state_waiting", "count", 2)},
			"mcp-conn:pw": {"waiting", i18n.TN(lang, "server.web.presence.state_waiting", 1, "count", 1)},
			"s-work":      {"working", i18n.T(lang, "server.web.presence.state_working")},
			"s-stop": {"stopped", i18n.T(lang, "server.web.presence.state_stopped", "elapsed",
				i18n.T(lang, "server.web.presence.elapsed_minutes", "minutes", 16))},
		}
		for _, path := range []string{"/im/p/pwb/presence", "/im/p/pwb/dashboard"} {
			t.Run(string(lang)+path, func(t *testing.T) {
				res, raw := e.get(cl, path, "Accept-Language", string(lang))
				if res.StatusCode != http.StatusOK {
					t.Fatalf("%d %s", res.StatusCode, raw)
				}
				page := html.UnescapeString(raw)
				for session, w := range want {
					row := dashboardRow(page, "data-session", session)
					if row == "" {
						t.Errorf("%s の行が無い", session)
						continue
					}
					// 返答待ちの状態の文は受信箱へのリンクで、作業中と停止の行にはリンクが無い
					cell := "<td>" + w.text + "</td>"
					if w.state == "waiting" {
						cell = `<td><a href="/im/p/pwb/decisions">` + w.text + "</a></td>"
					}
					if !strings.Contains(row, `data-state="`+w.state+`"`) || !strings.Contains(row, cell) {
						t.Errorf("%s の行（%s・%q が要る）: %q", session, w.state, cell, row)
					}
					if w.state != "waiting" && strings.Contains(row, "/decisions") {
						t.Errorf("%s の行に受信箱へのリンクがある: %q", session, row)
					}
				}
				// 依頼から作った行は送った時刻を持たないので「-」。在席のある行（対照）は時刻が出る
				if row := dashboardRow(page, "data-session", "mcp-conn:pw"); !strings.Contains(row, "<td>-</td>") {
					t.Errorf("依頼から作った行の時刻: %q", row)
				}
				if row := dashboardRow(page, "data-session", "s-stop"); !strings.Contains(row, "<td>"+start.In(e.s.svc.Loc).Format("2006-01-02 15:04")+"</td>") {
					t.Errorf("停止の行の時刻: %q", row)
				}
				// 説明の文面は状態の説明に替わり、15 分と 24 時間を数で示す
				if intro := i18n.T(lang, "server.web.presence.intro", "minutes", 15, "hours", 24); !strings.Contains(page, intro) {
					t.Errorf("説明の文面 %q が無い", intro)
				}
				for _, key := range []string{"server.web.presence.state_working", "server.web.presence.th_state"} {
					if strings.Contains(page, ">"+i18n.T(other, key)+"<") {
						t.Errorf("%s の画面に %s の %s が出た", lang, other, key)
					}
				}
			})
		}
	}
}

// 停止の経過時間は 1 時間未満なら分、以上なら時間と分で出す。
func TestPresenceElapsedText(t *testing.T) {
	cases := []struct {
		lang i18n.Lang
		d    time.Duration
		want string
	}{
		{"ja", 16 * time.Minute, "16 分"},
		{"ja", 59*time.Minute + 59*time.Second, "59 分"},
		{"ja", 3*time.Hour + 20*time.Minute, "3 時間 20 分"},
		{"ja", 24 * time.Hour, "24 時間 0 分"},
		{"en", 16 * time.Minute, "16 min"},
		{"en", 3*time.Hour + 20*time.Minute, "3 h 20 min"},
	}
	for _, c := range cases {
		if got := presenceElapsed(c.lang, c.d); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.lang, c.d, got, c.want)
		}
	}
}

// 返答待ちの件数は英語で単数と複数を分ける（1 件は request、2 件は requests）。日本語は同じ形。
func TestPresenceWaitingCountText(t *testing.T) {
	cases := []struct {
		lang i18n.Lang
		n    int
		want string
	}{
		{"en", 1, "Waiting for a reply (1 open request)"},
		{"en", 2, "Waiting for a reply (2 open requests)"},
		{"ja", 1, "返答待ち（未回答の依頼 1 件）"},
		{"ja", 2, "返答待ち（未回答の依頼 2 件）"},
	}
	for _, c := range cases {
		x := service.PresenceState{State: service.PresenceStateWaiting, PendingDecisions: c.n}
		if got := presenceStateText(c.lang, x); got != c.want {
			t.Errorf("%s %d: %q, want %q", c.lang, c.n, got, c.want)
		}
	}
}
