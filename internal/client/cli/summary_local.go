package cli

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
	"github.com/howashoji/looptrack/internal/i18n"
)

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
