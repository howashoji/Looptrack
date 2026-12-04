package service

import (
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/store"
)

// 工程の段階の CI・PR・マージの段（材料は issue_vcs_events）のテスト。土台は decisionEnv で、stages.view と vcs.facts を入れる。

const stagesVCSOn = `{"decision":{"requests":true},"stages":{"view":true},"vcs":{"facts":true}}`

// vcsFactFor はイシュー id に明示で結ぶ事実（読んだ時刻は at）。
func vcsFactFor(id, kind, source string, at time.Time) VCSFact {
	return VCSFact{Kind: kind, Host: "github.com", Repo: "acme/app", Source: source, Issue: id, ObservedAt: at}
}

// sendStageFact は事実を 1 件送り、足した行の id を返す。
func (e *decisionEnv) sendStageFact(f VCSFact) int64 {
	e.t.Helper()
	res, err := e.sendVCS(e.editor, f)
	if err != nil || res.Recorded != 1 || len(res.Facts[0].EventIDs) != 1 {
		e.t.Fatalf("事実の送信 %+v: %+v %v", f, res, err)
	}
	return res.Facts[0].EventIDs[0]
}

func ciFact(id, sha, state string, at time.Time) VCSFact {
	f := vcsFactFor(id, store.VCSKindCI, store.VCSSourceGH, at)
	f.HeadSHA, f.CIState = sha, state
	return f
}

// 受け入れ条件 1・4: 最後の head_sha の CI が success なら CI の段を通り、根拠の table は issue_vcs_events で id は行の id と一致する。
// その後に同じイシューの新しい head_sha の CI が failure なら通らない（対照）。読んだ時刻が古い行が後から届いても、
// 最後に CI を記録した head_sha は読んだ時刻で決まる。
func TestStagesCIFromVCSFacts(t *testing.T) {
	e := newDecisionEnv(t, stagesVCSOn)
	it := e.newIssue(CreateInput{Type: "task"})
	base := e.clock
	e.sendStageFact(ciFact(it.Item.ID, "1111111", store.VCSCIPending, base))
	okID := e.sendStageFact(ciFact(it.Item.ID, "1111111", store.VCSCISuccess, base.Add(time.Minute)))
	// 読んだ時刻が古い別の head_sha の失敗（後から届いた）: 最後の head_sha は 1111111 のまま
	e.sendStageFact(ciFact(it.Item.ID, "0000000", store.VCSCIFailure, base.Add(-time.Minute)))

	ci := stageIn(t, e.stages(it), domain.StageCI)
	if !ci.Available || !ci.Passed || len(ci.Evidence) != 1 {
		t.Fatalf("success の後の CI の段: %+v", ci)
	}
	ev := ci.Evidence[0]
	if ev.Table != "issue_vcs_events" || ev.ID != okID || ev.Source != store.VCSSourceGH || ev.Via != "cli" || !ev.At.Equal(base.Add(time.Minute)) {
		t.Errorf("CI の根拠: %+v（行の id %d）", ev, okID)
	}
	var table string
	var rowIssue int64
	if err := e.admin.QueryRowContext(e.ctx, "SELECT 'issue_vcs_events', issue_id FROM issue_vcs_events WHERE id = ?", ev.ID).Scan(&table, &rowIssue); err != nil || rowIssue != it.Row.ID {
		t.Errorf("根拠の id の行: %d %v", rowIssue, err)
	}

	// 対照: 新しい head_sha の CI が failure なら通らない
	e.sendStageFact(ciFact(it.Item.ID, "2222222", store.VCSCIFailure, base.Add(2*time.Minute)))
	ci = stageIn(t, e.stages(it), domain.StageCI)
	if !ci.Available || ci.Passed || len(ci.Evidence) != 0 {
		t.Errorf("新しい head_sha の failure の後の CI の段: %+v", ci)
	}
	// その head_sha の CI が後で success になれば、また通る
	againID := e.sendStageFact(ciFact(it.Item.ID, "2222222", store.VCSCISuccess, base.Add(3*time.Minute)))
	ci = stageIn(t, e.stages(it), domain.StageCI)
	if !ci.Passed || len(ci.Evidence) != 1 || ci.Evidence[0].ID != againID {
		t.Errorf("同じ head_sha の success の後の CI の段: %+v", ci)
	}
}

// 受け入れ条件 2・4: pr_open の行がある機能の型のイシューは PR の段を通り、根拠は issue_vcs_events の行。bug の型には PR の段が無い
// （同じ事実を結んでも段が増えない。CI とマージの段はある）。
func TestStagesPRFromVCSFacts(t *testing.T) {
	e := newDecisionEnv(t, stagesVCSOn)
	feat := e.newIssue(CreateInput{Type: "task"})
	pr := vcsFactFor(feat.Item.ID, store.VCSKindPROpen, store.VCSSourceGH, e.clock)
	pr.PRNumber = 12
	id := e.sendStageFact(pr)
	st := e.stages(feat)
	if st.Flow != domain.FlowFeature {
		t.Fatalf("工程の型: %s", st.Flow)
	}
	got := stageIn(t, st, domain.StagePR)
	if !got.Available || !got.Passed || len(got.Evidence) != 1 || got.Evidence[0].Table != "issue_vcs_events" || got.Evidence[0].ID != id {
		t.Errorf("機能の型の PR の段: %+v（行の id %d）", got, id)
	}
	// PR を開いただけではマージの段は通らない（対照）
	if m := stageIn(t, st, domain.StageMerge); !m.Available || m.Passed {
		t.Errorf("pr_open だけのマージの段: %+v", m)
	}

	bug := e.redIssue(e.demo, "bug", redBody)
	bpr := vcsFactFor(bug.Item.ID, store.VCSKindPROpen, store.VCSSourceGH, e.clock)
	bpr.PRNumber = 13
	e.sendStageFact(bpr)
	bst := e.stages(bug)
	if bst.Flow != domain.FlowBug {
		t.Fatalf("bug の工程の型: %s", bst.Flow)
	}
	keys := map[string]bool{}
	for _, s := range bst.Stages {
		keys[s.Key] = true
	}
	if keys[domain.StagePR] || !keys[domain.StageCI] || !keys[domain.StageMerge] {
		t.Errorf("bug の段: %+v", bst.Stages)
	}
}

// 受け入れ条件 3・4: source が git の merge の行だけがあるイシューはマージの段を通り、根拠に source が git で出る。
// pr_merged の行も数える（根拠は行の id の順）。
func TestStagesMergeFromGitFact(t *testing.T) {
	e := newDecisionEnv(t, stagesVCSOn)
	it := e.newIssue(CreateInput{Type: "task"})
	m := vcsFactFor(it.Item.ID, store.VCSKindMerge, store.VCSSourceGit, e.clock)
	m.MergeSHA = "abcdef1"
	id := e.sendStageFact(m)
	st := e.stages(it)
	got := stageIn(t, st, domain.StageMerge)
	if !got.Available || !got.Passed || len(got.Evidence) != 1 {
		t.Fatalf("git の merge だけのマージの段: %+v", got)
	}
	if ev := got.Evidence[0]; ev.Table != "issue_vcs_events" || ev.ID != id || ev.Source != store.VCSSourceGit {
		t.Errorf("マージの根拠: %+v（行の id %d）", ev, id)
	}
	// merge は PR の段の根拠にならない（対照）
	if p := stageIn(t, st, domain.StagePR); p.Passed {
		t.Errorf("merge だけの PR の段: %+v", p)
	}
	pm := vcsFactFor(it.Item.ID, store.VCSKindPRMerged, store.VCSSourceGH, e.clock.Add(time.Minute))
	pm.PRNumber, pm.MergeSHA = 14, "abcdef2"
	id2 := e.sendStageFact(pm)
	st = e.stages(it)
	got = stageIn(t, st, domain.StageMerge)
	if len(got.Evidence) != 2 || got.Evidence[0].ID != id || got.Evidence[1].ID != id2 || got.Evidence[1].Source != store.VCSSourceGH {
		t.Errorf("pr_merged を足した後のマージの根拠: %+v", got.Evidence)
	}
	if p := stageIn(t, st, domain.StagePR); !p.Passed || len(p.Evidence) != 1 || p.Evidence[0].ID != id2 {
		t.Errorf("pr_merged の PR の段: %+v", p)
	}
}

// 受け入れ条件 5: vcs.facts が切のプロジェクトでは、事実の行があっても CI・PR・マージの段は available が false で根拠が空のまま。
// 同じプロジェクトで入れると同じ行から段を通る（対照）。
func TestStagesVCSOffKeepsUnavailable(t *testing.T) {
	e := newDecisionEnv(t, stagesVCSOn)
	it := e.newIssue(CreateInput{Type: "task"})
	e.sendStageFact(ciFact(it.Item.ID, "1111111", store.VCSCISuccess, e.clock))
	pr := vcsFactFor(it.Item.ID, store.VCSKindPRMerged, store.VCSSourceGH, e.clock)
	pr.PRNumber, pr.MergeSHA = 3, "abcdef3"
	e.sendStageFact(pr)

	check := func(wantOn bool) {
		t.Helper()
		st := e.stages(it)
		n := 0
		for _, s := range st.Stages {
			switch s.Key {
			case domain.StageCI, domain.StagePR, domain.StageMerge:
				n++
				if wantOn && (!s.Available || !s.Passed || len(s.Evidence) == 0) {
					t.Errorf("入の %s: %+v", s.Key, s)
				}
				if !wantOn && (s.Available || s.Passed || s.Evidence == nil || len(s.Evidence) != 0) {
					t.Errorf("切の %s: %+v", s.Key, s)
				}
			}
		}
		if n != 3 {
			t.Errorf("CI・PR・マージの段の数: %d", n)
		}
	}
	if _, err := e.s.SetStatus(e.ctx, e.editor, e.demo, it.Row.ID, "In Progress", "", ""); err != nil {
		t.Fatal(err)
	}
	check(true)
	// 切にする（行は追記専用なので残る）
	e.setRules(`{"decision":{"requests":true},"stages":{"view":true}}`)
	if e.vcsRows(it.Row.ID) != 2 {
		t.Fatalf("前提が崩れています: 事実の行が残っていない")
	}
	check(false)
	// 一覧の読み出しも同じ
	list, err := e.s.ListInProgressStages(e.ctx, e.viewer, e.demo.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Issue != it.Item.ID {
		t.Fatalf("前提が崩れています: 一覧 %+v", list)
	}
	for _, l := range list {
		for _, s := range l.Stages {
			if (s.Key == domain.StageCI || s.Key == domain.StagePR || s.Key == domain.StageMerge) && s.Available {
				t.Errorf("切の一覧の %s %s: %+v", l.Issue, s.Key, s)
			}
		}
	}
}
