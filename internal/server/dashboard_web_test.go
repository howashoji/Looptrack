package server

import (
	"context"
	"html"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// ダッシュボードの画面（/p/{slug}/dashboard）。集計は summary・在席・基準値と同じ関数を通るので、
// ここでは区画が出ること・印の出し分け・一覧の中身・言語・権限・基準値の保持と失敗の形を見る。

// dashboardRow は画面の attr="id" の行（</tr> まで）を返す。無ければ空。
func dashboardRow(page, attr, id string) string {
	i := strings.Index(page, attr+`="`+id+`"`)
	if i < 0 {
		return ""
	}
	rest := page[i:]
	if j := strings.Index(rest, "</tr>"); j >= 0 {
		return rest[:j]
	}
	return rest
}

var dashboardSections = []string{`id="work"`, `id="review"`, `id="feedback"`, `id="sessions"`, `id="metrics"`}

func TestDashboardPage(t *testing.T) {
	l := newLoopsEnv(t)
	real := l.e.clock.Now()
	// 基準値の期間（直近の完了した 4 週）に入る In Review の出入り: 14 日前に入り、5 時間後に Todo へ出る
	l.e.clock.t = real.Add(-14 * 24 * time.Hour)
	old := l.create("差し戻したもの", nil)
	l.status(old, "In Review")
	l.e.clock.Add(5 * time.Hour)
	l.status(old, "Todo")
	// A は 50 時間 30 分前から、B は 3 時間 30 分前から In Review（時の境目で表示が揺れないよう 30 分ずらす）
	l.e.clock.t = real.Add(-(50*time.Hour + 30*time.Minute))
	a := l.create("長く待っている", nil)
	l.status(a, "In Review")
	l.e.clock.Add(47 * time.Hour)
	b := l.create("最近待ち始めた", map[string]any{"status": "In Review"})
	c := l.create("進めているもの", nil)
	l.status(c, "In Progress")
	d := l.create("反応のあるもの", nil)
	l.comment(d, "フィードバック: テスター A: 保存ボタンが見つからない")
	l.e.clock.t = real
	// 在席を 1 本送る
	l.ed.header["X-Looptrack-Session"] = "dash-session"
	if code, _, body := l.ed.do("POST", "/projects/"+l.pr.Slug+"/presence", map[string]any{"machine_label": "box-d", "branch": "feature/dash"}); code != http.StatusOK {
		t.Fatalf("在席: %d %s", code, body)
	}
	// 着手可能の期待値は summary の ready（同じ Set.Ready の数え方）から取る
	var sum struct {
		Ready      []issueJSON `json:"ready"`
		ReadyTotal int         `json:"ready_total"`
	}
	l.ed.json(200, "GET", "/projects/"+l.pr.Slug+"/summary?limit=5", nil, &sum)
	if len(sum.Ready) == 0 {
		t.Fatal("前提が崩れています: summary の着手可能が空")
	}

	cl, _, _ := l.e.boardSession("ed", "ed-password-123", l.pr.Slug)
	for _, lang := range []i18n.Lang{"ja", "en"} {
		t.Run(string(lang), func(t *testing.T) {
			_, board := l.e.get(cl, "/im/p/"+l.pr.Slug+"/", "Accept-Language", string(lang))
			if !strings.Contains(board, `href="/im/p/`+l.pr.Slug+`/dashboard" title="`+i18n.T(lang, "server.web.board.dashboard_title")+`">`+i18n.T(lang, "server.web.board.dashboard")+`</a>`) {
				t.Error("ボードの帯にダッシュボードへのリンクが無い")
			}
			res, raw := l.e.get(cl, "/im/p/"+l.pr.Slug+"/dashboard", "Accept-Language", string(lang))
			if res.StatusCode != http.StatusOK {
				t.Fatalf("ダッシュボード: %d %s", res.StatusCode, raw)
			}
			page := html.UnescapeString(raw)
			for _, s := range dashboardSections {
				if !strings.Contains(page, s) {
					t.Errorf("区画 %s が無い", s)
				}
			}
			if !strings.Contains(page, `href="/im/p/`+l.pr.Slug+`/" title="`+i18n.T(lang, "server.web.dashboard.back_title")+`"`) {
				t.Error("ダッシュボードからボードへ戻るリンクが無い")
			}
			if !strings.Contains(page, `href="/im/p/`+l.pr.Slug+`/presence">`+i18n.T(lang, "server.web.dashboard.sessions_link")+`</a>`) {
				t.Error("セッションの区画に在席の画面へのリンクが無い")
			}
			// ② 人の判断待ち: ID・タイトル・経過時間。48 時間超の A には印が付き、対照の B には付かない
			mark := i18n.T(lang, "server.web.dashboard.review_stale", "hours", 48)
			ra, rb := dashboardRow(page, "data-review", a), dashboardRow(page, "data-review", b)
			if !strings.Contains(ra, "長く待っている") || !strings.Contains(ra, reviewAge(lang, 50*time.Hour+30*time.Minute)) || !strings.Contains(ra, mark) {
				t.Errorf("48 時間超の行（印が要る）: %q", ra)
			}
			if !strings.Contains(rb, "最近待ち始めた") || !strings.Contains(rb, reviewAge(lang, 3*time.Hour+30*time.Minute)) || strings.Contains(rb, mark) {
				t.Errorf("48 時間未満の行（印は要らない）: %q", rb)
			}
			// ① 着手可能: summary の ready と同じ ID が同じ数だけ並び、各行に状態が出る
			if n := strings.Count(page, `data-ready="`); n != len(sum.Ready) {
				t.Errorf("着手可能の行数: %d（summary の ready は %d）", n, len(sum.Ready))
			}
			for _, it := range sum.Ready {
				row := dashboardRow(page, "data-ready", it.ID)
				if !strings.Contains(row, "<td>"+it.Status+"</td>") || !strings.Contains(row, it.Title) {
					t.Errorf("着手可能の %s（%s）の行: %q", it.ID, it.Status, row)
				}
			}
			// ① の件数・③ 外からの反応・セッション
			for _, want := range []string{i18n.T(lang, "server.web.dashboard.work_counts", "in_progress", 1, "ready", sum.ReadyTotal), c, "進めているもの",
				d, "テスター A: 保存ボタンが見つからない", "box-d", "feature/dash"} {
				if !strings.Contains(page, want) {
					t.Errorf("%q が無い", want)
				}
			}
			// 実測: 期間の両端と 3 つの値（記録の無い値は「記録なし」）
			loc := l.e.s.svc.Loc
			from, to := service.BaselineDefaultPeriod(l.e.s.svc.Now(), loc)
			for _, want := range []string{i18n.T(lang, "server.web.dashboard.metrics_period", "period", baselinePeriodText(lang, from, to, loc)),
				i18n.T(lang, "server.web.dashboard.metric_wait"), i18n.T(lang, "server.web.dashboard.metric_review"),
				i18n.T(lang, "server.web.dashboard.metric_ai"), i18n.T(lang, "server.web.dashboard.value_hours", "value", "5.0"),
				i18n.T(lang, "server.web.dashboard.metric_na")} {
				if !strings.Contains(page, want) {
					t.Errorf("実測の %q が無い", want)
				}
			}
			// 言語が混ざっていない（もう一方の言語の文面が出ない）
			other := i18n.Lang("en")
			if lang == "en" {
				other = "ja"
			}
			if strings.Contains(page, i18n.T(other, "server.web.dashboard.metric_wait")) {
				t.Errorf("%s の画面に %s の文面が出た", lang, other)
			}
		})
	}
}

// 記録が 1 件も無いプロジェクトでも 200 で、区画ごとに「無い」ことを示す文面が出る。
func TestDashboardEmptyProject(t *testing.T) {
	e := newEnv(t)
	pr := e.project("dashempty")
	u := e.user("dash-vi", "dash-vi-password-1", "member")
	if err := store.SetMember(context.Background(), e.db, pr.ID, u.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	cl, _, _ := e.boardSession("dash-vi", "dash-vi-password-1", "dashempty")
	for _, lang := range []i18n.Lang{"ja", "en"} {
		res, raw := e.get(cl, "/im/p/dashempty/dashboard", "Accept-Language", string(lang))
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %s", lang, res.StatusCode, raw)
		}
		page := html.UnescapeString(raw)
		for _, key := range []string{"server.web.dashboard.in_progress_none", "server.web.dashboard.ready_none", "server.web.dashboard.review_none",
			"server.web.dashboard.feedback_none", "server.web.presence.none", "server.web.dashboard.metrics_none"} {
			if !strings.Contains(page, i18n.T(lang, key)) {
				t.Errorf("%s: %s の文面が無い", lang, key)
			}
		}
	}
}

// プロジェクトを閲覧できない利用者には、ボードと同じ応答（404 の画面）で拒否する。閲覧者は通る（対照）。
func TestDashboardForbidden(t *testing.T) {
	e := newEnv(t)
	pr := e.project("dashsecret")
	vi := e.user("dash-member", "dash-member-password-1", "member")
	if err := store.SetMember(context.Background(), e.db, pr.ID, vi.ID, "viewer"); err != nil {
		t.Fatal(err)
	}
	e.user("dash-outsider", "dash-outsider-password-1", "member")

	ok, _, _ := e.boardSession("dash-member", "dash-member-password-1", "dashsecret")
	if res, page := e.get(ok, "/im/p/dashsecret/dashboard"); res.StatusCode != http.StatusOK || !strings.Contains(page, `id="metrics"`) {
		t.Fatalf("閲覧者（対照）: %d", res.StatusCode)
	}

	out := e.client()
	e.enroll(out, "dash-outsider", "dash-outsider-password-1")
	bres, bpage := e.get(out, "/im/p/dashsecret/")
	dres, dpage := e.get(out, "/im/p/dashsecret/dashboard")
	if bres.StatusCode != http.StatusNotFound || dres.StatusCode != bres.StatusCode || dpage != bpage {
		t.Errorf("閲覧できない利用者: ボード %d / ダッシュボード %d\n%s", bres.StatusCode, dres.StatusCode, dpage)
	}
	if strings.Contains(dpage, `id="metrics"`) {
		t.Error("閲覧できない利用者に区画が出た")
	}
}

// 基準値の集計は保持から読む: 期限内の 2 回目は集計を呼ばず、期限が切れたら取り直す。
// 集計が失敗しても画面は 200 で返り、実測の区画に取れなかったことを出す。失敗は保持しない。
func TestDashboardBaselineCacheAndFailure(t *testing.T) {
	l := newLoopsEnv(t)
	a := l.create("待っている", map[string]any{"status": "In Review"})
	cl, _, _ := l.e.boardSession("ed", "ed-password-123", l.pr.Slug)
	path := "/im/p/" + l.pr.Slug + "/dashboard"
	failed := i18n.T("ja", "server.web.dashboard.metrics_error")
	computed := func() int64 { return l.e.s.baselineCache.computed.Load() }

	if _, page := l.e.get(cl, path); strings.Contains(page, failed) || computed() != 1 {
		t.Fatalf("前提が崩れています: 1 回目で集計が通っていない（集計 %d 回）", computed())
	}
	l.e.clock.Add(baselineCacheTTL - time.Minute)
	l.e.get(cl, path)
	if computed() != 1 {
		t.Errorf("期限内の 2 回目で集計を呼んだ（集計 %d 回）", computed())
	}
	// 期限内なら集計の材料が無くなっても保持した結果を出す
	// 表は消さずに名前を変える（MySQL は外部キーで参照されている表の DROP を拒む。名前の変更は両方の方言で通る）
	if _, err := l.e.db.Exec("ALTER TABLE usage_snapshots RENAME TO usage_snapshots_gone"); err != nil {
		t.Fatal(err)
	}
	if _, page := l.e.get(cl, path); strings.Contains(page, failed) || computed() != 1 {
		t.Errorf("期限内なのに保持を使っていない（集計 %d 回）", computed())
	}
	// 期限が切れたら取り直す。ここでは集計が失敗するので、失敗の文面を出して 200 で返す
	l.e.clock.Add(2 * time.Minute)
	res, page := l.e.get(cl, path)
	if res.StatusCode != http.StatusOK || !strings.Contains(page, failed) || computed() != 2 {
		t.Fatalf("期限切れの後（集計が失敗する）: %d・集計 %d 回\n%s", res.StatusCode, computed(), page)
	}
	if dashboardRow(page, "data-review", a) == "" {
		t.Error("基準値が取れないときに人の判断待ちの区画が出ない")
	}
	// 失敗は保持しないので、次の表示でも集計を呼ぶ
	l.e.get(cl, path)
	if computed() != 3 {
		t.Errorf("失敗した結果を保持した（集計 %d 回）", computed())
	}
}
