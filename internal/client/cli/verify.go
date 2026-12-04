package cli

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/verify"
	"github.com/howashoji/looptrack/internal/i18n"
)

// Exit は「エラー: …」を出さずに、その終了コードで終える（出力は済ませてある）。Main が Code を返す。
type Exit struct{ Code int }

func (e *Exit) Error() string { return fmt.Sprintf("exit %d", e.Code) }

// cmdVerify は受け入れ条件の検証コマンドを実行して記録する（DESIGN §9-3-2）。
// 終了コード: 全成功 0・失敗あり 1・節なし 2（何も記録しない）・記録の送信に失敗 1（手元の結果は表示する）。
// --expect-fail では、赤を記録したら 0・全部成功して記録しなかったら ExitVerifyAllPassed（3）。
func cmdVerify(c *Ctx, v *Values) error {
	cl, err := c.Client()
	if err != nil {
		return err
	}
	if cl.BaseURL == "" {
		fmt.Fprintln(c.Stderr, i18n.T(c.Lang, "cli.err.verify_api_only",
			"url_env", env.Name(env.APIURL), "project_env", env.Name(env.Project)))
		return &Exit{2}
	}
	if err := checkVerifyFlags(v); err != nil {
		return err
	}
	// 添付は要求を送る前に全部読んで秘密の検査を通す（止まるなら、サーバに何も送らず、長い実行の前に止める）
	files, err := readAttachments(v.List("attach"))
	if err != nil {
		return err
	}
	plan, issueID, path, err := c.fetchVerifyPlan(cl, v)
	if err != nil {
		return err
	}
	commands := verify.Commands(plan)
	if done, err := c.showVerifyPlan(v, plan, issueID, commands); done {
		return err
	}
	run, err := c.runVerifyCommands(v, plan, issueID, commands)
	if err != nil {
		return err
	}
	defer run.close()
	if v.Bool("expect_fail") {
		return c.recordVerifyRed(cl, issueID, run.sha, run.dir, run.results, v.Bool("json"))
	}
	return c.recordVerify(cl, v, issueID, path, run, files)
}

// checkVerifyFlags は旗の組み合わせを検査する。
func checkVerifyFlags(v *Values) error {
	// --list・--last は実行も記録もしないので、添付を受け取っても付ける先が無い。黙って捨てずに止める
	if (v.Bool("list") || v.Bool("last")) && (len(v.List("attach")) > 0 || v.Bool("attach_output")) {
		return i18n.Errorf("cli.err.verify_attach_with_read")
	}
	// --expect-fail（着手時の赤）は実行して赤だけを記録する。読むだけの --list・--last とは組めず、添付も受け取らない
	if v.Bool("expect_fail") && (v.Bool("list") || v.Bool("last") || len(v.List("attach")) > 0 || v.Bool("attach_output")) {
		return i18n.Errorf("cli.err.verify_expect_fail_combo")
	}
	return nil
}

// fetchVerifyPlan は検証の計画を取る。サーバが返したイシューの ID が引数と違えば（別名で引いたとき）その ID に替える。
func (c *Ctx) fetchVerifyPlan(cl *api.Client, v *Values) (plan *jsonorder.Object, issueID, path string, err error) {
	issueID = v.Str("id")
	if path, err = c.verifyPath(issueID); err != nil {
		return nil, "", "", err
	}
	if plan, err = verify.Fetch(cl, path); err != nil {
		return nil, "", "", err
	}
	if id := plan.String("id"); id != "" && id != issueID {
		issueID = id
		if path, err = c.verifyPath(issueID); err != nil {
			return nil, "", "", err
		}
	}
	return plan, issueID, path, nil
}

// showVerifyPlan は、実行しない場合（検証コマンドの節が無い・--list・--last）の表示を出す。
// 実行しないなら done が真で、cmdVerify はそのまま err を返す。
func (c *Ctx) showVerifyPlan(v *Values, plan *jsonorder.Object, issueID string, commands []string) (done bool, err error) {
	if len(commands) == 0 {
		if v.Bool("json") {
			c.PrintJSON(plan)
		} else if msg := plan.String("message"); msg != "" {
			c.Println(msg)
		} else {
			c.Println(i18n.T(c.Lang, "cli.verify.no_commands", "id", issueID))
		}
		return true, &Exit{2}
	}
	if v.Bool("list") || v.Bool("last") {
		switch {
		case v.Bool("json"):
			c.PrintJSON(plan)
		case v.Bool("list"):
			x, _ := plan.Get("text")
			c.Println(jsonorder.Str(x))
		default:
			c.printVerifyLast(plan)
		}
		return true, nil
	}
	return false, nil
}

// verifyRun は検証コマンドを実行した結果。
type verifyRun struct {
	results        []verify.Result
	sha, dir       string
	passed, failed int
	cached         int
	summary        string
	full           *os.File // --attach-output の全文の控え（無ければ nil）
}

// close は全文の控えの一時ファイルを閉じて消す。
func (r *verifyRun) close() {
	if r.full != nil {
		r.full.Close()
		os.Remove(r.full.Name())
	}
}

// runVerifyCommands は検証コマンドを走らせ、手元に結果を出す（記録は送らない）。
func (c *Ctx) runVerifyCommands(v *Values, plan *jsonorder.Object, issueID string, commands []string) (*verifyRun, error) {
	timeout, total := v.Float("timeout"), v.Float("total_timeout")
	if !(timeout > 0) || !(total > 0) {
		return nil, i18n.Errorf("cli.err.verify_timeout")
	}

	// 受け入れ条件の節が更新されたのに検証コマンドの節が起票時のままなら、走らせる前に注記を出す（DESIGN.md §9-3-4）
	if x, _ := plan.Get("section_drift"); jsonorder.Truthy(x) && !v.Bool("json") {
		c.Println(i18n.T(c.Lang, "domain.verify.section_drift", "id", issueID, "command", "looptrack issue verify "+issueID))
	}

	dir := verify.Root(context.Background(), c.Env.Get("CLAUDE_PROJECT_DIR"))
	sha := plan.String("body_sha256")
	asJSON := v.Bool("json")
	if !asJSON {
		c.Println(i18n.T(c.Lang, "cli.verify.running", "id", issueID, "count", len(commands), "dir", dir, "sha", cutRunes(sha, 8)))
	}
	opts := verify.Options{
		Dir: dir, Env: verify.Env(os.Environ(), issueID),
		Timeout: seconds(timeout), TotalTimeout: seconds(total),
	}
	run := &verifyRun{sha: sha, dir: dir}
	// --attach-output: 切る前の出力の全文を一時ファイルに控える（記録の output_tail は今までどおり末尾だけ）
	if v.Bool("attach_output") {
		full, err := os.CreateTemp("", "looptrack-verify-*.log")
		if err != nil {
			return nil, err
		}
		run.full = full
		opts.Full = full
	}
	if !asJSON {
		opts.Before = func(i, n int, command string) { c.Printf("[%d/%d] $ %s\n", i, n, command) }
		opts.After = func(i, n int, r verify.Result) {
			c.Println(verify.Line(c.Lang, i, n, r))
			if r.Status == verify.StatusFail || r.Status == verify.StatusTimeout {
				if t := verify.IndentTail(r.OutputTail, verify.ShowLines); t != "" {
					c.Println(t)
				}
			}
		}
	}
	run.results = verify.RunAll(commands, opts)
	run.passed, run.failed = verify.Count(run.results)
	run.summary = i18n.T(c.Lang, "cli.verify.passed", "passed", run.passed, "total", len(run.results))
	if run.failed > 0 {
		run.summary += i18n.T(c.Lang, "cli.verify.failed", "failed", run.failed)
	}
	// 結果キャッシュの印（(cached)）があったら手元にも注記を出す（記録にも残る）
	for _, r := range run.results {
		if r.Cached {
			run.cached++
		}
	}
	if run.cached > 0 && !asJSON {
		c.Println(i18n.T(c.Lang, "cli.verify.cached_note", "count", run.cached))
	}
	return run, nil
}

// recordVerify は添付と検証の記録をサーバへ送り、結果を手元に出す。
// 終了コードは、記録を送れなければ 1・失敗したコマンドがあれば 1・それ以外は 0。
func (c *Ctx) recordVerify(cl *api.Client, v *Values, issueID, path string, run *verifyRun, files []attachFile) error {
	asJSON := v.Bool("json")
	results, sha, dir, passed, failed, summary, cached := run.results, run.sha, run.dir, run.passed, run.failed, run.summary, run.cached
	var err error
	var res any
	var sendErr string
	sent := false
	cachedDropped := false
	if run.full != nil {
		f, err := c.outputAttachment(run.full, issueID)
		if err != nil {
			return err
		}
		files = append([]attachFile{f}, files...)
	}
	// 添付を先に送り、その ID を記録に付ける。添付を送れなければ記録もしない（エビデンスの無い記録を黙って残さない）
	var attachIDs []any
	body := verify.Body(sha, results, dir)
	err = nil
	if len(files) > 0 {
		ids, _, aerr := c.uploadAttachments(cl, issueID, files, asJSON)
		attachIDs = ids
		if aerr != nil {
			err = aerr
		} else {
			body.Set("attachments", ids)
		}
	}
	var r any
	if err == nil {
		r, err = verify.Send(cl, path, body)
	}
	// cached の欄を知らない版のサーバは本文を丸ごと拒む。注記だけを捨てて、検証の記録そのものは残す
	// （記録が残らない方が害が大きい。注記が落ちたことは下で手元に出す）。
	if err != nil && len(attachIDs) == len(files) && unknownFieldRejected(err) && verify.StripCached(body) {
		if r2, err2 := verify.Send(cl, path, body); err2 == nil {
			r, err, cachedDropped = r2, nil, true
		}
	}
	if err != nil {
		var ae *api.Error
		var ce *api.ConnError
		switch {
		case errors.As(err, &ae):
			sendErr = ae.Text(c.Lang)
			if ae.Status == 401 {
				sendErr = i18n.T(c.Lang, "cli.err.unauthorized", "message", sendErr, "relogin", api.Relogin(c.Lang))
			}
		case errors.As(err, &ce):
			sendErr = i18n.Text(c.Lang, ce)
		default:
			var ie *i18n.Error
			if !errors.As(err, &ie) {
				return err
			}
			sendErr = i18n.Text(c.Lang, err) // 添付を送れない理由（古いサーバ・読めない応答）
		}
	} else {
		res, sent = r, true
	}
	if sent && cachedDropped && !asJSON {
		c.Println(i18n.T(c.Lang, "cli.verify.cached_not_recorded"))
	}
	// 注記を落としたことは記録の側にも残す。残さないと、後からコメントを読む人には
	// 「キャッシュが無かった」のか「サーバが古くて落ちた」のか区別が付かない。
	// 古いサーバも知っている経路（コメントの追加）で 1 行足す。失敗しても検証の記録は済んでいるので、手元に出すだけにする。
	if sent && cachedDropped {
		if err := c.recordCachedDropped(cl, issueID, cached); err != nil {
			fmt.Fprintln(c.Stderr, i18n.T(c.Lang, "cli.verify.cached_dropped_comment_failed", "reason", sendErrText(c, err)))
		}
	}
	if asJSON {
		var errv any
		if !sent {
			errv = sendErr
		}
		out := jsonorder.NewObject().Set("id", issueID).Set("body_sha256", sha).Set("ok", failed == 0).
			Set("passed", passed).Set("failed", failed).Set("results", verify.ResultsJSON(results)).
			Set("recorded", sent).Set("cached_not_recorded", cachedDropped).Set("response", res).Set("error", errv)
		if len(files) > 0 { // 添付を付けた実行だけ（付けない実行の出力はこれまでと同じ）
			out.Set("attachments", attachIDs)
		}
		c.PrintJSON(out)
	} else {
		var ms int64
		for _, r := range results {
			ms += r.DurationMS
		}
		c.Println(i18n.T(c.Lang, "cli.verify.result", "summary", summary, "seconds", fmt.Sprintf("%.1f", float64(ms)/1000)))
	}
	if !sent {
		fmt.Fprintln(c.Stderr, i18n.T(c.Lang, "cli.err.prefix", "message", i18n.T(c.Lang, "cli.err.verify_send", "reason", sendErr)))
		return &Exit{1}
	}
	if !asJSON {
		msg := ""
		if o, ok := res.(*jsonorder.Object); ok {
			msg = o.String("message")
		}
		if msg == "" {
			msg = i18n.T(c.Lang, "cli.verify.recorded", "id", issueID)
		}
		c.Println(msg)
		printBudgetNotice(c, res)
		if o, ok := res.(*jsonorder.Object); ok && o.String("repeat_notice") != "" { // 同じコマンドの連続失敗（サーバが判定する）
			c.Println(o.String("repeat_notice"))
		}
	}
	if err := c.afterChange(res, issueID, "verify"); err != nil {
		return err
	}
	if failed > 0 {
		return &Exit{1}
	}
	return nil
}

// ExitVerifyAllPassed は --expect-fail で全部のコマンドが成功したときの終了コード（赤を記録しない）。
// 0（記録した）・1（送信の失敗）・2（節なし）と重ならない値にする。
const ExitVerifyAllPassed = 3

// recordVerifyRed は --expect-fail の結果を送る（DESIGN.md §9-3-4「着手時の赤」）。失敗（fail か timeout）が 1 行以上なら
// POST /issues/<id>/verify/red で赤の記録を 1 件残して 0 で終わる。失敗が 1 行も無ければ（ok と skipped だけ）何も送らずに理由を出して ExitVerifyAllPassed で終わる。
// 経路を分けたので、この経路を知らない古いサーバは 404 unknown_api で拒み、通常の verify の記録は残らない。
func (c *Ctx) recordVerifyRed(cl *api.Client, issueID, sha, dir string, results []verify.Result, asJSON bool) error {
	red := 0
	for _, r := range results {
		if r.Status == verify.StatusFail || r.Status == verify.StatusTimeout {
			red++
		}
	}
	out := func(recorded bool, res, errv any) {
		if !asJSON {
			return
		}
		passed, failed := verify.Count(results)
		c.PrintJSON(jsonorder.NewObject().Set("id", issueID).Set("body_sha256", sha).Set("expect_fail", true).Set("red", red).
			Set("passed", passed).Set("failed", failed).Set("results", verify.ResultsJSON(results)).
			Set("recorded", recorded).Set("response", res).Set("error", errv))
	}
	if red == 0 {
		out(false, nil, nil)
		if !asJSON {
			c.Println(i18n.T(c.Lang, "cli.verify.red_all_passed", "id", issueID))
		}
		return &Exit{ExitVerifyAllPassed}
	}
	path, err := c.verifyRedPath(issueID)
	if err != nil {
		return err
	}
	res, err := verify.Send(cl, path, verify.Body(sha, results, dir))
	if err != nil {
		var ae *api.Error
		errors.As(err, &ae)
		reason := sendErrText(c, err)
		if api.IsUnknownAPI(err) {
			reason = i18n.T(c.Lang, "cli.err.verify_red_unsupported")
		} else if ae != nil && ae.Status == 401 {
			reason = i18n.T(c.Lang, "cli.err.unauthorized", "message", reason, "relogin", api.Relogin(c.Lang))
		}
		out(false, nil, reason)
		fmt.Fprintln(c.Stderr, i18n.T(c.Lang, "cli.err.prefix", "message", i18n.T(c.Lang, "cli.err.verify_send", "reason", reason)))
		return &Exit{1}
	}
	out(true, res, nil)
	if !asJSON {
		msg := ""
		if o, ok := res.(*jsonorder.Object); ok {
			msg = o.String("message")
		}
		if msg == "" {
			msg = i18n.T(c.Lang, "cli.verify.red_recorded", "id", issueID)
		}
		c.Println(i18n.T(c.Lang, "cli.verify.red_result", "id", issueID, "red", red, "total", len(results)))
		c.Println(msg)
		printBudgetNotice(c, res)
	}
	return c.afterChange(res, issueID, "verify")
}

// verifyRedPath は /issues/<id>/verify/red?project=<slug>。
func (c *Ctx) verifyRedPath(id string) (string, error) {
	slug, err := c.Project()
	if err != nil {
		return "", err
	}
	return "/issues/" + api.PathEscape(id) + "/verify/red?" + url.Values{"project": {slug}}.Encode(), nil
}

// outputAttachment は控えた出力の全文を添付の形にする（文字コードを揃えてマスクする。切りはしない）。
// マスクした後なので秘密の検査には当たらないはずだが、ほかの添付と同じ関所を通す。
func (c *Ctx) outputAttachment(full *os.File, issueID string) (attachFile, error) {
	raw, err := os.ReadFile(full.Name())
	if err != nil {
		return attachFile{}, err
	}
	data := []byte(verify.FullText(raw))
	name := "verify-output-" + issueID + ".txt"
	if err := checkAttachText(name, data); err != nil {
		return attachFile{}, err
	}
	return attachFile{Path: name, Name: name, MediaType: "text/plain; charset=utf-8", Data: data}, nil
}

// recordCachedDropped は、結果キャッシュの注記を外して記録したことをイシューのコメントに 1 行残す。
func (c *Ctx) recordCachedDropped(cl *api.Client, id string, count int) error {
	path, err := c.issuePath(id, "/comments")
	if err != nil {
		return err
	}
	_, err = c.send(cl, http.MethodPost, path,
		jsonorder.NewObject().Set("text", i18n.T(c.Lang, "cli.verify.cached_dropped_comment", "count", count)))
	return err
}

// sendErrText は送信の誤りを利用者向けの文面にする。
func sendErrText(c *Ctx, err error) string {
	var ae *api.Error
	var ce *api.ConnError
	switch {
	case errors.As(err, &ae):
		return ae.Text(c.Lang)
	case errors.As(err, &ce):
		return i18n.Text(c.Lang, ce)
	}
	return err.Error()
}

// unknownFieldRejected は「本文に知らない欄がある」としてサーバが拒んだ応答か
// （サーバは JSON を解釈できない要求をすべて 400 invalid_json にする）。
func unknownFieldRejected(err error) bool {
	var ae *api.Error
	return errors.As(err, &ae) && ae.Status == http.StatusBadRequest && ae.Code == "invalid_json"
}

// verifyPath は /issues/<id>/verify?project=<slug>。
func (c *Ctx) verifyPath(id string) (string, error) {
	slug, err := c.Project()
	if err != nil {
		return "", err
	}
	return "/issues/" + api.PathEscape(id) + "/verify?" + url.Values{"project": {slug}}.Encode(), nil
}

// printVerifyLast は直近の verify の記録を 1 行で出す。
func (c *Ctx) printVerifyLast(plan *jsonorder.Object) {
	loc, _ := serverTZ(c.Lang, plan) // 時刻は応答の timezone（サーバのローカル時刻）で描く
	last := plan.Object("last")
	if last == nil || len(last.Keys()) == 0 {
		c.Println(i18n.T(c.Lang, "cli.verify.last.none"))
		return
	}
	num := func(k string) int64 { x, _ := last.Get(k); n, _ := jsonorder.Int(x); return n }
	passed, failed := num("passed"), num("failed")
	head := i18n.T(c.Lang, "cli.verify.passed", "passed", passed, "total", passed+failed)
	if failed != 0 {
		head += i18n.T(c.Lang, "cli.verify.failed", "failed", failed)
	}
	state := i18n.T(c.Lang, "cli.verify.last.stale")
	if x, _ := plan.Get("current"); jsonorder.Truthy(x) {
		state = i18n.T(c.Lang, "cli.verify.last.current")
	}
	// 直近の verify が MCP の自己申告（report_verify）なら印を足す
	if x, _ := last.Get("self_reported"); jsonorder.Truthy(x) || last.String("via") == "mcp" {
		state += i18n.T(c.Lang, "cli.sep.list") + i18n.T(c.Lang, "cli.verify.self_reported")
	}
	// 結果キャッシュの印があった記録なら注記を足す
	if x, _ := last.Get("cached"); jsonorder.Truthy(x) {
		state += i18n.T(c.Lang, "cli.sep.list") + i18n.T(c.Lang, "cli.verify.cached")
	}
	orDash := func(k string) string {
		if x, _ := last.Get(k); jsonorder.Truthy(x) {
			return jsonorder.Str(x)
		}
		return "-"
	}
	c.Println(i18n.T(c.Lang, "cli.verify.last", "time", localTimeIn(last.String("at"), loc), "head", head, "state", state,
		"host", orDash("host"), "workspace", orDash("workspace")))
	rv, _ := last.Get("results")
	list, _ := rv.([]any)
	for i, x := range list {
		r := verify.ResultFromJSON(x)
		c.Println(verify.Line(c.Lang, i+1, len(list), r))
		if r.Status != verify.StatusSkipped {
			if t := verify.IndentTail(r.OutputTail, math.MaxInt); t != "" {
				c.Println(t)
			}
		}
	}
}

// seconds は秒（小数可）を Duration にする。
func seconds(s float64) time.Duration {
	if s >= math.MaxInt64/float64(time.Second) {
		return time.Duration(math.MaxInt64)
	}
	return time.Duration(s * float64(time.Second))
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// printBudgetNotice は記録の応答の budget_notice（トークンの上限を超えたイシューだけ・古いサーバは返さない）を、
// 記録の行の後に出す。通常の記録と着手時の赤の記録で同じ位置に出す。
func printBudgetNotice(c *Ctx, res any) {
	if o, ok := res.(*jsonorder.Object); ok && o.String("budget_notice") != "" {
		c.Println(o.String("budget_notice"))
	}
}
