package core

// SessionStart の summary（CLI の `summary --limit 12 --agent <AI>`、Copilot は `--hook-json` 付き）。
// 本文は `looptrack issue summary`（internal/client/cli）が作る。ここは読み取り専用で呼び、出力を additionalContext にする
// （AI ごとの形は hookio.Render。Copilot は --hook-json と同じくトップレベルと hookSpecificOutput の両方に置く）。
// SessionStart を止めない: CLI が失敗したら何も出さない（summary は 1 要求 2 秒で打ち切る）。

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/cli"
	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/client/session"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// summaryLimit は着手可能の表示件数の既定（init が書く配線の --limit 12）。
const summaryLimit = 12

// Summary は `looptrack hook summary --agent <AI> [--limit N]`。
func Summary(ctx context.Context, c *Call, ev hookio.Event) (hookio.Result, error) {
	c.reportPresence(ev)
	limit := summaryLimit
	if v, ok := c.arg("--limit"); ok {
		n, err := strconv.Atoi(v)
		if err != nil {
			return hookio.Result{}, err
		}
		limit = n
	}
	args := []string{"summary", "--limit", strconv.Itoa(limit)}
	if !ev.AgentGuessed {
		// 導入済みをサーバへ知らせる。配線に --agent が無い（推測した）ときは知らせない（CLI の --agent なしと同じ）
		args = append(args, "--agent", string(ev.Agent))
	}
	// 要求に付けるセッション ID は 明示の LOOPTRACK_SESSION_ID → hook の入力の session_id → AI の環境変数 の順
	// （hook の環境には AI の環境変数が渡らないことがあり、そのままでは X-Looptrack-Session が付かず、
	// 別のセッションの要約と「別のセッションが着手しています」の注記を出せない）
	vars := session.WithHookSession(*c.Vars, rawString(ev.Raw, "session_id", "sessionId"))
	var out bytes.Buffer
	code := cli.Main(args, cli.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: io.Discard}, vars)
	text := strings.TrimSpace(out.String())
	if code != 0 || text == "" {
		if summaryConfigured(vars) {
			// サーバとプロジェクトの設定があるのに要約を取れない（届かない・時間切れ・ログインしていない・形の違う応答）。
			// --agent を付けた CLI はこのとき何も出さずに 0 で終えるので、空の出力も失敗に数える。設定が無いのは該当なしで、控えない
			hookio.NoteFailure(ctx, "summary: failed")
		}
		// 以前の CLI も失敗したときは（--hook-json では）出力を捨てた。取り消せないコマンドのルールの写しが無いままなら、
		// git ガードがそのルールで何も止めないことだけを 1 行で知らせる（取れなかった要約の代わりは出さない）
		return hookio.Result{Context: irreversibleUnknown(c, vars)}, nil
	}
	return hookio.Result{Context: text}, nil
}

// summaryConfigured は、サーバの URL とプロジェクトの設定があるか（irreversibleUnknown・usage の写しと同じ判定）。
func summaryConfigured(vars env.Env) bool {
	base, _ := vars.Setting(env.APIURL)
	project, _ := vars.Setting(env.Project)
	return usagesnap.ProjectKey(base, project) != ""
}

// irreversibleUnknown は、取り消せないコマンドのルールの写しが無いまま要約を取れなかったときの 1 行（出さないときは ""）。
// 出すのは、この作業場所に loop の kit が入っていて（cli.LoopInstalled）、サーバとプロジェクトとトークンの設定があり、
// 写しが無いときだけ。loop の無い利用者・設定の済んでいない構成・写しのある構成（古い写しでも判定できる）では出さない。
func irreversibleUnknown(c *Call, vars env.Env) string {
	base, _ := vars.Setting(env.APIURL)
	project, _ := vars.Setting(env.Project)
	if usagesnap.ProjectKey(base, project) == "" || usagesnap.StateDir(vars) == "" {
		return ""
	}
	if !cli.LoopInstalled(c.root()) {
		return ""
	}
	if _, known := hookstate.Rules(vars); known {
		return ""
	}
	// トークンの有無は summary と同じ判定（値は使わない。ローカルモードのサーバはトークンなしで呼べる）
	cl, err := api.New(vars)
	if err != nil || cl.BaseURL == "" {
		return ""
	}
	if tok, _, err := cl.TokenSource(cl.BaseURL); err != nil || (tok == "" && !cl.LocalMode(cl.BaseURL)) {
		return ""
	}
	return i18n.T(c.lang(), "core.summary.irreversible_unknown")
}
