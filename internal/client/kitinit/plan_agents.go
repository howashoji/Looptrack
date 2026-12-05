package kitinit

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/i18n"
)

// ---------------------------------------------------------------- 各設定ファイル

// loadJSON は JSON のオブジェクトのファイルを読む（無ければ空）。
func loadJSON(p *Plan, rel string) (*jsonorder.Object, error) {
	fp := p.path(rel)
	if !isFile(fp) {
		return jsonorder.NewObject(), nil
	}
	b, _ := os.ReadFile(fp)
	v, err := jsonorder.Decode(b)
	if err != nil {
		return nil, i18n.Errorf("kitinit.init.err.bad_json", "file", rel, "reason", err)
	}
	o, ok := v.(*jsonorder.Object)
	if !ok {
		return nil, i18n.Errorf("kitinit.init.err.json_not_object", "file", rel)
	}
	return o, nil
}

func dumpJSON(o *jsonorder.Object) string { return jsonorder.Indent(o, 2) + "\n" }

// putJSON は data を rel に書く予定にする（意味が変わらなければ今のファイルのまま＝書式の違いで書き換えない）。
func putJSON(p *Plan, rel string, data *jsonorder.Object, before string, existed bool) {
	after := dumpJSON(data)
	if after == before && existed {
		cur, _ := readFile(p.path(rel))
		p.Text(rel, cur)
		return
	}
	p.Text(rel, after)
}

func beforeOf(data *jsonorder.Object) (string, bool) {
	if len(data.Keys()) == 0 {
		return "", false
	}
	return dumpJSON(data.Clone()), true
}

func ensureObj(parent *jsonorder.Object, key string) *jsonorder.Object {
	if o := parent.Object(key); o != nil {
		return o
	}
	o := jsonorder.NewObject()
	parent.Set(key, o)
	return o
}

func (in *installer) planClaude() error {
	p, o := in.plan, in.o
	rel := ".claude/settings.json"
	data, err := loadJSON(p, rel)
	if err != nil {
		return err
	}
	before, existed := beforeOf(data)
	if !data.Has("env") {
		data = &jsonorder.Object{Members: append([]jsonorder.Member{{Key: "env", Value: jsonorder.NewObject()}}, data.Members...)}
	}
	env := data.Object("env")
	if env == nil {
		return i18n.Errorf("kitinit.init.err.env_not_object", "file", rel)
	}
	if cur := env.String("LOOPTRACK_PROJECT"); cur != "" && cur != o.Project && !o.Force {
		return i18n.Errorf("kitinit.init.err.env_project", "file", rel, "current", cur, "next", o.Project)
	}
	if cur := env.String("LOOPTRACK_API_URL"); cur != "" && strings.TrimRight(cur, "/") != in.url && !o.Force {
		return i18n.Errorf("kitinit.init.err.env_url", "file", rel, "current", cur, "next", in.url)
	}
	if v, _ := env.Get("LOOPTRACK_TOKEN"); jsonorder.Truthy(v) {
		p.Note(i18n.T(p.Lang, "kitinit.init.note.env_token", "file", rel, "cli", GoCLI))
	}
	env.Set("LOOPTRACK_API_URL", in.url)
	env.Set("LOOPTRACK_PROJECT", o.Project)
	w := in.wiring("claude-code")
	var loopWant []want
	if in.loopOn {
		var skipped []string
		loopWant, skipped = loopWants(in.loop, w)
		for _, s := range skipped {
			p.Note(i18n.T(p.Lang, "kitinit.init.note.unknown_loop_hook", "name", s))
		}
	}
	hooks := ensureObj(data, "hooks")
	in.dropForeign(rel, hooks, w.agent, false)
	local := ".claude/settings.local.json"
	if in.bin.abs == "" {
		groupedSync(hooks, w, coreWants(w, o), loopWant, in.loopOn)
		if isFile(p.path(local)) { // 以前に絶対パスで配線していたら、手元の設定から外す
			ld, err := loadJSON(p, local)
			if err != nil {
				return err
			}
			lb, lex := beforeOf(ld)
			if lh := ld.Object("hooks"); lh != nil && stripManaged(lh) {
				if len(lh.Keys()) == 0 {
					ld.Delete("hooks")
				}
				putJSON(p, local, ld, lb, lex)
			}
		}
	} else {
		// PATH に looptrack が無い: 共有の設定から init の配線を外し、手元専用の設定に絶対パスで配線する
		groupedSync(hooks, w, nil, nil, false)
		stripManaged(hooks)
		ld, err := loadJSON(p, local)
		if err != nil {
			return err
		}
		lb, lex := beforeOf(ld)
		lh := ensureObj(ld, "hooks")
		in.dropForeign(local, lh, w.agent, false)
		groupedSync(lh, w, coreWants(w, o), loopWant, in.loopOn)
		if len(lh.Keys()) == 0 {
			ld.Delete("hooks")
		}
		putJSON(p, local, ld, lb, lex)
	}
	if len(hooks.Keys()) == 0 {
		data.Delete("hooks")
	}
	addPermission(data)
	putJSON(p, rel, data, before, existed)
	upsertBlock(p, "CLAUDE.md", claudeMDBody(p.Lang, in.url, o.Project))
	if !o.NoSkill {
		in.planCoreSkill("issue", kitSkill, true)
		// token-report。以前の CLI（1.0.0 より前）の init はリポジトリの skills/token-report へのディレクトリの
		// symlink で置いていた（その撤去で先が無くなる）。symlink は消して実体を置く
		if isLink(p.path(".claude/skills/token-report")) {
			p.Remove(".claude/skills/token-report")
		}
		in.planCoreSkill("token-report", kitTokenReport, false)
	}
	if o.MCP {
		wantMCP := jsonorder.NewObject().Set("type", "http").Set("url", in.url+"/mcp").Set("headers", jsonorder.NewObject().Set("X-Looptrack-Project", o.Project))
		if err := in.putMCP(".mcp.json", "mcpServers", wantMCP); err != nil {
			return err
		}
	}
	return nil
}

// addPermission は permissions.allow に looptrack の許可が無ければ足す（settings.json だけ。
// 手元専用の settings.local.json には足さない）。返り値は変えたか。
func addPermission(data *jsonorder.Object) bool {
	perms := data.Object("permissions")
	if perms == nil {
		perms = ensureObj(data, "permissions")
	}
	av, ok := perms.Get("allow")
	allow, isList := av.([]any)
	if ok && !isList {
		return false // allow が配列でない（手で変えた設定）は触らない
	}
	if containsStr(allow, goPermission) {
		return false
	}
	ensureObj(data, "permissions").Set("allow", append(allow, goPermission))
	return true
}

func containsStr(l []any, s string) bool {
	for _, x := range l {
		if v, ok := x.(string); ok && v == s {
			return true
		}
	}
	return false
}

func (in *installer) putMCP(rel, key string, wantMCP *jsonorder.Object) error {
	p := in.plan
	m, err := loadJSON(p, rel)
	if err != nil {
		return err
	}
	before, existed := beforeOf(m)
	servers := ensureObj(m, key)
	if cur, ok := servers.Get("looptrack"); ok && cur != nil && jsonorder.Compact(cur) != jsonorder.Compact(wantMCP) && !in.o.Force {
		p.Note(i18n.T(p.Lang, "kitinit.init.note.mcp_other", "file", rel, "key", key))
		return nil
	}
	servers.Set("looptrack", wantMCP)
	putJSON(p, rel, m, before, existed)
	return nil
}

// dropForeign は rel の配線から --agent の違う looptrack hook を外し、外したら注記する（dropForeignAgent）。
func (in *installer) dropForeign(rel string, hooks *jsonorder.Object, agent string, flat bool) {
	if n := dropForeignAgent(hooks, agent, flat); n > 0 {
		in.plan.Note(i18n.T(in.plan.Lang, "kitinit.init.note.foreign_agent", "file", rel, "count", n, "agent", agent))
	}
}

func (in *installer) planCodex() error {
	p, o := in.plan, in.o
	rel := ".codex/hooks.json"
	data, err := loadJSON(p, rel)
	if err != nil {
		return err
	}
	before, existed := beforeOf(data)
	hooks := ensureObj(data, "hooks")
	w := in.wiring("codex")
	in.dropForeign(rel, hooks, w.agent, false)
	if !o.NoUsage && fixCodexUsageMatcher(hooks) {
		p.Note(i18n.T(p.Lang, "kitinit.init.note.codex_matcher", "file", rel, "matcher", codexMCPMatcher))
	}
	var loopWant []want
	if in.loopOn {
		loopWant, _ = loopWants(in.loop, w)
	}
	groupedSync(hooks, w, coreWants(w, o), loopWant, in.loopOn)
	putJSON(p, rel, data, before, existed)
	in.planCodexEnv()
	return nil
}

// fixCodexUsageMatcher は以前の init が PostToolUse に matcher "mcp" で配線した usage を codexMCPMatcher へ移す。
func fixCodexUsageMatcher(hooks *jsonorder.Object) bool {
	fixed := false
	v, _ := hooks.Get("PostToolUse")
	for _, g := range objList(v) {
		gobj := asObj(g)
		if gobj == nil || matcherOf(gobj) != "mcp" {
			continue
		}
		hv, _ := gobj.Get("hooks")
		hs, ok := hv.([]any)
		if !ok {
			continue
		}
		var others []any
		for _, h := range hs {
			cmd := cmdOf(asObj(h))
			if classify(cmd).id == "usage" {
				continue
			}
			others = append(others, h)
		}
		if len(others) == len(hs) {
			continue
		}
		if len(others) > 0 {
			gobj.Set("hooks", others)
		} else {
			gobj.Set("matcher", codexMCPMatcher)
		}
		fixed = true
	}
	return fixed
}

var tomlTable = regexp.MustCompile(`(?m)^\s*(\[\s*shell_environment_policy\b|shell_environment_policy\s*[.=])`)

// planCodexEnv は .codex/config.toml の [shell_environment_policy] の set に LOOPTRACK_API_URL / LOOPTRACK_PROJECT を書く
// （TOML は読まず、以前の CLI（1.0.0 より前）と同じく文字列で確かめる）。
func (in *installer) planCodexEnv() {
	p, o := in.plan, in.o
	section := fmt.Sprintf("[shell_environment_policy]\nset = { LOOPTRACK_API_URL = \"%s\", LOOPTRACK_PROJECT = \"%s\" }\n", in.url, o.Project)
	cur, _ := readFile(p.path(codexConfig))
	if !tomlTable.MatchString(cur) {
		next := ""
		if trimSpace(cur) != "" {
			next = strings.TrimRight(cur, "\n") + "\n\n"
		}
		p.Text(codexConfig, next+codexConfigNoteFor(p.Lang)+"\n"+section)
		return
	}
	ok := true
	for k, v := range map[string]string{"LOOPTRACK_API_URL": in.url, "LOOPTRACK_PROJECT": o.Project} {
		if !regexp.MustCompile(k + `\s*=\s*"` + regexp.QuoteMeta(v) + `"`).MatchString(cur) {
			ok = false
		}
	}
	if !ok {
		p.Note(i18n.T(p.Lang, "kitinit.init.note.codex_shell_env", "file", codexConfig, "url", in.url, "project", o.Project))
	}
}

func (in *installer) planCopilot() error {
	p, o := in.plan, in.o
	src := copilotHooks
	if !isFile(p.path(copilotHooks)) && isFile(p.path(legacyCopilotHooks)) {
		src = legacyCopilotHooks // 旧名の置き場の中身（利用者が足した hook を含む）を引き継いで、新しい置き場へ移す
	}
	data, err := loadJSON(p, src)
	if err != nil {
		return err
	}
	before, existed := beforeOf(data)
	if src != copilotHooks {
		before, existed = "", false // 新しい置き場には無い（必ず書く）
		p.Remove(legacyCopilotHooks)
	}
	if !data.Has("version") {
		data = &jsonorder.Object{Members: append([]jsonorder.Member{{Key: "version", Value: jsonorder.Number("1")}}, data.Members...)}
	}
	if v, ok := data.Get("hooks"); ok {
		if _, isObj := v.(*jsonorder.Object); !isObj {
			return i18n.Errorf("kitinit.init.err.hooks_not_object", "file", copilotHooks)
		}
	}
	hooks := ensureObj(data, "hooks")
	w := in.wiring("copilot")
	in.dropForeign(copilotHooks, hooks, w.agent, true)
	var loopWant []want
	if in.loopOn {
		loopWant, _ = loopWants(in.loop, w)
	}
	coreWant, loopWant := mergeCopilotSessionStart(w, coreWants(w, o), loopWant) // SessionStart を 1 本に
	flatSync(hooks, w, coreWant, loopWant, in.loopOn)
	if len(hooks.Keys()) == 0 {
		data.Delete("hooks")
	}
	putJSON(p, copilotHooks, data, before, existed)
	if hasClaudeHooks(p) || has(o.agents, "claude-code") {
		p.Note(i18n.T(p.Lang, "kitinit.init.note.copilot_reads_claude"))
	}
	if o.MCP {
		base := func() *jsonorder.Object {
			return jsonorder.NewObject().Set("type", "http").Set("url", in.url+"/mcp").Set("headers", jsonorder.NewObject().Set("X-Looptrack-Project", o.Project))
		}
		if err := in.putMCP(copilotVSCMCP, "servers", base()); err != nil {
			return err
		}
		if err := in.putMCP(copilotCLIMCP, "mcpServers", base().Set("tools", []any{"*"})); err != nil {
			return err
		}
	}
	return nil
}

func hasClaudeHooks(p *Plan) bool {
	for _, rel := range []string{".claude/settings.json", ".claude/settings.local.json"} {
		b, err := os.ReadFile(p.path(rel))
		if err != nil {
			continue
		}
		if o, err := jsonorder.DecodeObject(b); err == nil {
			if v, ok := o.Get("hooks"); ok && jsonorder.Truthy(v) {
				return true
			}
		}
	}
	return false
}

func (in *installer) planAgentsMD() {
	p, o := in.plan, in.o
	upsertBlock(p, "AGENTS.md", agentsMDBody(p.Lang, o.agents, in.url, o.Project))
	if in.loopOn {
		agent := "copilot"
		if has(o.agents, "codex") {
			agent = "codex"
		}
		body := loopAgentsText(in.files, in.loop, agent, in.kitLang)
		upsertLoopBlock(p, "AGENTS.md", &body)
	}
}

// upsertBlock は CLAUDE.md / AGENTS.md の管理節を入れる・差し替える。
//
// 節は印で見分ける。始まりの印は言語ごとに違うので日英のどちらでも見つけ、節を丸ごと p.Lang の本文と印に
// 差し替える（言語を変えて打ち直しても節は 1 つのまま）。
func upsertBlock(p *Plan, rel, body string) {
	cur, _ := readFile(p.path(rel))
	block := blockBeginFor(p.Lang) + "\n" + body + blockEnd + "\n"
	begin := blockBeginAt(cur)
	end := strings.Index(cur, blockEnd)
	var next string
	switch {
	case begin != -1 && end > begin:
		next = cur[:begin] + block + strings.TrimPrefix(cur[end+len(blockEnd):], "\n")
	case strings.Contains(cur, legacyHead):
		p.Note(i18n.T(p.Lang, "kitinit.init.note.manual_section", "file", rel, "section", strings.TrimLeft(legacyHead, "# ")))
		return
	default:
		if trimSpace(cur) != "" {
			next = strings.TrimRight(cur, "\n") + "\n\n"
		}
		next += block
	}
	p.Text(rel, next)
}

func (in *installer) planKitJSON(prev, loopState *jsonorder.Object) {
	var agents []any
	prevAgents := map[string]bool{}
	if v, ok := prev.Get("agent"); ok {
		for _, a := range objList(v) {
			if s, ok := a.(string); ok {
				prevAgents[s] = true
			}
		}
	}
	for _, a := range agentsAll {
		if prevAgents[a] || has(in.o.agents, a) {
			agents = append(agents, a)
		}
	}
	coreSums := map[string]string{}
	for n, b := range in.files {
		if strings.HasPrefix(n, "kit/core/") {
			coreSums[n] = sha(b)
		}
	}
	var bundle any
	if len(coreSums) > 0 {
		bundle = bundleSHA(coreSums)
	}
	data := jsonorder.NewObject().Set("version", jsonorder.Number("1")).Set("url", in.url).Set("project", in.o.Project).Set("agent", agents).
		Set("source", in.source).
		Set("core", jsonorder.NewObject().Set("bundle_sha256", bundle).Set("files", walkObj(coreSums))).Set("loop", loopState)
	in.plan.Text(kitJSON, dumpJSON(data))
}

// readKitJSON は .claude/.looptrack-kit.json（無ければ空）。
func readKitJSON(root string) (*jsonorder.Object, error) {
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(kitJSON)))
	if err == nil {
		v, err := jsonorder.Decode(b)
		if err != nil {
			return nil, i18n.Errorf("kitinit.init.err.bad_kit_json", "file", kitJSON, "reason", err)
		}
		if o, ok := v.(*jsonorder.Object); ok {
			return o, nil
		}
		return jsonorder.NewObject(), nil
	}
	return jsonorder.NewObject(), nil
}
