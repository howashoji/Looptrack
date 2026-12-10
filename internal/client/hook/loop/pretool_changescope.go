package loop

// pre-tool-scope-guard の変更範囲の確認: このセッションが着手中のイシューの本文の「## 変更範囲」節（next と summary の
// change_scope）を手元の写し（hookstate）で読み、範囲の外のファイルを Edit・Write で編集する前に利用者に確認する（ask）。
//
//   - 判定の対象は着手中のイシューのうち、ファイルが入っている作業ツリーのブランチ名に ID があるもの（scopeCandidates）。
//     ブランチ名に着手中の ID が無ければ着手中の全件を対象にする。サブエージェントの hook はセッション ID が親と同じで、
//     写しには親の着手中のイシューが並ぶので、worktree の担当をブランチのイシューだけで判定するため
//   - 対象のどれか 1 件の「触らない」に当たれば確認する（別のイシューの「触る」に当たっていても確認する）
//   - それ以外は、どれかの「触る」に当たるか、「触る」が空のイシューがあれば通す。どれにも当たらなければ確認する
//   - 着手中が 0 件か、節の無いイシューが 1 件でもあれば何も確認しない（範囲を決めていない作業を止めない）
//   - 写しが古い（無い・着手中のものか本文が変わった印より古い・書いてから hookstate.ScopeMaxAge より経った）ときは summary を取り直す。取り直しに失敗したら時刻を残し、
//     60 秒は取り直さずに古い写しで判定する。写しも無くサーバにも届かなければ何も出さずに通す
//   - 引き継ぎ・記憶のファイルと looptrack 自身の状態の置き場は確認しない（changeScopeExempt）
//
// 見るのは Edit・Write の種類のツールだけで、Bash での書き込みは見ない。基準は、ファイルが入っている作業ツリーの最上位。

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/cli"
	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

const (
	// changeScopeRefreshLimit は写しを取り直す summary の打ち切り（hook の持ち時間 5 秒の中で、判定の時間を残す）
	changeScopeRefreshLimit = 2500 * time.Millisecond
	// changeScopeMinRefresh は取り直しに使える時間の下限（これより短ければ取り直さない）
	changeScopeMinRefresh = 500 * time.Millisecond
)

// changeScopeVerdict は変更範囲の確認（ok が true なら res を返す）。p はファイルの絶対パス、r はプロジェクトのルート。
func changeScopeVerdict(ctx context.Context, ev hookio.Event, e *Env, r, p string) (hookio.Result, bool) {
	if ev.Tool == nil || (ev.Tool.Kind != hookio.KindEdit && ev.Tool.Kind != hookio.KindWrite) || rawSessionID(ev) == "" {
		return hookio.Result{}, false
	}
	vars := clientenv.FromFunc(func(k string) string { return e.env(k) })
	base, project := vars.Value(clientenv.APIURL), vars.Value(clientenv.Project)
	if usagesnap.ProjectKey(base, project) == "" || usagesnap.StateDir(vars) == "" {
		return hookio.Result{}, false // 写しの置き場が決まらない（写しは書かれず、読みもしない）
	}
	p, r = realpath(p), realpath(r)
	top, ok := changeScopeBase(r, p)
	if !ok || changeScopeExempt(ev, e, r, top, p) {
		return hookio.Result{}, false
	}
	sid := digestSessionID(ev, e)
	if sid == "" {
		return hookio.Result{}, false
	}
	sc, have := changeScopeCopy(ctx, ev, e, vars, r, sid, false)
	if !have || len(sc.Issues) == 0 {
		return hookio.Result{}, false
	}
	// ブランチは照合の基準の作業ツリー（top）から読む。プロジェクトの下に置いた別の clone（共通の git ディレクトリが違う）の
	// ブランチ名では絞らない（changeScopeBase はその clone を基準にせずルートに戻す）
	branch := gitBranch(top)
	if res, ok := gateVerdict(ctx, ev, e, vars, r, sid, sc, branch, top, p); ok {
		return res, true
	}
	cands, _ := scopeCandidates(sc.Issues, branch)
	for _, it := range cands {
		if it.ChangeScope == nil {
			return hookio.Result{}, false // 範囲を決めていない着手中のイシューがある
		}
	}
	rel := relpath(p, top)
	fold := runtime.GOOS == "darwin" || runtime.GOOS == "windows"
	lang := e.lang()
	for _, it := range cands {
		for _, pat := range it.ChangeScope.Avoid {
			if domain.MatchScope(pat, rel, fold) {
				return hookio.Result{Ask: i18n.T(lang, "loop.changescope.ask.avoid", "path", rel, "id", it.ID, "pattern", pat),
					Kind: "change-scope: avoid"}, true
			}
		}
	}
	var ranges []string
	for _, it := range cands {
		if len(it.ChangeScope.Touch) == 0 {
			return hookio.Result{}, false // 触らないものだけを決めたイシュー（触ってよい範囲は決めていない）
		}
		for _, pat := range it.ChangeScope.Touch {
			if domain.MatchScope(pat, rel, fold) {
				return hookio.Result{}, false
			}
		}
		ranges = append(ranges, it.ID+": "+strings.Join(it.ChangeScope.Touch, ", "))
	}
	return hookio.Result{Ask: i18n.T(lang, "loop.changescope.ask.outside", "path", rel, "ranges", strings.Join(ranges, " / ")),
		Kind: "change-scope: outside"}, true
}

// changeScopeBase は照合の基準（ファイルが入っている作業ツリーの最上位）。プロジェクトの外なら ok が false。
// projectBase はルートの下にあるファイルの基準をルートにするので、ルートの下に置いた別の作業ツリー
// （.claude/worktrees/<名前> など）のファイルは、その作業ツリーの最上位に替える。
func changeScopeBase(r, p string) (string, bool) {
	base, ok := projectBase(r, p)
	if !ok {
		return "", false
	}
	if top := gitTop(filepath.Dir(p)); top != "" {
		if t := realpath(top); t != base && under(t, base) && under(p, t) && gitCommonDir(t) == gitCommonDir(base) {
			return t, true
		}
	}
	return base, true
}

// changeScopeExempt は変更範囲の確認から外すファイル。外す範囲はここ 1 か所で決める。
//   - 引き継ぎのファイル（handoffTargets・handoffFile）と記憶の置き場（memoriesDir の下。MEMORY.md もその中だけ）
//   - looptrack 自身の状態の置き場: 完了のマーカー・差し戻しの記録・タスクモードの記録・文脈の警告の状態・
//     .looptrack-freshness・本文の作業コピー（cli.WorkDir。ルートと、ファイルが入っている作業ツリーの両方）・
//     LOOPTRACK_LOOP_STATE_DIR を明示したときはその下
//
// それ以外の .claude/・.codex/ の下（settings.json・hook のスクリプトなど）は確認の対象にする。
func changeScopeExempt(ev hookio.Event, e *Env, r, top, p string) bool {
	targets := append(handoffTargets(ev, e, handoffBackend(e), r), handoffFile(ev, e))
	for _, h := range targets {
		if h != "" && realpath(h) == p {
			return true
		}
	}
	state := stateDir(ev, e)
	noSess := hookio.Event{}
	dirs := []string{
		memoriesDir(ev, e, ""),
		filepath.Dir(pendingPath(ev, state)), pendingPath(noSess, state),
		filepath.Dir(blockedPath(ev, state)), blockedPath(noSess, state),
		filepath.Dir(taskMarker(ev, state)), taskMarker(noSess, state),
		sessionScopeDir(ev, e),
		filepath.Dir(HookLogPath(ev, e.env, e.Getwd)),
		cli.WorkDir(r), cli.WorkDir(top),
	}
	if d := e.env("LOOPTRACK_LOOP_STATE_DIR"); d != "" && under(p, realpath(e.abs(d))) {
		return true // 明示した状態の置き場は looptrack だけのもの
	}
	for _, d := range dirs {
		// 既定の状態の置き場（<ルート>/.claude）そのものは外さない（settings.json などが並ぶ）
		if d != "" && d != state && under(p, realpath(d)) {
			return true
		}
	}
	return false
}

// changeScopeCopy はこのセッションの写し。古ければ summary を取り直す（直近 60 秒に失敗していれば取り直さない）。
// 取り直しに失敗したら時刻を残して古い写しを使う。写しが無ければ have が false。
// force が true なら、古くない写しでも取り直す（承認を待つ印が回答の後も残らないように。gateVerdict）。
func changeScopeCopy(ctx context.Context, ev hookio.Event, e *Env, vars clientenv.Env, r, sid string, force bool) (hookstate.Scope, bool) {
	sc, have := hookstate.SessionScope(vars, sid)
	now := time.Now()
	if (!force && !hookstate.Stale(vars, sid)) || hookstate.RecentFailure(vars, now) {
		return sc, have
	}
	limit := changeScopeRefreshLimit
	if dl, ok := ctx.Deadline(); ok {
		limit = min(limit, time.Until(dl)-time.Second)
	}
	if limit < changeScopeMinRefresh {
		return sc, have
	}
	doc, _, _ := fetchSummary(ctx, ev, e, r, sid, limit)
	if doc == nil {
		hookstate.RecordRefreshFailure(vars, now)
		return sc, have
	}
	// 子プロセスの CLI も写しを書くが、古い CLI は書かないので、ここでも応答から書き、書いた写しを読み直す
	// （応答の読み方は hookstate.ScopeFromSummary の 1 か所）
	b, err := json.Marshal(doc)
	if err != nil {
		return sc, have
	}
	o, err := jsonorder.DecodeObject(b)
	if err != nil {
		return sc, have
	}
	hookstate.SaveFromSummary(vars, sid, o)
	if fresh, ok := hookstate.SessionScope(vars, sid); ok && !hookstate.Stale(vars, sid) && (!force || !fresh.FetchedAt.Before(now.UTC().Add(-time.Second))) {
		return fresh, true
	}
	// 写しを書けなかった（状態の置き場に書けない）: 取り直した応答をそのまま判定に使う（読み方は同じ関数）
	if fresh, ok := hookstate.ScopeFromSummary(o); ok {
		return fresh, true
	}
	return sc, have
}

// gateRecheckAge は承認を待つ印のある写しを取り直す間隔。回答は Web で付くので、写しの期限（hookstate.ScopeMaxAge）まで
// 止め続けないよう、これより古い写しで止める前に summary を取り直す。
var gateRecheckAge = 30 * time.Second

// gateVerdict は工程の型ごとのゲートの承認の前の編集を止める（deny）。判定の対象（scopeCandidates）のどれかに承認を待つ印
// （summary の gate_pending）があれば止める。変更範囲の節の有無には関わらない。印のある写しが gateRecheckAge より
// 古ければ取り直してから判定する（取り直せなければ写しのまま止める。最後の判定は Done の遷移のゲートが行う）。
//
// ブランチ名で絞れず、対象が 2 件以上でその一部だけが承認を待つときは、止めずに確認する（ask）。どのイシューの編集かを
// hook は決められないので、承認を待たない別のイシューの編集を止めないため。対象の全件が承認を待つなら、どれの編集でも
// 承認の前なので止める。
func gateVerdict(ctx context.Context, ev hookio.Event, e *Env, vars clientenv.Env, r, sid string, sc hookstate.Scope, branch, top, p string) (hookio.Result, bool) {
	judge := func(sc hookstate.Scope) (cands, pending []hookstate.ScopeIssue, narrowed bool) {
		cands, narrowed = scopeCandidates(sc.Issues, branch)
		for _, it := range cands {
			if it.GatePending != nil {
				pending = append(pending, it)
			}
		}
		return cands, pending, narrowed
	}
	cands, pending, narrowed := judge(sc)
	if len(pending) == 0 {
		return hookio.Result{}, false
	}
	if time.Since(sc.FetchedAt) > gateRecheckAge {
		if fresh, ok := changeScopeCopy(ctx, ev, e, vars, r, sid, true); ok {
			if cands, pending, narrowed = judge(fresh); len(pending) == 0 {
				return hookio.Result{}, false
			}
		}
	}
	lang := e.lang()
	rel := relpath(p, top)
	if !narrowed && len(pending) < len(cands) {
		ids := make([]string, 0, len(cands))
		for _, it := range cands {
			ids = append(ids, it.ID)
		}
		waits := make([]string, 0, len(pending))
		for _, it := range pending {
			waits = append(waits, it.ID+" ("+it.GatePending.Flow+" / "+it.GatePending.Stage+")")
		}
		return hookio.Result{Ask: i18n.T(lang, "loop.gate.ask.ambiguous", "path", rel, "ids", strings.Join(ids, ", "),
			"pending", strings.Join(waits, ", ")), Kind: "change-scope: gate-ambiguous"}, true
	}
	it := pending[0]
	return hookio.Result{Deny: i18n.T(lang, "loop.gate.deny.approval", "id", it.ID, "flow", it.GatePending.Flow,
		"stage", it.GatePending.Stage, "path", rel), Kind: "change-scope: gate"}, true
}

// scopeCandidates は判定の対象にする着手中のイシュー。ブランチ名に ID が現れるもの（大小を問わない。前が英数字でなく、
// 後ろが数字でない）があればそれだけを返し、narrowed を true にする。無ければ着手中の全件を返す。
// ブランチ名に着手中でないイシューの ID があっても絞らない（ブランチの名前だけで着手中のイシューの判定を外さないため。
// 外したいなら、そのイシューを In Progress にする）。
func scopeCandidates(issues []hookstate.ScopeIssue, branch string) ([]hookstate.ScopeIssue, bool) {
	if branch == "" {
		return issues, false
	}
	lb := strings.ToLower(branch)
	var out []hookstate.ScopeIssue
	for _, it := range issues {
		if it.ID != "" && branchHasID(lb, strings.ToLower(it.ID)) {
			out = append(out, it)
		}
	}
	if len(out) == 0 {
		return issues, false
	}
	return out, true
}

// branchHasID は小文字にしたブランチ名 b に、小文字にした ID が語として現れるか。
func branchHasID(b, id string) bool {
	alnum := func(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' }
	for i := 0; ; {
		j := strings.Index(b[i:], id)
		if j < 0 {
			return false
		}
		j += i
		end := j + len(id)
		if (j == 0 || !alnum(b[j-1])) && (end == len(b) || !(b[end] >= '0' && b[end] <= '9')) {
			return true
		}
		i = j + 1
	}
}
