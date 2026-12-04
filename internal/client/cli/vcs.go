package cli

// PR・CI・マージの事実のサブコマンド: `looptrack vcs sync|record|show`。
// 事実の形の検査・イシューへの結び付け・出どころの規則（CI の結果は gh で読んだものだけ）・ルール vcs.facts はサーバの service の
// 1 か所で、ここでは行わない。サーバの拒否はその文面のまま利用者に出す。
//
//   - sync は手元の git と gh から読み直して送る。PR と CI は GitHub の remote でだけ gh pr view --json で読む。gh が無い・
//     失敗したときは取れなかったことを 1 行出し、git の祖先の判定で取れるマージの SHA だけを source git で送る（終了コードは 0）
//   - GitHub 以外のホストでは gh を呼ばず、git のマージの SHA だけを送る。PR は record で足す
//   - record は手入力（source manual）。イシューを明示するのでサーバが link_by を explicit にする。CI の結果を手入力する引数は持たない
//   - looptrack は GitHub のトークンを持たない。gh の出力は解釈して欄に詰めるだけで、画面にもエラーの文面にもそのまま出さない

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/i18n"
)

// VCSCommand は `looptrack vcs` の引数の木。
func VCSCommand(lang i18n.Lang) *Command {
	jsonArg := func() *Arg { return &Arg{Name: "--json", Kind: Bool, Help: i18n.T(lang, "cli.arg.vcs.json")} }
	return &Command{
		Name:        "vcs",
		Description: i18n.T(lang, "cli.cmd.vcs.root.desc"),
		Subs: []*Command{
			{Name: "sync", Help: i18n.T(lang, "cli.cmd.vcs.sync"), Run: cmdVCSSync, Args: []*Arg{
				{Name: "id", Nargs: "?", Help: i18n.T(lang, "cli.arg.vcs.sync_id")},
				jsonArg(),
			}},
			{Name: "record", Help: i18n.T(lang, "cli.cmd.vcs.record"), Run: cmdVCSRecord, Args: []*Arg{
				{Name: "id", Help: i18n.T(lang, "cli.arg.vcs.id")},
				{Name: "--pr", Metavar: "URL", Help: i18n.T(lang, "cli.arg.vcs.pr")},
				{Name: "--merge", Metavar: "SHA", Help: i18n.T(lang, "cli.arg.vcs.merge")},
				jsonArg(),
			}},
			{Name: "show", Help: i18n.T(lang, "cli.cmd.vcs.show"), Run: cmdVCSShow, Args: []*Arg{
				{Name: "id", Help: i18n.T(lang, "cli.arg.vcs.id")},
				jsonArg(),
			}},
		},
	}
}

// VCSMain は `looptrack vcs` の入口。args は vcs の後ろの引数。終了コードを返す。
func VCSMain(args []string, stdio IO, e env.Env) int {
	return runGroup("looptrack vcs", VCSCommand, args, stdio, e)
}

// 事実の種類と出どころ（サーバの service の値と同じ語）。
const (
	vcsKindPROpen   = "pr_open"
	vcsKindPRMerged = "pr_merged"
	vcsKindPRClosed = "pr_closed"
	vcsKindCI       = "ci"
	vcsKindMerge    = "merge"

	vcsSourceGH     = "gh"
	vcsSourceGit    = "git"
	vcsSourceManual = "manual"
)

// CI の detail に載せるチェックの数・名前の長さ・JSON の大きさの上限。大きさはサーバの上限 16 KiB より小さく取る
// （超えるとサーバが事実ごと拒み、PR とマージの事実まで送れなくなるため）。
const (
	vcsMaxChecks      = 100
	vcsMaxCheckRunes  = 200
	vcsMaxDetailBytes = 15 * 1024
	vcsMaxSubjects    = 50
)

// vcsFact は送る事実 1 件（REST の POST /projects/{slug}/vcs/facts の facts の要素）。
type vcsFact struct {
	Kind     string          `json:"kind"`
	Host     string          `json:"host"`
	Repo     string          `json:"repo"`
	PRNumber int64           `json:"pr_number,omitempty"`
	URL      string          `json:"url,omitempty"`
	HeadSHA  string          `json:"head_sha,omitempty"`
	MergeSHA string          `json:"merge_sha,omitempty"`
	CIState  string          `json:"ci_state,omitempty"`
	CIDetail json.RawMessage `json:"ci_detail,omitempty"`
	Source   string          `json:"source"`
	Branch   string          `json:"branch,omitempty"`
	Title    string          `json:"title,omitempty"`
	Subjects []string        `json:"subjects,omitempty"`
	Issue    string          `json:"issue,omitempty"`
}

// vcsFactsResult は送った結果。
type vcsFactsResult struct {
	Recorded   int `json:"recorded"`
	Duplicates int `json:"duplicates"`
	Unlinked   int `json:"unlinked"`
	Facts      []struct {
		Issues []string `json:"issues"`
		LinkBy string   `json:"link_by"`
		Added  []bool   `json:"added"`
	} `json:"facts"`
}

// gh と git はテストで差し替える。
var (
	// vcsLookPath は gh を PATH から探す（無ければ gh を呼ばない）。
	vcsLookPath = exec.LookPath
	// vcsRunGH は見つけた gh を dir で実行し、標準出力を返す。標準エラーは捨てる（画面にも誤りの文面にも出さない）。
	vcsRunGH = func(path, dir string, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path, args...)
		cmd.Dir = dir
		// 端末の問い合わせ（認証の促しなど）で止まらないようにする
		cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "NO_COLOR=1")
		var out bytes.Buffer
		cmd.Stdout = &out
		err := cmd.Run()
		return out.Bytes(), err
	}
)

// vcsDo は PR・CI・マージの事実の API を呼び、応答の本文を v に読む。経路を持たない古いサーバ（404 unknown_api）は
// 「このサーバは PR・CI・マージの事実に対応していない」にする。
func vcsDo(cl *api.Client, req api.Request, v any) (*api.Response, error) {
	req.Raw = true
	res, err := cl.Do(req)
	if err != nil {
		var ae *api.Error
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound && ae.Code == "unknown_api" {
			return nil, i18n.Errorf("cli.err.vcs.unsupported")
		}
		return nil, err
	}
	if err := json.Unmarshal(res.Raw, v); err != nil {
		return nil, i18n.Errorf("cli.err.vcs.bad_response", "reason", err)
	}
	return res, nil
}

// vcsRemote は remote の URL から読んだホストと owner/name。
type vcsRemote struct {
	Host string
	Repo string
}

// parseVCSRemote は remote の URL（https://host/owner/name.git・ssh://git@host:22/owner/name.git・git@host:owner/name.git）を読む。
func parseVCSRemote(raw string) (vcsRemote, bool) {
	raw = strings.TrimSpace(raw)
	var host, path string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return vcsRemote{}, false
		}
		host, path = u.Hostname(), u.Path
	} else {
		// scp の形（user@host:owner/name）。ドライブ文字（C:\…）やローカルのパスは remote として読まない
		at := strings.LastIndex(raw, "@")
		rest := raw[at+1:]
		h, p, ok := strings.Cut(rest, ":")
		if !ok || h == "" || strings.ContainsAny(h, `/\`) || len(h) == 1 {
			return vcsRemote{}, false
		}
		host, path = h, p
	}
	path = strings.Trim(strings.TrimSuffix(strings.Trim(path, "/"), ".git"), "/")
	if host == "" || !strings.Contains(path, "/") {
		return vcsRemote{}, false
	}
	return vcsRemote{Host: strings.ToLower(host), Repo: path}, true
}

// vcsIsGitHub は gh で読むホストか。github.com と、gh の既定のホストとして GH_HOST に書かれたホスト（GitHub Enterprise）。
func vcsIsGitHub(host string, e env.Env) bool {
	if strings.EqualFold(host, "github.com") {
		return true
	}
	gh := strings.TrimSpace(e.Get("GH_HOST"))
	return gh != "" && strings.EqualFold(gh, host)
}

// VCSRemoteIsGitHub は remote の URL が gh で読むホスト（github.com か GH_HOST）を指すか。hook が `vcs sync` の子を起こす前に、
// sync と同じ読み方（parseVCSRemote・vcsIsGitHub）で判定する。読めない URL（ssh の別名を含め、サーバの書式に合わないもの）は false。
func VCSRemoteIsGitHub(rawURL string, e env.Env) bool {
	r, ok := parseVCSRemote(rawURL)
	return ok && vcsIsGitHub(r.Host, e)
}

// vcsGit は c.Root で git を実行し、出力の前後の空白を除いて返す。
func (c *Ctx) vcsGit(args ...string) (string, error) {
	out, err := gitOutput(c.Root, args...)
	return strings.TrimSpace(out), err
}

// vcsRepoState は手元の git から読んだもの。
type vcsRepoState struct {
	Branch  string
	Remote  vcsRemote
	HeadSHA string
	// BaseRef は取り込み先の既定のブランチの参照（refs/remotes/<remote>/<base> か refs/heads/<base>）。決められなければ空
	BaseRef string
	OnBase  bool
}

// vcsReadRepo は作業ツリーのブランチ・remote・既定のブランチを読む。git が無い・リポジトリでない・remote が読めないときは false。
func (c *Ctx) vcsReadRepo() (vcsRepoState, bool) {
	var s vcsRepoState
	branch, err := c.vcsGit("rev-parse", "--abbrev-ref", "HEAD")
	if err != nil || branch == "" || branch == "HEAD" {
		return s, false
	}
	s.Branch = branch
	remote, err := c.vcsGit("config", "--get", "branch."+branch+".remote")
	if err != nil || remote == "" || remote == "." {
		remote = "origin"
	}
	rawURL, err := c.vcsGit("remote", "get-url", remote)
	if err != nil {
		return s, false
	}
	r, ok := parseVCSRemote(rawURL)
	if !ok {
		return s, false
	}
	s.Remote = r
	if s.HeadSHA, err = c.vcsGit("rev-parse", "HEAD"); err != nil {
		return s, false
	}
	base := ""
	if ref, err := c.vcsGit("symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD"); err == nil {
		base = strings.TrimPrefix(ref, remote+"/")
	}
	cands := []string{"main", "master"}
	if base != "" {
		cands = []string{base}
	}
	for _, b := range cands {
		for _, ref := range []string{"refs/remotes/" + remote + "/" + b, "refs/heads/" + b} {
			if _, err := c.vcsGit("rev-parse", "--verify", "--quiet", ref); err == nil {
				s.BaseRef = ref
				s.OnBase = branch == b
				return s, true
			}
		}
	}
	return s, true
}

// vcsGitMergeSHA は git の祖先の判定でマージの SHA を決める。ブランチの先端が既定のブランチに取り込まれていて、
// 既定のブランチの第 1 親の列に先端を第 2 親以降に持つコミット（マージコミット）があれば、その SHA を返す。
// 早送りで取り込まれた先端は返さない。既定のブランチから切ったばかりでコミットの無いブランチと、git では見分けられないため
// （どちらも先端が既定のブランチの第 1 親の列に乗る）。早送り・squash・rebase のマージは gh か record --merge で記録する。
func (c *Ctx) vcsGitMergeSHA(s vcsRepoState) string {
	if s.BaseRef == "" || s.OnBase {
		return ""
	}
	if _, err := c.vcsGit("merge-base", "--is-ancestor", s.HeadSHA, s.BaseRef); err != nil {
		return ""
	}
	list, err := c.vcsGit("rev-list", "--first-parent", "--ancestry-path", "--reverse", s.HeadSHA+".."+s.BaseRef)
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(list, "\n")
	first = strings.TrimSpace(first)
	if first != "" {
		if parents, err := c.vcsGit("rev-list", "--parents", "-n", "1", first); err == nil {
			// 先端を第 2 親以降に持つものだけがマージコミット（第 1 親に持つのは早送りの後に積んだコミット）
			if f := strings.Fields(parents); len(f) > 2 && slices.Contains(f[2:], s.HeadSHA) {
				return first
			}
		}
	}
	return ""
}

// vcsSubjects は既定のブランチに無いコミットの件名（結び付けの材料。新しい順に上限まで）。
func (c *Ctx) vcsSubjects(s vcsRepoState) []string {
	if s.BaseRef == "" || s.OnBase {
		return nil
	}
	out, err := c.vcsGit("log", "-n", strconv.Itoa(vcsMaxSubjects), "--format=%s", s.BaseRef+".."+s.HeadSHA)
	if err != nil || out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

// ghPR は gh pr view --json の応答のうち読む欄。
type ghPR struct {
	Number      int64  `json:"number"`
	URL         string `json:"url"`
	State       string `json:"state"`
	Title       string `json:"title"`
	HeadRefOid  string `json:"headRefOid"`
	MergeCommit *struct {
		Oid string `json:"oid"`
	} `json:"mergeCommit"`
	StatusCheckRollup []struct {
		Typename   string `json:"__typename"`
		Name       string `json:"name"`
		Context    string `json:"context"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		State      string `json:"state"`
	} `json:"statusCheckRollup"`
}

// vcsCheck は CI の detail に載せるチェック 1 件（名前と結論だけ）。
type vcsCheck struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

func vcsCut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// ghCIState はチェックの集まりを pending・success・failure の 1 つにまとめる（1 つでも失敗なら failure、終わっていないものが
// あれば pending、全部が通るか飛ばされたら success）。チェックが 1 つも無ければ空。
func ghCIState(pr ghPR) (string, []vcsCheck) {
	if len(pr.StatusCheckRollup) == 0 {
		return "", nil
	}
	failed, pending := false, false
	checks := make([]vcsCheck, 0, len(pr.StatusCheckRollup))
	for _, ck := range pr.StatusCheckRollup {
		name, st := ck.Name, ""
		if name == "" {
			name = ck.Context
		}
		switch {
		case ck.State != "": // StatusContext
			switch strings.ToUpper(ck.State) {
			case "SUCCESS":
				st = "success"
			case "PENDING", "EXPECTED":
				st, pending = "pending", true
			default:
				st, failed = "failure", true
			}
		case !strings.EqualFold(ck.Status, "COMPLETED"):
			st, pending = "pending", true
		default:
			switch strings.ToUpper(ck.Conclusion) {
			case "SUCCESS", "NEUTRAL", "SKIPPED":
				st = "success"
			default:
				st, failed = "failure", true
			}
		}
		if len(checks) < vcsMaxChecks {
			checks = append(checks, vcsCheck{Name: vcsCut(name, vcsMaxCheckRunes), State: st})
		}
	}
	switch {
	case failed:
		return "failure", checks
	case pending:
		return "pending", checks
	}
	return "success", checks
}

// vcsCIDetail はチェックの一覧を JSON にする。大きさの上限を超える分は後ろから落とす。
func vcsCIDetail(checks []vcsCheck) json.RawMessage {
	for n := len(checks); n > 0; n-- {
		raw, err := json.Marshal(checks[:n])
		if err != nil {
			return nil
		}
		if len(raw) <= vcsMaxDetailBytes {
			return raw
		}
	}
	return nil
}

// vcsGHOutcome は gh で読めたかの結果（画面の 1 行を選ぶ）。
type vcsGHOutcome int

const (
	vcsGHNotTried vcsGHOutcome = iota // GitHub 以外のホスト（gh を呼ばない）
	vcsGHRead                         // 読めた
	vcsGHMissing                      // PATH に gh が無い
	vcsGHFailed                       // 実行に失敗した（認証が無い・PR が無い・応答を読めない）
)

// vcsReadGH は GitHub の remote でブランチの PR を gh で読む。
func (c *Ctx) vcsReadGH(s vcsRepoState) (*ghPR, vcsGHOutcome) {
	// 既定のブランチの上には PR が無いので gh を呼ばない（呼ぶと毎回「読めなかった」の行が出る）
	if !vcsIsGitHub(s.Remote.Host, c.Env) || s.OnBase {
		return nil, vcsGHNotTried
	}
	path, err := vcsLookPath("gh")
	if err != nil {
		return nil, vcsGHMissing
	}
	repo := s.Remote.Repo
	if !strings.EqualFold(s.Remote.Host, "github.com") {
		repo = s.Remote.Host + "/" + repo
	}
	out, err := vcsRunGH(path, c.Root, "pr", "view", s.Branch, "--repo", repo,
		"--json", "number,url,state,title,headRefOid,mergeCommit,statusCheckRollup")
	if err != nil {
		return nil, vcsGHFailed
	}
	var pr ghPR
	if json.Unmarshal(out, &pr) != nil || pr.Number <= 0 {
		return nil, vcsGHFailed
	}
	return &pr, vcsGHRead
}

// vcsSyncFacts は手元の git と gh から送る事実を組み立てる。2 つ目の戻りは gh の結果（画面の 1 行に使う）。
func (c *Ctx) vcsSyncFacts(issue string) ([]vcsFact, vcsGHOutcome) {
	s, ok := c.vcsReadRepo()
	if !ok {
		return nil, vcsGHNotTried
	}
	base := vcsFact{Host: s.Remote.Host, Repo: s.Remote.Repo, Branch: s.Branch, Subjects: c.vcsSubjects(s), Issue: issue}
	var facts []vcsFact
	pr, outcome := c.vcsReadGH(s)
	mergeKnown := false
	if pr != nil {
		f := base
		f.Source, f.PRNumber, f.URL, f.Title = vcsSourceGH, pr.Number, pr.URL, pr.Title
		// URL のホストが remote のホストと違う PR（転送された remote など）は、サーバが拒むので URL を付けない
		if u, err := url.Parse(pr.URL); err != nil || !strings.EqualFold(u.Hostname(), s.Remote.Host) {
			f.URL = ""
		}
		switch strings.ToUpper(pr.State) {
		case "MERGED":
			f.Kind = vcsKindPRMerged
			if pr.MergeCommit != nil && pr.MergeCommit.Oid != "" {
				f.MergeSHA, mergeKnown = strings.ToLower(pr.MergeCommit.Oid), true
			}
		case "CLOSED":
			f.Kind = vcsKindPRClosed
		default:
			f.Kind = vcsKindPROpen
		}
		facts = append(facts, f)
		if state, checks := ghCIState(*pr); state != "" && pr.HeadRefOid != "" {
			ci := base
			ci.Kind, ci.Source, ci.HeadSHA, ci.CIState, ci.Title = vcsKindCI, vcsSourceGH, strings.ToLower(pr.HeadRefOid), state, pr.Title
			ci.PRNumber, ci.URL = f.PRNumber, f.URL
			ci.CIDetail = vcsCIDetail(checks)
			facts = append(facts, ci)
		}
		// 開いている・閉じた PR のブランチを git の祖先の判定でマージ済みと読むと、gh の読みと食い違うので補わない
		if !strings.EqualFold(pr.State, "MERGED") {
			mergeKnown = true
		}
	}
	if !mergeKnown {
		if sha := c.vcsGitMergeSHA(s); sha != "" {
			m := base
			m.Kind, m.Source, m.MergeSHA = vcsKindMerge, vcsSourceGit, sha
			if pr != nil {
				m.Title = pr.Title
			}
			facts = append(facts, m)
		}
	}
	return facts, outcome
}

// vcsPost は事実を送って結果を出す。
func (c *Ctx) vcsPost(facts []vcsFact, asJSON bool) error {
	cl, err := c.RequireAPI("")
	if err != nil {
		return err
	}
	path, err := c.ProjectPath("/vcs/facts")
	if err != nil {
		return err
	}
	var res vcsFactsResult
	raw, err := vcsDo(cl, api.Request{Method: http.MethodPost, Path: path, Body: map[string]any{"facts": facts}}, &res)
	if err != nil {
		return err
	}
	if asJSON {
		return c.printRawJSON(raw.Raw)
	}
	c.Println(i18n.T(c.Lang, "cli.vcs.sent", "recorded", res.Recorded, "duplicates", res.Duplicates, "unlinked", res.Unlinked))
	for i, f := range facts {
		what := f.Kind
		switch {
		case f.PRNumber > 0:
			what += " #" + strconv.FormatInt(f.PRNumber, 10)
		case f.MergeSHA != "":
			what += " " + vcsShortSHA(f.MergeSHA)
		}
		if f.Kind == vcsKindCI {
			what += " " + f.CIState + " " + vcsShortSHA(f.HeadSHA)
		}
		if i >= len(res.Facts) || len(res.Facts[i].Issues) == 0 {
			c.Println(i18n.T(c.Lang, "cli.vcs.fact.unlinked", "fact", what, "source", f.Source))
			continue
		}
		c.Println(i18n.T(c.Lang, "cli.vcs.fact.linked", "fact", what, "source", f.Source,
			"issues", strings.Join(res.Facts[i].Issues, ", "), "link_by", orDash(res.Facts[i].LinkBy)))
	}
	return nil
}

func vcsShortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func cmdVCSSync(c *Ctx, v *Values) error {
	issue := strings.TrimSpace(v.Str("id"))
	facts, outcome := c.vcsSyncFacts(issue)
	// gh で読めなかったことは 1 行で知らせ、作業は止めない（gh の出力は出さない）
	switch outcome {
	case vcsGHMissing:
		_, _ = c.Stderr.Write([]byte(i18n.T(c.Lang, "cli.vcs.gh_missing") + "\n"))
	case vcsGHFailed:
		_, _ = c.Stderr.Write([]byte(i18n.T(c.Lang, "cli.vcs.gh_failed") + "\n"))
	}
	if len(facts) == 0 {
		c.Println(i18n.T(c.Lang, "cli.vcs.nothing"))
		return nil
	}
	return c.vcsPost(facts, v.Bool("json"))
}

// parseVCSPRURL は PR の URL（…/owner/name/pull/12・GitLab の …/group/name/-/merge_requests/12）からホスト・owner/name・番号を読む。
func parseVCSPRURL(raw string) (vcsRemote, int64, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	// 利用者名やパスワードを含む URL は送らない（トークンを URL に書いた形を、サーバへ渡さないため）
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return vcsRemote{}, 0, false
	}
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := 1; i+1 < len(segs); i++ {
		if segs[i] != "pull" && segs[i] != "pulls" && segs[i] != "merge_requests" {
			continue
		}
		n, err := strconv.ParseInt(segs[i+1], 10, 64)
		if err != nil || n <= 0 {
			return vcsRemote{}, 0, false
		}
		repo := segs[:i]
		if len(repo) > 0 && repo[len(repo)-1] == "-" {
			repo = repo[:len(repo)-1]
		}
		if len(repo) < 2 {
			return vcsRemote{}, 0, false
		}
		return vcsRemote{Host: strings.ToLower(u.Hostname()), Repo: strings.Join(repo, "/")}, n, true
	}
	return vcsRemote{}, 0, false
}

func cmdVCSRecord(c *Ctx, v *Values) error {
	issue := strings.TrimSpace(v.Str("id"))
	prURL, merge := strings.TrimSpace(v.Str("pr")), strings.TrimSpace(v.Str("merge"))
	if (prURL == "") == (merge == "") {
		return i18n.Errorf("cli.err.vcs.record_one")
	}
	var f vcsFact
	if prURL != "" {
		r, n, ok := parseVCSPRURL(prURL)
		if !ok {
			return i18n.Errorf("cli.err.vcs.pr_url")
		}
		f = vcsFact{Kind: vcsKindPROpen, Host: r.Host, Repo: r.Repo, PRNumber: n, URL: prURL}
	} else {
		s, ok := c.vcsReadRepo()
		if !ok {
			return i18n.Errorf("cli.err.vcs.no_remote")
		}
		f = vcsFact{Kind: vcsKindMerge, Host: s.Remote.Host, Repo: s.Remote.Repo, MergeSHA: merge}
	}
	f.Source, f.Issue = vcsSourceManual, issue
	return c.vcsPost([]vcsFact{f}, v.Bool("json"))
}

// vcsShow は GET /issues/{id}/vcs の応答のうち画面に出す欄。
type vcsShow struct {
	ID     string            `json:"id"`
	Events []json.RawMessage `json:"events"`
	Sum    struct {
		PRs []struct {
			Repo     string `json:"repo"`
			Number   int64  `json:"number"`
			State    string `json:"state"`
			MergeSHA string `json:"merge_sha"`
			EventID  int64  `json:"event_id"`
			At       string `json:"at"`
			Source   string `json:"source"`
		} `json:"prs"`
		CI *struct {
			HeadSHA string `json:"head_sha"`
			State   string `json:"state"`
			EventID int64  `json:"event_id"`
			At      string `json:"at"`
			Source  string `json:"source"`
		} `json:"ci"`
		Merge *struct {
			SHA     string `json:"sha"`
			EventID int64  `json:"event_id"`
			At      string `json:"at"`
			Source  string `json:"source"`
		} `json:"merge"`
	} `json:"summary"`
}

func cmdVCSShow(c *Ctx, v *Values) error {
	cl, err := c.RequireAPI("")
	if err != nil {
		return err
	}
	path, err := c.issuePath(v.Str("id"), "/vcs")
	if err != nil {
		return err
	}
	var body vcsShow
	res, err := vcsDo(cl, api.Request{Method: http.MethodGet, Path: path}, &body)
	if err != nil {
		return err
	}
	if v.Bool("json") {
		return c.printRawJSON(res.Raw)
	}
	loc := timelinePostLoc(c.Lang, "")
	c.Println(i18n.T(c.Lang, "cli.vcs.heading", "id", body.ID, "count", len(body.Events)))
	if len(body.Events) == 0 {
		c.Println(i18n.T(c.Lang, "cli.vcs.none"))
		return nil
	}
	for _, p := range body.Sum.PRs {
		c.Println(i18n.T(c.Lang, "cli.vcs.pr", "repo", p.Repo, "number", p.Number, "state", p.State, "source", p.Source,
			"at", leaseTime(p.At, loc), "event", p.EventID))
	}
	if ci := body.Sum.CI; ci != nil {
		c.Println(i18n.T(c.Lang, "cli.vcs.ci", "sha", vcsShortSHA(ci.HeadSHA), "state", ci.State, "source", ci.Source,
			"at", leaseTime(ci.At, loc), "event", ci.EventID))
	} else {
		c.Println(i18n.T(c.Lang, "cli.vcs.ci_none"))
	}
	if m := body.Sum.Merge; m != nil {
		c.Println(i18n.T(c.Lang, "cli.vcs.merge", "sha", vcsShortSHA(m.SHA), "source", m.Source, "at", leaseTime(m.At, loc), "event", m.EventID))
	} else {
		c.Println(i18n.T(c.Lang, "cli.vcs.merge_none"))
	}
	return nil
}
