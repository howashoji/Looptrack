package server

import (
	"context"
	"html"
	"net/http"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 推移の保持はプロジェクトごとのキーで持つ。値の違う 2 つのプロジェクトのダッシュボードを交互に開いても、
// 先に開いたほうの値が後のプロジェクトに返らない。対照として、同じプロジェクトを開き直すと同じ値が出る。
func TestDashboardTrendCacheKeepsProjectsApart(t *testing.T) {
	l := newLoopsEnv(t)
	other := l.e.project("kz")
	var uid int64
	if err := l.e.db.QueryRow("SELECT id FROM users WHERE login = 'ed'").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if err := store.SetMember(context.Background(), l.e.db, other.ID, uid, "editor"); err != nil {
		t.Fatal(err)
	}
	l.create("A の 1 件目", nil)
	l.create("A の 2 件目", nil)
	l.ed.json(http.StatusCreated, "POST", "/projects/kz/issues", map[string]any{"title": "B の 1 件目"}, nil)

	cl, _, _ := l.e.boardSession("ed", "ed-password-123", l.pr.Slug)
	lastRow := func(slug string) []string {
		t.Helper()
		res, raw := l.e.get(cl, "/im/p/"+slug+"/dashboard", "Accept-Language", "ja")
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s のダッシュボード: %d", slug, res.StatusCode)
		}
		rows := weekRowRe.FindAllStringSubmatch(dashboardSection(html.UnescapeString(raw), "trend"), -1)
		if len(rows) != dashboardTrendWeeks {
			t.Fatalf("%s の推移の行 %d", slug, len(rows))
		}
		return rows[len(rows)-1][2:] // 起票・クローズ・未クローズ
	}
	wantA, wantB := "2,0,2", "1,0,1"
	for i, c := range []struct{ slug, want string }{{l.pr.Slug, wantA}, {"kz", wantB}, {l.pr.Slug, wantA}, {"kz", wantB}} {
		if got := strings.Join(lastRow(c.slug), ","); got != c.want {
			t.Errorf("%d 回目 %s の今週: %s（欲しいのは %s）", i+1, c.slug, got, c.want)
		}
	}
}

// SVG に入れる文字は、ラベルに < や引用符を含んでいてもエスケープされ、要素や属性を壊さない。
// 対照として、同じ入力の安全な文字は欠けずに出る。
func TestDashboardSVGEscapesLabels(t *testing.T) {
	const evil = `<script>x</script>"&`
	check := func(name string, svg string) {
		t.Helper()
		if strings.Contains(svg, "<script") || strings.Contains(svg, `x</script>`) {
			t.Errorf("%s: エスケープされていない: %s", name, svg)
		}
		if !strings.Contains(svg, "&lt;script&gt;") {
			t.Errorf("%s: 前提が崩れています（エスケープ済みの文字が出ていない）: %s", name, svg)
		}
	}
	check("帯グラフ", string(stackBarSVG(i18n.JA, evil, evil, []chartPart{{Key: evil, Label: evil, Class: "seg-0", N: 1}}, 1)))
	check("折れ線", string(lineChartSVG(evil, evil, []string{evil}, []chartSeries{{Key: evil, Label: evil, Values: []int{1}}})))
	bar, _ := dashboardStageBar(i18n.JA, dashboardStageRow{ID: evil, Stages: []dashboardStage{{Key: evil, State: evil, Text: evil}}})
	check("段の進捗バー", string(bar))
}
