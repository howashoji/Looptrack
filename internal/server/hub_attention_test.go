package server

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"testing"

	"github.com/howashoji/looptrack/internal/store"
)

// ハブ（プロジェクトの一覧の API）の attention は、ダッシュボードのタイルと同じ数え方（service.ProjectAttention）で、
// 回答待ちの判断の依頼（全員分）・In Review・未応答のフィードバックを数える。対照は 3 種類とも 0 件のプロジェクト。
func TestHubAttentionMatchesDashboard(t *testing.T) {
	e := newEnv(t)
	pr := decisionProject(t, e, "hba", true)
	ed := timelinePostMember(t, e, pr, "hba-ed", "editor", "s1")
	timelinePostMember(t, e, pr, "hba-ed2", "editor", "s2")
	quiet := e.project("hbz")
	var uid int64
	if err := e.db.QueryRow("SELECT id FROM users WHERE login = 'hba-ed'").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	if err := store.SetMember(context.Background(), e.db, quiet.ID, uid, "editor"); err != nil {
		t.Fatal(err)
	}
	ed.json(http.StatusCreated, "POST", "/projects/hbz/issues", map[string]any{"title": "静かなイシュー"}, nil)

	ed.json(http.StatusCreated, "POST", "/projects/hba/issues", map[string]any{"title": "止められているイシュー"}, nil)
	ed.json(http.StatusCreated, "POST", "/projects/hba/issues", map[string]any{"title": "レビュー待ち", "status": "In Review"}, nil)
	ed.json(http.StatusCreated, "POST", "/projects/hba/issues", map[string]any{"title": "反応のあるもの"}, nil)
	ed.json(http.StatusCreated, "POST", "/issues/HBA-0003/comments", map[string]any{"text": "フィードバック: テスター A: 保存ボタンが見つからない"}, nil)
	var mine, other, gone decisionOne
	ed.json(http.StatusCreated, "POST", "/projects/hba/decisions", decisionAskBody("HBA-0001"), &mine)
	body := decisionAskBody("HBA-0001")
	body["answerer"] = "hba-ed2"
	ed.json(http.StatusCreated, "POST", "/projects/hba/decisions", body, &other)
	ed.json(http.StatusCreated, "POST", "/projects/hba/decisions", decisionAskBody("HBA-0001"), &gone)
	ed.json(http.StatusOK, "POST", fmt.Sprintf("/projects/hba/decisions/%d/withdraw", gone.Decision.ID), nil, nil) // 取り下げは数えない

	var list struct {
		Projects []struct {
			Slug      string         `json:"slug"`
			Attention *attentionJSON `json:"attention"`
		} `json:"projects"`
	}
	ed.json(http.StatusOK, "GET", "/projects", nil, &list)
	got := map[string]*attentionJSON{}
	for _, p := range list.Projects {
		got[p.Slug] = p.Attention
	}
	if a := got["hba"]; a == nil || *a != (attentionJSON{Decisions: 2, InReview: 1, Feedback: 1}) {
		t.Errorf("hba の attention: %+v", a)
	}
	if a := got["hbz"]; a == nil || *a != (attentionJSON{}) {
		t.Errorf("対照 hbz の attention: %+v", a)
	}

	// 同じプロジェクトのダッシュボードの判断待ちとレビュー待ちのタイルは、ハブと同じ数を出す
	cl, _, _ := e.boardSession("hba-ed", "hba-ed-password-1", "hba")
	for _, slug := range []string{"hba", "hbz"} {
		res, raw := e.get(cl, "/im/p/"+slug+"/dashboard", "Accept-Language", "ja")
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s のダッシュボード: %d %s", slug, res.StatusCode, raw)
		}
		tiles := map[string]string{}
		for _, p := range attrPairs(dashboardSection(html.UnescapeString(raw), "overview"), tileRe) {
			tiles[p[0]] = p[1]
		}
		if a := got[slug]; a == nil || tiles["decisions"] != fmt.Sprint(a.Decisions) || tiles["review"] != fmt.Sprint(a.InReview) {
			t.Errorf("%s: タイル %v とハブ %+v が食い違う", slug, tiles, a)
		}
	}
}
