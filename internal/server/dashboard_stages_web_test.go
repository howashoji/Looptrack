package server

import (
	"context"
	"html"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// ダッシュボードの「工程の進み」の区画。段を導く規則は domain と service のテストが見るので、ここでは区画の出し分け・
// 行と段の並び・状態の文・言語・無いときの文面・上位の件数を見る。

var stagesStateKeys = []string{"passed", "current", "pending", "unavailable", "current_unavailable"}

// dashboardSection は画面の id の区画（</section> まで）を返す。無ければ空。
func dashboardSection(page, id string) string {
	i := strings.Index(page, `id="`+id+`"`)
	if i < 0 {
		return ""
	}
	rest := page[i:]
	if j := strings.Index(rest, "</section>"); j >= 0 {
		return rest[:j]
	}
	return rest
}

var dashboardStageItemRe = regexp.MustCompile(`<li data-stage="([a-z]+)" data-state="([a-z-]+)">([^<]*)</li>`)

// dashboardStageItems は行の段を「キー・状態・文」の組で並び順に返す。
func dashboardStageItems(row string) [][3]string {
	var out [][3]string
	for _, m := range dashboardStageItemRe.FindAllStringSubmatch(row, -1) {
		out = append(out, [3]string{m[1], m[2], m[3]})
	}
	return out
}

func stageCellText(lang i18n.Lang, key, state string) string {
	return i18n.T(lang, "server.web.dashboard.stage_cell", "stage", i18n.T(lang, "server.web.dashboard.stage_"+key),
		"state", i18n.T(lang, "server.web.dashboard.stage_state_"+state))
}

func (s *stagesEnv) dashboard(cl *http.Client, slug string, lang i18n.Lang) string {
	s.t.Helper()
	res, raw := s.get(cl, "/im/p/"+slug+"/dashboard", "Accept-Language", string(lang))
	if res.StatusCode != http.StatusOK {
		s.t.Fatalf("ダッシュボード %s（%s）: %d %s", slug, lang, res.StatusCode, raw)
	}
	return html.UnescapeString(raw)
}

// stages.view を入れたプロジェクトだけに区画が出て、進行中のイシューの ID と段の並びと状態の文が両方の言語で出る。
// 切のプロジェクトには区画が出ず、既存の 5 つの区画は出る。
func TestDashboardStages(t *testing.T) {
	s := newStagesEnv(t)
	bug := s.create("stg", "bug", verifyBody)
	task := s.create("stg", "task", "説明")
	epic := s.create("stg", "epic", "束ね")
	todo := s.create("stg", "task", "まだ着手しない")
	s.red(bug)
	for _, id := range []string{bug, task, epic} {
		s.start(id)
	}
	offID := s.create("stgoff", "task", "切の側の進行中")
	s.start(offID)
	cl, _, _ := s.boardSession("stg-ed", "stg-ed-password-1", "stg")

	for _, lang := range []i18n.Lang{"ja", "en"} {
		t.Run(string(lang), func(t *testing.T) {
			page := s.dashboard(cl, "stg", lang)
			sec := dashboardSection(page, "stages")
			if sec == "" {
				t.Fatalf("区画 stages が無い:\n%s", page)
			}
			// 区画は work の次で review の前
			if w, st, r := strings.Index(page, `id="work"`), strings.Index(page, `id="stages"`), strings.Index(page, `id="review"`); !(w < st && st < r) {
				t.Errorf("区画の位置: work %d / stages %d / review %d", w, st, r)
			}
			if !strings.Contains(sec, i18n.T(lang, "server.web.dashboard.stages_h2")) {
				t.Error("区画の見出しが無い")
			}
			check := func(id, flow string, want [][2]string) {
				t.Helper()
				row := dashboardRow(sec, "data-stages", id)
				if row == "" || !strings.Contains(row, ">"+id+"</a>") || !strings.Contains(row, "<td>"+i18n.T(lang, "server.web.dashboard.flow_"+flow)+"</td>") {
					t.Fatalf("%s の行: %q", id, row)
				}
				items := dashboardStageItems(row)
				if len(items) != len(want) {
					t.Fatalf("%s の段の数: %v", id, items)
				}
				for i, w := range want {
					key, state := w[0], w[1]
					got := items[i]
					if got[0] != key || got[1] != strings.ReplaceAll(state, "_", "-") || got[2] != stageCellText(lang, key, state) {
						t.Errorf("%s の %d 番目の段: %v（欲しいのは %s %s %q）", id, i, got, key, state, stageCellText(lang, key, state))
					}
				}
			}
			check(bug, "bug", [][2]string{{"red", "passed"}, {"fix", "current"}, {"green", "pending"}, {"ci", "unavailable"}, {"merge", "unavailable"}})
			check(task, "feature", [][2]string{{"solution", "current"}, {"design", "pending"}, {"red", "pending"}, {"implement", "pending"},
				{"green", "pending"}, {"ci", "unavailable"}, {"pr", "unavailable"}, {"merge", "unavailable"}})
			// 段を持たないイシューは行を出して、段が無いことを文で出す
			if row := dashboardRow(sec, "data-stages", epic); !strings.Contains(row, i18n.T(lang, "server.web.dashboard.stages_no_flow")) || len(dashboardStageItems(row)) != 0 {
				t.Errorf("epic の行: %q", row)
			}
			if n := strings.Count(sec, `data-stages="`); n != 3 || dashboardRow(sec, "data-stages", todo) != "" {
				t.Errorf("行は進行中の 3 件だけ: %d 行", n)
			}
			other := i18n.Lang("en")
			if lang == "en" {
				other = "ja"
			}
			// 状態の英語は data-state の値にも出るので、段の名前を添えた文で見る
			for _, text := range []string{i18n.T(other, "server.web.dashboard.stages_h2"), i18n.T(other, "server.web.dashboard.stages_intro", "count", dashboardTop),
				stageCellText(other, "red", "passed"), stageCellText(other, "design", "pending")} {
				if strings.Contains(sec, text) {
					t.Errorf("%s の区画に %s の文面が出た: %q", lang, other, text)
				}
			}

			// 切のプロジェクト（対照は上の入のプロジェクト）
			off := s.dashboard(cl, "stgoff", lang)
			if strings.Contains(off, `id="stages"`) || strings.Contains(off, "data-stage") || strings.Contains(off, i18n.T(lang, "server.web.dashboard.stages_h2")) {
				t.Errorf("切のプロジェクトに区画が出た")
			}
			for _, id := range dashboardSections {
				if !strings.Contains(off, id) {
					t.Errorf("切のプロジェクトに区画 %s が無い", id)
				}
				if !strings.Contains(page, id) {
					t.Errorf("入のプロジェクトに区画 %s が無い", id)
				}
			}
			if !strings.Contains(off, offID) {
				t.Error("前提が崩れています: 切のプロジェクトの進行中のイシューが画面に無い")
			}
		})
	}

	// 読めないルールは切と同じに扱い、画面は返す
	if err := store.SetRules(context.Background(), s.db, s.on.ID, []byte(`{"stages":{"view":true},"no_such_rule":true}`)); err != nil {
		t.Fatal(err)
	}
	if page := s.dashboard(cl, "stg", "ja"); strings.Contains(page, `id="stages"`) || !strings.Contains(page, `id="work"`) {
		t.Errorf("読めないルールのプロジェクト: %s", page)
	}
}

// 進行中のイシューが無くても 200 で、区画に無いことを示す文面が出る。
func TestDashboardStagesNone(t *testing.T) {
	s := newStagesEnv(t)
	todo := s.create("stg", "task", "まだ着手しない")
	cl, _, _ := s.boardSession("stg-ed", "stg-ed-password-1", "stg")
	for _, lang := range []i18n.Lang{"ja", "en"} {
		sec := dashboardSection(s.dashboard(cl, "stg", lang), "stages")
		if !strings.Contains(sec, i18n.T(lang, "server.web.dashboard.stages_none")) || strings.Contains(sec, "data-stages") {
			t.Errorf("%s: 進行中が無いときの区画: %q", lang, sec)
		}
	}
	// 対照: 着手すると同じ区画に行が出て、無いことを示す文面は消える
	s.start(todo)
	sec := dashboardSection(s.dashboard(cl, "stg", "ja"), "stages")
	if dashboardRow(sec, "data-stages", todo) == "" || strings.Contains(sec, i18n.T("ja", "server.web.dashboard.stages_none")) {
		t.Errorf("着手した後の区画: %q", sec)
	}
}

// 段階の読み取りが失敗しても画面は 200 で返り、区画 stages に取れなかったことを出して、ほかの区画はそのまま出る。
// 警告のログは表示 1 回につき 1 行。対照は同じテストの読み取りが通る側（行と段が出て、失敗の文面もログも無い）。
func TestDashboardStagesFailure(t *testing.T) {
	s := newStagesEnv(t)
	var logs syncBuffer
	s.s.cfg.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	bug := s.create("stg", "bug", verifyBody)
	todo := s.create("stg", "task", "まだ着手しない")
	s.start(bug)
	cl, _, _ := s.boardSession("stg-ed", "stg-ed-password-1", "stg")
	warnings := func() int { return strings.Count(logs.String(), `level=WARN msg="dashboard stages" project=stg`) }

	for _, lang := range []i18n.Lang{"ja", "en"} {
		sec := dashboardSection(s.dashboard(cl, "stg", lang), "stages")
		if len(dashboardStageItems(dashboardRow(sec, "data-stages", bug))) == 0 || strings.Contains(sec, i18n.T(lang, "server.web.dashboard.stages_error")) || warnings() != 0 {
			t.Fatalf("前提が崩れています: %s の読み取りが通る側の区画: %q\nログ: %s", lang, sec, logs.String())
		}
	}
	// 段階の材料の読み出しだけが読む列の名前を変える（画面のほかの区画はこの列を読まない。名前の変更は両方の方言で通る）
	if _, err := s.db.Exec("ALTER TABLE decision_requests RENAME COLUMN approve_choice TO approve_choice_gone"); err != nil {
		t.Fatal(err)
	}
	for i, lang := range []i18n.Lang{"ja", "en"} {
		page := s.dashboard(cl, "stg", lang) // 200 でなければここで落ちる
		sec := dashboardSection(page, "stages")
		failed, other := i18n.T(lang, "server.web.dashboard.stages_error"), i18n.Lang("en")
		if lang == "en" {
			other = "ja"
		}
		if strings.HasPrefix(failed, "server.web.") || !strings.Contains(sec, failed) || strings.Contains(sec, i18n.T(other, "server.web.dashboard.stages_error")) {
			t.Errorf("%s: 失敗の文面が無い: %q", lang, sec)
		}
		if strings.Contains(sec, "data-stages") || strings.Contains(sec, i18n.T(lang, "server.web.dashboard.stages_none")) {
			t.Errorf("%s: 読めないのに行か「無い」文面が出た: %q", lang, sec)
		}
		for _, id := range dashboardSections {
			if !strings.Contains(page, id) {
				t.Errorf("%s: 区画 %s が無い", lang, id)
			}
		}
		if dashboardRow(page, "data-ready", todo) == "" || !strings.Contains(dashboardSection(page, "work"), bug) {
			t.Errorf("%s: いまの周の区画の中身が欠けた:\n%s", lang, page)
		}
		if strings.Contains(page, i18n.T(lang, "server.web.dashboard.metrics_error")) {
			t.Errorf("%s: 実測の区画まで失敗した", lang)
		}
		if warnings() != i+1 {
			t.Errorf("%s: 警告のログの行数 %d（欲しいのは %d）: %s", lang, warnings(), i+1, logs.String())
		}
	}
}

// 行は ① の進行中と同じ上位（件数は dashboardTop・並びは優先度の高い順）。
func TestDashboardStagesTop(t *testing.T) {
	s := newStagesEnv(t)
	var ids []string
	for range dashboardTop {
		ids = append(ids, s.create("stg", "task", "進める"))
	}
	var created struct {
		Issue issueDetailJSON `json:"issue"`
	}
	s.ed.json(http.StatusCreated, "POST", "/projects/stg/issues", map[string]any{"title": "急ぎ", "type": "task", "priority": "P0"}, &created)
	urgent := created.Issue.ID
	for _, id := range append([]string{urgent}, ids...) {
		s.start(id)
	}
	cl, _, _ := s.boardSession("stg-ed", "stg-ed-password-1", "stg")
	sec := dashboardSection(s.dashboard(cl, "stg", "ja"), "stages")
	var got []string
	for _, m := range regexp.MustCompile(`data-stages="([^"]+)"`).FindAllStringSubmatch(sec, -1) {
		got = append(got, m[1])
	}
	if want := append([]string{urgent}, ids[:dashboardTop-1]...); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("区画の行: %v（欲しいのは %v）", got, want)
	}
}

// 状態は 5 通りとも文が違う（色や枠に頼らずに読み分けられる）。いまの段が証跡の源の無い段のときは両方を書く。
func TestDashboardStageState(t *testing.T) {
	cases := []struct {
		s       domain.StageResult
		current bool
		state   string
	}{
		{domain.StageResult{Available: true, Passed: true}, false, "passed"},
		{domain.StageResult{Available: true}, true, "current"},
		{domain.StageResult{Available: true}, false, "pending"},
		{domain.StageResult{}, false, "unavailable"},
		{domain.StageResult{}, true, "current-unavailable"},
	}
	for _, lang := range []i18n.Lang{"ja", "en"} {
		seen := map[string]bool{}
		for _, c := range cases {
			state, text := dashboardStageState(lang, c.s, c.current)
			if state != c.state || text != i18n.T(lang, "server.web.dashboard.stage_state_"+strings.ReplaceAll(c.state, "-", "_")) || text == "" {
				t.Errorf("%s: %+v current=%v → %q %q", lang, c.s, c.current, state, text)
			}
			seen[text] = true
		}
		if len(seen) != len(stagesStateKeys) {
			t.Errorf("%s: 状態の文が重なっている: %v", lang, seen)
		}
		// 段の名前は工程の型に出るすべてのキーに文面がある
		for _, flow := range domain.FlowTypes {
			if dashboardFlowName(lang, flow) == "" {
				t.Errorf("%s: 工程の型 %s の名前が無い", lang, flow)
			}
			for _, key := range domain.FlowStages[flow] {
				if got, want := dashboardStageName(lang, key), i18n.T(lang, "server.web.dashboard.stage_"+key); got != want || strings.HasPrefix(want, "server.web.") {
					t.Errorf("%s: 段 %s の名前: %q / %q", lang, key, got, want)
				}
			}
		}
	}
}

// 段の状態ごとの見た目の規則は、太さと線の種類だけを変え、色を指定しない。
func TestDashboardStagesCSSHasNoColor(t *testing.T) {
	css, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	rules := regexp.MustCompile(`(?m)^ol\.stages li\[data-state[^{]*\{([^}]*)\}`).FindAllStringSubmatch(string(css), -1)
	if len(rules) == 0 {
		t.Fatal("前提が崩れています: 段の状態の規則が無い")
	}
	colorProp := regexp.MustCompile(`(^|;)\s*(color|background|background-color|border-color|border)\s*:`)
	if !colorProp.MatchString(" color: red;") { // 対照: 色の指定は見つかる
		t.Fatal("前提が崩れています: 色の指定を見つけられない")
	}
	for _, r := range rules {
		if colorProp.MatchString(r[1]) {
			t.Errorf("段の状態の規則が色を指定している: %s", r[0])
		}
	}
}
