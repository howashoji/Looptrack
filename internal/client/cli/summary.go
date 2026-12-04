package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/session"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// SessionStart 用の要約（DESIGN.md §9-3-7）。

// summaryTimeout は SessionStart を止めないための打ち切り（1 要求 2 秒）。
const summaryTimeout = 2 * time.Second

// installReportTimeout は、フックからの導入済み通知（trigger=hook）の打ち切り。1 要求の待ち時間と、
// ローカルモードの確かめ・古いサーバ向けの送り直しを含めた通知の全体の両方をこの値で切る。
//
// 要約の 2 秒では足りないことがある。ローカルモード（SQLite）のサーバは書き込みを 1 本ずつ通すので、
// SessionStart に並ぶほかのフックの書き込みの後ろで待つと 2 秒を超える。通知は書き込みなので要約の取得より遅れやすく、
// 切れても黙って捨てていたので、フックが動いていてもサーバの導入状態が変わらなかった。
//
// 値はフックの持ち時間（internal/client/hook/core の registry の summary は 9 秒）から決める。通知は要約の取得の後に、
// 取得に成功したときも失敗したとき（時間切れを含む）も 1 回だけ送る。要約の側はどちらでも最大で
// ローカルモードの確かめ 2 秒 + 取得 2 秒 = 4 秒かかる（失敗は打ち切りの 2 秒より長くはかからない）。
// 残りの 5 秒から、プロセスの起動と出力の分を 1 秒残して 4 秒にした（4 + 4 = 8 秒で 9 秒に収まる）。
const installReportTimeout = 4 * time.Second

// cmdSummary は SessionStart の要約を出す。
func cmdSummary(c *Ctx, v *Values) error {
	if v.Str("agent") == "claude-code" && hookio.ForeignHost(c.Env.Get, nil) {
		return nil // Copilot は .claude/settings.json の SessionStart も実行する。導入済みの通知も案内も出さない（fail-open）
	}
	if !v.Bool("hook_json") {
		return c.summaryBody(v)
	}
	// hook の出力を JSON の additionalContext に包む（GitHub Copilot の hook は標準出力を JSON として読む）。
	// Copilot CLI はトップレベルの additionalContext、VS Code は hookSpecificOutput の中を読むので両方に置く
	var buf bytes.Buffer
	sub := *c
	sub.Stdout = &buf
	if err := sub.summaryBody(v); err != nil {
		return err // 失敗したときは包んだ出力を捨てる
	}
	if text := strings.TrimSpace(buf.String()); text != "" {
		c.Println(jsonorder.Compact(jsonorder.NewObject().Set("additionalContext", text).
			Set("hookSpecificOutput", jsonorder.NewObject().Set("hookEventName", "SessionStart").Set("additionalContext", text))))
	}
	return nil
}

// summaryBody は要約の本体を出す（API モード）。
//
// 出せない理由（サーバの設定が無い・トークンが無い・届かない・応答が要約の形でない）の見せ方は、呼ばれ方で分ける:
//
//   - hook 経由（--agent か --hook-json が付く。付けるのは配線だけ。91 行目の「フックとして動いている証拠」と同じ見方）は、
//     SessionStart を止めないよう何も出さずに 0 で終える（fail-open。1 要求 2 秒で打ち切る）。
//   - 人・AI が手で `looptrack issue summary` を打ったときは、list / ready / show と同じ案内を出して非 0 で終える。
//     無出力・終了コード 0 は「該当なし」と区別がつかず、実際に「イシューは無い」と誤読された。
//
// `looptrack hook summary`（いまの配線）はここが非 0 で終えても止まらない（CLI の終了コードが 0 でなければ
// 空の結果にする。internal/client/hook/core/summary.go）。--hook-json は、それを通さず直接呼ぶ古い配線のための保険。
func (c *Ctx) summaryBody(v *Values) error {
	quiet := v.Bool("hook_json") || v.Str("agent") != ""
	// fail は hook 経由なら黙って 0 で終え、手で打ったときは理由を出して非 0 で終える。
	fail := func(err error) error {
		if quiet {
			return nil
		}
		return err
	}
	cl, err := api.NewWithTimeout(c.Env, summaryTimeout)
	if err != nil {
		return err
	}
	c.useServerLang(cl)
	if cl.BaseURL == "" {
		return fail(c.noAPI()) // サーバの設定が無い（list / ready / show と同じ案内）
	}
	tok, _, err := cl.TokenSource(cl.BaseURL)
	if err != nil {
		return err // 資格情報の権限・形式の誤り（以前の CLI と同じく握りつぶさない）
	}
	if tok == "" && !cl.LocalMode(cl.BaseURL) { // ローカルモードのサーバはトークンなしで呼べる
		return fail(&api.NoTokenError{URL: cl.BaseURL}) // 設定はある（ログインしていない。show と同じ案内）
	}
	path, err := c.ProjectPath(fmt.Sprintf("/summary?limit=%d", v.Int("limit")))
	if err != nil {
		return err
	}
	raw, err := cl.Get(path)
	if err != nil {
		// 要約を取れなくてもフックとしては動いている。導入済みの通知は送り、届かなければ失敗を手元に残す
		// （送らずに返すと、要約の取得が 2 秒で切れる環境では通知が一度も届かず、その理由もどこにも残らない）
		if agent := v.Str("agent"); agent != "" {
			c.reportHookInstall(agent)
		}
		return fail(err) // 設定はあるが届かない・時間切れ・認証切れ（文面は api が持つ）
	}
	res, ok := raw.(*jsonorder.Object)
	if !ok {
		return fail(i18n.Errorf("cli.summary.err.bad_response", "url", cl.BaseURL))
	}
	data := jsonorder.NewObject()
	for _, k := range []string{"in_progress", "in_review", "ready", "ready_total", "counts"} {
		x, ok := res.Get(k)
		if !ok {
			return fail(i18n.Errorf("cli.err.missing_key", "key", k)) // 古い・別物のサーバ（hook 経由では何も出さない）
		}
		data.Set(k, x)
	}
	// hook が読む写し（取り消せないコマンドのルールと、このセッションの着手中のイシュー）。SessionStart の要約と
	// PreToolUse の取り直しの両方がここを通る。セッションの分からない手打ちでは書かない
	if sid := session.Detect(c.Env).Session; sid != "" {
		hookstate.SaveFromSummary(c.Env, sid, res)
	}
	data.Set("usage_requests", orList(res, "usage_requests"))
	if v, _ := res.Get("vcs_facts"); v == true { // プロジェクト別ルール vcs.facts（入のときだけ。hook の取り直しが --json から写しを書く）
		data.Set("vcs_facts", true)
	}
	if truthy(res, "unread_messages") { // 未読の連絡に対応したサーバで、未読があるときだけ
		data.Set("unread_messages", get(res, "unread_messages", nil))
	}
	if b := asObject(get(res, "timeline", nil)); truthy(b, "active") || truthy(b, "unacked") || truthy(b, "holds") {
		data.Set("timeline", b) // 自分に効くタイムラインの件数（§9-9。古いサーバには無い。1 件以上あるときだけ）
	}
	if truthy(res, "leases") { // 今取られている占有（§9-9。古いサーバには無い）
		data.Set("leases", orList(res, "leases"))
	}
	if truthy(res, "active_sessions") { // 動いているほかのセッション（§9-9。古いサーバには無い）
		data.Set("active_sessions", orList(res, "active_sessions"))
	}
	if x, ok := res.Get("timezone"); ok { // 時刻を描く時間帯（timezone を載せる前のサーバには無い）
		data.Set("timezone", x)
	}
	if x, ok := res.Get("feedback"); ok { // 3 層の要約に対応したサーバ
		data.Set("feedback", x)
	}
	if x, ok := res.Get("irreversible_commands"); ok { // プロジェクト別ルール irreversible（古いサーバには無い。hook が写しを読む）
		data.Set("irreversible_commands", x)
	}
	if x, ok := res.Get("session_digest_required"); ok { // プロジェクト別ルール session.digest_required（引き継ぎの鮮度ガードが --json で読む）
		data.Set("session_digest_required", x)
	}
	if truthy(res, "requirements_ready_total") { // 下位がすべて完了した要件
		data.Set("requirements_ready", orList(res, "requirements_ready"))
		data.Set("requirements_ready_total", get(res, "requirements_ready_total", nil))
	}
	if truthy(res, "usage_missing") {
		data.Set("usage_missing", get(res, "usage_missing", nil))
	}
	// 上の ProjectPath で解決できている
	slug, _ := c.Project()
	if local := localUsageFailure(c.Env, slug); local != nil { // この PC のフックの送信の失敗（サーバには届いていない）
		data.Set("usage_send_failure", local)
	}
	var serverRule *bool // サーバが返したルール session.transcripts（返さない古いサーバでは nil。表示だけに使い、覚えた値は書き換えない）
	if x, ok := res.Get("session_transcripts"); ok {
		if b, isBool := x.(bool); isBool {
			serverRule = &b
		}
	}
	if tr := localTranscriptState(c.Env, c.Root, slug, v.Str("agent"), serverRule); tr != nil { // 会話記録の自動送信の鍵と配線、この PC の hook の失敗（DESIGN.md §9-8）
		data.Set("transcript_send", tr)
	}
	if agent := v.Str("agent"); agent != "" {
		// SessionStart のフックとして動いている = フックが承認されて動いている証拠。導入済みをサーバへ知らせる
		if inst := c.reportHookInstall(agent); inst != nil {
			data.Set("install", inst)
		}
		if f := localInstallFailure(c.Env, slug, agent); f != nil { // 届かなかった（理由はこの PC にだけある）
			data.Set("install_report_failure", f)
		}
	}
	if v.Bool("json") {
		c.PrintJSON(data)
		return nil
	}
	return c.printSummary(data, v.Int("limit"))
}

func orList(o *jsonorder.Object, key string) any {
	if x, _ := o.Get(key); jsonorder.Truthy(x) {
		return x
	}
	return []any{}
}

func (c *Ctx) printSummary(data *jsonorder.Object, limit int64) error {
	loc, _ := serverTZ(c.Lang, data) // 時刻は応答の timezone（サーバのローカル時刻）で描く
	readyTotal := intOf(get(data, "ready_total", nil))
	readyTitle := i18n.T(c.Lang, "cli.summary.ready_title", "shown", min(limit, readyTotal), "total", readyTotal)
	type section struct {
		title string
		rows  any
	}
	var sections []section
	_, layered := data.Get("feedback")
	inProgress := i18n.T(c.Lang, "cli.summary.in_progress")
	if layered {
		c.Println(i18n.T(c.Lang, "cli.summary.layer.work"))
		sections = []section{{inProgress, get(data, "in_progress", nil)}, {readyTitle, get(data, "ready", nil)}}
	} else {
		sections = []section{{inProgress, get(data, "in_progress", nil)},
			{i18n.T(c.Lang, "cli.summary.in_review"), get(data, "in_review", nil)}, {readyTitle, get(data, "ready", nil)}}
	}
	for _, s := range sections {
		c.Println("── " + s.title + " ──")
		if jsonorder.Truthy(s.rows) {
			c.printRows(objects(s.rows), "priority")
			if note := otherSessionNote(c.Lang, objects(s.rows)); note != "" {
				c.Println(note)
			}
			if note := crossPathNote(c.Lang, objects(s.rows)); note != "" {
				c.Println(note)
			}
			if note := digestOtherNotes(c.Lang, objects(s.rows)); note != "" {
				c.Println(note)
			}
		} else {
			c.Println(i18n.T(c.Lang, "cli.none"))
		}
		c.Println("")
	}
	if truthy(data, "requirements_ready_total") {
		c.Println(closableSection(c.Lang, objects(get(data, "requirements_ready", nil)), intOf(get(data, "requirements_ready_total", nil))))
	}
	if layered {
		c.Println(reviewLayer(c.Lang, objects(get(data, "in_review", nil))))
		c.Println(feedbackLayer(c.Lang, asObject(get(data, "feedback", nil)), loc))
	}
	if leases := objects(get(data, "leases", nil)); len(leases) > 0 {
		c.Println("── " + i18n.T(c.Lang, "cli.summary.leases", "count", len(leases)) + " ──")
		for _, l := range leases {
			c.Println(leaseLine(l, loc))
		}
		c.Println("")
	}
	if others := objects(get(data, "active_sessions", nil)); len(others) > 0 {
		c.Println("── " + i18n.T(c.Lang, "cli.summary.active_sessions", "count", len(others)) + " ──")
		for _, o := range others {
			c.Println(presenceLine(o, loc))
		}
		c.Println("")
	}
	counts := asObject(get(data, "counts", nil))
	open, err := must(counts, "open")
	if err != nil {
		return err
	}
	bugs, err := must(counts, "open_bugs")
	if err != nil {
		return err
	}
	c.Println(i18n.T(c.Lang, "cli.summary.counts", "open", intOf(open), "bugs", intOf(bugs)))
	if truthy(data, "unread_messages") {
		c.Println(i18n.T(c.Lang, "cli.summary.unread_messages", "count", intOf(get(data, "unread_messages", nil))))
	}
	if truthy(data, "timeline") {
		b := asObject(get(data, "timeline", nil))
		c.Println(i18n.T(c.Lang, "cli.summary.timeline", "active", intOf(get(b, "active", nil)), "unacked", intOf(get(b, "unacked", nil)),
			"holds", intOf(get(b, "holds", nil))))
	}
	// 前のセッションで付けそこねたトークン情報を、このセッションで回収させる
	missing := asObject(get(data, "usage_missing", nil))
	if truthy(missing, "count") {
		if truthy(missing, "message") {
			c.Println(getStr(missing, "message", ""))
		} else {
			c.Println(i18n.T(c.Lang, "cli.summary.usage_missing", "count", intOf(get(missing, "count", nil))))
		}
	}
	if line := usageFailureText(c.Lang, asObject(get(data, "usage_send_failure", nil)), loc); line != "" {
		c.Println(line)
	}
	for _, line := range transcriptStateText(c.Lang, asObject(get(data, "transcript_send", nil)), loc) {
		c.Println(line)
	}
	if err := c.printUsageRequests(objects(get(data, "usage_requests", nil)), loc); err != nil {
		return err
	}
	if line := pathMissingNote(c.Lang, c.Root); line != "" {
		c.Println("\n" + line)
	}
	if line := installFailureText(c.Lang, asObject(get(data, "install_report_failure", nil)), loc); line != "" {
		c.Println("\n" + line)
	}
	// 導入状態。導入済みで最新なら何も出さない
	install := asObject(get(data, "install", nil))
	if truthy(data, "install") && getStr(install, "state", "") != "current" {
		c.Println("\n" + getStr(install, "message", ""))
	}
	return nil
}

// closableSection は ① の末尾: 下位がすべて完了した開いている要件（サーバの closableSummaryText と同じ文言）。
func closableSection(lang i18n.Lang, items []*jsonorder.Object, total int64) string {
	lines := []string{i18n.T(lang, "cli.summary.closable.heading", "total", total)}
	for _, it := range items {
		r := asObject(get(it, "requirement", nil))
		breakdown := i18n.T(lang, "cli.summary.closable.done", "count", intOf(get(it, "done", int64(0))))
		if truthy(it, "canceled") {
			breakdown += i18n.T(lang, "cli.summary.closable.canceled", "count", intOf(get(it, "canceled", nil)))
		}
		lines = append(lines, fmt.Sprintf("%-9s %s（%s）→ %s", getStr(r, "id", "?"), getStr(r, "title", ""), breakdown, getStr(it, "command", "")))
	}
	if rest := total - int64(len(items)); rest > 0 {
		lines = append(lines, i18n.T(lang, "cli.summary.closable.more", "rest", rest))
	}
	return strings.Join(lines, "\n") + "\n"
}

// reviewLayer は ② 人の判断待ち（In Review と滞留。48 時間超に [48h超]）。
func reviewLayer(lang i18n.Lang, items []*jsonorder.Object) string {
	stale := 0
	for _, it := range items {
		if truthy(it, "review_stale") {
			stale++
		}
	}
	lines := []string{i18n.T(lang, "cli.summary.review.heading", "count", len(items), "stale", stale)}
	if len(items) == 0 {
		lines = append(lines, i18n.T(lang, "cli.none"))
	}
	for _, it := range items {
		mark := ""
		if truthy(it, "review_stale") {
			mark = i18n.T(lang, "cli.summary.review.stale")
		}
		line := fmt.Sprintf("%-9s %-11s %-11s %-3s %-10s %-7s %s", getStr(it, "id", "?"), getStr(it, "type", "?"), getStr(it, "status", "?"),
			getStr(it, "priority", "?"), orStr(it, "review_age", "-"), mark, getStr(it, "title", ""))
		if truthy(it, "verify_self_reported") {
			line += i18n.T(lang, "cli.summary.verify_self_reported")
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n") + "\n"
}

// feedbackLayer は ③ 外からの反応（未応答のフィードバック）。
// feedbackLayer の loc は時刻を描く時間帯（応答の timezone。serverTZ が決める）。
func feedbackLayer(lang i18n.Lang, fb *jsonorder.Object, loc *time.Location) string {
	issueCount := intOf(get(fb, "issue_count", int64(0)))
	lines := []string{i18n.T(lang, "cli.summary.feedback.heading", "count", intOf(get(fb, "count", int64(0))), "issues", issueCount)}
	if !truthy(fb, "count") {
		lines = append(lines, i18n.T(lang, "cli.none"))
	}
	shown := objects(orList(fb, "issues"))
	for _, it := range shown {
		lines = append(lines, fmt.Sprintf("%-9s ", getStr(it, "id", ""))+
			i18n.T(lang, "cli.summary.feedback.row", "time", localTimeIn(orStr(it, "first_at", ""), loc),
				"count", intOf(get(it, "pending", int64(0))), "excerpt", getStr(it, "excerpt", "")))
	}
	if rest := issueCount - int64(len(shown)); rest > 0 {
		lines = append(lines, i18n.TN(lang, "cli.summary.feedback.more", int(rest), "rest", rest))
	}
	return strings.Join(lines, "\n") + "\n"
}

// printUsageRequests は画面の「レポート作成」で登録された未完了の依頼。無ければ何も出さない。
func (c *Ctx) printUsageRequests(requests []*jsonorder.Object, loc *time.Location) error {
	if len(requests) == 0 {
		return nil
	}
	c.Println("")
	c.Println(i18n.T(c.Lang, "cli.summary.usage_requests.heading", "count", len(requests)))
	for _, q := range requests {
		line := i18n.T(c.Lang, "cli.summary.usage_requests.row", "id", getStr(q, "id", ""), "time", localTimeIn(orStr(q, "created_at", ""), loc),
			"by", orStr(q, "requested_by", "-"), "period", getStr(q, "period", ""))
		if truthy(q, "target") {
			line += i18n.T(c.Lang, "cli.summary.usage_requests.target", "target", getStr(q, "target", ""))
		}
		if truthy(q, "note") {
			line += i18n.T(c.Lang, "cli.summary.usage_requests.note", "note", strings.Join(strings.Fields(getStr(q, "note", "")), " "))
		}
		c.Println(line)
	}
	c.Println(i18n.T(c.Lang, "cli.next_command", "command", getStr(requests[len(requests)-1], "command", "")))
	return nil
}

// crossPathNote は「別の経路（CLI / MCP）で着手されている」の注記（対象が無ければ空）。
// サーバは同じセッションかを判定できないので、黙って自分のものとして扱わず、判定できないことを出す。
func crossPathNote(lang i18n.Lang, items []*jsonorder.Object) string {
	ids := noteIDs(lang, items, "cross_path_session")
	if len(ids) == 0 {
		return ""
	}
	return i18n.T(lang, "cli.summary.cross_path", "ids", strings.Join(ids, i18n.T(lang, "cli.sep.list")))
}

// noteIDs は印の付いた ID を並べる（経過時間があれば ID に添える）。
func noteIDs(lang i18n.Lang, items []*jsonorder.Object, flag string) []string {
	var ids []string
	for _, it := range items {
		if !truthy(it, flag) {
			continue
		}
		id := getStr(it, "id", "")
		if ago := getStr(it, "started_ago", ""); ago != "" {
			id = i18n.T(lang, "cli.summary.other_session.item", "id", id, "ago", ago)
		}
		ids = append(ids, id)
	}
	return ids
}

// digestOtherNotes は、別のセッションが書いた最新のセッション要約の注記（対象が無ければ空。DESIGN.md §9-7）。
// 要約は summary の in_progress のイシューごとに latest_digest として届く。出すのは other_session が true のものだけで
// （同じセッションの要約・比べられないものは出さない）、見出しの行（端末のラベル・経過）と字下げした抜粋を並べる。
func digestOtherNotes(lang i18n.Lang, items []*jsonorder.Object) string {
	var lines []string
	for _, it := range items {
		d := asObject(get(it, "latest_digest", nil))
		if !truthy(d, "other_session") {
			continue
		}
		lines = append(lines, i18n.T(lang, "cli.summary.digest_other", "id", getStr(it, "id", ""),
			"label", getStr(d, "machine_label", ""), "age", getStr(d, "age", "")))
		for _, l := range strings.Split(getStr(d, "excerpt", ""), "\n") {
			if l != "" { // 空行は字下げしない（行末に空白を残さない。サーバの digestOtherNote と同じ形）
				l = "  " + l
			}
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

// otherSessionNote は「別のセッションが着手中」の注記（対象が無ければ空）。
// 同じ作業ツリーで複数の AI のセッションが動くとき、着手済みのものを取りに行かせないために出す。
// 経過時間も添えるので、長く動いていないもの（渡したまま放置されたもの）にも気づける。
func otherSessionNote(lang i18n.Lang, items []*jsonorder.Object) string {
	ids := noteIDs(lang, items, "other_session")
	if len(ids) == 0 {
		return ""
	}
	return i18n.T(lang, "cli.summary.other_session", "ids", strings.Join(ids, i18n.T(lang, "cli.sep.list")))
}

// reportHookInstall はフックからの導入済み通知（trigger=hook）を、要約とは別の打ち切りの client で送る。
// 届いたら導入状態を返して手元の失敗の記録を消し、届かなければ失敗を手元に残して nil を返す（フックは止めない）。
func (c *Ctx) reportHookInstall(agent string) *jsonorder.Object {
	slug, _ := c.Project()
	state, apiURL := usagesnap.StateDir(c.Env), c.Env.Value(env.APIURL)
	cl, err := api.NewWithTimeout(c.Env, installReportTimeout)
	if err != nil {
		usagesnap.RecordInstallFailure(state, apiURL, slug, agent, time.Now(), usagesnap.FailClient, 0)
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), installReportTimeout)
	defer cancel()
	cl.Context = ctx
	c.useServerLang(cl)
	inst, err := c.reportInstall(cl, agent, "hook")
	if err != nil {
		reason, status := installFailReason(err)
		usagesnap.RecordInstallFailure(state, apiURL, slug, agent, time.Now(), reason, status)
		return nil
	}
	usagesnap.ClearInstallFailure(state, apiURL, slug, agent)
	return inst
}

// installFailReason は導入済み通知の失敗を、記録に書く理由のキーと HTTP の状態にする。
func installFailReason(err error) (string, int) {
	var ae *api.Error
	if errors.As(err, &ae) {
		if ae.Status >= 500 {
			return usagesnap.FailUnreachable, ae.Status
		}
		return usagesnap.FailRejected, ae.Status
	}
	var ce *api.ConnError
	var nt *api.NoTokenError
	switch {
	case errors.As(err, &ce):
		return usagesnap.FailUnreachable, 0
	case errors.As(err, &nt):
		// ここに来るのは要約の取得が通った後（トークンが無くて通るのはローカルモードのサーバだけ）。
		// 通知の側でローカルモードの確かめが届かなかったので、トークンではなく届かなかったことを理由にする
		return usagesnap.FailUnreachable, 0
	}
	return usagesnap.FailClient, 0
}

// localInstallFailure は、フックからの導入済み通知の最後の失敗（このプロジェクトと AI の分。無ければ nil）。
func localInstallFailure(e env.Env, project, agent string) *jsonorder.Object {
	f := usagesnap.ReadInstallFailure(usagesnap.StateDir(e), e.Value(env.APIURL), project, agent)
	if f == nil {
		return nil
	}
	o := jsonorder.NewObject().Set("reason", f.Reason).Set("at", f.At.UTC().Format(time.RFC3339)).Set("count", f.Count)
	if f.Status != 0 {
		o.Set("status", f.Status)
	}
	return o
}

// installFailureText は localInstallFailure の 1 行（無ければ ""）。
func installFailureText(lang i18n.Lang, o *jsonorder.Object, loc *time.Location) string {
	reason := getStr(o, "reason", "")
	if o == nil || reason == "" {
		return ""
	}
	var why string
	switch reason {
	case usagesnap.FailUnreachable:
		why = i18n.T(lang, "cli.summary.install_fail.unreachable")
		if s := intOf(get(o, "status", int64(0))); s != 0 {
			why = i18n.T(lang, "cli.summary.install_fail.server_error", "status", s)
		}
	case usagesnap.FailRejected:
		why = i18n.T(lang, "cli.summary.install_fail.rejected", "status", intOf(get(o, "status", int64(0))))
	case usagesnap.FailClient:
		why = i18n.T(lang, "cli.summary.install_fail.client_error")
	default:
		why = reason // 新しい版が書いた知らないキーはそのまま出す
	}
	return i18n.T(lang, "cli.summary.install_report_failed", "at", localTimeIn(getStr(o, "at", ""), loc), "reason", why,
		"count", intOf(get(o, "count", int64(0))))
}

// localUsageFailure は、この PC の付与のフックが送れていないこと（最後の失敗と、このプロジェクトで再送を待っている件数）。
// どちらも無ければ nil。フックの失敗はフックの中では誰にも見えない（操作を妨げないよう黙って 0 で終わる）ので、
// 利用者と AI が毎セッション読む要約に出す（internal/client/usagesnap の failure.go）。再送はプロジェクトごとなので、
// 数えるのはこのプロジェクト（API の URL + slug）の置き場だけ（ほかのプロジェクトの分は、そのプロジェクトの要約に出る）。
func localUsageFailure(e env.Env, project string) *jsonorder.Object {
	dir := usagesnap.StateDir(e)
	f := usagesnap.ReadFailure(dir)
	spooled := len(usagesnap.SpoolFiles(usagesnap.SpoolDir(dir, e.Value(env.APIURL), project)))
	if f == nil && spooled == 0 {
		return nil
	}
	o := jsonorder.NewObject().Set("spooled", spooled)
	if f != nil {
		o.Set("reason", f.Reason).Set("at", f.At.UTC().Format(time.RFC3339)).Set("count", f.Count)
		if f.Status != 0 {
			o.Set("status", f.Status)
		}
	}
	return o
}

// usageFailureText は localUsageFailure の 1 行（無ければ ""）。
func usageFailureText(lang i18n.Lang, o *jsonorder.Object, loc *time.Location) string {
	if o == nil || len(o.Keys()) == 0 {
		return ""
	}
	spooled := intOf(get(o, "spooled", int64(0)))
	reason := getStr(o, "reason", "")
	if reason == "" {
		return i18n.TN(lang, "cli.summary.usage_spooled", int(spooled), "count", spooled)
	}
	var why string
	switch reason {
	case usagesnap.FailUnreachable:
		why = i18n.T(lang, "cli.summary.usage_fail.unreachable")
	case usagesnap.FailRejected:
		why = i18n.T(lang, "cli.summary.usage_fail.rejected", "status", intOf(get(o, "status", int64(0))))
	case usagesnap.FailNoToken:
		why = i18n.T(lang, "cli.summary.usage_fail.no_token")
	case usagesnap.FailSpool:
		why = i18n.T(lang, "cli.summary.usage_fail.spool_failed")
	case usagesnap.FailClient:
		why = i18n.T(lang, "cli.summary.usage_fail.client_error")
	default:
		why = reason // 新しい版が書いた知らないキーはそのまま出す
	}
	return i18n.TN(lang, "cli.summary.usage_send_failed", int(spooled), "at", localTimeIn(getStr(o, "at", ""), loc), "reason", why,
		"count", intOf(get(o, "count", int64(0))), "spooled", spooled)
}

// localTranscriptState は会話記録の自動送信（DESIGN.md §9-8「hook」）の、この PC での状態。auto は 2 つの鍵の組み合わせ
// （on: 端末のオプトインとルールの両方が入・opt_in_off: ルールは入だが端末のオプトインが切・rule_off: サーバが返したルールが切）。
// ルールは summary の応答の session_transcripts（server）を先に使い、返さない古いサーバでは覚えた値に戻る
// （古いサーバで、覚えたルールが切か覚えていなければ auto は載せない）。覚えた値は push の応答からしか作られないので、
// 端末のオプトインが無いと一度も覚えず、ルールが切でも何も出なかった。server は表示だけに使い、覚えた値のファイルは
// 書き換えない（hook が送るかどうかは覚えた値で決まるので、表示のために hook の挙動を変えない）。
// rule_off のときは端末のオプトインの有無を opt_in に載せる（無ければ、ルールを入れた後に要る変数のことも添える）。
// 失敗と退避の件数は usagesnap の transcript-failure.json と transcript-spool（このプロジェクトの分）。出すものが無ければ nil。
// 両方の鍵が入なのに送る hook の配線が無い AI は unwired に挙げ、配線し直す init のコマンドを rewire に載せる（正本では載せない）。
// 鍵のどちらかが切なら hook は配線があっても送らないので、配線は見ない（`init --no-transcript` は控えに残らないので、鍵が両方とも入で外した利用者には案内が出る）。
// agent は SessionStart の hook から呼ばれたときの AI（その AI の設定だけを見る）。手で打った要約では空で、Claude Code と Codex を見る。
func localTranscriptState(e env.Env, root, project, agent string, server *bool) *jsonorder.Object {
	dir := usagesnap.StateDir(e)
	f := usagesnap.ReadTranscriptFailure(dir)
	spooled := len(usagesnap.SpoolFiles(usagesnap.TranscriptSpoolDir(dir, e.Value(env.APIURL), project)))
	rule, _, known := usagesnap.TranscriptsRule(usagesnap.Options{Env: env.Overlay(e, map[string]string{env.Name(env.Project): project})})
	if server != nil {
		rule, known = *server, true
	}
	optIn := usagesnap.TranscriptsOptIn(e)
	auto := ""
	switch {
	case known && rule:
		auto = "opt_in_off"
		if optIn {
			auto = "on"
		}
	case server != nil && !*server:
		auto = "rule_off"
	}
	if auto == "" && f == nil && spooled == 0 {
		return nil
	}
	o := jsonorder.NewObject()
	if auto != "" {
		o.Set("auto", auto)
	}
	if auto == "rule_off" {
		o.Set("opt_in", optIn)
	}
	if auto == "on" && root != "" {
		if agents := transcriptUnwired(root, agent); len(agents) > 0 {
			list := make([]any, len(agents))
			for i, a := range agents {
				list[i] = a
			}
			o.Set("unwired", list)
			if !IsSelfRepo(root) {
				o.Set("rewire", transcriptRewireCommand(e, root, project, agents))
			}
		}
	}
	if f != nil || spooled > 0 {
		o.Set("spooled", spooled)
	}
	if f != nil {
		o.Set("reason", f.Reason).Set("at", f.At.UTC().Format(time.RFC3339)).Set("count", f.Count)
		if f.Status != 0 {
			o.Set("status", f.Status)
		}
		if f.Files != 0 {
			o.Set("files", f.Files)
		}
		if usagesnap.ValidFailureCode(f.Code) {
			o.Set("code", f.Code)
		}
	}
	return o
}

// transcriptStateText は localTranscriptState の行（鍵の状態の 1 行と、送れていないときの 1 行。無ければ空）。
func transcriptStateText(lang i18n.Lang, o *jsonorder.Object, loc *time.Location) []string {
	if o == nil || len(o.Keys()) == 0 {
		return nil
	}
	var lines []string
	optIn := env.Name(env.SessionTranscripts)
	switch getStr(o, "auto", "") {
	case "on":
		if unwired := get(o, "unwired", nil); jsonorder.Truthy(unwired) {
			// 鍵は入でも送る hook が無いので「送ります」とは言わず、配線のやり直しを案内する
			var names []string
			for _, a := range unwired.([]any) {
				names = append(names, jsonorder.Str(a))
			}
			agents := strings.Join(names, ", ")
			if cmd := getStr(o, "rewire", ""); cmd != "" {
				lines = append(lines, i18n.T(lang, "cli.summary.transcript_unwired", "agents", agents, "cmd", cmd))
			} else {
				lines = append(lines, i18n.T(lang, "cli.summary.transcript_unwired.self_repo", "agents", agents))
			}
			break
		}
		lines = append(lines, i18n.T(lang, "cli.summary.transcript_auto_on", "env", optIn))
	case "opt_in_off":
		lines = append(lines, i18n.T(lang, "cli.summary.transcript_auto_opt_in_off", "env", optIn))
	case "rule_off":
		if truthy(o, "opt_in") {
			lines = append(lines, i18n.T(lang, "cli.summary.transcript_rule_off"))
		} else {
			lines = append(lines, i18n.T(lang, "cli.summary.transcript_rule_off.no_opt_in", "env", optIn))
		}
	}
	spooled := intOf(get(o, "spooled", int64(0)))
	reason := getStr(o, "reason", "")
	switch {
	case reason != "":
		var why string
		switch reason {
		case usagesnap.FailUnreachable:
			why = i18n.T(lang, "cli.summary.usage_fail.unreachable")
		case usagesnap.FailNoToken:
			why = i18n.T(lang, "cli.summary.transcript_fail.no_token")
		case usagesnap.FailRejected:
			status := intOf(get(o, "status", int64(0)))
			switch code := getStr(o, "code", ""); {
			case code == "transcript_quota":
				why = i18n.T(lang, "cli.summary.transcript_fail.quota", "status", status, "code", code)
			case usagesnap.ValidFailureCode(code):
				why = i18n.T(lang, "cli.summary.transcript_fail.rejected_code", "status", status, "code", code)
			default:
				why = i18n.T(lang, "cli.summary.transcript_fail.rejected", "status", status)
			}
		case usagesnap.FailProxyLimit:
			why = i18n.T(lang, "cli.summary.transcript_fail.proxy_limit")
		case usagesnap.FailSpool:
			why = i18n.T(lang, "cli.summary.transcript_fail.spool_failed")
		case usagesnap.FailClient:
			why = i18n.T(lang, "cli.summary.transcript_fail.client_error")
		case usagesnap.FailTranscriptRejected:
			why = i18n.T(lang, "cli.summary.transcript_fail.converted", "files", intOf(get(o, "files", int64(0))))
		case usagesnap.FailTranscriptRewritten:
			why = i18n.T(lang, "cli.summary.transcript_fail.rewritten")
		default:
			why = reason // 新しい版が書いた知らないキーはそのまま出す
		}
		lines = append(lines, i18n.TN(lang, "cli.summary.transcript_send_failed", int(spooled), "at", localTimeIn(getStr(o, "at", ""), loc),
			"reason", why, "count", intOf(get(o, "count", int64(0))), "spooled", spooled))
	case spooled > 0:
		lines = append(lines, i18n.TN(lang, "cli.summary.transcript_spooled", int(spooled), "count", spooled))
	}
	return lines
}

// lookPathFn・executableFn は PATH の探し方と実行中の looptrack の場所（テストで差し替える）。
var (
	lookPathFn   = exec.LookPath
	executableFn = os.Executable
)

// pathMissingNote は、サーバ版の導入（控えの置き方が server）で PATH から looptrack を解決できないときの注意（それ以外は ""）。
// スキル・規律・hook の案内は looptrack を名前で呼ぶので、解決できないと AI が打つコマンドが動かない。直し方は setup の手順の
// 再実行（置き場を PATH に足す）で、導入済みで手順が返らないときは doctor が PATH を足すコマンドを示す。
//
// SessionStart の hook として動くときに見る PATH は、AI のアプリが hook に渡す PATH（アプリのプロセスの環境）で、AI がコマンドを
// 流すシェルの PATH とは別のもの。シェルの PATH は起動ファイルを読むぶん広いことがあるので、ここで見つからなくてもシェルでは
// 見つかることがある（アプリを開き直すまでの間など）。直し方はどちらでも「開き直す」なので、案内はそろえる。
func pathMissingNote(lang i18n.Lang, root string) string {
	if source, _ := installFiles(root); source != "server" {
		return ""
	}
	if p, err := lookPathFn("looptrack"); err == nil && p != "" {
		return ""
	}
	doctor := "looptrack doctor"
	if exe, err := executableFn(); err == nil && exe != "" {
		if runtime.GOOS == "windows" {
			doctor = "& '" + strings.ReplaceAll(exe, "'", "''") + "' doctor"
		} else {
			doctor = `"` + exe + `" doctor`
		}
	}
	// 正本（looptrack 自身のリポジトリ）では init をしないので、取得と PATH だけを案内する
	if IsSelfRepo(root) {
		return i18n.T(lang, "cli.summary.path_missing.self_repo", "doctor", doctor)
	}
	return i18n.T(lang, "cli.summary.path_missing", "doctor", doctor)
}
