package cli

// 判断の依頼のサブコマンド: `looptrack decision ask|list|show|withdraw`。
// 項目の検査（種類・選択肢の数・推奨の番号・答えが無いときの扱い・期限・秘密）と権限・回答者の解決はサーバの service の 1 か所で、
// ここでは行わない。回答は回答者の本人だけが、AI の質問のツール（hook が経路 prompt で送る）か Web の画面で行うので、
// CLI は回答のコマンドを持たない。届け（回答と期限切れをセッションに渡す）も hook の経路なので持たない。
// ask は、質問のツールで尋ねる手順（サーバの prompt_howto）を 1 行目の直後に出す。答えを記録する hook（post-ask-decision-answer）が
// 作業場所に配線されていなければ、質問のツールで答えても依頼は待ったままになるので、手順の代わりに Web の受信箱を案内する。
//
//   - ask は止めているイシューと問いを位置引数で、選択肢を --option の繰り返しで受ける。期限は --ttl（いまからの長さ）か
//     --expires-at（RFC 3339）で書く
//   - show は読むだけで、届いた記録は残さない（記録は hook の届けと、MCP の decision_status・next・set_status・project_summary が残す）
//   - 問い・選択肢・根拠・回答と取り下げに添えた文は人やセッションが書いた文なので、タイムラインの本文と同じく行ごとの引用で出す

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// DecisionCommand は `looptrack decision` の引数の木。
func DecisionCommand(lang i18n.Lang) *Command {
	id := func() *Arg { return &Arg{Name: "id", Kind: Int, Help: i18n.T(lang, "cli.arg.decision.id")} }
	jsonArg := func() *Arg { return &Arg{Name: "--json", Kind: Bool, Help: i18n.T(lang, "cli.arg.decision.json")} }
	return &Command{
		Name:        "decision",
		Description: i18n.T(lang, "cli.cmd.decision.root.desc"),
		Subs: []*Command{
			{Name: "ask", Help: i18n.T(lang, "cli.cmd.decision.ask"), Run: cmdDecisionAsk, Args: []*Arg{
				{Name: "issue", Help: i18n.T(lang, "cli.arg.decision.issue")},
				{Name: "question", Help: i18n.T(lang, "cli.arg.decision.question")},
				{Name: "--option", Metavar: "TEXT", Append: true, Help: i18n.T(lang, "cli.arg.decision.option")},
				{Name: "--recommended", Kind: Int, Metavar: "N", Required: true, Help: i18n.T(lang, "cli.arg.decision.recommended")},
				{Name: "--rationale", Metavar: "TEXT", Help: i18n.T(lang, "cli.arg.decision.rationale")},
				{Name: "--on-timeout", Metavar: "WHAT", Required: true, Help: i18n.T(lang, "cli.arg.decision.on_timeout")},
				{Name: "--kind", Metavar: "KIND", Help: i18n.T(lang, "cli.arg.decision.kind")},
				{Name: "--stage", Metavar: "STAGE", Help: i18n.T(lang, "cli.arg.decision.stage")},
				{Name: "--approve-choice", Kind: Int, Metavar: "N", Help: i18n.T(lang, "cli.arg.decision.approve_choice")},
				{Name: "--ttl", Metavar: "DURATION", Help: i18n.T(lang, "cli.arg.decision.ttl")},
				{Name: "--expires-at", Metavar: "TIME", Help: i18n.T(lang, "cli.arg.decision.expires_at")},
				{Name: "--answerer", Metavar: "LOGIN", Help: i18n.T(lang, "cli.arg.decision.answerer")},
				jsonArg(),
			}},
			{Name: "list", Help: i18n.T(lang, "cli.cmd.decision.list"), Run: cmdDecisionList, Args: []*Arg{
				{Name: "--limit", Kind: Int, Metavar: "N", Help: i18n.T(lang, "cli.arg.decision.limit")},
				jsonArg(),
			}},
			{Name: "show", Help: i18n.T(lang, "cli.cmd.decision.show"), Run: cmdDecisionShow, Args: []*Arg{id(), jsonArg()}},
			{Name: "withdraw", Help: i18n.T(lang, "cli.cmd.decision.withdraw"), Run: cmdDecisionWithdraw, Args: []*Arg{id(),
				{Name: "--note", Metavar: "TEXT", Help: i18n.T(lang, "cli.arg.decision.note")},
			}},
		},
	}
}

// DecisionMain は `looptrack decision` の入口。args は decision の後ろの引数。終了コードを返す。
func DecisionMain(args []string, stdio IO, e env.Env) int {
	return runGroup("looptrack decision", DecisionCommand, args, stdio, e)
}

// decisionEvent は回答か取り下げの出来事。
type decisionEvent struct {
	Action       string `json:"action"`
	Choice       *int64 `json:"choice"`
	Note         string `json:"note"`
	User         string `json:"user"`
	MachineLabel string `json:"machine_label"`
	Via          string `json:"via"`
	CreatedAt    string `json:"created_at"`
}

// decisionItem は依頼 1 件の応答（読む時点の状態）。
type decisionItem struct {
	ID          int64    `json:"id"`
	Issue       string   `json:"issue"`
	Kind        string   `json:"kind"`
	Stage       string   `json:"stage"`
	Question    string   `json:"question"`
	Options     []string `json:"options"`
	Recommended int64    `json:"recommended"`
	// ApproveChoice は承認に当たる選択肢の番号（承認の依頼だけが持つ。項目を返さない古いサーバと decision では nil）
	ApproveChoice *int64         `json:"approve_choice"`
	Rationale     string         `json:"rationale"`
	OnTimeout     string         `json:"on_timeout"`
	ExpiresAt     string         `json:"expires_at"`
	Answerer      string         `json:"answerer"`
	Requester     string         `json:"requester"`
	CreatedAt     string         `json:"created_at"`
	State         string         `json:"state"`
	Event         *decisionEvent `json:"event"`
}

// decisionDo は判断の依頼の API を呼び、応答の本文を v に読む。経路を持たない古いサーバ（404 unknown_api）は
// 「このサーバは判断の依頼に対応していない」にする（タイムラインと同じ扱い）。
func decisionDo(cl *api.Client, req api.Request, v any) (*api.Response, error) {
	return doRaw(cl, req, v, i18n.Errorf("cli.err.decision.unsupported"),
		func(err error) error { return i18n.Errorf("cli.err.decision.bad_response", "reason", err) })
}

// decisionPath は /projects/<slug>/decisions<suffix>。
func (c *Ctx) decisionPath(suffix string) (string, error) {
	return c.ProjectPath("/decisions" + suffix)
}

// decisionIDPath は /projects/<slug>/decisions/<id><suffix>。
func (c *Ctx) decisionIDPath(v *Values, suffix string) (string, error) {
	return c.decisionPath("/" + strconv.FormatInt(v.Int("id"), 10) + suffix)
}

// decisionExpiresAt は --ttl と --expires-at から期限（RFC 3339。無ければ空）を作る。--expires-at の形の検査はサーバが行う。
func (c *Ctx) decisionExpiresAt(v *Values) (string, error) {
	ttl, at := strings.TrimSpace(v.Str("ttl")), strings.TrimSpace(v.Str("expires_at"))
	if ttl != "" && at != "" {
		return "", i18n.Errorf("cli.err.decision.ttl_expires_at")
	}
	if ttl == "" {
		return at, nil
	}
	d, err := time.ParseDuration(ttl)
	if err != nil || d < time.Second {
		return "", i18n.Errorf("cli.err.decision.ttl")
	}
	return time.Now().Add(d).UTC().Format(time.RFC3339), nil
}

// printDecision は依頼 1 件を出す。地の文にはサーバが決める値（ID・種類・状態・login・番号・時刻）だけを置き、
// 人やセッションが書いた文（問い・選択肢・根拠・回答と取り下げに添えた文）は引用で出す。
func (c *Ctx) printDecision(d decisionItem, loc *time.Location) {
	c.Println(i18n.T(c.Lang, "cli.decision.heading", "id", d.ID, "kind", d.Kind, "state", d.State, "issue", d.Issue,
		"answerer", orDash(d.Answerer), "requester", orDash(d.Requester)))
	c.Println(timelinePostQuote(d.Question))
	for i, o := range d.Options {
		c.Println(timelinePostQuote(strconv.Itoa(i+1) + ". " + o))
	}
	c.Println(i18n.T(c.Lang, "cli.decision.recommended", "n", d.Recommended))
	// 承認の依頼は、どの番号が承認に当たるかが無いと回答の意味を読めないので出す（段と番号はサーバが決めた値なので地の文に置く）
	if d.ApproveChoice != nil {
		c.Println(i18n.T(c.Lang, "cli.decision.approve_choice", "n", *d.ApproveChoice))
	}
	if d.Stage != "" {
		c.Println(i18n.T(c.Lang, "cli.decision.stage", "stage", d.Stage))
	}
	if strings.TrimSpace(d.Rationale) != "" {
		c.Println(i18n.T(c.Lang, "cli.decision.rationale"))
		c.Println(timelinePostQuote(d.Rationale))
	}
	if d.ExpiresAt != "" {
		c.Println(i18n.T(c.Lang, "cli.decision.expires", "at", leaseTime(d.ExpiresAt, loc), "on_timeout", d.OnTimeout))
	}
	switch e := d.Event; {
	case e != nil && e.Action == "answer":
		choice := "-"
		if e.Choice != nil {
			choice = strconv.FormatInt(*e.Choice, 10)
		}
		c.Println(i18n.T(c.Lang, "cli.decision.answered", "choice", choice, "user", orDash(e.User), "at", leaseTime(e.CreatedAt, loc)))
		if strings.TrimSpace(e.Note) != "" {
			c.Println(timelinePostQuote(e.Note))
		}
	case e != nil && e.Action == "withdraw":
		c.Println(i18n.T(c.Lang, "cli.decision.withdrawn_by", "user", orDash(e.User), "at", leaseTime(e.CreatedAt, loc)))
		if strings.TrimSpace(e.Note) != "" {
			c.Println(timelinePostQuote(e.Note))
		}
	case d.State == "expired":
		c.Println(i18n.T(c.Lang, "cli.decision.expired", "on_timeout", d.OnTimeout))
	}
}

// decisionLoc は時刻を描く時間帯（判断の依頼の応答は timezone を持たないので、サーバの既定の時間帯で描く）。
func (c *Ctx) decisionLoc() *time.Location { return timelinePostLoc(c.Lang, "") }

func cmdDecisionAsk(c *Ctx, v *Values) error {
	cl, err := c.RequireAPI("")
	if err != nil {
		return err
	}
	path, err := c.decisionPath("")
	if err != nil {
		return err
	}
	exp, err := c.decisionExpiresAt(v)
	if err != nil {
		return err
	}
	opts := v.List("option")
	if opts == nil {
		opts = []string{}
	}
	req := jsonorder.NewObject().Set("issue", v.Str("issue")).Set("question", v.Str("question")).Set("options", opts).
		Set("recommended", v.Int("recommended")).Set("on_timeout", v.Str("on_timeout"))
	for _, k := range []string{"kind", "stage", "rationale", "answerer"} { // 省いた項目は送らない（種類・段・回答者の既定はサーバが決める）
		if s := v.Str(k); s != "" {
			req.Set(k, s)
		}
	}
	// 承認に当たる番号は、省いたときだけ送らない（項目を知らないサーバでも既定の依頼が通る）。0 も書いたとおりに送り、検査はサーバに任せる
	if v.IsSet("approve_choice") {
		req.Set("approve_choice", v.Int("approve_choice"))
	}
	if exp != "" {
		req.Set("expires_at", exp)
	}
	req.Set("machine_label", c.memLabel())
	var res struct {
		Decision decisionItem `json:"decision"`
		// PromptHowto は質問のツールで尋ねる手順（サーバが要求の言語で作る。欄の無い古いサーバでは空）
		PromptHowto string `json:"prompt_howto"`
	}
	raw, err := decisionDo(cl, api.Request{Method: http.MethodPost, Path: path, Body: req}, &res)
	if err != nil {
		return err
	}
	if v.Bool("json") {
		return c.printRawJSON(raw.Raw)
	}
	// 尋ね方の案内（問いの書き出しを含む）は 1 行目の直後に置く。出力を grep や head で絞っても書き出しが切れないように
	c.Println(i18n.T(c.Lang, "cli.decision.asked", "id", res.Decision.ID, "answerer", orDash(res.Decision.Answerer)))
	if h := c.decisionHowto(res.Decision.ID, strings.TrimSpace(res.PromptHowto)); h != "" {
		c.Println(h)
	}
	c.Println("")
	c.Println(i18n.T(c.Lang, "cli.decision.quote_note"))
	c.Println("")
	c.printDecision(res.Decision, c.decisionLoc())
	return nil
}

// decisionPromptHook は質問のツールの答えを記録する hook の名前（core の配線。kitinit の coreWants）。
const decisionPromptHook = "post-ask-decision-answer"

// decisionHowto は依頼を出した 1 行目の直後に出す案内。サーバの手順（howto）を基にし、答えを記録する hook が作業場所に配線されていなければ
// 受信箱の案内に替える。サーバが受信箱の案内（プロンプトの答えを記録できない依頼）を返したときは、その文面を優先する。
func (c *Ctx) decisionHowto(id int64, howto string) string {
	if decisionPromptHookWired(c.Root) {
		return howto
	}
	for _, l := range []i18n.Lang{c.Lang, i18n.JA, i18n.EN} {
		if howto != "" && howto == i18n.T(l, "server.decision.prompt_howto_inbox", "id", id) {
			return howto
		}
	}
	return i18n.T(c.Lang, "cli.decision.no_prompt_hook", "id", id)
}

// decisionPromptHookWired は作業場所の .claude/settings.json か .claude/settings.local.json に、答えを記録する hook の配線が
// あるか。作業場所は root（init が書く作業ディレクトリ）と、root を含む git のルートと、本体の作業ツリーのルートを見る。
// 本体を見るのは、git worktree add で切った作業ツリーの中から尋ねたとき。Claude Code は起動した本体の設定を読んで hook を動かすので、
// 配線が本体にだけある（未コミットのまま作業ツリーを切った）と、作業ツリーだけを見る判定は受信箱の案内を誤って出す。数えるのは PostToolUse の
// matcher が AskUserQuestion に当たるグループの、looptrack hook post-ask-decision-answer（shell form か exec form）だけ。
func decisionPromptHookWired(root string) bool {
	dirs := []string{root}
	if top := hookio.GitRoot(root); top != "" && top != root {
		dirs = append(dirs, top)
	}
	if m := mainWorktreeRoot(root); m != "" && !slices.Contains(dirs, m) {
		dirs = append(dirs, m)
	}
	for _, dir := range dirs {
		for _, name := range []string{"settings.json", "settings.local.json"} {
			if settingsWireDecisionHook(filepath.Join(dir, ".claude", name)) {
				return true
			}
		}
	}
	return false
}

// settingsWireDecisionHook は設定ファイル p の hooks.PostToolUse に、答えを記録する hook の配線があるか。
func settingsWireDecisionHook(p string) bool {
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	o, err := jsonorder.DecodeObject(b)
	if err != nil {
		return false
	}
	hooks := o.Object("hooks")
	if hooks == nil {
		return false
	}
	groups, _ := hooks.Get("PostToolUse")
	gl, _ := groups.([]any)
	for _, g := range gl {
		gobj, _ := g.(*jsonorder.Object)
		if gobj == nil || !matcherHitsAskUserQuestion(gobj.String("matcher")) {
			continue
		}
		hv, _ := gobj.Get("hooks")
		hl, _ := hv.([]any)
		for _, h := range hl {
			ho, _ := h.(*jsonorder.Object)
			if ho == nil {
				continue
			}
			args, _ := ho.Get("args")
			if isDecisionHookCmd(hookio.WiredCommand(ho.String("command"), args)) {
				return true
			}
		}
	}
	return false
}

// matcherHitsAskUserQuestion は matcher が AskUserQuestion のツールに当たるか（空は全部のツール。| 区切りの候補のどれかが
// AskUserQuestion か、正規表現として AskUserQuestion にまるごと当たる）。
func matcherHitsAskUserQuestion(m string) bool {
	m = strings.TrimSpace(m)
	if m == "" || m == "*" {
		return true
	}
	for _, alt := range strings.Split(m, "|") {
		if strings.TrimSpace(alt) == "AskUserQuestion" {
			return true
		}
	}
	re, err := regexp.Compile("^(?:" + m + ")$")
	return err == nil && re.MatchString("AskUserQuestion")
}

// isDecisionHookCmd はコマンドが looptrack hook post-ask-decision-answer の配線か（先頭の VAR=値 は飛ばし、実行ファイルの名前が
// looptrack か looptrack.exe のものだけ）。
func isDecisionHookCmd(cmd string) bool {
	w := strings.Fields(cmd)
	for len(w) > 0 && strings.Contains(w[0], "=") && !strings.ContainsAny(w[0], `/\`) {
		w = w[1:]
	}
	if len(w) < 3 || w[1] != "hook" || w[2] != decisionPromptHook {
		return false
	}
	bin := strings.Trim(w[0], `"'`)
	if i := strings.LastIndexAny(bin, `/\`); i >= 0 {
		bin = bin[i+1:]
	}
	bin = strings.ToLower(bin)
	return bin == "looptrack" || bin == "looptrack.exe"
}

func cmdDecisionList(c *Ctx, v *Values) error {
	cl, err := c.RequireAPI("")
	if err != nil {
		return err
	}
	suffix := ""
	if v.IsSet("limit") {
		if v.Int("limit") <= 0 {
			return i18n.Errorf("cli.err.decision.limit")
		}
		suffix = "?limit=" + strconv.FormatInt(v.Int("limit"), 10)
	}
	path, err := c.decisionPath(suffix)
	if err != nil {
		return err
	}
	var body struct {
		Decisions []decisionItem `json:"decisions"`
	}
	res, err := decisionDo(cl, api.Request{Method: http.MethodGet, Path: path}, &body)
	if err != nil {
		return err
	}
	if v.Bool("json") {
		return c.printRawJSON(res.Raw)
	}
	if len(body.Decisions) == 0 {
		c.Println(i18n.T(c.Lang, "cli.decision.none"))
		return nil
	}
	c.Println(i18n.T(c.Lang, "cli.decision.quote_note"))
	loc := c.decisionLoc()
	for _, d := range body.Decisions {
		c.Println("")
		c.printDecision(d, loc)
	}
	return nil
}

func cmdDecisionShow(c *Ctx, v *Values) error {
	cl, err := c.RequireAPI("")
	if err != nil {
		return err
	}
	path, err := c.decisionIDPath(v, "")
	if err != nil {
		return err
	}
	var body struct {
		Decision decisionItem `json:"decision"`
	}
	res, err := decisionDo(cl, api.Request{Method: http.MethodGet, Path: path}, &body)
	if err != nil {
		return err
	}
	if v.Bool("json") {
		return c.printRawJSON(res.Raw)
	}
	c.Println(i18n.T(c.Lang, "cli.decision.quote_note"))
	c.Println("")
	c.printDecision(body.Decision, c.decisionLoc())
	return nil
}

func cmdDecisionWithdraw(c *Ctx, v *Values) error {
	cl, err := c.RequireAPI("")
	if err != nil {
		return err
	}
	path, err := c.decisionIDPath(v, "/withdraw")
	if err != nil {
		return err
	}
	req := jsonorder.NewObject()
	if note := v.Str("note"); note != "" {
		req.Set("note", note)
	}
	req.Set("machine_label", c.memLabel())
	var res struct {
		Decision decisionItem `json:"decision"`
	}
	if _, err := decisionDo(cl, api.Request{Method: http.MethodPost, Path: path, Body: req}, &res); err != nil {
		return err
	}
	c.Println(i18n.T(c.Lang, "cli.decision.withdrawn", "id", res.Decision.ID))
	return nil
}
