package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/howashoji/looptrack/internal/guide"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// MCP の接続設定だけで導入が完了するための仕組み（設計は DESIGN.md §6）。
//   - 接続の記録: initialize の clientInfo を接続（Mcp-Session-Id）ごとに DB へ記録する（/im/mcp は stateless のため）
//   - setup ツール: 接続してきた AI の種類に合わせた導入手順と、配布物の SHA-256・取得 URL（期限つきの券）を返す
//   - 導入済み通知: フック（SessionStart の looptrack hook）が POST /projects/{slug}/install で知らせる。
//     未導入・フック未承認・配布物が古い間は、MCP のツール結果に導入・更新の指示を付け続ける
//   - prompts: ループの定型（loop）と導入（setup）

const (
	agentClaudeCode = "claude-code"
	agentCodex      = "codex"
	agentCopilot    = "copilot"
	agentOther      = "other"

	mcpSessionHeader = "Mcp-Session-Id"
	maxMCPPeek       = 1 << 20 // initialize を探すために読む本文の上限
	setupTicketTTL   = time.Hour
	setupTicketKind  = "dist"
	setupNoticeMeta  = "looptrack/notice" // ツール結果に付けた導入の指示の印（_meta のキー）
)

var agentKinds = []string{agentClaudeCode, agentCodex, agentCopilot, agentOther}

// ---------------------------------------------------------------- MCP: setup ツール・prompts・ツール結果への指示

type setupIn struct {
	projectArg
	Agent string `json:"agent,omitempty" jsonschema:"server.mcp.arg.setup.agent"`
	CLI   string `json:"cli,omitempty" jsonschema:"server.mcp.arg.setup.cli"`
	OS    string `json:"os,omitempty" jsonschema:"server.mcp.arg.setup.os"`
	// 導入済みかを作業ディレクトリの単位で判定する。省略時は従来どおり利用者・プロジェクト・AI の単位
	Workspace string `json:"workspace,omitempty" jsonschema:"server.mcp.arg.setup.workspace"`
	// loop の選択が要るとき、1 回目（loop なし）は問いだけを返し、利用者の答えを付けた 2 回目に答えに合うコマンドを 1 つ返す
	Loop string `json:"loop,omitempty" jsonschema:"server.mcp.arg.setup.loop"`
}

// loopAnswerOf は setup の引数 loop（利用者の答え）を yes / no / 空にそろえる。
func loopAnswerOf(lang i18n.Lang, v string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return "", nil
	case "yes", "y":
		return "yes", nil
	case "no", "n":
		return "no", nil
	}
	return "", &serviceErrorText{i18n.T(lang, "server.mcp.setup.err.loop_answer")}
}

// workspaceName は setup の引数 workspace（絶対パスか名前）の最後の要素。導入済み通知の workspace
// （CLI が送る「導入先ディレクトリの名前」。looptrack は filepath.Base(EvalSymlinks(Root))）と同じ形にそろえる。「/」「\」のどちらの区切りも受ける。空・ルートだけなら空。
func workspaceName(p string) string {
	p = strings.TrimRight(strings.TrimSpace(p), `/\`)
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		p = p[i+1:]
	}
	if p == "." || p == ".." || strings.HasSuffix(p, ":") { // 「C:」のようなドライブだけ
		return ""
	}
	return p
}

type setupStepJSON struct {
	Who     string `json:"who"` // ai（AI が実行。コマンドは利用者の承認を得る）/ human（利用者が行う）
	Title   string `json:"title"`
	Command string `json:"command,omitempty"`
	// 利用者に問う手順（loop を入れるか）の問いの文面。問いだけの結果（ask: loop）の手順にだけ付く。
	// 答えごとのコマンドは返さない（答えを付けて呼び直したときに、答えに合うコマンドを 1 つだけ Command で返す）
	Text string `json:"text,omitempty"`
	// OS が分からないとき、Command は macOS・Linux（sh）、CommandWindows は Windows（PowerShell）
	CommandWindows string `json:"command_windows,omitempty"`
}

// loopQuestion は loop を入れるかの問いの文面（looptrack issue init の問いと同じ。本数は配布物の kit/loop から数える）。
func loopQuestion(lang i18n.Lang, l distLatest) string {
	return i18n.T(lang, "server.mcp.setup.loop.question", "hooks", l.LoopHooks, "rules", l.LoopRules, "skills", l.LoopSkills)
}

// needLoopAsk は loop を入れるかを利用者に問う状態か。導入状態の loop が none（未選択）で、配布物に kit/loop があり、
// loop を入れられる AI（Claude Code / Codex / Copilot）のとき（辞退・導入済み・other には問わない）。
// looptrack 自身のリポジトリ（kit の正本）からの通知にも問わない: 答えに合わせて返す init はクライアントが「自身です」と
// 拒否するので、問いに答えても実行できないコマンドしか返らない（正本の .claude/ は kit を指して手で配線する）。
// 問いの手順（loopAskStep）も答えの手順（loopStep）もこの判定だけを見る。
func needLoopAsk(agent string, st installStateJSON, l distLatest) bool {
	return st.Loop == "none" && l.HasLoop && agent != agentOther && !selfRepoLoop(st.SelfRepo, st.Loop)
}

// loopAskStep は問いだけの結果の手順（who: human）。コマンドは持たない。
func loopAskStep(lang i18n.Lang, l distLatest) setupStepJSON {
	return setupStepJSON{Who: "human", Title: i18n.T(lang, "server.mcp.setup.step.loop_ask"), Text: loopQuestion(lang, l)}
}

// loopFlag は利用者の答えに合う init の旗。
func loopFlag(answer string) string {
	if answer == "yes" {
		return " --loop"
	}
	return " --no-loop"
}

// loopAnswerPhrase は手順の見出しに添える利用者の答え。
func loopAnswerPhrase(lang i18n.Lang, answer string) string {
	if answer == "yes" {
		return i18n.T(lang, "server.mcp.setup.loop.answer_yes")
	}
	return i18n.T(lang, "server.mcp.setup.loop.answer_no")
}

type setupFileJSON struct {
	distFileJSON
	URL string `json:"url"`
}

type setupJSON struct {
	Project   string `json:"project"`
	Agent     string `json:"agent"`
	CLI       string `json:"cli"` // 手順の CLI（looptrack）
	OS        string `json:"os,omitempty"`
	Workspace string `json:"workspace,omitempty"` // 引数 workspace の名前（判定に使ったもの）
	// Ask が "loop" なら問いだけの結果（steps は問いの 1 つ・コマンド・files・取得 URL は無い）。
	// LoopAnswer は手順に反映した利用者の答え（yes / no。問う状態でない呼び出しでは引数 loop を使わないので空）
	Ask        string           `json:"ask,omitempty"`
	LoopAnswer string           `json:"loop_answer,omitempty"`
	Client     clientJSON       `json:"client"`
	Install    installStateJSON `json:"install"`
	Steps      []setupStepJSON  `json:"steps"`
	Files      []setupFileJSON  `json:"files"`
	Binaries   []distBinaryJSON `json:"binaries"` // looptrack の実行ファイル（券の URL。配布ディレクトリが無ければ空）
	DistURL    string           `json:"dist_url"`
	ExpiresAt  string           `json:"dist_url_expires_at"`
	Text       string           `json:"text"`
}

// setupStepsFor は AI の種類と導入状態に合わせた手順。answer は loop の利用者の答え
// （yes / no。問う状態なら composeSetupFor が答えのある呼び出しでだけここへ来る）で、答えに合う loop の手順を挟む。
// 取得と init がある手順（missing・stale）では、取得 + init のコマンドに答えの旗（--loop / --no-loop）を付けた
// 1 つにし、承認 1 回で導入を終える。
// Copilot・Codex 向けは、手順のコマンドにサーバの URL とプロジェクトを環境変数で前置する（agentEnvPrefix）。
func setupStepsFor(lang i18n.Lang, agent, slug, base, dist string, st installStateJSON, l distLatest, g *goSetup, answer string) []setupStepJSON {
	steps := setupStepsOf(lang, agent, slug, base, dist, st, l, g, answer)
	if note := gitForWindowsStep(lang, agent, st, g); note != nil {
		steps = append(steps, *note)
	}
	if !needsEnvPrefix(agent) {
		return steps
	}
	for i := range steps {
		s := &steps[i]
		s.Command, s.CommandWindows = agentEnvPrefix(s.Command, base, slug, g.isWindows()), agentEnvPrefix(s.CommandWindows, base, slug, true)
	}
	return steps
}

// gitForWindowsStep は Windows の Claude Code への導入の手順に添える、Git for Windows の前提（利用者の手順）。
// フックは init が絶対パスを exec form（シェルを通さない形）で配線するので Git Bash が無くても動くが、
// looptrack issue verify の検証コマンドは Git Bash で実行する。導入済み（current）と Windows でないときは nil。
func gitForWindowsStep(lang i18n.Lang, agent string, st installStateJSON, g *goSetup) *setupStepJSON {
	if agent != agentClaudeCode || st.State == "current" || g == nil || !g.isWindows() {
		return nil
	}
	return &setupStepJSON{Who: "ai", Title: i18n.T(lang, "server.mcp.setup.step.git_for_windows")}
}

// needsEnvPrefix は、init が書いた設定を CLI にすぐには渡さない AI かどうか。
// Copilot（CLI・VS Code）は init が書く設定（.claude/settings.json 相当の env）を持たず、
// Codex は init が `.codex/config.toml` に書く `[shell_environment_policy]` を Codex を起動し直すまで渡さない。
// どちらも前置しないと「サーバの URL がありません」になる。
func needsEnvPrefix(agent string) bool {
	return agent == agentCopilot || agent == agentCodex
}

// agentEnvPrefix は Copilot・Codex 向けの手順のコマンドの前に、サーバの URL とプロジェクトの環境変数を置く。
// Claude Code は init が書いた .claude/settings.json の env を CLI に渡すが、Copilot（CLI・VS Code）は渡さず、
// Codex は起動し直すまで .codex/config.toml の env を渡さないため、前置しないと「サーバの URL がありません」になる。
// looptrack は LOOPTRACK_* を読む。
// 手順のコマンドは利用者の端末に貼られることがあるので、値を呼び出し元のシェルに残さない。残ると、同じ端末で別の
// プロジェクトに移ったときに、そちらの looptrack が黙ってこのプロジェクトに向く。&& でつないだ後ろのコマンドにも効くよう、
// sh はサブシェルの中で export し（終われば消える）、PowerShell は envRestoreWin で終わったら前の値に戻す。
// 既に前置したコマンド（envPrefixSimple の形）と空のコマンドはそのまま。
func agentEnvPrefix(cmd, base, slug string, win bool) string {
	if cmd == "" || strings.HasPrefix(cmd, envURLVar+"=") || strings.HasPrefix(cmd, envWinHead) {
		return cmd
	}
	if win {
		return envRestoreWin(cmd, base, slug)
	}
	return fmt.Sprintf("(export %s=%s %s=%s && %s)", envURLVar, base, envProjVar, slug, cmd)
}

const (
	envURLVar  = "LOOPTRACK_API_URL"
	envProjVar = "LOOPTRACK_PROJECT"
	// 退避の変数名は、包む中身（winFetch の $U・$S・$D・$B・$P など）と重ならない名前にする。PowerShell の変数名は
	// 大小を区別しないので、$u と書くと中身の $U = '<取得 URL>' に上書きされ、finally が取得 URL を戻してしまう
	envWinPrevURL  = "$__ltPrevApiUrl"
	envWinPrevProj = "$__ltPrevProject"
	envWinHead     = "& { " + envWinPrevURL + " = $env:" + envURLVar
)

// envPrefixSimple は単純コマンド 1 つ（置いた looptrack の呼び出し）に、サーバの URL とプロジェクトを渡す。
// sh は export の無い代入の前置（そのコマンドの環境にだけ入り、シェルには残らない）、PowerShell は envRestoreWin。
func envPrefixSimple(cmd, base, slug string, win bool) string {
	if cmd == "" {
		return cmd
	}
	if win {
		return envRestoreWin(cmd, base, slug)
	}
	return fmt.Sprintf("%s=%s %s=%s %s", envURLVar, base, envProjVar, slug, cmd)
}

// envRestoreWin は PowerShell で環境変数を置いて cmd を実行し、終わったら（失敗しても）前の値に戻す。
// PowerShell の環境変数はプロセス全体のもので、スクリプトブロックのスコープでは戻らないため、退避して finally で戻す
// （前の値が無ければ $null の代入で消える）。全体を & { } で包み、退避の変数も呼び出し元に残さない。
func envRestoreWin(cmd, base, slug string) string {
	return fmt.Sprintf("%s; %s = $env:%s; $env:%s = '%s'; $env:%s = '%s'; try { %s } finally { $env:%s = %s; $env:%s = %s } }",
		envWinHead, envWinPrevProj, envProjVar, envURLVar, base, envProjVar, slug, cmd, envURLVar, envWinPrevURL, envProjVar, envWinPrevProj)
}

func setupStepsOf(lang i18n.Lang, agent, slug, base, dist string, st installStateJSON, l distLatest, g *goSetup, answer string) []setupStepJSON {
	steps := g.baseSteps(lang, agent, slug, base, dist, st)
	ls := g.loopStep(lang, agent, slug, base, dist, st, l, answer)
	if ls == nil {
		return steps
	}
	at := 0 // current: 最初に問う
	switch {
	case st.State == "no_hook":
		at = 1 // login の後・承認の前
		if g.local {
			at = 0 // ローカルモードには login の手順が無い（baseSteps）。承認の前
		}
	case st.State != "current":
		// missing・stale: 取得と init の手順（steps[0]）を、答えの旗を付けた取得 + init の 1 つに置き換える
		// （loop の手順を別に挟むと init が 2 回続く）
		steps[0] = g.fetchStep(lang, agent, slug, base, dist, loopFlag(answer), loopAnswerPhrase(lang, answer), st.SelfRepo)
		return steps
	}
	return append(steps[:at], append([]setupStepJSON{*ls}, steps[at:]...)...)
}

// composeSetupFor は setup ツールの本体。in.OS で取得コマンドの形を選ぶ。ua は MCP の要求の User-Agent（OS の推測）。
func (s *Server) composeSetupFor(ctx context.Context, lang i18n.Lang, base string, p *principal, pr store.Project, client clientJSON, in setupIn, ua string) (setupJSON, error) {
	agentArg := in.Agent
	agent := strings.ToLower(strings.TrimSpace(agentArg))
	if agent == "" {
		agent = client.Agent
	}
	if agent == "" {
		agent = agentOther
	}
	if !contains(agentKinds, agent) {
		return setupJSON{}, &serviceErrorText{i18n.T(lang, "server.mcp.setup.err.agent", "kinds", strings.Join(agentKinds, " / "))}
	}
	st, err := s.installState(ctx, lang, p.User.ID, pr, agent)
	if err != nil {
		return setupJSON{}, err
	}
	latest, err := latestDist()
	if err != nil {
		return setupJSON{}, err
	}
	answer, err := loopAnswerOf(lang, in.Loop)
	if err != nil {
		return setupJSON{}, err
	}
	ws := workspaceName(in.Workspace)
	if ws != "" && st.State != "missing" && st.Workspace != "" && !strings.EqualFold(st.Workspace, ws) {
		// 導入済み通知（利用者 × プロジェクト × AI で 1 行・最後の通知）が別の作業ディレクトリからのもの。
		// この作業ディレクトリは未導入として手順を返す（loop の選択もこのディレクトリで問う）。通知に workspace が無い
		// （送らない古い CLI）ときは比べられないので従来どおり
		prev := st
		st = s.evalInstall(lang, pr, agent, nil, latest)
		st.Message = i18n.T(lang, "server.mcp.setup.state.other_workspace", "workspace", ws, "agent", agentLabel(lang, agent),
			"project", pr.Slug, "prev_workspace", prev.Workspace, "host", orDash(prev.Host), "at", prev.ReportedAt)
	}
	ask := needLoopAsk(agent, st, latest)
	if ask && answer == "" {
		// loop の選択が要るのに利用者の答えが無い。問いだけを返し、導入のコマンドは返さない（問いを飛ばせない形にする）
		if _, err := s.goSetupOf(lang, in, ua, nil); err != nil { // cli・os の値の検査だけ（手順は答えの後に作る）
			return setupJSON{}, err
		}
		return s.loopAskSetup(lang, pr, agent, client, st, latest, ws), nil
	}
	if !ask {
		answer = "" // loop の選択が済んでいる（導入済み・辞退済み）・問わない AI では、引数 loop を使わない
	}
	ticket, exp, err := s.newSetupTicket(p.User.ID)
	if err != nil {
		return setupJSON{}, err
	}
	dist := base + "/setup/" + ticket
	files, err := distFiles()
	if err != nil {
		return setupJSON{}, err
	}
	out := setupJSON{Project: pr.Slug, Agent: agent, Client: client, Install: st, DistURL: dist, ExpiresAt: s.fmtTime(exp),
		CLI: goClientName, Binaries: s.distBinaries(dist + "/"), Workspace: ws, LoopAnswer: answer}
	g, err := s.goSetupOf(lang, in, ua, out.Binaries)
	if err != nil {
		return setupJSON{}, err
	}
	out.OS = g.os
	for _, f := range files {
		out.Files = append(out.Files, setupFileJSON{distFileJSON: f, URL: dist + "/" + f.Name})
	}
	out.Steps = setupStepsFor(lang, agent, pr.Slug, base, dist, st, latest, g, answer)

	// 本文の先頭に AI への指示を置く（Copilot CLI は大きな結果をファイルに逃がし、先頭のプレビューだけを渡す。
	// MCP の instructions も既定では読まれない）。配布物の一覧は本文に出さない（構造化データの files と一覧の URL にある。
	// 取得コマンドが looptrack の SHA-256 を、init が一覧の SHA-256 で kit を確かめる）
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", i18n.T(lang, "server.mcp.setup.text.heading", "project", pr.Slug,
		"agent", agentLabel(lang, agent), "state", stateWord(lang, st.State)))
	switch {
	case answer == "yes":
		b.WriteString(i18n.T(lang, "server.mcp.setup.text.instruction_yes") + "\n")
	case answer == "no":
		b.WriteString(i18n.T(lang, "server.mcp.setup.text.instruction_no") + "\n")
	case st.State != "current":
		b.WriteString(i18n.T(lang, "server.mcp.setup.text.instruction") + "\n")
	}
	b.WriteString("\n")
	writeSetupClient(&b, lang, client, agent)
	fmt.Fprintf(&b, "%s\n", i18n.T(lang, "server.mcp.setup.text.state", "message", st.Message))
	if g.missing != "" && g.local {
		fmt.Fprintf(&b, "%s\n", i18n.T(lang, "server.mcp.setup.text.cli_local", "menu", i18n.T(lang, "desktop.menu.install_cli")))
	} else if g.missing != "" {
		fmt.Fprintf(&b, "%s\n", i18n.T(lang, "server.mcp.setup.text.cli_missing", "reason", g.missing))
	} else {
		fmt.Fprintf(&b, "%s\n", i18n.T(lang, "server.mcp.setup.text.cli", "place", g.placeText()))
	}
	if agent != agentOther && st.State != "current" && st.State != "missing" {
		fmt.Fprintf(&b, "%s\n", loopPhrase(lang, st))
	}
	if in.Loop != "" && answer == "" {
		fmt.Fprintf(&b, "%s\n", i18n.T(lang, "server.mcp.setup.text.loop_arg_unused", "value", strings.TrimSpace(in.Loop)))
	}
	fmt.Fprintf(&b, "\n## %s\n\n", i18n.T(lang, "server.mcp.setup.text.steps_heading"))
	for i, step := range out.Steps {
		who := "AI"
		if step.Who == "human" {
			who = i18n.T(lang, "server.mcp.setup.text.who_human")
		}
		fmt.Fprintf(&b, "%d. [%s] %s\n", i+1, who, step.Title)
		if step.Text != "" {
			fmt.Fprintf(&b, "   > %s\n", step.Text)
		}
		if step.Command != "" && step.CommandWindows != "" {
			fmt.Fprintf(&b, "   - macOS / Linux:\n     ```sh\n     %s\n     ```\n   - Windows（PowerShell）:\n     ```powershell\n     %s\n     ```\n", step.Command, step.CommandWindows)
		} else if step.Command != "" {
			fmt.Fprintf(&b, "   ```%s\n   %s\n   ```\n", g.fence(), step.Command)
		}
		// 取得の手順を出せない（looptrack を配っていない）ときは、init のコマンドが利用者の手順の見出しにある
		if answer == "yes" && strings.Contains(step.Command+" "+step.Title, " --loop") {
			fmt.Fprintf(&b, "   %s\n", i18n.T(lang, "server.mcp.setup.text.after_loop_install"))
		}
	}
	if st.Loop == "declined" && agent != agentOther && !selfRepoLoop(st.SelfRepo, st.Loop) { // 正本には init を勧めない（クライアントが拒否する）
		// 置き場の looptrack の絶対パスで書く（PATH の looptrack に頼らない。OS が分からなければ両方）
		c, w := g.run(goInitCommand("", agent, pr.Slug, base, dist) + " --loop")
		if needsEnvPrefix(agent) { // Copilot・Codex には環境変数を付けて渡す
			c, w = envPrefixSimple(c, base, pr.Slug, g.isWindows()), envPrefixSimple(w, base, pr.Slug, true)
		}
		cmd := "`" + c + "`"
		if w != "" {
			cmd = joinOS(lang, cmd, "`"+w+"`")
		}
		fmt.Fprintf(&b, "\n%s\n", i18n.T(lang, "server.mcp.setup.text.loop_declined", "command", cmd))
	}
	fmt.Fprintf(&b, "\n## %s\n\n", i18n.T(lang, "server.mcp.setup.text.dist_heading", "expires", out.ExpiresAt))
	// kit の正本では取得の手順に init を付けない（fetchStep）ので、「init が kit を確かめる」とも書かない
	kitFiles := i18n.MN("server.mcp.setup.text.dist_files", len(out.Files), "n", len(out.Files))
	executables := i18n.MN("server.mcp.setup.text.dist_binaries", len(out.Binaries), "n", len(out.Binaries))
	note := i18n.T(lang, "server.mcp.setup.text.dist_note", "files", kitFiles, "binaries", executables, "url", dist)
	if st.SelfRepo {
		note = i18n.T(lang, "server.mcp.setup.text.dist_note_self_repo", "files", kitFiles, "binaries", executables, "url", dist)
	}
	fmt.Fprintf(&b, "- %s\n", note)
	out.Text = strings.TrimRight(b.String(), "\n")
	return out, nil
}

// writeSetupClient は setup の本文の「接続してきた AI」の行。
func writeSetupClient(b *strings.Builder, lang i18n.Lang, client clientJSON, agent string) {
	if client.Source == "" {
		fmt.Fprintf(b, "%s\n", i18n.T(lang, "server.mcp.setup.client.unknown", "agent", agent))
		return
	}
	src := "User-Agent"
	switch client.Source {
	case "request":
		src = i18n.T(lang, "server.mcp.setup.client.src_request")
	case "connection":
		src = i18n.T(lang, "server.mcp.setup.client.src_connection")
	}
	fmt.Fprintf(b, "%s\n", i18n.T(lang, "server.mcp.setup.client.detected",
		"name", client.Name, "version", client.Version, "source", src, "agent", client.Agent))
}

// loopAskSetup は loop の問いだけの setup の結果。導入のコマンド・配布物・取得 URL（券）を返さない。
// AI は問いを利用者にそのまま示し、答えを得てから setup を loop=yes / no で呼び直す（そのときに答えに合うコマンドが 1 つ返る）。
// 本文の先頭（Copilot CLI のプレビューの 500 文字）に、指示と問いの全文を置く。
func (s *Server) loopAskSetup(lang i18n.Lang, pr store.Project, agent string, client clientJSON, st installStateJSON, l distLatest, ws string) setupJSON {
	step := loopAskStep(lang, l)
	out := setupJSON{Project: pr.Slug, Agent: agent, CLI: goClientName, Workspace: ws, Ask: "loop", Client: client, Install: st,
		Steps: []setupStepJSON{step}, Files: []setupFileJSON{}, Binaries: []distBinaryJSON{}}
	again := i18n.T(lang, "server.mcp.setup.ask.again")
	if ws != "" {
		again = i18n.T(lang, "server.mcp.setup.ask.again_workspace")
	}
	// 先頭 500 文字（Copilot CLI のプレビュー）に収まるよう、指示の前半 → 問いの全文 → 呼び直し方、の順に置く
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n", i18n.T(lang, "server.mcp.setup.ask.heading", "project", pr.Slug,
		"agent", agentLabel(lang, agent), "state", stateWord(lang, st.State)))
	fmt.Fprintf(&b, "%s\n\n", i18n.T(lang, "server.mcp.setup.ask.instruction", "question", step.Text, "again", again))
	writeSetupClient(&b, lang, client, agent)
	if st.State == "missing" {
		fmt.Fprintf(&b, "%s\n", i18n.T(lang, "server.mcp.setup.text.state", "message", st.Message))
	} else {
		// 更新が必要・フックの承認待ちの文は更新のコマンドを含むので、問いの段階では出さない（答えの後の結果に出る）
		fmt.Fprintf(&b, "%s\n", i18n.T(lang, "server.mcp.setup.ask.state_detail", "state", stateWord(lang, st.State)))
	}
	b.WriteString("\n" + i18n.T(lang, "server.mcp.setup.ask.no_command"))
	out.Text = b.String()
	return out
}

// stateWord は setup の本文の見出しに付ける導入状態の短い語。
func stateWord(lang i18n.Lang, state string) string {
	switch state {
	case "missing":
		return i18n.T(lang, "server.mcp.setup.word.missing")
	case "no_hook":
		return i18n.T(lang, "server.mcp.setup.word.no_hook")
	case "stale":
		return i18n.T(lang, "server.mcp.setup.word.stale")
	case "current":
		return i18n.T(lang, "server.mcp.setup.word.current")
	}
	return state
}

// serviceErrorText はツールの利用者向けエラー（内部エラーとして伏せない）。
type serviceErrorText struct{ msg string }

func (e *serviceErrorText) Error() string { return e.msg }

// mcpBaseHeader は recordMCPConnections が要求に付ける、外から見たサーバの URL（例 https://example.com/looptrack）。
// ツールの処理は http.Request を持たないため、ヘッダで渡す（クライアントが送った同名のヘッダは上書きする）。
const mcpBaseHeader = "X-Looptrack-Internal-Base"

func baseOf(extra *mcp.RequestExtra) string {
	if extra == nil || extra.Header == nil {
		return ""
	}
	return extra.Header.Get(mcpBaseHeader)
}

const loopPromptText = `イシュー管理（looptrack）のループを 1 周回してください%s。

0. このセッションでまだなら guide ツールを 1 回呼び、共通規則・このプロジェクトのルール・運用文書を読む（ツール結果に、導入が未完了であることを知らせる注記（setup ツールを呼ぶよう促す別の行。文面は利用者の言語で変わる）が付いていれば、先に setup ツールの手順を利用者に提案する）
0'. project_summary の「人の判断待ち」「外からの反応」に項目があり、利用者がこの会話にいるなら、先に prompt「review」の手順を行う（いなければ飛ばす）
1. next ツールで着手する（自分が着手中のものがあればそれが返る）。「着手可能なイシューはありません」なら止まって利用者に相談する
2. 返った本文・受け入れ条件・関連に沿って作業する。原因・判断・方針が分かった時点で add_comment に記録する（会話だけで進めない。不具合は見つけた時点で create_issue。利用者から参加者・テスターの反応を聞いたら、該当するイシューに先頭「フィードバック: 」で add_comment）
3. 受け入れ条件を 1 つずつ検証する（テスト・実行結果で確かめる）。満たせない条件があれば、閉じずに止まって相談する
4. set_status で Done にし、comment に検証結果（条件ごとの結果と確かめた方法）を書く。プロジェクト別ルールで拒否されたらメッセージの指示に従う。利用者の判断が要るもの（仕様の解釈・見た目・方針）は Done にせず In Review にし、comment に判断してほしい点を書く（人の判断待ち）。結果の末尾に、要件の検証と close を促す行（looptrack issue show <要件ID> と close のコマンドを含む。文面ではなくこのコマンドで判断する）が付いたら、次へ進む前にその要件の受け入れ条件を get_issue で確かめ、満たしていれば set_status で Done にする（comment に検証結果）
5. 利用者が続けるよう指示していれば次の next へ。そうでなければ、この周の結果（イシュー ID・変更・検証）を報告して止まる`

// loopIteratePromptText は loop（ループエンジニアリング一式）が入っている作業環境の prompt「loop」（DESIGN.md §8）。
// skill /iterate（kit/loop）の手順: next → 実装 → ゲート → close → next。0・0' は最小ループと同じ。
const loopIteratePromptText = `イシュー管理（looptrack）のループを 1 周回してください%s。この作業環境にはループエンジニアリング一式（loop）が入っているので、skill /iterate の手順で回す。

0. このセッションでまだなら guide ツールを 1 回呼び、共通規則・このプロジェクトのルール・運用文書を読む（ツール結果に、導入が未完了であることを知らせる注記（setup ツールを呼ぶよう促す別の行。文面は利用者の言語で変わる）が付いていれば、先に setup ツールの手順を利用者に提案する）
0'. project_summary の「人の判断待ち」「外からの反応」に項目があり、利用者がこの会話にいるなら、先に prompt「review」の手順を行う（いなければ飛ばす）
1. 未解決の bug の確認: list_issues（type: bug）で未クローズの bug を見る。bug を抱えたまま新しい実装を積み上げず、直せるものから直す（next も bug を先に選ぶ）
2. next ツールで着手する（自分が着手中のものがあればそれが返る）。「着手可能なイシューはありません」なら止まって利用者に相談する。対象の要件・設計を読んでから実装する
3. 実装し、受け入れ条件からテストを書く。手元のシェルでゲート（looptrack gates）を回す。失敗は問題 1 件ごとに create_issue（type: bug）で起票し、直して同じ問題を検出するテストを足してから回し直す。原因・判断・方針が分かった時点で add_comment に記録する（利用者から参加者・テスターの反応を聞いたら、該当するイシューに先頭「フィードバック: 」で add_comment）
4. 受け入れ条件を 1 つずつ検証する（ゲートが全段グリーン。この周で見つけた問題が起票済みで、直したものは close 済み）。満たせない条件があれば、閉じずに止まって相談する
5. set_status で Done にし、comment にゲートの結果と受け入れ条件ごとの結果を書く。プロジェクト別ルールで拒否されたらメッセージの指示に従う。利用者の判断が要るもの（仕様の解釈・見た目・方針）は Done にせず In Review にし、comment に判断してほしい点を書く（人の判断待ち）。結果の末尾に、要件の検証と close を促す行（looptrack issue show <要件ID> と close のコマンドを含む。文面ではなくこのコマンドで判断する）が付いたら、次へ進む前にその要件の受け入れ条件を get_issue で確かめ、満たしていれば set_status で Done にする（comment に検証結果）
6. 1 に戻って次のイシューへ進んでよい。止めて利用者に諮るのは、親イシューの範囲を超える・設計の変更が要る・要件の解釈が割れる・同じ bug の修正が 3 回失敗したとき。止めるときは、この周の結果（イシュー ID・変更・検証）を報告する`

const setupPromptText = `イシュー管理（looptrack）をこの作業環境に導入してください%s。

1. setup ツールを呼ぶ。引数 workspace に作業ディレクトリの git のルート（git でなければ作業ディレクトリ）の絶対パスを渡す（接続してきた AI とこの作業ディレクトリに合わせた手順・配布物の SHA-256・取得 URL が返る）
2. 結果が loop（ループエンジニアリング一式）を入れるかの問いだけなら（コマンドは返らない）、その問いを利用者にそのまま示して答え（入れる / 入れない）を得る。
   AI が答えを決めない。答えを得たら setup ツールを引数 loop（yes / no）と同じ workspace を付けて呼び直す（答えに合うコマンドが 1 つだけ返る）
3. 返った手順のうち [AI] のものは、コマンドの内容を利用者に示して承認を得てから、プロジェクトのルートで実行する。SHA-256 が一致しなければ止まる
4. [利用者] の手順（トークンの登録・再起動とフックの承認）は利用者に依頼する。トークンは AI が扱わない
5. 利用者が再起動したら setup ツールをもう一度呼び、「導入済み」になったことを確かめる。続けて guide → next（prompt「loop」）`

// loopPromptTextEN・loopIteratePromptTextEN・setupPromptTextEN は prompt の英語版（日本語の定数が正本。
// 項目の並びと数をそろえる。instructions と同じく、言語ごとの *mcp.Server にその言語で登録する）。
const loopPromptTextEN = `Run one round of the issue management (looptrack) loop%s.

0. If you have not done so in this session, call the guide tool once and read the common rules, this project's rules and its operating document (if the tool result carries a note that the installation is incomplete (a separate line urging you to call the setup tool; the wording changes with the user's language), first offer the user the steps of the setup tool)
0'. If project_summary lists items under "waiting for a human decision" or "feedback from outside" and the user is in this conversation, follow the prompt "review" first (skip it when they are not)
1. Start with the next tool (if you already have an issue in progress, that one comes back). If it says there is no issue ready to start, stop and consult the user
2. Work along the body, the acceptance criteria and the related issues that came back. Record the cause, a decision or the approach with add_comment as soon as you know it (do not move on in the conversation alone. File a defect with create_issue the moment you find it. When the user tells you how participants or testers reacted, add_comment on the issue in question starting with "Feedback: ")
3. Verify the acceptance criteria one by one (confirm them with tests and real output). If a criterion cannot be met, do not close; stop and consult the user
4. Set it to Done with set_status and write the verification result in comment (the result per criterion and how you confirmed it). When a per-project rule rejects it, do what the message tells you. When the user has to decide something (how to read the specification, how it looks, the direction), do not set Done: set In Review and write in comment what they need to decide (waiting on a human decision). When the result ends with a line urging you to verify and close a requirement (it holds looptrack issue show <requirement-ID> and the close command; decide from that command, not from the wording), check that requirement's acceptance criteria with get_issue before moving on, and set it to Done with set_status when they are met (with the verification result in comment)
5. If the user has told you to keep going, go on to the next next. Otherwise report the result of this round (issue IDs, changes, verification) and stop`

const loopIteratePromptTextEN = `Run one round of the issue management (looptrack) loop%s. This working environment has the loop engineering set (loop) installed, so run it with the steps of the skill /iterate.

0. If you have not done so in this session, call the guide tool once and read the common rules, this project's rules and its operating document (if the tool result carries a note that the installation is incomplete (a separate line urging you to call the setup tool; the wording changes with the user's language), first offer the user the steps of the setup tool)
0'. If project_summary lists items under "waiting for a human decision" or "feedback from outside" and the user is in this conversation, follow the prompt "review" first (skip it when they are not)
1. Check the open bugs: look at the open bugs with list_issues (type: bug). Do not pile new implementation on top of open bugs; fix what you can first (next also picks bugs first)
2. Start with the next tool (if you already have an issue in progress, that one comes back). If it says there is no issue ready to start, stop and consult the user. Read the requirement and the design in question before you implement
3. Implement, and write tests from the acceptance criteria. Run the gates (looptrack gates) in your local shell. File every failure with create_issue (type: bug), one issue per problem; fix it, add a test that catches the same problem, and run the gates again. Record the cause, a decision or the approach with add_comment as soon as you know it (when the user tells you how participants or testers reacted, add_comment on the issue in question starting with "Feedback: ")
4. Verify the acceptance criteria one by one (every gate green; the problems found in this round filed, and the ones you fixed closed). If a criterion cannot be met, do not close; stop and consult the user
5. Set it to Done with set_status and write the gate results and the result per acceptance criterion in comment. When a per-project rule rejects it, do what the message tells you. When the user has to decide something (how to read the specification, how it looks, the direction), do not set Done: set In Review and write in comment what they need to decide (waiting on a human decision). When the result ends with a line urging you to verify and close a requirement (it holds looptrack issue show <requirement-ID> and the close command; decide from that command, not from the wording), check that requirement's acceptance criteria with get_issue before moving on, and set it to Done with set_status when they are met (with the verification result in comment)
6. You may go back to 1 and move on to the next issue. Stop and put it to the user only when the work goes beyond the parent issue, the design has to change, the requirement can be read more than one way, or the fix for the same bug has failed three times. When you stop, report the result of this round (issue IDs, changes, verification)`

const setupPromptTextEN = `Install issue management (looptrack) in this working environment%s.

1. Call the setup tool. Pass the absolute path of the git root of your working directory (or the working directory itself when it is not a git repository) in the workspace argument (it returns the steps for the AI that connected and for this working directory, the SHA-256 of the files and the URL to fetch them from)
2. If the result is nothing but the question of whether to install the loop engineering set (loop) (no command comes back), show the user that question as it is and get their answer (install it / do not).
   The AI does not decide the answer. Once you have it, call the setup tool again with the loop argument (yes / no) and the same workspace (exactly one command that matches the answer comes back)
3. For the steps marked [AI], show the user what the command does, get their approval, and run it at the root of the project. Stop if the SHA-256 does not match
4. Ask the user to do the steps marked [user] (registering the token, restarting and approving the hooks). The AI never handles the token
5. Once the user has restarted, call the setup tool again and confirm that it reports the installation as complete. Then guide → next (the prompt "loop")`

// promptText は prompt の本文を lang で選ぶ（日本語のときだけ日本語の正本、それ以外は英語）。
func promptText(lang i18n.Lang, ja, en string) string {
	if lang == i18n.JA {
		return ja
	}
	return en
}

// projectSuffix は prompt の本文の先頭の文に足す、対象のプロジェクトの指定（slug が無ければ空）。
func projectSuffix(lang i18n.Lang, slug string) string {
	if slug == "" {
		return ""
	}
	return i18n.T(lang, "server.mcp.prompt.project_suffix", "slug", slug)
}

// setupProjectError は setup の対象のプロジェクトが引けないときのエラー。「見つかりません」には次の手を足す:
// 管理者なら create_project で作れること（prefix と width は後から変えられないので、値を利用者に確かめてから）、
// 管理者でなければ管理者に作ってもらう（か参加させてもらう）こと。管理者は全プロジェクトを引けるので、
// 管理者に NotFound が返るのはプロジェクトが無いときだけ。
func (s *Server) setupProjectError(c *mcpCall, slug string, err error) error {
	var se *service.Error
	if !errors.As(err, &se) || se.Kind != service.NotFound {
		return s.toolError(c.lang, "setup", err)
	}
	hint := i18n.T(c.lang, "server.mcp.setup.project_missing_member", "slug", slug)
	if c.p.User.Role == "admin" {
		d := service.NewProjectDefaults(store.Project{Slug: slug}) // 省略したときに使われる値（create_project と同じ既定）
		hint = i18n.T(c.lang, "server.mcp.setup.project_missing_admin", "slug", d.Slug, "prefix", d.Prefix, "width", d.Width)
	}
	return errors.New(i18n.Text(c.lang, se) + "\n" + hint)
}

func (s *Server) addSetupMCP(srv *mcp.Server, lang i18n.Lang) {
	addTool(srv, lang, &mcp.Tool{Name: "setup",
		Description: i18n.T(lang, "server.mcp.tool.setup"),
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, req *mcp.CallToolRequest, in setupIn) (*mcp.CallToolResult, any, error) {
			c, err := s.mcpCallOf(req)
			if err != nil {
				return nil, nil, err
			}
			slug, err := s.projectSlug(ctx, c, in.Project)
			if err != nil {
				return nil, nil, s.toolError(c.lang, "setup", err)
			}
			pr, _, err := s.resolveProject(ctx, c.lang, c.p.User, slug)
			if err != nil {
				return nil, nil, s.setupProjectError(c, slug, err)
			}
			client := s.mcpClient(ctx, req.GetExtra(), req.ClientInfo(), c.p.User.ID)
			ua := ""
			if ex := req.GetExtra(); ex != nil && ex.Header != nil {
				ua = ex.Header.Get("User-Agent")
			}
			out, err := s.composeSetupFor(ctx, setupMCPLang(req.GetExtra(), c.p), baseOf(req.GetExtra()), c.p, pr, client, in, ua)
			if err != nil {
				var te *serviceErrorText
				if errors.As(err, &te) {
					return nil, nil, te
				}
				return nil, nil, s.toolError(c.lang, "setup", err)
			}
			return result(out.Text, out), nil, nil
		})

	projectArgDef := []*mcp.PromptArgument{{Name: "project", Title: i18n.T(lang, "server.mcp.prompt.arg.project.title"),
		Description: i18n.T(lang, "server.mcp.prompt.arg.project.description")}}
	prompt := func(text string) mcp.PromptHandler {
		return func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			if principalOfExtra(req.GetExtra()) == nil {
				return nil, errors.New(i18n.T(lang, "server.mcp.err.auth_required"))
			}
			slug := ""
			if req.Params != nil {
				slug = strings.TrimSpace(req.Params.Arguments["project"])
			}
			if slug == "" && req.GetExtra() != nil && req.GetExtra().Header != nil {
				slug = strings.TrimSpace(req.GetExtra().Header.Get("X-Looptrack-Project"))
			}
			return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{{Role: "user", Content: &mcp.TextContent{Text: fmt.Sprintf(text, projectSuffix(lang, slug))}}}}, nil
		}
	}
	srv.AddPrompt(&mcp.Prompt{Name: "loop", Title: i18n.T(lang, "server.mcp.prompt.loop.title"),
		Description: i18n.T(lang, "server.mcp.prompt.loop.description"),
		Arguments:   projectArgDef}, func(ctx context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		text := promptText(lang, loopPromptText, loopPromptTextEN)
		if s.promptLoopIterate(ctx, req) {
			text = promptText(lang, loopIteratePromptText, loopIteratePromptTextEN)
		}
		return prompt(text)(ctx, req)
	})
	srv.AddPrompt(&mcp.Prompt{Name: "review", Title: i18n.T(lang, "server.mcp.prompt.review.title"),
		Description: i18n.T(lang, "server.mcp.prompt.review.description"), Arguments: projectArgDef},
		prompt(promptText(lang, reviewPromptText, reviewPromptTextEN)))
	srv.AddPrompt(&mcp.Prompt{Name: "setup", Title: i18n.T(lang, "server.mcp.prompt.setup.title"),
		Description: i18n.T(lang, "server.mcp.prompt.setup.description"), Arguments: projectArgDef},
		prompt(promptText(lang, setupPromptText, setupPromptTextEN)))

	srv.AddReceivingMiddleware(s.setupNoticeMiddleware)
}

// promptLoopIterate は prompt「loop」を skill /iterate の版にするか。prompt を求めた利用者・プロジェクト・AI の導入に
// loop が入っているか、正本として扱う導入（selfRepoLoop）で手で配線した skill のある AI（guide.SelfRepoSkill）のとき。
func (s *Server) promptLoopIterate(ctx context.Context, req *mcp.GetPromptRequest) bool {
	st, self, agent := s.promptLoopState(ctx, req)
	return st == "installed" || (self && guide.SelfRepoSkill(agent))
}

// promptLoopState は prompt を求めた利用者・プロジェクト・AI の loop の状態（installed / declined / none）と、
// その導入を正本として扱うか（selfRepoLoop）と、判定した AI。
// プロジェクトは引数 → X-Looptrack-Project → 唯一のプロジェクト。決まらない・引けないときは none（最小ループ）。
func (s *Server) promptLoopState(ctx context.Context, req *mcp.GetPromptRequest) (string, bool, string) {
	extra := req.GetExtra()
	p := principalOfExtra(extra)
	if p == nil {
		return "none", false, ""
	}
	c := &mcpCall{p: p, lang: setupMCPLang(extra, p)}
	if extra.Header != nil {
		c.project = strings.TrimSpace(extra.Header.Get("X-Looptrack-Project"))
	}
	arg := ""
	if req.Params != nil {
		arg = strings.TrimSpace(req.Params.Arguments["project"])
	}
	slug, err := s.projectSlug(ctx, c, arg)
	if err != nil {
		return "none", false, ""
	}
	pr, _, err := s.resolveProject(ctx, c.lang, p.User, slug)
	if err != nil {
		return "none", false, ""
	}
	client := s.mcpClient(ctx, extra, req.ClientInfo(), p.User.ID)
	st, self, err := s.loopState(ctx, p.User.ID, pr, client.Agent)
	if err != nil {
		s.cfg.Logger.Warn("prompt loop state", "err", err)
		return "none", false, ""
	}
	return st, self, client.Agent
}

// loopState は利用者のそのプロジェクトへの導入の loop の状態と、その導入を正本として扱うか（selfRepoLoop）。
// agent が空（AI を判定できない）なら、どれかの AI の導入に loop が入っていれば installed
// （guide は CLI・REST・MCP で同じ Markdown を返すため agent を使わない）。AI が決まらないときは正本として扱わない
// （正本の扱いは AI ごとに違う。guide.SelfRepoSkill）。
func (s *Server) loopState(ctx context.Context, userID int64, pr store.Project, agent string) (string, bool, error) {
	installs, err := store.AgentInstalls(ctx, s.db, userID, pr.ID)
	if err != nil {
		return "", false, err
	}
	best := "none"
	for i := range installs {
		st := loopStateOf(&installs[i])
		if agent != "" && installs[i].Agent == agent {
			return st, selfRepoLoop(installs[i].SelfRepo, st), nil
		}
		if agent == "" && (st == "installed" || (st == "declined" && best == "none")) {
			best = st
		}
	}
	return best, false, nil
}

// setupNoticeMiddleware は tools/call の結果に、未導入・フック未承認・配布物が古いときの指示を付ける（setup ツール自身には付けない）。
func (s *Server) setupNoticeMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		if err != nil || method != "tools/call" {
			return res, err
		}
		call, ok1 := req.(*mcp.CallToolRequest)
		out, ok2 := res.(*mcp.CallToolResult)
		if !ok1 || !ok2 || out == nil || call.Params == nil || call.Params.Name == "setup" {
			return res, err
		}
		if notice := s.setupNotice(ctx, call); notice != "" {
			out.Content = append(out.Content, &mcp.TextContent{Text: notice, Meta: mcp.Meta{setupNoticeMeta: "setup"}})
		}
		return res, err
	}
}

// setupNotice は、その呼び出しの利用者・プロジェクト・AI の導入状態が最新でなければ指示の文を返す。
// プロジェクトを決められない呼び出し（複数プロジェクトで project 未指定）には付けない。
func (s *Server) setupNotice(ctx context.Context, call *mcp.CallToolRequest) string {
	c, err := s.mcpCallOf(call)
	if err != nil {
		return ""
	}
	var args struct {
		Project string `json:"project"`
	}
	if len(call.Params.Arguments) > 0 {
		_ = json.Unmarshal(call.Params.Arguments, &args)
	}
	slug, err := s.projectSlug(ctx, c, args.Project)
	if err != nil {
		return ""
	}
	pr, _, err := s.resolveProject(ctx, c.lang, c.p.User, slug)
	if err != nil {
		return ""
	}
	client := s.mcpClient(ctx, call.GetExtra(), call.ClientInfo(), c.p.User.ID)
	st, err := s.installState(ctx, setupMCPLang(call.GetExtra(), c.p), c.p.User.ID, pr, client.Agent)
	if err != nil {
		s.cfg.Logger.Warn("setup notice", "err", err)
		return ""
	}
	if st.State == "current" {
		return ""
	}
	return st.Message
}
