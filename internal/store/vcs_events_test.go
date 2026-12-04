package store

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/migrations"
)

// vcsKey は fact_key に使う 64 文字の値を作る（テストでは中身の正規化は問わない）。
func vcsKey(s string) string {
	return (s + strings.Repeat("0", 64))[:64]
}

// vcsEvent は f のイシューに結んだ PR を開いた事実を 1 件作る（値はテストが上書きする）。
func vcsEvent(f *decisionFixture, key string) VCSEvent {
	return VCSEvent{ProjectID: f.pid, IssueID: f.issueID, Kind: VCSKindPROpen, Host: "github.com", Repo: "o/r", PRNumber: 7,
		URL: "https://github.com/o/r/pull/7", Source: VCSSourceGH, LinkBy: VCSLinkBranch, ObservedAt: f.now, FactKey: vcsKey(key),
		ActorUserID: f.requester, SessionID: "s-1", Via: "cli", CreatedAt: f.now}
}

func countVCSEvents(t *testing.T, f *decisionFixture) int {
	t.Helper()
	var n int
	if err := f.db.QueryRowContext(f.ctx, "SELECT COUNT(*) FROM issue_vcs_events").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestVCSEventRoundTrip は、事実の全部の列が書いた値で読め、無い値（PR の番号・URL・CI の結果・detail）は空で読めること、
// 一覧が足した順に並び、別のイシューと別のプロジェクトの行を含まないことを確かめる。
func TestVCSEventRoundTrip(t *testing.T) {
	f := newDecisionFixture(t, usageTestDB(t))
	observed := f.now.Add(-time.Minute)
	ci := VCSEvent{ProjectID: f.pid, IssueID: f.issueID, Kind: VCSKindCI, Host: "github.com", Repo: "o/r", PRNumber: 7,
		URL: "https://github.com/o/r/pull/7", HeadSHA: "abc123", CIState: VCSCIFailure, CIDetail: json.RawMessage(`[{"name":"test","conclusion":"failure"}]`),
		Source: VCSSourceGH, LinkBy: VCSLinkCommitSession, ObservedAt: observed, FactKey: vcsKey("ci"), ActorUserID: f.requester,
		SessionID: "s-1", Via: "cli", CreatedAt: f.now}
	id, inserted, err := InsertVCSEvent(f.ctx, f.db, ci)
	if err != nil || !inserted || id == 0 {
		t.Fatalf("CI の事実の挿入: %d %v %v", id, inserted, err)
	}
	merge := VCSEvent{ProjectID: f.pid, IssueID: f.issueID, Kind: VCSKindMerge, MergeSHA: "def456", Source: VCSSourceGit, LinkBy: VCSLinkExplicit,
		ObservedAt: f.now, FactKey: vcsKey("merge"), ActorUserID: f.answerer, Via: "api", CreatedAt: f.now.Add(time.Second)}
	if _, _, err := InsertVCSEvent(f.ctx, f.db, merge); err != nil {
		t.Fatal(err)
	}
	other := vcsEvent(f, "other")
	other.ProjectID, other.IssueID = f.other, f.otherIssueID
	if _, _, err := InsertVCSEvent(f.ctx, f.db, other); err != nil {
		t.Fatal(err)
	}

	got, err := ListIssueVCSEvents(f.ctx, f.db, f.pid, f.issueID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("イシューの事実の数 = %d, want 2: %+v", len(got), got)
	}
	g := got[0]
	if g.ID != id || g.IssueDisplay != "DD-0001" || g.Kind != VCSKindCI || g.Host != "github.com" || g.Repo != "o/r" || g.PRNumber != 7 ||
		g.URL != ci.URL || g.HeadSHA != "abc123" || g.MergeSHA != "" || g.CIState != VCSCIFailure || g.Source != VCSSourceGH ||
		g.LinkBy != VCSLinkCommitSession || !g.ObservedAt.Equal(observed) || g.FactKey != ci.FactKey || g.ActorLogin != "requester" ||
		g.SessionID != "s-1" || g.Via != "cli" || !g.CreatedAt.Equal(f.now) {
		t.Errorf("読んだ CI の事実が書いた値と違う: %+v", g)
	}
	var detail []map[string]string
	if err := json.Unmarshal(g.CIDetail, &detail); err != nil || len(detail) != 1 || detail[0]["conclusion"] != "failure" {
		t.Errorf("ci_detail: %s %v", g.CIDetail, err)
	}
	m := got[1]
	if m.Kind != VCSKindMerge || m.MergeSHA != "def456" || m.PRNumber != 0 || m.URL != "" || m.CIState != "" || m.CIDetail != nil ||
		m.Source != VCSSourceGit || m.LinkBy != VCSLinkExplicit || m.ActorLogin != "answerer" || m.SessionID != "" {
		t.Errorf("無い値は空で読めるはず: %+v", m)
	}
	if rows, err := ListIssueVCSEvents(f.ctx, f.db, f.other, f.issueID); err != nil || len(rows) != 0 {
		t.Errorf("別のプロジェクトを指定した一覧: %d 件 %v（0 件のはず）", len(rows), err)
	}
	if rows, err := ListIssueVCSEvents(f.ctx, f.db, f.other, f.otherIssueID); err != nil || len(rows) != 1 {
		t.Errorf("対照: 別のプロジェクトのイシューの一覧: %d 件 %v（1 件のはず）", len(rows), err)
	}
}

// TestInsertVCSEventSameFactTwice は、同じイシューに同じ fact_key の事実を 2 回足すと、2 回目は誤りにならず行も増えず、
// 1 回目の行の id と「足していない」を返すことを確かめる。対照: 同じイシューの別の fact_key と、別のイシューの同じ fact_key は入る。
func TestInsertVCSEventSameFactTwice(t *testing.T) {
	f := newDecisionFixture(t, usageTestDB(t))
	e := vcsEvent(f, "pr7")
	first, inserted, err := InsertVCSEvent(f.ctx, f.db, e)
	if err != nil || !inserted {
		t.Fatalf("前提が崩れています: 1 回目が入らない: %v %v", inserted, err)
	}
	e.ObservedAt, e.SessionID = f.now.Add(time.Hour), "s-2" // 読んだ時刻と送ったセッションが違っても同じ事実
	second, inserted, err := InsertVCSEvent(f.ctx, f.db, e)
	if err != nil || inserted || second != first {
		t.Errorf("2 回目: id = %d（want %d）inserted = %v err = %v（足さず、誤りにもならないはず）", second, first, inserted, err)
	}
	if n := countVCSEvents(t, f); n != 1 {
		t.Errorf("2 回足した後の行の数 = %d, want 1", n)
	}

	e2 := vcsEvent(f, "pr7-merged")
	if _, inserted, err := InsertVCSEvent(f.ctx, f.db, e2); err != nil || !inserted {
		t.Errorf("対照: 同じイシューの別の事実が入らない: %v %v", inserted, err)
	}
	e3 := vcsEvent(f, "pr7")
	e3.ProjectID, e3.IssueID = f.other, f.otherIssueID
	if _, inserted, err := InsertVCSEvent(f.ctx, f.db, e3); err != nil || !inserted {
		t.Errorf("対照: 別のイシューへの同じ事実が入らない: %v %v", inserted, err)
	}
	if n := countVCSEvents(t, f); n != 3 {
		t.Errorf("対照の後の行の数 = %d, want 3", n)
	}
}

// TestVCSEventConstraints は、kind・ci_state・source・link_by に一覧の外の値を入れた行を表が拒み、行が増えないことを
// MySQL と SQLite の両方で確かめる（接続先は usageTestDB が選ぶ）。対照: 同じ欄に一覧の全部の値を入れた行はどれも入る。
func TestVCSEventConstraints(t *testing.T) {
	f := newDecisionFixture(t, usageTestDB(t))
	cases := []struct {
		column string
		valid  []string
		bad    string
		set    func(*VCSEvent, string)
	}{
		{"kind", []string{VCSKindPROpen, VCSKindPRMerged, VCSKindPRClosed, VCSKindCI, VCSKindMerge}, "pr_reopen", func(e *VCSEvent, v string) { e.Kind = v }},
		{"ci_state", []string{VCSCIPending, VCSCISuccess, VCSCIFailure}, "error", func(e *VCSEvent, v string) { e.Kind, e.CIState = VCSKindCI, v }},
		{"source", []string{VCSSourceGH, VCSSourceGit, VCSSourceManual}, "glab", func(e *VCSEvent, v string) { e.Source = v }},
		{"link_by", []string{VCSLinkBranch, VCSLinkCommitSession, VCSLinkText, VCSLinkExplicit}, "guess", func(e *VCSEvent, v string) { e.LinkBy = v }},
	}
	seq := 0
	for _, c := range cases {
		for _, v := range c.valid {
			seq++
			e := vcsEvent(f, c.column+"-"+v)
			c.set(&e, v)
			if _, inserted, err := InsertVCSEvent(f.ctx, f.db, e); err != nil || !inserted {
				t.Errorf("対照: %s = %q の行が入らない: %v %v", c.column, v, inserted, err)
			}
		}
		before := countVCSEvents(t, f)
		e := vcsEvent(f, c.column+"-bad")
		c.set(&e, c.bad)
		_, inserted, err := InsertVCSEvent(f.ctx, f.db, e)
		// 拒んだのがその欄の CHECK であることを制約の名前で確かめる（MySQL も SQLite もエラー文に名前が出る）。
		// 名前を見ないと、外部キーなど別の誤りで拒まれても通ってしまう
		if err == nil || inserted || !strings.Contains(err.Error(), "chk_issue_vcs_events_"+c.column) {
			t.Errorf("%s = %q の行: inserted = %v err = %v（表の CHECK chk_issue_vcs_events_%s で拒まれるはず）", c.column, c.bad, inserted, err, c.column)
		}
		if n := countVCSEvents(t, f); n != before {
			t.Errorf("%s = %q の後の行の数 = %d, want %d", c.column, c.bad, n, before)
		}
	}
	if n := countVCSEvents(t, f); n != seq {
		t.Errorf("前提が崩れています: 対照の行の数 = %d, want %d", n, seq)
	}
}

// TestVCSEventTableAppendOnlySQLite は、SQLite で issue_vcs_events の UPDATE・DELETE がトリガで拒まれ、行が変わらないことを確かめる。
// 対照: 同じ接続で INSERT は通り、追記専用でない表（users）の UPDATE も通る。MySQL はアプリ用の利用者の権限（deploy/grants.sql）で守る。
func TestVCSEventTableAppendOnlySQLite(t *testing.T) {
	db, _ := sqliteTestDB(t)
	if _, err := Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	f := newDecisionFixture(t, db)
	if _, _, err := InsertVCSEvent(f.ctx, db, vcsEvent(f, "a")); err != nil {
		t.Fatalf("前提が崩れています: 事実（INSERT）を足せない: %v", err)
	}
	for _, stmt := range []string{"UPDATE issue_vcs_events SET repo = 'x'", "DELETE FROM issue_vcs_events"} {
		if _, err := db.Exec(stmt); !IsAppendOnlyViolation(err) {
			t.Errorf("%s: err = %v（追記専用の拒否のはず）", stmt, err)
		}
	}
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM issue_vcs_events WHERE repo = 'o/r'").Scan(&n); err != nil || n != 1 {
		t.Errorf("行が書き換わった・消えた: %d %v", n, err)
	}
	if _, err := db.Exec("UPDATE users SET display_name = display_name WHERE id = ?", f.requester); err != nil {
		t.Errorf("前提が崩れています: users を UPDATE できない: %v", err)
	}
}

// TestVCSEventsStoreHasNoRewrite は、vcs_events.go の関数が足すと読むだけで、行を書き換える SQL と消す SQL を持たないことを確かめる。
// 対照: 同じファイルから INSERT の SQL と 2 つの公開関数が見つかる（読み違えたファイルや空振りでは通らない）。
func TestVCSEventsStoreHasNoRewrite(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "vcs_events.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var funcs, sqls []string
	ast.Inspect(file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncDecl:
			if x.Name.IsExported() {
				funcs = append(funcs, x.Name.Name)
			}
		case *ast.BasicLit:
			if x.Kind == token.STRING {
				sqls = append(sqls, strings.ToUpper(x.Value))
			}
		}
		return true
	})
	sort.Strings(funcs)
	if strings.Join(funcs, ",") != "InsertVCSEvent,ListIssueVCSEvents" {
		t.Errorf("公開関数 = %v（足す InsertVCSEvent と読む ListIssueVCSEvents だけのはず）", funcs)
	}
	sawInsert := false
	for _, s := range sqls {
		if strings.Contains(s, "INSERT INTO ISSUE_VCS_EVENTS") {
			sawInsert = true
		}
		for _, w := range []string{"UPDATE ", "DELETE ", "REPLACE ", "ON DUPLICATE KEY"} {
			if strings.Contains(s, w) {
				t.Errorf("書き換えか削除の SQL がある（%q）: %s", w, s)
			}
		}
	}
	if !sawInsert {
		t.Error("前提が崩れています: INSERT の SQL が見つからない")
	}
}
