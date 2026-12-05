package loop

// post-work-complete-handoff-mark・stop-handoff-freshness（kit/loop/hooks/ の同名の .sh の Go 版）: 引き継ぎ鮮度ガード。
//
// 1 段目（PostToolUse）: 成功した git commit（--dry-run・nothing to commit・引き継ぎのファイルだけのコミットは除く）・
// CLI の close / status <ID> Done|Canceled（--help / -h は除く）・MCP の set_status で Done / Canceled を検知したら、
// <状態>/handoff-pending.d/<session_id> に「時刻<TAB>イベント」を 1 行足して、引き継ぎの更新を促す。
// 2 段目（Stop）: 積まれたマーカーより引き継ぎが古ければ差し戻す。新しければマーカーを畳む。鮮度の判定（LOOPTRACK_LOOP_HANDOFF_BACKEND）は
// file（既定。LOOPTRACK_LOOP_HANDOFF_FILE）・auto-memory（<CLAUDE_CONFIG_DIR か ~/.claude>/projects/<パス>/memory/MEMORY.md）・command（LOOPTRACK_LOOP_HANDOFF_CHECK_CMD を
// bash -c で実行。0 = 新しい / 1 = 古い / それ以外 = 判定できない）・issue（着手中のイシューのセッション要約。handoffdigest.go）・
// server（サーバのプロジェクト記憶。memoryserver.go）。
//
// bash 版との違い: シェルのツールは名前（Bash・bash・run_in_terminal）に加えて種類（hookio.KindBash）でも見分ける。ツールの結果は
// Copilot CLI の camelCase の toolResult も読む。git diff-tree は git を起動する。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// pendingPath はマーカーのパス（session_id が無ければ共有のマーカー）。
func pendingPath(ev hookio.Event, state string) string {
	if sid := sessionFile(ev); sid != "" {
		return filepath.Join(state, "handoff-pending.d", sid)
	}
	return filepath.Join(state, "handoff-pending")
}

// PostWorkCompleteHandoffMark は作業完了のイベントを積む（引き継ぎ鮮度ガードの 1 段目）。
func PostWorkCompleteHandoffMark(ctx context.Context, ev hookio.Event) (hookio.Result, error) {
	e := envFrom(ctx)
	if ev.Tool == nil {
		return hookio.Result{}, nil
	}
	state := stateDir(ev, e)
	ti := toolInput(ev)
	resp := toolResponseText(ev)
	tool := ev.Tool.RawName
	if mcpScopeChange.MatchString(tool) {
		// 着手中のものか本文が変わったかもしれない（pre-tool-scope-guard が次の編集の前に変更範囲の写しを取り直す）
		hookstate.TouchChanged(clientenv.FromFunc(func(k string) string { return e.env(k) }))
	}

	// 完了のイベントは言語に依らないキー（kind）と引数で持つ。マーカーのファイルに残って
	// あとから別の言語で読まれることがあるため、文面ではなくキーを書く（表示は handoffEvent が訳す）。
	//
	// 1 回のツールの呼び出しで完了が複数起きる（`looptrack issue status A Done; looptrack issue status B Done`）ので、
	// 見つけたものを**ためて全部書く**。1 つの変数に上書きすると最後の 1 件しか残らず、ほかは黙って記録から消える。
	var events [][]string
	wroteHandoff := false // このツールの呼び出しが looptrack handoff を実行した
	tlCommitDir := ""     // タイムラインへコミットを送る作業ツリー（数える価値のあるコミットがあったときだけ）
	shellDir := ""        // シェルの呼び出しの最後の場所（タイムラインの観測。cd を追った先）
	vcsDir := ""          // PR・CI・マージの取り込みの契機を打った場所（1 回の呼び出しで子は 1 本まで）
	addEvent := func(fields ...string) {
		line := strings.Join(fields, "\t")
		for _, prev := range events {
			if strings.Join(prev, "\t") == line {
				return // 同じ呼び出しの中の重複は 1 件にまとめる
			}
		}
		events = append(events, fields)
	}
	if shellTools[tool] || ev.Tool.Kind == hookio.KindBash {
		// コミットした作業ツリーを後で問い合わせるため、`cd <dir>` と `-C <dir>` を追う。
		// 記録は本体の <状態> に集まるので、別の作業ツリーでのコミットは本体の履歴には見えない。
		dir := ev.CWD
		if dir == "" {
			dir = e.Getwd()
		}
		commitDir := ""
		for _, seg := range commandSegments(normalizeHandoffCmd(toStr(ti["command"]))) {
			// 環境変数の代入と、直後がコマンドの位置になる予約語を、先頭から剥がす
			// （`do FOO=1 looptrack …` のように混ざるので、1 つのループで両方見る）。
			for len(seg) > 0 && (envAssignRe.MatchString(seg[0]) || shellKeywords[seg[0]]) {
				if seg[0] == "function" && len(seg) > 1 {
					seg = seg[1:] // 関数名（`function f { … }` の f）も外す
				}
				seg = seg[1:]
			}
			if len(seg) == 0 {
				continue
			}
			head := baseName(seg[0])
			if head == "cd" {
				if len(seg) > 1 && seg[1] != "-" {
					dir = joinDir(dir, seg[1])
				}
				continue
			}
			// PR・CI・マージの取り込みの契機（vcssync.go）。成功の読み方は区間ごとの出力ではなくツールの結果で見る（commit と同じ）
			if ok, fail := vcsTrigger(seg); ok != nil && vcsDir == "" && vcsTriggerSucceeded(ev, resp, ok, fail) {
				vcsDir = dir
				if head == "git" || head == "git.exe" {
					vcsDir = gitDir(dir, seg)
				}
			}
			if head == "git" {
				if sub, rest := gitSub(seg); sub == "commit" && !contains(rest, "--dry-run") {
					addEvent("commit")
					commitDir = gitDir(dir, seg)
				}
				continue
			}
			// looptrack issue …（args[0] が "issue"・args[1] がサブコマンド）
			if head != "looptrack" && head != "looptrack.exe" {
				continue
			}
			args := seg[1:]
			if len(args) >= 2 && args[0] == "handoff" && (args[1] == "append" || args[1] == "compact") {
				wroteHandoff = true
				continue
			}
			if len(args) < 2 || args[0] != "issue" {
				continue
			}
			// --help / -h を含む呼び出しは使い方を表示するだけで状態を変えない
			if contains(args[1:], "--help") || contains(args[1:], "-h") {
				continue
			}
			switch {
			case args[1] == "close":
				id := "?"
				if len(args) > 2 {
					id = args[2]
				}
				if id = literalID(id); statusApplied(ev, id, "Done", false) {
					addEvent("issue.close", id)
				}
			case args[1] == "status" && len(args) > 3 && (args[3] == "Done" || args[3] == "Canceled"):
				if id := literalID(args[2]); statusApplied(ev, id, args[3], false) {
					addEvent("issue.status", args[3], id)
				}
			}
		}
		shellDir = dir
		for i, done := range events {
			if len(done) != 1 || done[0] != "commit" {
				continue
			}
			// addEvent が重複を畳むので "commit" は高々 1 件
			if commitCounts(ctx, ev, e, commitDir, resp) {
				events[i] = append([]string{"commit"}, commitFields(ctx, e, commitDir, resp)...)
				tlCommitDir = commitDir
			} else {
				events = append(events[:i:i], events[i+1:]...)
			}
			break
		}
	} else if mcpSetStatus.MatchString(tool) {
		if st := toStr(ti["status"]); st == "Done" || st == "Canceled" {
			id := toStr(ti["id"])
			if id == "" {
				id = toStr(ti["issue_id"])
			}
			if id == "" {
				id = "?"
			}
			if statusApplied(ev, id, st, true) {
				addEvent("issue.status", st, id)
			}
		}
	}
	// server の置き場の書き手は、シェルの中のセッション ID では hook の ID と結べないことがある（器の ID・ID の無い器）。
	// hook はこのセッションの呼び出しとして見ているので、ここで手元の時計の記録を残す
	if wroteHandoff && handoffBackend(e) == backendServer {
		switch {
		case handoffServerWrote.MatchString(resp):
			markHandoffWritten(state, sessionFile(ev))
		case handoffSpoolName.MatchString(resp):
			noteSpoolHookSession(ev, e, handoffSpoolName.FindString(resp))
		}
	}
	// 取り込みの子を起こす（gh が無ければ知らせの 1 行。完了の記録とは別に足すだけで、ほかの出力と終了は変えない）
	vcsNote := ""
	if vcsDir != "" {
		vcsNote = vcsKick(ctx, ev, e, vcsDir)
	}
	if len(events) == 0 {
		// 完了でないシェルの呼び出しでも、その場所の HEAD をタイムラインの観測として記録する（pull・rebase で取り込んだ分を、次に
		// 送るコミットの範囲から外す）
		timelineObserve(ctx, ev, e, shellDir)
		if vcsNote != "" {
			return hookio.Result{Context: vcsNote, Kind: "vcs: gh_missing"}, nil
		}
		return hookio.Result{}, nil
	}

	pend := pendingPath(ev, state)
	lang := e.lang()
	// 完了の印を書けないと、引き継ぎの鮮度ガードが完了を知らないまま黙って通る。失敗は利用者に知らせる（作業は止めない）
	recordFailed := func(err error) (hookio.Result, error) {
		hookio.NoteFailure(ctx, "handoff: record_failed") // 知らせは出すが、次の Stop の差し戻しは起きない
		return hookio.Result{
			SystemMessage: i18n.T(lang, "loop.handoff.record_failed", "path", pend, "err", err.Error()),
			Kind:          "handoff: record_failed",
		}, nil
	}
	if err := os.MkdirAll(filepath.Dir(pend), 0o777); err != nil {
		return recordFailed(err)
	}
	f, err := os.OpenFile(pend, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return recordFailed(err)
	}
	now := e.Now().Local().Format("2006-01-02 15:04:05")
	var lines strings.Builder
	shown := make([]string, 0, len(events))
	for _, fields := range events {
		fmt.Fprintf(&lines, "%s\t%s\n", now, strings.Join(fields, "\t"))
		shown = append(shown, handoffEvent(lang, fields))
	}
	// 1 回で書く（O_APPEND なので、ほかのセッションの行と混ざらない）
	_, werr := f.WriteString(lines.String())
	if cerr := f.Close(); werr != nil || cerr != nil {
		if werr == nil {
			werr = cerr
		}
		return recordFailed(werr)
	}
	msg := i18n.T(lang, "loop.handoff.detected", "event", strings.Join(shown, i18n.T(lang, "loop.handoff.event.sep")))
	// 印で判定するときは、実物の行をここで渡す（AI は自分のセッション ID を知らないので、文面で説明するだけでは書けない）
	backend := handoffBackend(e)
	if backend == "issue" { // 引き継ぎはイシューのセッション要約で判定する（送るコマンドをここで示す）
		msg += "\n" + i18n.T(lang, "loop.handoff.digest.detected")
	}
	if backend == backendServer { // 書き手は版の履歴で判定するので、印は要らない
		msg += "\n" + i18n.T(lang, "loop.handoff.server.detected")
	}
	if backend == "file" && handoffWriterMode(e) == writerSession {
		if sid := sessionFile(ev); sid != "" {
			msg += "\n" + i18n.T(lang, "loop.handoff.mark.howto", "mark", writerMark(sid))
		}
	}
	// タイムラインの作業区切り: コミットを送り、未読を入れて近況を促し、区切りの番号を印に残す（timeline.go）
	n := 0
	if tlCommitDir != "" {
		out := resp
		if ev.Tool.Response != nil && ev.Tool.Response.Text != "" {
			out = ev.Tool.Response.Text // Bash の結果が JSON（stdout・stderr）でも、成功の行を行頭で数えられる本文
		}
		n = len(commitHead.FindAllString(out, -1))
	}
	if tl, ok := timelineBoundary(ctx, ev, e, tlCommitDir, n); ok && tl != "" {
		msg += "\n\n" + tl
	}
	if shellDir != tlCommitDir {
		timelineObserve(ctx, ev, e, shellDir)
	}
	if vcsNote != "" {
		msg += "\n\n" + vcsNote
	}
	return hookio.Result{Context: msg, Kind: "handoff: detected"}, nil
}

// blockedPath は Copilot で差し戻した記録（差し戻したときのマーカーの中身の写し）のパス。
func blockedPath(ev hookio.Event, state string) string {
	if sid := sessionFile(ev); sid != "" {
		return filepath.Join(state, "handoff-blocked.d", sid)
	}
	return filepath.Join(state, "handoff-blocked")
}

// StopHandoffFreshness は、完了のイベントが積まれているのに引き継ぎが古いまま止まるのを差し戻す（引き継ぎ鮮度ガードの 2 段目）。
//
// Copilot: Copilot CLI は差し戻しの理由を次の利用者のメッセージとして渡して続ける（Stop の systemMessage は捨てる）。
// 同じ積み残しで何度も差し戻さないよう、差し戻したときのマーカーの中身を <状態>/handoff-blocked.d/<session_id> に写し、
// 中身が変わらない（新しい完了が積まれていない）間は差し戻さずに通す。マーカーが無くなったら（畳んだ・消した）写しも消す。
func StopHandoffFreshness(ctx context.Context, ev hookio.Event) (hookio.Result, error) {
	e := envFrom(ctx)
	res, err := stopHandoffFreshness(ctx, ev, e)
	if err != nil {
		return res, err
	}
	// タイムラインの作業区切りの後の確認（印の番号までの読み残し。timeline.go）。引き継ぎの差し戻しと同じ 1 回に並べる
	if block, notice := timelineStop(ctx, ev, e); block != "" {
		if res.Block != "" {
			res.Block += "\n\n" + block
		} else {
			res.Block, res.Kind = block, "timeline: unread"
		}
	} else if notice != "" {
		res.SystemMessage = joinNotices(res.SystemMessage, notice)
		if res.Kind == "" {
			res.Kind = "timeline: unreachable"
		}
	}
	if ev.StopHookActive {
		return res, nil
	}
	// 本体以外の作業ツリーに取り残された引き継ぎを知らせる（止めない）。server の置き場は手元のファイルを使わない
	if res.SystemMessage == "" && handoffBackend(e) != backendServer {
		res.SystemMessage = strayHandoffNotice(ev, e)
		if res.SystemMessage != "" && res.Kind == "" {
			res.Kind = "handoff: stray"
		}
	}
	return res, nil
}

func stopHandoffFreshness(ctx context.Context, ev hookio.Event, e *Env) (hookio.Result, error) {
	if ev.StopHookActive {
		return hookio.Result{}, nil
	}
	// 「更新が遅れている」より先に「前回あった記録が無い」を見る（別の文言で知らせる。recordloss.go）。
	// マーカーが積まれていなくても消失は知らせるので、鮮度の判定より前に置く
	// server の置き場は記録がサーバの版に残るので見ない（取り込んだ後に手元のファイルを消しても消失ではない）
	backend := handoffBackend(e)
	if backend != backendServer {
		if res := StopRecordLoss(ev, e); !res.IsZero() {
			return res, nil
		}
	}
	r, state := root(ev, e), stateDir(ev, e)
	lang := e.lang()
	pend := pendingPath(ev, state)
	blocked := blockedPath(ev, state)
	st, err := os.Stat(pend)
	if err != nil && !os.IsNotExist(err) {
		hookio.NoteFailure(ctx, "handoff: read_failed") // 完了の印を確かめられない（差し戻さずに通す）
	}
	if err != nil || st.Size() == 0 {
		_ = os.Remove(blocked)
		if backend == backendServer {
			flushServerSpoolOnStop(ctx, ev, e, r, state)
		}
		return hookio.Result{}, nil
	}
	pendMT := st.ModTime()
	text, err := readText(pend)
	if err != nil {
		// 差し戻さずに通すのは同じ。error を返すとタイムラインの確認まで飛ぶので、返さずに記録だけ失敗にする
		hookio.NoteFailure(ctx, "handoff: read_failed")
		return hookio.Result{}, nil
	}
	var events []string
	for _, l := range textLines(text) {
		if trimSpace(l) != "" {
			events = append(events, l)
		}
	}

	var fresh bool
	var where string
	var byMark bool   // 印で判定したか（差し戻しの文に印の行を添えるかの判断に使う）
	var notice string // 止めずに知らせる注意（要約の判定でサーバに届かない・判定できないとき）
	keep := false     // 通すがマーカーを畳まない（backend issue・server でサーバに届かなかったとき）
	decided := true   // backend が判定したか（false = 判定できない・判定しない。ルールが無ければ従来どおり何もせずに通す）
	switch backend {
	case "issue":
		// イシューのセッション要約で判定する（handoffdigest.go。届かなければ止めずに注意だけ出す）
		d := checkDigests(ctx, ev, e, r, pendMT)
		fresh, notice, keep = d.fresh, d.notice, d.keep
		if !fresh {
			where = d.where(lang)
		}
	case backendServer:
		// サーバの版の履歴で判定する（memoryserver.go。届かなければ止めずに注意だけ出す）
		fresh, where, notice, keep = checkServerHandoff(ctx, ev, e, r, state, pendMT)
	case "command":
		cmd := e.env("LOOPTRACK_LOOP_HANDOFF_CHECK_CMD")
		if cmd == "" {
			decided = false
			break
		}
		c, cancel := context.WithTimeout(ctx, 8*time.Second)
		out, rc, err := e.run(c, r, []string{"LOOPTRACK_LOOP_HANDOFF_PENDING=" + pend}, "bash", "-c", cmd)
		cancel()
		if err != nil || (rc != 0 && rc != 1) {
			hookio.NoteFailure(ctx, "handoff: check_failed") // 判定のコマンドが起動できない・時間切れ・0 と 1 のほかで終わった
			decided = false
			break
		}
		fresh = rc == 0
		where = i18n.T(lang, "loop.handoff.where.command")
		if !fresh {
			if reason := checkCmdReason(string(out)); reason != "" {
				where += "\n" + reason // 判定コマンドが書いた「何が古いか」を、差し戻しの文に添える
			}
		}
	case "auto-memory", "file":
		// 後方互換: 引き継ぎに印が 1 つも無いファイル（印を知らない既存のプロジェクト）は、従来どおり
		// 更新時刻で判定する。印が 1 つでも入っているファイルだけ「自分の印のある更新か」で厳密に見る。
		// こうしないと、配布物を更新しただけの既存のプロジェクトが、普通に引き継ぎを更新しても一斉に
		// 差し戻される（模擬環境の実測で再現した）。
		if backend == "file" && handoffWriterMode(e) == writerSession && handoffHasAnyWriterMark(ev, e) {
			if sid := sessionFile(ev); sid != "" {
				byMark = true
				fresh, where = freshByWriterMark(ev, e, lang, sid, pendMT)
				break
			}
		}
		targets := handoffTargets(ev, e, backend, r)
		// 見るのは「いちばん新しく更新されたもの」。auto-memory は、AI が本体の記憶に書くか
		// 作業ツリーの記憶に書くかが AI 側の都合で決まるので、どちらかが新しければ更新済みと見る
		// （片方だけを見ると、書いたのに差し戻す＝作業を止める）。
		var best string
		var bestMT time.Time
		for _, t := range targets {
			tst, err := os.Stat(t)
			if err != nil {
				continue
			}
			if best == "" || tst.ModTime().After(bestMT) {
				best, bestMT = t, tst.ModTime()
			}
		}
		if best != "" {
			fresh = !bestMT.Before(pendMT)
			where = i18n.T(lang, "loop.handoff.where.mtime", "path", best, "time", bestMT.Local().Format("2006-01-02 15:04:05"))
		} else {
			where = i18n.T(lang, "loop.handoff.where.missing", "path", targets[0])
		}
	default:
		decided = false // 知らないバックエンドは判定しない
	}

	// プロジェクト別ルール session.digest_required が入なら、backend に関わらず要約の判定も行う（両方が通って「新しい」）。
	// backend issue は同じ判定そのものなので重ねない。ルールが切・分からないときは nil（backend の判定だけ）。
	// backend の判定を先に済ませ、summary は hook の持ち時間の残りの中でだけ取る（ruleDigests）。先に固定の時間で取ると、
	// command の判定（8 秒まで）と合わせて持ち時間（9 秒）を越え、backend が差し戻すはずの Stop まで黙って通っていた。
	// 差し戻すときも残りがあれば取る（差し戻しは 1 回だけなので、要約の理由も同じ 1 回に並べる）。
	var rule *digestCheck
	if backend != "issue" {
		d, ok, unchecked := ruleDigests(ctx, ev, e, r, pendMT)
		if ok {
			rule = &d
		}
		// ルールを確かめられなかった（残りが足りない・打ち切った）ことは、通すときだけ知らせる。
		// 差し戻すときは backend の文面のまま（ルールの側は fail-open、backend の判定は落とさない）
		if unchecked != "" && (!decided || fresh) {
			notice = unchecked
		}
	}

	switch {
	case !decided && (rule == nil || rule.fresh):
		if notice != "" { // ルールを確かめられなかった。マーカーには従来どおり触れない
			return hookio.Result{SystemMessage: notice, Kind: "handoff: digest unchecked"}, nil
		}
		return hookio.Result{}, nil // 従来どおり、マーカーに触れずに通す
	case !decided: // backend は判定しないが、ルールの要約が足りない
		fresh, where, notice = false, rule.where(lang), rule.notice
	case rule != nil:
		if !rule.fresh {
			if fresh {
				where = rule.where(lang)
			} else {
				where += "\n\n" + rule.where(lang)
			}
			fresh = false
		}
		if notice == "" {
			notice = rule.notice
		}
	}

	if fresh {
		if !keep {
			_ = os.Remove(pend)
			_ = os.Remove(blocked)
		}
		if notice != "" {
			return hookio.Result{SystemMessage: notice, Kind: "handoff: digest unchecked"}, nil
		}
		return hookio.Result{}, nil
	}
	if ev.Agent == hookio.Copilot {
		if b, err := os.ReadFile(blocked); err == nil && string(b) == text {
			return hookio.Result{}, nil // 同じ積み残し（マーカーの中身が同じ）では 1 回だけ差し戻す
		}
		if os.MkdirAll(filepath.Dir(blocked), 0o777) == nil {
			_ = os.WriteFile(blocked, []byte(text), 0o666)
		}
	}
	shown := filepath.ToSlash(pend) // コマンドに埋めるので区切りは /（relpath を参照）
	if strings.HasPrefix(realpath(pend), realpath(r)+string(filepath.Separator)) {
		shown = relpath(pend, r)
	}
	if len(events) > 10 {
		events = events[len(events)-10:]
	}
	var list []string
	for _, ev := range events {
		ts, rest, found := strings.Cut(ev, "\t")
		if !found {
			list = append(list, "  - "+ev)
			continue
		}
		list = append(list, "  - "+ts+" "+handoffEvent(lang, strings.Split(rest, "\t")))
	}
	reason := i18n.T(lang, "loop.handoff.stop.reason", "list", strings.Join(list, "\n"), "where", where, "pending", shown)
	if byMark {
		if sid := sessionFile(ev); sid != "" {
			reason += "\n\n" + i18n.T(lang, "loop.handoff.mark.howto", "mark", writerMark(sid))
		}
	}
	// LOOPTRACK_LOOP_NO_BLOCK=1（--no-block）のときは hookio.Render が systemMessage に回す
	if notice != "" { // 判定できなかったイシューがあれば、差し戻しの文の末尾に添える
		reason += "\n\n" + notice
	}
	return hookio.Result{Block: reason, Kind: "handoff: stale"}, nil
}

// 判定コマンドの出力を差し戻しの文に添えるときの上限。AI の文脈を使いすぎないための値で、
// 理由を 1〜数行で書くコマンドが収まる大きさにしてある。
const (
	checkCmdMaxLines = 5
	checkCmdMaxRunes = 400
)

// checkCmdReason は判定コマンドの標準出力を、差し戻しの文に添える形（各行を字下げ・行数と字数に上限）にする。
// 出力に資格情報が混ざりうるので、先に domain.MaskSecrets を通す。空（空白だけを含む）なら "" を返す。
func checkCmdReason(out string) string {
	var lines []string
	for _, l := range strings.Split(stripControl(domain.MaskSecrets(out)), "\n") {
		if l = strings.TrimRight(l, " \t\r"); strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	cut := len(lines) > checkCmdMaxLines
	if cut {
		lines = lines[:checkCmdMaxLines]
	}
	text := strings.Join(lines, "\n")
	if runeLen(text) > checkCmdMaxRunes {
		text, cut = string([]rune(text)[:checkCmdMaxRunes]), true
	}
	if cut {
		text += "…"
	}
	return "  " + strings.ReplaceAll(text, "\n", "\n  ")
}

// ansiSeq は端末の制御列（CSI と OSC）。色つきの出力がそのまま AI の文脈に入らないよう取り除く。
var ansiSeq = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)?|\x1b.?")

// stripControl は制御列と、改行・タブ以外の制御文字（単独の \r を含む）を取り除く。\r\n は \n として残す。
func stripControl(s string) string {
	s = ansiSeq.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || !unicode.IsControl(r) {
			return r
		}
		return -1
	}, s)
}
