package server

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/store"
)

// 横断の要約（GET /api/v1/overview）の検査。プロジェクトは 3 つ:
//   - ova: 管理者が参加している（中身のあるほう）
//   - ovb: 管理者が参加していない（ほかの利用者だけが参加。管理者でも含めない）
//   - ovc: 管理者が参加している（中身の少ないほう。読み取りの失敗を起こすのに使う）

type overviewBody struct {
	Generated string `json:"generated"`
	Projects  int    `json:"projects"`
	Failed    []struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"failed"`
	Yours struct {
		Decisions int `json:"decisions"`
		InReview  int `json:"in_review"`
		Feedback  int `json:"feedback"`
		Total     int `json:"total"`
		Rows      []struct {
			Slug      string `json:"slug"`
			Name      string `json:"name"`
			Decisions int    `json:"decisions"`
			InReview  int    `json:"in_review"`
			Feedback  int    `json:"feedback"`
			Total     int    `json:"total"`
		} `json:"rows"`
		More int `json:"more"`
	} `json:"yours"`
	InProgress struct {
		Count    int                 `json:"count"`
		Issues   []overviewIssueJSON `json:"issues"`
		More     int                 `json:"more"`
		Sessions []struct {
			Slug      string   `json:"slug"`
			Name      string   `json:"name"`
			User      string   `json:"user"`
			Machine   string   `json:"machine"`
			State     string   `json:"state"`
			StateText string   `json:"state_text"`
			Issues    []string `json:"issues"`
		} `json:"sessions"`
		SessionsMore int `json:"sessions_more"`
	} `json:"in_progress"`
	Bugs struct {
		Count  int                 `json:"count"`
		Issues []overviewIssueJSON `json:"issues"`
		More   int                 `json:"more"`
	} `json:"bugs"`
	Recent struct {
		Count  int                 `json:"count"`
		Issues []overviewIssueJSON `json:"issues"`
		More   int                 `json:"more"`
	} `json:"recent"`
}

type overviewEnv struct {
	e     *env
	admin *apiClient
	other *apiClient
}

func newOverviewEnv(t *testing.T) overviewEnv {
	t.Helper()
	e := newEnv(t)
	a := decisionProject(t, e, "ova", true)
	b := e.project("ovb")
	c := e.project("ovc")
	adm := e.user("ov-admin", "ov-admin-password-1", "admin")
	for _, pr := range []store.Project{a, c} {
		if err := store.SetMember(context.Background(), e.db, pr.ID, adm.ID, "editor"); err != nil {
			t.Fatal(err)
		}
	}
	admin := e.apiAs(adm)
	admin.header["X-Looptrack-Session"] = "ov-admin-s1"
	admin.header["Accept-Language"] = "ja"
	other := timelinePostMember(t, e, b, "ov-other", "editor", "ov-other-s1")
	return overviewEnv{e: e, admin: admin, other: other}
}

func (o overviewEnv) create(c *apiClient, slug string, body map[string]any) {
	o.e.t.Helper()
	o.e.clock.Add(2 * time.Minute) // 更新の時刻（分の単位）を 1 件ずつずらし、最近の動きの並びを決める
	c.json(http.StatusCreated, "POST", "/projects/"+slug+"/issues", body, nil)
}

func (o overviewEnv) overview(t *testing.T) overviewBody {
	t.Helper()
	var ov overviewBody
	o.admin.json(http.StatusOK, "GET", "/overview", nil, &ov)
	return ov
}

func (o overviewEnv) seed(t *testing.T) {
	t.Helper()
	// ova: 進行中 2（P2・P1）・レビュー待ち 1・bug 2（P2・P0）とクローズ済みの bug 1・フィードバック 1・判断の依頼 1
	o.create(o.admin, "ova", map[string]any{"title": "進行中の低いもの", "status": "In Progress", "priority": "P2"}) // OVA-0001
	o.create(o.admin, "ova", map[string]any{"title": "進行中の高いもの", "status": "In Progress", "priority": "P1"}) // OVA-0002
	o.create(o.admin, "ova", map[string]any{"title": "レビュー待ち", "status": "In Review"})                       // OVA-0003
	o.create(o.admin, "ova", map[string]any{"title": "ふつうの bug", "type": "bug", "priority": "P2"})           // OVA-0004
	o.create(o.admin, "ova", map[string]any{"title": "急ぎの bug", "type": "bug", "priority": "P0"})            // OVA-0005
	o.create(o.admin, "ova", map[string]any{"title": "直した bug", "type": "bug", "status": "Done"})            // OVA-0006
	o.create(o.admin, "ova", map[string]any{"title": "反応のあるもの"})                                             // OVA-0007
	o.admin.json(http.StatusCreated, "POST", "/issues/OVA-0007/comments", map[string]any{"text": "フィードバック: テスター A: 保存ボタンが見つからない"}, nil)
	o.admin.json(http.StatusCreated, "POST", "/projects/ova/decisions", decisionAskBody("OVA-0001"), nil)
	// ovc: 静かなイシュー 1
	o.create(o.admin, "ovc", map[string]any{"title": "静かなイシュー"}) // OVC-0001
	// ovb（管理者は参加していない）: 進行中・bug・レビュー待ち。どれも管理者の要約に出てはいけない
	o.create(o.other, "ovb", map[string]any{"title": "参加していない進行中", "status": "In Progress", "priority": "P0"})
	o.create(o.other, "ovb", map[string]any{"title": "参加していない bug", "type": "bug", "priority": "P0"})
	o.create(o.other, "ovb", map[string]any{"title": "参加していないレビュー待ち", "status": "In Review"})
	// 在席: ova の管理者のセッションと、ovb のほかの利用者のセッション
	for _, x := range []struct {
		c    *apiClient
		slug string
	}{{o.admin, "ova"}, {o.other, "ovb"}} {
		if code, _, body := x.c.do("POST", "/projects/"+x.slug+"/presence", map[string]any{"machine_label": "box-" + x.slug, "branch": "feature/" + x.slug}); code != http.StatusOK {
			t.Fatalf("在席 %s: %d %s", x.slug, code, body)
		}
	}
}

func overviewIDs(list []overviewIssueJSON) []string {
	out := make([]string, 0, len(list))
	for _, it := range list {
		out = append(out, it.ID)
	}
	return out
}

// 4 区画の中身と、参加していないプロジェクトが管理者でも含まれないこと（含まれる側の対照として参加しているプロジェクトの行を数える）。
func TestOverviewSections(t *testing.T) {
	o := newOverviewEnv(t)
	o.seed(t)
	ov := o.overview(t)
	if ov.Projects != 2 || len(ov.Failed) != 0 || ov.Generated == "" {
		t.Fatalf("projects=%d failed=%v generated=%q（参加している 2 つだけを読み、失敗は無い）", ov.Projects, ov.Failed, ov.Generated)
	}
	// 進行中の作業: 優先度順（P1 が先）。ova の分だけ
	if got := strings.Join(overviewIDs(ov.InProgress.Issues), ","); got != "OVA-0002,OVA-0001" || ov.InProgress.Count != 2 {
		t.Errorf("進行中: %s（count %d）, want OVA-0002,OVA-0001", got, ov.InProgress.Count)
	}
	for _, it := range ov.InProgress.Issues {
		if it.Slug != "ova" || it.Name != "ova" || it.Title == "" || it.Status != "In Progress" {
			t.Errorf("進行中の行にプロジェクトと値が無い: %+v", it)
		}
	}
	// 未解決の bug: クローズ済みを除き、優先度順（P0 が先）
	if got := strings.Join(overviewIDs(ov.Bugs.Issues), ","); got != "OVA-0005,OVA-0004" || ov.Bugs.Count != 2 {
		t.Errorf("bug: %s（count %d）, want OVA-0005,OVA-0004", got, ov.Bugs.Count)
	}
	// 最近の動き: 更新の新しい順。最後に作った ovc のイシューが先頭、クローズ済みも含む
	recent := overviewIDs(ov.Recent.Issues)
	if len(recent) < 3 || recent[0] != "OVC-0001" || ov.Recent.Count != 8 {
		t.Errorf("最近の動き: %v（count %d）, want OVC-0001 が先頭で 8 件", recent, ov.Recent.Count)
	}
	if len(recent) >= 2 && recent[1] != "OVA-0007" {
		t.Errorf("最近の動き の 2 件目: %v, want OVA-0007", recent)
	}
	// あなたの作業: 判断の依頼 1・In Review 1・フィードバック 1。行は ova だけ（ovc は 0 件なので出さない）
	y := ov.Yours
	if y.Decisions != 1 || y.InReview != 1 || y.Feedback != 1 || y.Total != 3 {
		t.Errorf("あなたの作業: %+v", y)
	}
	if len(y.Rows) != 1 || y.Rows[0].Slug != "ova" || y.Rows[0].Total != 3 {
		t.Errorf("あなたの作業の行: %+v", y.Rows)
	}
	// セッション: ova の管理者のセッションだけ
	if len(ov.InProgress.Sessions) != 1 || ov.InProgress.Sessions[0].Slug != "ova" || ov.InProgress.Sessions[0].User != "ov-admin" ||
		ov.InProgress.Sessions[0].State == "" || ov.InProgress.Sessions[0].StateText == "" {
		t.Errorf("セッション: %+v", ov.InProgress.Sessions)
	}

	// 参加していないプロジェクト（ovb）のものは、どの区画にも出ない。対照: 参加している ova の行は出ている
	var member, outsider int
	all := append(append(append([]overviewIssueJSON{}, ov.InProgress.Issues...), ov.Bugs.Issues...), ov.Recent.Issues...)
	for _, it := range all {
		switch it.Slug {
		case "ova":
			member++
		case "ovb":
			outsider++
		}
	}
	for _, r := range y.Rows {
		if r.Slug == "ovb" {
			outsider++
		}
	}
	for _, s := range ov.InProgress.Sessions {
		if s.Slug == "ovb" {
			outsider++
		}
	}
	if member == 0 {
		t.Fatal("前提が崩れています: 参加している ova の行が 1 つも無い")
	}
	if outsider != 0 {
		t.Errorf("参加していない ovb の行が %d 件出ている（管理者でも参加分だけ）", outsider)
	}
	// 対照: ovb の参加者の要約には ovb が出る（データが無いせいで出ないのではないことを確かめる）
	var ob overviewBody
	o.other.json(http.StatusOK, "GET", "/overview", nil, &ob)
	if ob.Projects != 1 || len(ob.InProgress.Issues) != 1 || ob.InProgress.Issues[0].Slug != "ovb" || ob.Yours.InReview != 1 {
		t.Errorf("ovb の参加者の要約: projects=%d in_progress=%+v yours=%+v", ob.Projects, ob.InProgress.Issues, ob.Yours)
	}
}

// あなたの作業の合計は、同じプロジェクトのハブのカード（GET /api/v1/projects）の attention の和と一致する。
func TestOverviewYoursMatchesHubAttention(t *testing.T) {
	o := newOverviewEnv(t)
	o.seed(t)
	var list struct {
		Projects []struct {
			Slug      string         `json:"slug"`
			Attention *attentionJSON `json:"attention"`
		} `json:"projects"`
	}
	o.admin.json(http.StatusOK, "GET", "/projects", nil, &list)
	var sum attentionJSON
	for _, p := range list.Projects {
		if p.Attention == nil {
			t.Fatalf("%s の attention が無い", p.Slug)
		}
		sum.Decisions += p.Attention.Decisions
		sum.InReview += p.Attention.InReview
		sum.Feedback += p.Attention.Feedback
	}
	if sum.Decisions+sum.InReview+sum.Feedback == 0 {
		t.Fatal("前提が崩れています: カードの attention がすべて 0")
	}
	ov := o.overview(t)
	if ov.Yours.Decisions != sum.Decisions || ov.Yours.InReview != sum.InReview || ov.Yours.Feedback != sum.Feedback ||
		ov.Yours.Total != sum.Decisions+sum.InReview+sum.Feedback {
		t.Errorf("あなたの作業 %+v とカードの attention の和 %+v が食い違う", ov.Yours, sum)
	}
}

// 1 つのプロジェクトの読み取りが失敗しても、ほかのプロジェクトの分と応答は返る。
func TestOverviewSurvivesProjectFailure(t *testing.T) {
	o := newOverviewEnv(t)
	o.seed(t)
	// 対照: 壊す前は失敗が無く、ovc のイシューが最近の動きに出る
	before := o.overview(t)
	if len(before.Failed) != 0 || !strings.Contains(strings.Join(overviewIDs(before.Recent.Issues), ","), "OVC-0001") {
		t.Fatalf("前提が崩れています: 壊す前の要約 failed=%v recent=%v", before.Failed, overviewIDs(before.Recent.Issues))
	}
	// ovc のイシューの frontmatter のキーの並びを配列でない JSON にして、イシューの読み込みを失敗させる
	if _, err := o.e.db.Exec("UPDATE issues SET front_keys = '{}' WHERE display_id = 'OVC-0001'"); err != nil {
		t.Fatal(err)
	}
	ov := o.overview(t)
	if len(ov.Failed) != 1 || ov.Failed[0].Slug != "ovc" || ov.Failed[0].Name != "ovc" {
		t.Errorf("failed: %+v, want ovc だけ", ov.Failed)
	}
	if strings.Contains(strings.Join(overviewIDs(ov.Recent.Issues), ","), "OVC-") {
		t.Errorf("読めなかった ovc の行が出ている: %v", overviewIDs(ov.Recent.Issues))
	}
	if got := strings.Join(overviewIDs(ov.InProgress.Issues), ","); got != "OVA-0002,OVA-0001" || ov.Yours.Total != 3 {
		t.Errorf("ほかのプロジェクト（ova）の分が欠けた: in_progress=%s yours=%+v", got, ov.Yours)
	}
}

// ハブのカード（GET /api/v1/projects）も、1 つのプロジェクトの読み取りが失敗したら
// そのカードだけを欠けさせて failed に挙げ、ほかのカードは返す。
func TestProjectsListSurvivesProjectFailure(t *testing.T) {
	o := newOverviewEnv(t)
	o.seed(t)
	type listBody struct {
		Projects []struct {
			Slug string `json:"slug"`
		} `json:"projects"`
		Failed []struct {
			Slug string `json:"slug"`
			Name string `json:"name"`
		} `json:"failed"`
	}
	slugs := func(l listBody) string {
		var s []string
		for _, p := range l.Projects {
			s = append(s, p.Slug)
		}
		return strings.Join(s, ",")
	}
	// 対照: 壊す前は ova・ovc のカードが両方あり、failed は空の配列
	var before listBody
	o.admin.json(http.StatusOK, "GET", "/projects", nil, &before)
	if !strings.Contains(slugs(before), "ova") || !strings.Contains(slugs(before), "ovc") || len(before.Failed) != 0 {
		t.Fatalf("前提が崩れています: 壊す前 projects=%s failed=%+v", slugs(before), before.Failed)
	}
	// TestOverviewSurvivesProjectFailure と同じ壊し方で、ovc のイシューの読み込みだけを失敗させる
	if _, err := o.e.db.Exec("UPDATE issues SET front_keys = '{}' WHERE display_id = 'OVC-0001'"); err != nil {
		t.Fatal(err)
	}
	var after listBody
	o.admin.json(http.StatusOK, "GET", "/projects", nil, &after)
	if len(after.Failed) != 1 || after.Failed[0].Slug != "ovc" || after.Failed[0].Name != "ovc" {
		t.Errorf("failed: %+v, want ovc だけ", after.Failed)
	}
	if !strings.Contains(slugs(after), "ova") || strings.Contains(slugs(after), "ovc") {
		t.Errorf("カード: %s, want ova が残り ovc だけ欠ける", slugs(after))
	}
}
