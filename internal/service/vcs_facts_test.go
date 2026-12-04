package service

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/store"
)

// PR・CI・マージの事実の取り込み（vcs_facts.go）のテスト。土台は decisionEnv（プロジェクト demo の prefix は DEMO・width は 4。
// 時計は固定で、e.clock を進めると s.Now も進む）。

const vcsOn = `{"vcs":{"facts":true}}`

func newVCSEnv(t *testing.T) *decisionEnv {
	t.Helper()
	return newDecisionEnv(t, vcsOn)
}

func prFact(branch string, number int64) VCSFact {
	return VCSFact{Kind: store.VCSKindPROpen, Host: "github.com", Repo: "acme/app", PRNumber: number,
		URL: "https://github.com/acme/app/pull/" + strconv.FormatInt(number, 10), Source: store.VCSSourceGH, Branch: branch}
}

func (e *decisionEnv) vcsRows(issueRow int64) int {
	e.t.Helper()
	var n int
	if err := e.admin.QueryRowContext(e.ctx, "SELECT COUNT(*) FROM issue_vcs_events WHERE issue_id = ?", issueRow).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *decisionEnv) vcsAll() int {
	e.t.Helper()
	var n int
	if err := e.admin.QueryRowContext(e.ctx, "SELECT COUNT(*) FROM issue_vcs_events").Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *decisionEnv) sendVCS(a Actor, facts ...VCSFact) (*VCSFactsResult, error) {
	return e.s.RecordVCSFacts(e.ctx, a, VCSFactsInput{Project: e.demo.Slug, Facts: facts})
}

// 受け入れ条件 1: ブランチ名の中の ID（小文字でも、区切りの - が無くても）で branch として結ばれ、ID の無いブランチの事実は
// そのブランチにコミットを送ったセッションが送った時点で着手中だったイシューに commit_session として結ばれる。
// 着手の前に送られたコミットと、別のブランチのコミットでは結ばれない（同じテストの対照）。
func TestVCSFactsLinkBranchAndCommitSession(t *testing.T) {
	e := newVCSEnv(t)
	id1 := e.issue.Item.ID // DEMO-0001
	branch := "claude/" + strings.ToLower(id1) + "-x"
	res, err := e.sendVCS(e.editor, prFact(branch, 1), prFact("feature/"+strings.ToLower(strings.ReplaceAll(e.issue2.Item.ID, "-", "")), 2))
	if err != nil {
		t.Fatal(err)
	}
	if res.Recorded != 2 || res.Unlinked != 0 {
		t.Fatalf("ブランチ名の ID: %+v", res)
	}
	if f := res.Facts[0]; len(f.Issues) != 1 || f.Issues[0] != id1 || f.LinkBy != store.VCSLinkBranch || !f.Added[0] {
		t.Errorf("1 件目: %+v", f)
	}
	if f := res.Facts[1]; len(f.Issues) != 1 || f.Issues[0] != e.issue2.Item.ID || f.LinkBy != store.VCSLinkBranch {
		t.Errorf("- の無い ID: %+v", f)
	}

	// commit_session: sess-a が issue2 に着手し、ID の無いブランチ work/topic にコミットを送る
	a := inSession(e.editor, "sess-a")
	commit := func(who Actor, branch, sha string) {
		t.Helper()
		e.clock = e.clock.Add(time.Minute)
		if _, err := e.s.RecordTimelineCommits(e.ctx, who, TimelineCommitsInput{Project: e.demo.Slug, Branch: branch,
			Commits: []TimelineCommit{{SHA: sha, Subject: "変更 " + sha}}}); err != nil {
			t.Fatalf("コミット %s: %v", sha, err)
		}
	}
	commit(a, "work/early", "aaaaaaa") // 着手の前
	e.clock = e.clock.Add(time.Minute)
	if _, err := e.s.SetStatus(e.ctx, a, e.demo, e.issue2.Row.ID, "In Progress", "", ""); err != nil {
		t.Fatal(err)
	}
	commit(a, "work/topic", "bbbbbbb")
	e.clock = e.clock.Add(time.Minute)

	// 送るのは別のセッション（作業したセッションと事実を見つけたセッションは別でよい）
	other := inSession(e.editor, "sess-other")
	res, err = e.sendVCS(other, prFact("work/topic", 3), prFact("work/early", 4))
	if err != nil {
		t.Fatal(err)
	}
	if f := res.Facts[0]; len(f.Issues) != 1 || f.Issues[0] != e.issue2.Item.ID || f.LinkBy != store.VCSLinkCommitSession {
		t.Errorf("commit_session: %+v", f)
	}
	if f := res.Facts[1]; len(f.Issues) != 0 || res.Unlinked != 1 || res.Recorded != 1 {
		t.Errorf("着手の前のコミットのブランチで結ばれた: %+v / %+v", f, res)
	}
	var linkBy string
	if err := e.admin.QueryRowContext(e.ctx, "SELECT link_by FROM issue_vcs_events WHERE pr_number = 3").Scan(&linkBy); err != nil || linkBy != store.VCSLinkCommitSession {
		t.Errorf("表の link_by: %q %v", linkBy, err)
	}
}

// 受け入れ条件 2: どの規則にも当たらない事実は記録されず、応答に記録しなかった件数が出る。同じ送信の中の、題の中の ID で
// 結ばれる事実（text）と明示した事実（explicit）は記録される（対照）。プロジェクトに無い ID と、前後が英数字につながった ID と、
// 書式の違う番号（DEMO-0001 は実在するので、拾えば結ばれてしまう入力）は拾わない。
func TestVCSFactsUnlinkedNotRecorded(t *testing.T) {
	e := newVCSEnv(t)
	before := e.vcsAll()
	titled := prFact("work/none", 10)
	titled.Title = "修正（" + e.issue.Item.ID + "）"
	subj := prFact("work/none2", 11)
	subj.Subjects = []string{"fix: 関係なし", "refs " + strings.ToLower(e.issue2.Item.ID)}
	explicit := VCSFact{Kind: store.VCSKindMerge, Host: "git.example.com", Repo: "acme/app", MergeSHA: "abcdef1", Source: store.VCSSourceGit, Issue: e.issue.Item.ID}
	lost := prFact("work/none3", 12)
	lost.Title = "DEMO-9999 と XDEMO-0001 と DEMO-0001x と DEMO-00001"
	res, err := e.sendVCS(e.editor, titled, lost, subj, explicit)
	if err != nil {
		t.Fatal(err)
	}
	if res.Recorded != 3 || res.Unlinked != 1 || res.Duplicates != 0 {
		t.Fatalf("件数: %+v", res)
	}
	if f := res.Facts[0]; f.LinkBy != store.VCSLinkText || len(f.Issues) != 1 || f.Issues[0] != e.issue.Item.ID {
		t.Errorf("題の ID: %+v", f)
	}
	if f := res.Facts[1]; len(f.Issues) != 0 || f.LinkBy != "" {
		t.Errorf("当たらない事実: %+v", f)
	}
	if f := res.Facts[2]; f.LinkBy != store.VCSLinkText || len(f.Issues) != 1 || f.Issues[0] != e.issue2.Item.ID {
		t.Errorf("件名の ID: %+v", f)
	}
	if f := res.Facts[3]; f.LinkBy != store.VCSLinkExplicit || f.Issues[0] != e.issue.Item.ID {
		t.Errorf("明示: %+v", f)
	}
	if got := e.vcsAll() - before; got != 3 {
		t.Errorf("増えた行: %d", got)
	}
	var n int
	if err := e.admin.QueryRowContext(e.ctx, "SELECT COUNT(*) FROM issue_vcs_events WHERE pr_number = 12").Scan(&n); err != nil || n != 0 {
		t.Errorf("当たらない事実の行: %d %v", n, err)
	}
	// 明示したイシューが無ければ拒み、何も記録しない
	bad := explicit
	bad.Issue, bad.MergeSHA = "DEMO-9999", "abcdef2"
	if _, err := e.sendVCS(e.editor, bad); errKind(err) != NotFound {
		t.Errorf("無いイシューの明示: %v", err)
	}
	if got := e.vcsAll() - before; got != 3 {
		t.Errorf("拒んだ送信で行が増えた: %d", got)
	}
}

// 受け入れ条件 3: source が manual と git の CI の事実は拒まれ、gh の CI の事実は記録される。URL のホストと host が食い違う事実も拒む。
func TestVCSFactsCISource(t *testing.T) {
	e := newVCSEnv(t)
	branch := "claude/" + strings.ToLower(e.issue.Item.ID)
	ci := func(source string) VCSFact {
		return VCSFact{Kind: store.VCSKindCI, Host: "github.com", Repo: "acme/app", HeadSHA: "1234567", CIState: store.VCSCISuccess,
			CIDetail: json.RawMessage(`[{"name": "test", "conclusion": "success"}]`), Source: source, Branch: branch}
	}
	for _, src := range []string{store.VCSSourceManual, store.VCSSourceGit} {
		if _, err := e.sendVCS(e.editor, ci(src)); errKind(err) != Invalid || !strings.Contains(err.Error(), src) {
			t.Errorf("%s の CI: %v", src, err)
		}
	}
	if n := e.vcsRows(e.issue.Row.ID); n != 0 {
		t.Fatalf("拒んだ CI が記録された: %d", n)
	}
	res, err := e.sendVCS(e.editor, ci(store.VCSSourceGH))
	if err != nil || res.Recorded != 1 {
		t.Fatalf("gh の CI: %+v %v", res, err)
	}
	var state, detail, source string
	if err := e.admin.QueryRowContext(e.ctx, "SELECT ci_state, ci_detail, source FROM issue_vcs_events WHERE issue_id = ?", e.issue.Row.ID).
		Scan(&state, &detail, &source); err != nil {
		t.Fatal(err)
	}
	if state != "success" || source != "gh" || !strings.Contains(detail, "conclusion") {
		t.Errorf("記録: %s %s %s", state, source, detail)
	}

	// URL のホストの食い違い: 拒む（大小の違いだけなら通す。対照）
	mismatch := prFact(branch, 5)
	mismatch.URL = "https://evil.example.com/acme/app/pull/5"
	if _, err := e.sendVCS(e.editor, mismatch); errKind(err) != Invalid || !strings.Contains(err.Error(), "evil.example.com") {
		t.Errorf("ホストの食い違い: %v", err)
	}
	same := prFact(branch, 5)
	same.URL = "https://GitHub.com/acme/app/pull/5"
	if _, err := e.sendVCS(e.editor, same); err != nil {
		t.Errorf("大小だけ違うホスト: %v", err)
	}
}

// 受け入れ条件 4: 同じ事実を 2 回送っても行は 1 つで、2 回目の応答は誤りにならず duplicates に数える。読んだ時刻と出どころが
// 違っても同じ事実で、CI の結果が変われば別の行になる（対照。戻る変化は TestVCSFactsStateReturns）。
func TestVCSFactsIdempotent(t *testing.T) {
	e := newVCSEnv(t)
	f := prFact("claude/"+strings.ToLower(e.issue.Item.ID), 7)
	first, err := e.sendVCS(e.editor, f)
	if err != nil || first.Recorded != 1 {
		t.Fatalf("1 回目: %+v %v", first, err)
	}
	e.clock = e.clock.Add(time.Hour)
	second, err := e.sendVCS(e.editor, f)
	if err != nil {
		t.Fatalf("2 回目が誤り: %v", err)
	}
	if second.Recorded != 0 || second.Duplicates != 1 || second.Facts[0].Added[0] || second.Facts[0].EventIDs[0] != first.Facts[0].EventIDs[0] {
		t.Errorf("2 回目: %+v", second)
	}
	if n := e.vcsRows(e.issue.Row.ID); n != 1 {
		t.Errorf("行の数: %d", n)
	}
	pending := VCSFact{Kind: store.VCSKindCI, Host: "github.com", Repo: "acme/app", HeadSHA: "7777777", CIState: store.VCSCIPending, Source: store.VCSSourceGH, Branch: f.Branch}
	done := pending
	done.CIState = store.VCSCISuccess
	res, err := e.sendVCS(e.editor, pending, done, done)
	if err != nil || res.Recorded != 2 || res.Duplicates != 1 {
		t.Errorf("CI の結果の変化: %+v %v", res, err)
	}
}

// 受け入れ条件 6: viewer からの送信は拒まれ、editor からは通る（対照）。参加していない利用者は 404。
func TestVCSFactsViewerForbidden(t *testing.T) {
	e := newVCSEnv(t)
	f := prFact("claude/"+strings.ToLower(e.issue.Item.ID), 8)
	if _, err := e.sendVCS(e.viewer, f); errKind(err) != Forbidden {
		t.Errorf("viewer: %v", err)
	}
	if n := e.vcsRows(e.issue.Row.ID); n != 0 {
		t.Fatalf("viewer の送信が記録された: %d", n)
	}
	if _, err := e.sendVCS(e.outside, f); errKind(err) != NotFound {
		t.Errorf("参加していない利用者: %v", err)
	}
	if res, err := e.sendVCS(e.editor, f); err != nil || res.Recorded != 1 {
		t.Errorf("editor: %+v %v", res, err)
	}
	// viewer も読める
	if v, err := e.s.GetIssueVCS(e.ctx, e.viewer, e.demo.Slug, e.issue.Item.ID); err != nil || len(v.Events) != 1 {
		t.Errorf("viewer の読み取り: %+v %v", v, err)
	}
}

// 受け入れ条件 5（service の側）: vcs.facts が切なら送る経路も読む経路も vcs_off で拒み、入れると通る（対照）。
func TestVCSFactsOff(t *testing.T) {
	e := newDecisionEnv(t, "")
	f := prFact("claude/"+strings.ToLower(e.issue.Item.ID), 9)
	for _, rules := range []string{"", `{"vcs":{"facts":false}}`, `{"stages":{"view":true}}`} {
		e.setRules(rules)
		if _, err := e.sendVCS(e.editor, f); memErrCode(err) != "vcs_off" || errKind(err) != Rejected || !strings.Contains(err.Error(), "vcs.facts") {
			t.Errorf("%q の送信: %v", rules, err)
		}
		if _, err := e.s.GetIssueVCS(e.ctx, e.editor, e.demo.Slug, e.issue.Item.ID); memErrCode(err) != "vcs_off" {
			t.Errorf("%q の読み取り: %v", rules, err)
		}
	}
	e.setRules(vcsOn)
	if res, err := e.sendVCS(e.editor, f); err != nil || res.Recorded != 1 {
		t.Errorf("入の送信: %+v %v", res, err)
	}
	if _, err := e.s.GetIssueVCS(e.ctx, e.editor, e.demo.Slug, e.issue.Item.ID); err != nil {
		t.Errorf("入の読み取り: %v", err)
	}
}

// 受け入れ条件 7（service の側）: 要約は PR ごとの最新の状態・最後に CI を記録した head_sha の最新の CI・最新のマージの SHA。
func TestVCSFactsSummary(t *testing.T) {
	e := newVCSEnv(t)
	branch := "claude/" + strings.ToLower(e.issue.Item.ID)
	at := func(m int) time.Time { return e.clock.Add(time.Duration(m) * time.Minute) }
	open := prFact(branch, 21)
	open.ObservedAt = at(1)
	merged := prFact(branch, 21)
	merged.Kind, merged.MergeSHA, merged.ObservedAt = store.VCSKindPRMerged, "eeeeeee", at(5)
	other := prFact(branch, 22)
	other.ObservedAt = at(2)
	ci := func(sha, state string, m int) VCSFact {
		return VCSFact{Kind: store.VCSKindCI, Host: "github.com", Repo: "acme/app", HeadSHA: sha, CIState: state, Source: store.VCSSourceGH, Branch: branch, ObservedAt: at(m)}
	}
	// 送る順と読んだ時刻の順を変えておく（要約は読んだ時刻で決める）
	if _, err := e.sendVCS(e.editor, merged, ci("2222222", store.VCSCISuccess, 4), open, other, ci("1111111", store.VCSCIFailure, 1), ci("2222222", store.VCSCIPending, 3)); err != nil {
		t.Fatal(err)
	}
	v, err := e.s.GetIssueVCS(e.ctx, e.editor, e.demo.Slug, e.issue.Item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Events) != 6 || v.Issue != e.issue.Item.ID {
		t.Fatalf("行: %d %s", len(v.Events), v.Issue)
	}
	if len(v.PRs) != 2 || v.PRs[0].Number != 21 || v.PRs[0].State != "merged" || v.PRs[0].MergeSHA != "eeeeeee" || v.PRs[1].Number != 22 || v.PRs[1].State != "open" {
		t.Errorf("PR の要約: %+v", v.PRs)
	}
	if v.CI == nil || v.CI.HeadSHA != "2222222" || v.CI.State != store.VCSCISuccess {
		t.Errorf("CI の要約: %+v", v.CI)
	}
	if v.Merge == nil || v.Merge.SHA != "eeeeeee" || v.Merge.Source != store.VCSSourceGH {
		t.Errorf("マージの要約: %+v", v.Merge)
	}
}

// ID の拾い方: 続けて書いた 2 つ目以降の ID も拾い、区切りの - の有無と大小は問わない。前後が英数字につながったものと、
// 番号の書き方がプロジェクトの書式（width 4）と違うものは拾わない。拾う側と拾わない側を同じ表に並べる。
func TestVCSIDsIn(t *testing.T) {
	p := store.Project{Prefix: "DEMO", Width: 4}
	re := vcsIDPattern(p)
	for _, c := range []struct {
		in   string
		want string
	}{
		{"DEMO-0001 DEMO-0002", "DEMO-0001,DEMO-0002"},
		{"DEMO-0001,DEMO-0002", "DEMO-0001,DEMO-0002"},
		{"refs DEMO-0001/DEMO-0002", "DEMO-0001,DEMO-0002"},
		{"claude/demo-0003-x", "DEMO-0003"},
		{"feature/demo0004", "DEMO-0004"},
		{"DEMO-12345", "DEMO-12345"},
		{"（DEMO-0005）と DEMO-0005", "DEMO-0005"},
		{"DEMO-0001abc", ""},
		{"DEMO-00012", ""},
		{"DEMO-001", ""},
		{"XDEMO-0001", ""},
		{"DEMO-", ""},
	} {
		if got := strings.Join(vcsIDsIn(re, p, c.in), ","); got != c.want {
			t.Errorf("%q: %q（期待 %q）", c.in, got, c.want)
		}
	}
}

// 1 つの題で 2 件のイシューを指す PR は 2 行になり、どちらも text で結ばれる。
func TestVCSFactsTwoIssuesInTitle(t *testing.T) {
	e := newVCSEnv(t)
	f := prFact("work/none", 30)
	f.Title = e.issue.Item.ID + "," + e.issue2.Item.ID
	res, err := e.sendVCS(e.editor, f)
	if err != nil || res.Recorded != 2 || len(res.Facts[0].Issues) != 2 || res.Facts[0].LinkBy != store.VCSLinkText {
		t.Fatalf("2 件の ID: %+v %v", res, err)
	}
	if e.vcsRows(e.issue.Row.ID) != 1 || e.vcsRows(e.issue2.Row.ID) != 1 {
		t.Errorf("行: %d %d", e.vcsRows(e.issue.Row.ID), e.vcsRows(e.issue2.Row.ID))
	}
}

// 状態が A → B → A と戻ったとき、3 回目も直前と違う状態として 1 行になり、要約は最後の状態を示す（CI の再実行と PR の開き直し）。
// 直前と同じ状態の繰り返しは行を足さない（同じテストの対照）。
func TestVCSFactsStateReturns(t *testing.T) {
	e := newVCSEnv(t)
	branch := "claude/" + strings.ToLower(e.issue.Item.ID)
	ci := func(state string) VCSFact {
		e.clock = e.clock.Add(time.Minute)
		return VCSFact{Kind: store.VCSKindCI, Host: "github.com", Repo: "acme/app", HeadSHA: "5555555", CIState: state, Source: store.VCSSourceGH, Branch: branch}
	}
	pr := func(kind string) VCSFact {
		e.clock = e.clock.Add(time.Minute)
		f := prFact(branch, 40)
		f.Kind = kind
		return f
	}
	for _, f := range []VCSFact{ci(store.VCSCISuccess), ci(store.VCSCIFailure), ci(store.VCSCISuccess), pr(store.VCSKindPROpen), pr(store.VCSKindPRClosed), pr(store.VCSKindPROpen)} {
		res, err := e.sendVCS(e.editor, f)
		if err != nil || res.Recorded != 1 {
			t.Fatalf("%s %s: %+v %v", f.Kind, f.CIState, res, err)
		}
	}
	// 直前と同じ状態の繰り返しは足さない
	for _, f := range []VCSFact{ci(store.VCSCISuccess), pr(store.VCSKindPROpen)} {
		res, err := e.sendVCS(e.editor, f)
		if err != nil || res.Recorded != 0 || res.Duplicates != 1 {
			t.Errorf("繰り返し %s %s: %+v %v", f.Kind, f.CIState, res, err)
		}
	}
	if n := e.vcsRows(e.issue.Row.ID); n != 6 {
		t.Errorf("行: %d", n)
	}
	v, err := e.s.GetIssueVCS(e.ctx, e.editor, e.demo.Slug, e.issue.Item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.CI == nil || v.CI.State != store.VCSCISuccess || len(v.PRs) != 1 || v.PRs[0].State != "open" {
		t.Errorf("要約: %+v %+v", v.CI, v.PRs)
	}
}

// ci_detail が JSON の null の PR とマージの事実は detail 無しとして受ける（Go の nil の RawMessage は null で送られる）。
// 中身のある detail を PR に付けたら拒む（対照）。
func TestVCSFactsNullDetail(t *testing.T) {
	e := newVCSEnv(t)
	f := prFact("claude/"+strings.ToLower(e.issue.Item.ID), 50)
	f.CIDetail = json.RawMessage("null")
	m := VCSFact{Kind: store.VCSKindMerge, Host: "github.com", Repo: "acme/app", MergeSHA: "abcdef9", Source: store.VCSSourceGit, Issue: e.issue.Item.ID, CIDetail: json.RawMessage(" null ")}
	if res, err := e.sendVCS(e.editor, f, m); err != nil || res.Recorded != 2 {
		t.Errorf("null の detail: %+v %v", res, err)
	}
	f.PRNumber, f.CIDetail = 51, json.RawMessage(`[{"name":"x"}]`)
	if _, err := e.sendVCS(e.editor, f); errKind(err) != Invalid {
		t.Errorf("中身のある detail の PR: %v", err)
	}
}

// pr_merged を merge_sha 無しで送った後に、同じ PR の pr_merged を merge_sha つきで送ると別の行になり、要約にマージの SHA が出る。
// 同じ merge_sha の 3 回目は行を足さない（同じテストの対照）。
func TestVCSFactsMergedSHAArrivesLater(t *testing.T) {
	e := newVCSEnv(t)
	branch := "claude/" + strings.ToLower(e.issue.Item.ID)
	merged := func(sha string) VCSFact {
		e.clock = e.clock.Add(time.Minute)
		f := prFact(branch, 60)
		f.Kind, f.MergeSHA = store.VCSKindPRMerged, sha
		return f
	}
	if res, err := e.sendVCS(e.editor, merged("")); err != nil || res.Recorded != 1 {
		t.Fatalf("SHA の無いマージ: %+v %v", res, err)
	}
	if res, err := e.sendVCS(e.editor, merged("abcdef0")); err != nil || res.Recorded != 1 || res.Duplicates != 0 {
		t.Errorf("SHA つきのマージが重複として捨てられた: %+v %v", res, err)
	}
	if res, err := e.sendVCS(e.editor, merged("abcdef0")); err != nil || res.Recorded != 0 || res.Duplicates != 1 {
		t.Errorf("同じ SHA の 3 回目: %+v %v", res, err)
	}
	v, err := e.s.GetIssueVCS(e.ctx, e.editor, e.demo.Slug, e.issue.Item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Merge == nil || v.Merge.SHA != "abcdef0" || len(v.PRs) != 1 || v.PRs[0].MergeSHA != "abcdef0" {
		t.Errorf("要約のマージの SHA: %+v %+v", v.Merge, v.PRs)
	}
}

// 500 字を超える題は境い目の語を捨てて切る。切った位置に番号がかかっても、短くなった番号を別の ID として拾わない。
// 境い目より前の ID は拾う（対照）。
func TestVCSTextCutDropsBoundaryWord(t *testing.T) {
	p := store.Project{Prefix: "DEMO", Width: 4}
	re := vcsIDPattern(p)
	// 500 字目が DEMO-00123 の "DEMO-0012" の直後に来る長さ（10 + 480 + 1 + 9 = 500）
	cut, ok := vcsText("DEMO-0002 " + strings.Repeat("あ", maxVCSTextRunes-20) + " DEMO-00123")
	if !ok || !strings.HasSuffix(string([]rune("DEMO-0002 " + strings.Repeat("あ", maxVCSTextRunes-20) + " DEMO-00123")[:maxVCSTextRunes]), "DEMO-0012") {
		t.Fatal("前提が崩れています: 境い目が番号にかからない")
	}
	// 対照: 語を捨てずに 500 字で切っただけなら、境い目の DEMO-0012 を拾ってしまう
	raw := string([]rune("DEMO-0002 " + strings.Repeat("あ", maxVCSTextRunes-20) + " DEMO-00123")[:maxVCSTextRunes])
	if got := strings.Join(vcsIDsIn(re, p, raw), ","); got != "DEMO-0002,DEMO-0012" {
		t.Fatalf("前提が崩れています: 切っただけの題から %q", got)
	}
	if got := strings.Join(vcsIDsIn(re, p, cut), ","); got != "DEMO-0002" {
		t.Errorf("切った題の ID: %q", got)
	}
}
