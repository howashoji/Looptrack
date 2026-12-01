package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// GET /projects/{slug}/baseline（基準値。数え方そのものは internal/service の baseline_report_test.go）。
// ここでは経路・期間の引数・既定の期間・権限・表示用の文を確かめる。

type baselineResp struct {
	Project           string `json:"project"`
	DefinitionVersion int    `json:"definition_version"`
	Experimental      bool   `json:"experimental"`
	From              string `json:"from"`
	To                string `json:"to"`
	Timezone          string `json:"timezone"`
	Weeks             []string
	Conversation      struct {
		Count int `json:"count"`
		Human int `json:"human"`
	} `json:"conversation"`
	Via struct {
		Count int `json:"count"`
	} `json:"via"`
	Notes []struct {
		Code string `json:"code"`
		Text string `json:"text"`
	} `json:"notes"`
}

func TestBaselineAPI(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	pr := e.project("req")
	e.project("secret")
	editor := e.user("editor", "editor-password-1", "member")
	viewer := e.user("viewer", "viewer-password-1", "member")
	store.SetMember(ctx, e.db, pr.ID, editor.ID, "editor")
	store.SetMember(ctx, e.db, pr.ID, viewer.ID, "viewer")
	a, v := e.apiAs(editor), e.apiAs(viewer)
	a.json(201, "POST", "/projects/req/issues", map[string]any{"title": "一つ目"}, nil)

	now := e.clock.Now()
	start := now.Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000000Z")
	b := usageBody("c1", "s1", "stop", "", "", 100, 10, 1)
	b["at"] = now.UTC().Format(time.RFC3339)
	loc := time.FixedZone("JST", 9*60*60)
	day := func(d int) string { return now.In(loc).AddDate(0, 0, d).Format("2006-01-02") }
	// 明日の 0:00（日本時間）ちょうどに始まる区間。--to に明日の日付を渡すと入らない（to はその日を含まない）
	midnight, _ := time.ParseInLocation("2006-01-02", day(1), loc)
	b["segments"] = []map[string]any{
		{"start": start, "kind": "human", "idle_m": 1.5, "work_m": 3.0, "responses": 1, "sub_responses": 0, "main": 100, "sub": 0},
		{"start": midnight.UTC().Format("2006-01-02T15:04:05.000000Z"), "kind": "human", "idle_m": 1.0, "work_m": 1.0, "responses": 1, "sub_responses": 0, "main": 100, "sub": 0},
	}
	a.json(201, "POST", "/projects/req/usage", b, nil)
	var rep baselineResp
	v.json(200, "GET", "/projects/req/baseline?from="+day(-1)+"&to="+day(1), nil, &rep) // 閲覧者も読める
	if rep.Project != "req" || rep.DefinitionVersion != service.BaselineDefinitionVersion || !rep.Experimental || rep.Timezone != "Asia/Tokyo" {
		t.Errorf("応答の見出し: %+v", rep)
	}
	if rep.Conversation.Count != 1 || rep.Conversation.Human != 1 || rep.Via.Count != 1 {
		t.Errorf("期間の件数（区間 1・起票 1）: %+v", rep)
	}
	if len(rep.Notes) != len(service.BaselineNotes) || rep.Notes[0].Text == "" || rep.Notes[0].Text == rep.Notes[0].Code {
		t.Errorf("数え方の上で入らないもの: %+v", rep.Notes)
	}

	// 対照: 明後日までにすると、明日の 0:00 の区間が入る
	v.json(200, "GET", "/projects/req/baseline?from="+day(-1)+"&to="+day(2), nil, &rep)
	if rep.Conversation.Count != 2 {
		t.Errorf("to の翌日の 0:00 の区間（対照）: %+v", rep.Conversation)
	}

	// 既定は直近の完了した 4 週（今週の月曜 0:00 まで）。いまの区間は入らない
	wantFrom, wantTo := service.BaselineDefaultPeriod(now, e.s.svc.Loc)
	v.json(200, "GET", "/projects/req/baseline", nil, &rep)
	if rep.From != wantFrom.Format(time.RFC3339) || rep.To != wantTo.Format(time.RFC3339) || len(rep.Weeks) != 4 || rep.Conversation.Count != 0 {
		t.Errorf("既定の期間: %s 〜 %s weeks=%v count=%d", rep.From, rep.To, rep.Weeks, rep.Conversation.Count)
	}
	// --to だけなら、その 4 週前から
	v.json(200, "GET", "/projects/req/baseline?to="+day(1), nil, &rep)
	if len(rep.Weeks) < 4 || rep.Conversation.Count != 1 {
		t.Errorf("to だけ: %+v", rep)
	}

	// 表示用の文
	code, _, body := v.do("GET", "/projects/req/baseline?from="+day(-1)+"&to="+day(1)+"&format=md", nil)
	for _, want := range []string{"# 基準値 req（実験的）", "## 1. 人の指示の回数と待ち時間", "## データの限界", "質問の画面の回答",
		"- 赤から緑までの記録（記録が 1 件も無い週）: "} {
		if code != 200 || !strings.Contains(string(body), want) {
			t.Errorf("format=md に %q がありません: %d %s", want, code, body)
		}
	}
	// 値の名前が「の記録」で終わっても、限界の行で「の記録」が重ならない（上の対照の行が出ていることが前提）
	if strings.Contains(string(body), "記録の記録") {
		t.Errorf("format=md の限界の行で「の記録」が重なっています: %s", body)
	}

	// 入力誤りと権限
	for name, q := range map[string]string{
		"from が後": "?from=" + day(1) + "&to=" + day(-1),
		"同じ時刻":    "?from=" + day(0) + "&to=" + day(0),
		"時刻の形":    "?from=2026/11/01",
	} {
		if code, _, body := v.do("GET", "/projects/req/baseline"+q, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if code, _, _ := v.do("GET", "/projects/secret/baseline", nil); code != http.StatusNotFound && code != http.StatusForbidden {
		t.Errorf("メンバーでないプロジェクト: %d", code)
	}
}
