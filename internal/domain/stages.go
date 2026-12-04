package domain

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// 工程の段階。イシューごとの段階は書き込む欄を持たず、読む時点で既にある記録（証跡）から導く。
// 書き込む経路が無いので、AI が段を「通った」にすることはできない。判定の規則はこのファイルの 1 か所に置き、
// 材料（ID つきの記録の一覧）は store が読み、service が集めて渡す。ここは DB を読まない。

// 工程の型。
const (
	FlowBug          = "bug"
	FlowFeature      = "feature"
	FlowDocs         = "docs"
	FlowIrreversible = "irreversible"
)

// 工程の型をどこから決めたか（FlowOf の 2 つ目の戻り値）。
const (
	FlowSourceType  = "type"
	FlowSourceLabel = "label"
)

// FlowLabelPrefix は工程の型を上書きするラベルの接頭辞（flow:bug など）。
const FlowLabelPrefix = "flow:"

// 段のキー。
const (
	StageSolution  = "solution"
	StageDesign    = "design"
	StagePlan      = "plan"
	StageRed       = "red"
	StageImplement = "implement"
	StageFix       = "fix"
	StageGreen     = "green"
	StageCheck     = "check"
	StageConfirm   = "confirm"
	StageExecute   = "execute"
	StageCI        = "ci"
	StagePR        = "pr"
	StageMerge     = "merge"
)

// FlowStages は工程の型ごとの段の並び（左から順に通る）。
var FlowStages = map[string][]string{
	FlowBug:          {StageRed, StageFix, StageGreen, StageCI, StageMerge},
	FlowFeature:      {StageSolution, StageDesign, StageRed, StageImplement, StageGreen, StageCI, StagePR, StageMerge},
	FlowDocs:         {StageImplement, StageCheck, StageMerge},
	FlowIrreversible: {StagePlan, StageExecute, StageConfirm},
}

// FlowTypes は工程の型に書ける値（ラベルの上書きで受ける値。並びは表示の順）。
var FlowTypes = []string{FlowBug, FlowFeature, FlowDocs, FlowIrreversible}

// defaultFlowOfType はイシューの型から決める既定の工程の型。test を bug に置くのは、赤先の既定の対象が bug と test だから
// （DefaultRedFirstTypes）。取り返しのつかない操作はどの型にも当てず、ラベルで選ぶ。epic は束ねなので段を持たない（表に無い）。
var defaultFlowOfType = map[string]string{
	"bug":         FlowBug,
	"test":        FlowBug,
	"requirement": FlowFeature,
	"task":        FlowFeature,
	"design":      FlowDocs,
}

// FlowOf はイシューの型とラベルから工程の型と、その決め方（FlowSourceType か FlowSourceLabel）を返す。
// ラベル flow:<型> があれば既定より優先する（複数あればラベルの並びで先のもの）。epic はラベルに関わらず段を持たず、
// 空の型を返す（束ねのイシューに段を付けると、子の段と二重に数えるため）。型の表に無い型も空を返す。
func FlowOf(issueType string, labels []string) (flow, source string) {
	if issueType == "epic" {
		return "", FlowSourceType
	}
	for _, l := range labels {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), FlowLabelPrefix); ok && slices.Contains(FlowTypes, v) {
			return v, FlowSourceLabel
		}
	}
	return defaultFlowOfType[issueType], FlowSourceType
}

// 根拠の表の名前。
const (
	StageTableDecisionEvents = "decision_request_events"
	StageTableIssueEvents    = "issue_events"
	StageTableTimelineEvents = "timeline_events"
	StageTableVCSEvents      = "issue_vcs_events"
)

// StageEvidence は段を通った根拠 1 件（表の名前と行の ID の組。ID の空間は表ごとに別なので、組で返す）。
type StageEvidence struct {
	Table string
	ID    int64
	At    time.Time
	Via   string
	// SelfReported は根拠が MCP の自己申告の verify（経路 mcp か detail の印）であること
	SelfReported bool
	// Source は PR・CI・マージの事実の出どころ（gh / git / manual。ほかの表の根拠では空）
	Source string
}

// StageDecision は判断の依頼 1 件と、その出来事（回答か取り下げ）の材料。出来事の無い依頼（待ち・期限切れ）は渡さなくてよい
// （渡しても数えない。期限切れは回答の行を作らないので、承認にも回答にも数えない）。
type StageDecision struct {
	// Own は対象のイシュー自身の依頼か（false は対象を traces で指す design のイシューの依頼。承認にだけ数える）
	Own   bool
	Kind  string // decision / approval
	Stage string // 空 / solution / design / plan
	// ApproveChoice は承認に当たる選択肢の番号（HasApproveChoice が false なら無い）
	ApproveChoice    int64
	HasApproveChoice bool
	// 以下は出来事の行（decision_request_events）
	EventID   int64
	Action    string // answer / withdraw
	Choice    int64
	HasChoice bool
	Via       string
	At        time.Time
}

// StageVerify は verify か verify_red の記録 1 件（issue_events の行）。古い順に並べて渡す。
type StageVerify struct {
	EventID      int64
	Red          bool // kind verify_red（着手時の赤）
	At           time.Time
	Via          string
	OK           bool
	Statuses     []string // コマンドごとの結果
	Attachments  int      // detail.attachments の件数
	SelfReported bool     // detail.self_reported
}

// StageCommit はイシューに結んだコミット 1 件（timeline_events の行。結び方は CommitsInSpans）。
type StageCommit struct {
	EventID int64
	UserID  int64
	Session string
	SHA     string
	Via     string
	At      time.Time
}

// PR・CI・マージの事実の種類（issue_vcs_events.kind と同じ値）と CI の成功。
const (
	VCSKindPROpen   = "pr_open"
	VCSKindPRMerged = "pr_merged"
	VCSKindCI       = "ci"
	VCSKindMerge    = "merge"
	VCSCISuccess    = "success"
)

// StageVCSFact はイシューに結んだ PR・CI・マージの事実 1 件（issue_vcs_events の行）。
type StageVCSFact struct {
	EventID    int64
	Kind       string
	HeadSHA    string
	CIState    string
	Source     string
	Via        string
	ObservedAt time.Time
}

// StageMaterial は 1 件のイシューの段を判定する材料。Decisions はそのイシューと、それを traces で指す design のイシューの依頼。
// VCSEnabled はプロジェクト別ルール vcs.facts が入か（切なら CI・PR・マージの段は証跡の源が無いものとして扱う）。
type StageMaterial struct {
	Decisions  []StageDecision
	Verifies   []StageVerify
	Commits    []StageCommit
	VCSEnabled bool
	VCS        []StageVCSFact
}

// StageResult は段 1 つの判定。Available が false の段は証跡の源が無く、Passed は false・Evidence は空になる。
type StageResult struct {
	Key       string
	Passed    bool
	Available bool
	Evidence  []StageEvidence
}

// StageReport は 1 件のイシューの段階。Current は順に見て最初に通っていない段、Reached は通った段のうち最も後ろの段
// （どちらも無ければ空）。工程の型が空（epic など）なら Stages も空。
type StageReport struct {
	Flow       string
	FlowSource string
	Current    string
	Reached    string
	Stages     []StageResult
}

// unavailableStages は証跡の源がまだ無い段（実行は源が無いので出せない）。
var unavailableStages = map[string]bool{StageExecute: true}

// vcsStages は PR・CI・マージの事実を源にする段。vcs.facts が切のプロジェクトでは証跡の源が無い。
var vcsStages = map[string]bool{StageCI: true, StagePR: true, StageMerge: true}

func stageAvailable(key string, m StageMaterial) bool {
	if vcsStages[key] {
		return m.VCSEnabled
	}
	return !unavailableStages[key]
}

// DeriveStages は工程の型と材料から段階を導く。
func DeriveStages(flow, source string, m StageMaterial) StageReport {
	rep := StageReport{Flow: flow, FlowSource: source, Stages: []StageResult{}}
	for _, key := range FlowStages[flow] {
		res := StageResult{Key: key, Available: stageAvailable(key, m), Evidence: []StageEvidence{}}
		if res.Available {
			res.Evidence = stageEvidence(key, m)
			res.Passed = len(res.Evidence) > 0
		}
		if res.Passed {
			rep.Reached = key
		} else if rep.Current == "" {
			rep.Current = key
		}
		rep.Stages = append(rep.Stages, res)
	}
	return rep
}

func stageEvidence(key string, m StageMaterial) []StageEvidence {
	switch key {
	case StageSolution:
		return solutionEvidence(m.Decisions)
	case StageDesign, StagePlan:
		return approvalEvidence(key, m.Decisions)
	case StageRed:
		return redEvidence(m.Verifies)
	case StageImplement, StageFix:
		out := []StageEvidence{}
		for _, c := range m.Commits {
			out = append(out, StageEvidence{Table: StageTableTimelineEvents, ID: c.EventID, At: c.At, Via: c.Via})
		}
		return out
	case StageGreen, StageCheck, StageConfirm:
		return greenEvidence(m.Verifies)
	case StageCI:
		return ciEvidence(m.VCS)
	case StagePR:
		return vcsKindEvidence(m.VCS, VCSKindPROpen, VCSKindPRMerged)
	case StageMerge:
		return vcsKindEvidence(m.VCS, VCSKindPRMerged, VCSKindMerge)
	}
	return []StageEvidence{}
}

// answeredByPerson は人の経路（Web の画面か、質問のツールの答えを hook が送った prompt）の回答か。回答はこの 2 つの経路だけが
// 受け付けるので、ほかの経路の行は数えない（材料の取り違えへの守り）。
func answeredByPerson(d StageDecision) bool {
	return d.EventID != 0 && d.Action == DecisionActionAnswer && (d.Via == "web" || d.Via == "prompt")
}

// solutionEvidence は解決案の段: 対象のイシュー自身の kind decision の依頼への回答（どの選択肢でもよい。段の印は問わない）と、
// 段が solution の kind approval の依頼に承認の選択肢が回答されたもの（承認の数え方は approvalEvidence と同じ。
// どちらも対象のイシュー自身の依頼だけを数える。traces で指す design のイシューから数えるのは設計・計画の承認だけ）。
func solutionEvidence(ds []StageDecision) []StageEvidence {
	out := []StageEvidence{}
	for _, d := range ds {
		if d.Own && d.Kind == DecisionKindDecision && answeredByPerson(d) {
			out = append(out, StageEvidence{Table: StageTableDecisionEvents, ID: d.EventID, At: d.At, Via: d.Via})
		}
	}
	own := slices.DeleteFunc(slices.Clone(ds), func(d StageDecision) bool { return !d.Own })
	out = append(out, approvalEvidence(DecisionStageSolution, own)...)
	slices.SortFunc(out, func(a, b StageEvidence) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// approvalEvidence は設計・計画の段: kind approval で段がその段の依頼に、承認に当たる選択肢が回答されたもの。
// kind decision の依頼にも段を付けられるが、承認の選択肢を持たないので数えない。根拠は出来事の ID の順に並べる（材料はイシューの順に来る）。
func approvalEvidence(stage string, ds []StageDecision) []StageEvidence {
	out := []StageEvidence{}
	for _, d := range ds {
		if d.Kind != DecisionKindApproval || d.Stage != stage || !answeredByPerson(d) {
			continue
		}
		if d.HasChoice && d.HasApproveChoice && d.Choice == d.ApproveChoice {
			out = append(out, StageEvidence{Table: StageTableDecisionEvents, ID: d.EventID, At: d.At, Via: d.Via})
		}
	}
	slices.SortFunc(out, func(a, b StageEvidence) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func verifyEvidence(v StageVerify) StageEvidence {
	return StageEvidence{Table: StageTableIssueEvents, ID: v.EventID, At: v.At, Via: v.Via, SelfReported: v.SelfReported || v.Via == "mcp"}
}

// redEvidence は赤の段: verify_red の記録に fail か timeout の結果がある（RedStatus）。過去の 1 件があれば通ったままにする。
func redEvidence(vs []StageVerify) []StageEvidence {
	out := []StageEvidence{}
	for _, v := range vs {
		if v.Red && slices.ContainsFunc(v.Statuses, RedStatus) {
			out = append(out, verifyEvidence(v))
		}
	}
	return out
}

// greenEvidence は緑・検査・確認の段: 直近の verify（verify_red は混ぜない）が成功で、エビデンスの添付がある。
// 直近の 1 件だけを見るので、後の失敗で外れる（verify.require_on_close と同じ読み方）。
func greenEvidence(vs []StageVerify) []StageEvidence {
	for i := len(vs) - 1; i >= 0; i-- {
		if vs[i].Red {
			continue
		}
		if vs[i].OK && vs[i].Attachments > 0 {
			return []StageEvidence{verifyEvidence(vs[i])}
		}
		break
	}
	return []StageEvidence{}
}

func vcsEvidence(f StageVCSFact) StageEvidence {
	return StageEvidence{Table: StageTableVCSEvents, ID: f.EventID, At: f.ObservedAt, Via: f.Via, Source: f.Source}
}

// vcsLater は事実 a が b より新しいか（読んだ時刻で比べ、同じなら足した順で後のもの）。
func vcsLater(a, b StageVCSFact) bool {
	if !a.ObservedAt.Equal(b.ObservedAt) {
		return a.ObservedAt.After(b.ObservedAt)
	}
	return a.EventID > b.EventID
}

// ciEvidence は CI の段: 最後に CI を記録した head_sha の、最新の CI の行が success なら、その 1 行を根拠にする。
// 「最後に CI を記録した head_sha の最新の行」は CI の行全体で最も新しい行と同じ行になるので、それを 1 回で探す。
// 緑の段と同じく直近の 1 件で読むので、新しい head_sha の CI が失敗すれば外れる。マージの SHA の CI は求めない。
func ciEvidence(fs []StageVCSFact) []StageEvidence {
	var last *StageVCSFact
	for i := range fs {
		if fs[i].Kind == VCSKindCI && (last == nil || vcsLater(fs[i], *last)) {
			last = &fs[i]
		}
	}
	if last == nil || last.CIState != VCSCISuccess {
		return []StageEvidence{}
	}
	return []StageEvidence{vcsEvidence(*last)}
}

// vcsKindEvidence は PR・マージの段: 種類が kinds のどれかの行を全部根拠にする（出どころは問わず、根拠に source を付ける）。
// 並びは行の ID の順。
func vcsKindEvidence(fs []StageVCSFact, kinds ...string) []StageEvidence {
	out := []StageEvidence{}
	for _, f := range fs {
		if slices.Contains(kinds, f.Kind) {
			out = append(out, vcsEvidence(f))
		}
	}
	slices.SortFunc(out, func(a, b StageEvidence) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// InProgressTransition は In Progress の出入りに関わる出来事 1 件（issue_events の status か、起票時の状態を持つ create）。
type InProgressTransition struct {
	EventID   int64
	IssueID   int64
	At        time.Time
	ToStatus  string // status の出来事の to、create の出来事の status
	UserID    int64
	SessionID string // issue_events.session_id（記録したままの値）
	// LinkedSessionID は MCP の操作を後から会話に結んだ値（issue_event_sessions。無ければ空）
	LinkedSessionID string
}

// InProgressSpan はイシューを 1 つのセッションが In Progress にしていた区間。To がゼロなら今も続いている。
// 区間は [From, To) で、着手の出来事の時刻を含み、In Progress を出た出来事の時刻を含まない。
type InProgressSpan struct {
	IssueID         int64
	StartEventID    int64
	UserID          int64
	SessionID       string
	LinkedSessionID string
	From            time.Time
	To              time.Time
}

// InProgressSpans は出来事（イシューごとに古い順。複数のイシューが混ざっていてよい）から着手の区間を組み立てる。
// In Progress にした出来事で区間が始まり、In Progress 以外にした出来事で終わる。In Progress のまま別の出来事で
// In Progress にし直したとき（別のセッションが引き取ったなど）は、そこで前の区間を閉じて新しい区間を始める。
func InProgressSpans(ts []InProgressTransition) []InProgressSpan {
	open := map[int64]int{} // イシューごとの開いている区間の添字
	var out []InProgressSpan
	for _, t := range ts {
		if i, ok := open[t.IssueID]; ok {
			out[i].To = t.At
			delete(open, t.IssueID)
		}
		if t.ToStatus == "In Progress" {
			open[t.IssueID] = len(out)
			out = append(out, InProgressSpan{IssueID: t.IssueID, StartEventID: t.EventID, UserID: t.UserID, SessionID: t.SessionID,
				LinkedSessionID: t.LinkedSessionID, From: t.At})
		}
	}
	return out
}

// Covers は、利用者 userID のセッション session が時刻 at にこの区間の着手者だったか。セッションは記録したままの値か、
// MCP の着手を会話に結んだ値のどちらかで当たる（在席の着手中のイシューと同じ判定）。利用者も同じであることを求める
// （セッション ID はクライアントが名乗る値なので、他人の着手に自分のコミットを結ばせないため）。
func (s InProgressSpan) Covers(userID int64, session string, at time.Time) bool {
	if session == "" || userID != s.UserID || (session != s.SessionID && session != s.LinkedSessionID) {
		return false
	}
	return !at.Before(s.From) && (s.To.IsZero() || at.Before(s.To))
}

// CommitsInSpans はコミットのうち、どれかの区間の着手者が送ったものを返す（並びは commits の順。重ねて返さない）。
func CommitsInSpans(spans []InProgressSpan, commits []StageCommit) []StageCommit {
	out := []StageCommit{}
	for _, c := range commits {
		if slices.ContainsFunc(spans, func(s InProgressSpan) bool { return s.Covers(c.UserID, c.Session, c.At) }) {
			out = append(out, c)
		}
	}
	return out
}

// ApprovalSources は、対象のイシュー target の設計・計画の承認を数える元のイシューの ID を返す（target 自身と、
// target を traces で指す design のイシュー。設計を別のイシューに置く運用でも数えるため）。並びは target の後に issues の順。
// ID は大文字と小文字を区別せずに比べる。
func ApprovalSources(target string, issues []Issue) []string {
	out := []string{target}
	for _, it := range issues {
		if it.Type != "design" || strings.EqualFold(it.ID, target) {
			continue
		}
		if slices.ContainsFunc(it.Traces, func(t string) bool { return strings.EqualFold(strings.TrimSpace(t), target) }) {
			out = append(out, it.ID)
		}
	}
	return out
}
