package cli

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/i18n"
)

// looptrack vcs のテスト。gh は実物を呼ばない。PATH の中に gh という名前のファイルを置くかどうかで「見つかるか」を決め、
// 実行そのものは vcsRunGH の差し替えで答える（置いたファイルは実行しないので、Windows でも gh.exe という空のファイルで足りる）。
// git は gitOutput の差し替えで答える（実物の git での祖先の判定は TestVCSGitMergeSHAWithRealGit が見る）。

const (
	vcsHead  = "1111111111111111111111111111111111111111"
	vcsMerge = "2222222222222222222222222222222222222222"
	vcsGHHit = "3333333333333333333333333333333333333333"
)

// vcsFakeGit は git の差し替え。remote の URL と、ブランチが既定のブランチに取り込まれているかを決める。
func vcsFakeGit(t *testing.T, remoteURL string, merged bool) {
	t.Helper()
	orig := gitOutput
	t.Cleanup(func() { gitOutput = orig })
	gitOutput = func(dir string, args ...string) (string, error) {
		switch strings.Join(args, " ") {
		case "rev-parse --abbrev-ref HEAD":
			return "demo-0001-work\n", nil
		case "config --get branch.demo-0001-work.remote":
			return "origin\n", nil
		case "remote get-url origin":
			return remoteURL + "\n", nil
		case "rev-parse HEAD":
			return vcsHead + "\n", nil
		case "symbolic-ref --short refs/remotes/origin/HEAD":
			return "origin/main\n", nil
		case "rev-parse --verify --quiet refs/remotes/origin/main":
			return "abc\n", nil
		case "merge-base --is-ancestor " + vcsHead + " refs/remotes/origin/main":
			if merged {
				return "", nil
			}
			return "", errors.New("exit status 1")
		case "rev-list --first-parent --ancestry-path --reverse " + vcsHead + "..refs/remotes/origin/main":
			return vcsMerge + "\n", nil
		case "rev-list --parents -n 1 " + vcsMerge:
			return vcsMerge + " 4444444444444444444444444444444444444444 " + vcsHead + "\n", nil
		case "log -n 50 --format=%s refs/remotes/origin/main.." + vcsHead:
			return "作業の件名\n", nil
		}
		return "", errors.New("unexpected git " + strings.Join(args, " "))
	}
}

// vcsFakeGH は gh の差し替え。present なら PATH に gh を置き、呼ばれた引数を calls に積んで out・err を返す。
type vcsFakeGH struct {
	calls [][]string
	out   string
	err   error
}

func vcsInstallGH(t *testing.T, present bool, g *vcsFakeGH) {
	t.Helper()
	dir := t.TempDir()
	if present {
		name := "gh"
		if runtime.GOOS == "windows" {
			name = "gh.exe"
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not executed"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	orig := vcsRunGH
	t.Cleanup(func() { vcsRunGH = orig })
	vcsRunGH = func(path, d string, args ...string) ([]byte, error) {
		g.calls = append(g.calls, args)
		return []byte(g.out), g.err
	}
}

// vcsServer は事実を受ける偽のサーバ。受けた facts を got に入れ、結んだ先として DEMO-0001 を返す。
func vcsServer(t *testing.T, got *[]map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/projects/demo/vcs/facts") {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":{"code":"unknown_api","message":"no"}}`)
			return
		}
		var body struct {
			Facts []map[string]any `json:"facts"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("要求の本文を読めません: %v", err)
		}
		*got = body.Facts
		var facts []string
		for _, f := range body.Facts {
			linkBy := "branch"
			if f["issue"] != nil {
				linkBy = "explicit"
			}
			facts = append(facts, `{"issues":["DEMO-0001"],"link_by":"`+linkBy+`","event_ids":[1],"added":[true]}`)
		}
		io.WriteString(w, `{"recorded":`+jsonInt(len(facts))+`,"duplicates":0,"unlinked":0,"facts":[`+strings.Join(facts, ",")+`]}`)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func jsonInt(n int) string { b, _ := json.Marshal(n); return string(b) }

func runVCS(t *testing.T, srvURL string, extra map[string]string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb strings.Builder
	m := map[string]string{"LOOPTRACK_API_URL": srvURL, "LOOPTRACK_PROJECT": "demo", "LOOPTRACK_TOKEN": "t",
		"LOOPTRACK_LANG": "ja", "HOME": t.TempDir(), "CLAUDE_PROJECT_DIR": t.TempDir()}
	m["USERPROFILE"] = m["HOME"]
	for k, v := range extra {
		m[k] = v
	}
	code := VCSMain(args, IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, env.FromMap(m))
	return code, out.String(), errb.String()
}

const ghMergedJSON = `{"number":12,"url":"https://github.com/acme/app/pull/12","state":"MERGED","title":"DEMO-0001 を直す",` +
	`"headRefOid":"` + vcsGHHit + `","mergeCommit":{"oid":"` + vcsMerge + `"},"statusCheckRollup":[` +
	`{"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS"},` +
	`{"__typename":"StatusContext","context":"lint","state":"SUCCESS"}]}`

// TestVCSSyncSendsGHFacts は、gh を差し替えた試験で sync が PR の番号・URL・CI の結果・マージの SHA を source gh で送ることを確かめる。
func TestVCSSyncSendsGHFacts(t *testing.T) {
	vcsFakeGit(t, "git@github.com:acme/app.git", true)
	g := &vcsFakeGH{out: ghMergedJSON}
	vcsInstallGH(t, true, g)
	var got []map[string]any
	srv := vcsServer(t, &got)

	code, out, errOut := runVCS(t, srv.URL, nil, "sync")
	if code != 0 {
		t.Fatalf("sync が失敗しました: %d %q", code, errOut)
	}
	if len(g.calls) != 1 || strings.Join(g.calls[0], " ") != "pr view demo-0001-work --repo acme/app --json number,url,state,title,headRefOid,mergeCommit,statusCheckRollup" {
		t.Fatalf("gh の呼び方が違います: %v", g.calls)
	}
	if len(got) != 2 {
		t.Fatalf("送った事実が 2 件ではありません: %v", got)
	}
	pr, ci := got[0], got[1]
	if pr["kind"] != "pr_merged" || pr["source"] != "gh" || pr["pr_number"] != float64(12) || pr["url"] != "https://github.com/acme/app/pull/12" ||
		pr["merge_sha"] != vcsMerge || pr["host"] != "github.com" || pr["repo"] != "acme/app" || pr["branch"] != "demo-0001-work" {
		t.Fatalf("PR の事実が違います: %v", pr)
	}
	if ci["kind"] != "ci" || ci["source"] != "gh" || ci["ci_state"] != "success" || ci["head_sha"] != vcsGHHit {
		t.Fatalf("CI の事実が違います: %v", ci)
	}
	if detail, _ := json.Marshal(ci["ci_detail"]); string(detail) != `[{"name":"test","state":"success"},{"name":"lint","state":"success"}]` {
		t.Fatalf("CI の detail が違います: %s", detail)
	}
	if _, ok := pr["issue"]; ok {
		t.Fatalf("ID を省いたのに issue を送っています: %v", pr)
	}
	if errOut != "" || !strings.Contains(out, "記録 2 件") || !strings.Contains(out, "→ DEMO-0001（branch）") {
		t.Fatalf("表示が違います: out=%q err=%q", out, errOut)
	}
	if strings.Contains(out, "statusCheckRollup") || strings.Contains(out, "headRefOid") {
		t.Fatalf("gh の出力をそのまま出しています: %q", out)
	}

	// ID を明示すると、すべての事実に issue を付ける
	if code, _, errOut := runVCS(t, srv.URL, nil, "sync", "DEMO-0002"); code != 0 || got[0]["issue"] != "DEMO-0002" || got[1]["issue"] != "DEMO-0002" {
		t.Fatalf("明示した ID を送っていません: %d %q %v", code, errOut, got)
	}
}

// TestVCSSyncWithoutGHSendsOnlyGitMerge は、PATH に gh が無いと取れなかったことを 1 行出し、終了コード 0 で git のマージの SHA だけを
// source git で送ることを確かめる。同じテストで gh がある側（対照）は gh を呼んで gh の事実を送る。gh が失敗した側も見る。
func TestVCSSyncWithoutGHSendsOnlyGitMerge(t *testing.T) {
	vcsFakeGit(t, "https://github.com/acme/app.git", true)
	var got []map[string]any
	srv := vcsServer(t, &got)

	// 対照: gh がある
	present := &vcsFakeGH{out: ghMergedJSON}
	vcsInstallGH(t, true, present)
	if code, _, errOut := runVCS(t, srv.URL, nil, "sync"); code != 0 || len(present.calls) != 1 || got[0]["source"] != "gh" {
		t.Fatalf("前提が崩れています（gh がある側で gh の事実を送っていません）: %d %q %v", code, errOut, got)
	}

	// gh が無い
	missing := &vcsFakeGH{out: ghMergedJSON}
	vcsInstallGH(t, false, missing)
	code, out, errOut := runVCS(t, srv.URL, nil, "sync")
	if code != 0 {
		t.Fatalf("gh が無いと終了コードが 0 になりません: %d %q", code, errOut)
	}
	if len(missing.calls) != 0 {
		t.Fatalf("PATH に無い gh を呼んでいます: %v", missing.calls)
	}
	want := i18n.T(i18n.JA, "cli.vcs.gh_missing")
	if strings.Count(errOut, "\n") != 1 || strings.TrimSpace(errOut) != want {
		t.Fatalf("取れなかったことの 1 行が出ていません: %q", errOut)
	}
	if len(got) != 1 || got[0]["kind"] != "merge" || got[0]["source"] != "git" || got[0]["merge_sha"] != vcsMerge {
		t.Fatalf("git のマージの SHA だけを送っていません: %v", got)
	}
	if !strings.Contains(out, "merge 222222222222（git）") {
		t.Fatalf("送った事実の表示が違います: %q", out)
	}

	// gh が失敗した（認証が無いなど）: 誤りの文面は出さず、決まった 1 行と git の事実だけ
	failed := &vcsFakeGH{out: "", err: errors.New("gh: auth token abcdef was rejected")}
	vcsInstallGH(t, true, failed)
	code, _, errOut = runVCS(t, srv.URL, nil, "sync")
	if code != 0 || len(failed.calls) != 1 || strings.TrimSpace(errOut) != i18n.T(i18n.JA, "cli.vcs.gh_failed") || strings.Contains(errOut, "abcdef") {
		t.Fatalf("gh の失敗の扱いが違います: %d %q", code, errOut)
	}
	if len(got) != 1 || got[0]["source"] != "git" {
		t.Fatalf("gh の失敗で git の事実だけを送っていません: %v", got)
	}

	// マージされていないブランチで gh が無い: 送る事実が無く、送らずに 0 で終わる
	vcsFakeGit(t, "https://github.com/acme/app.git", false)
	got = nil
	vcsInstallGH(t, false, &vcsFakeGH{})
	code, out, _ = runVCS(t, srv.URL, nil, "sync")
	if code != 0 || got != nil || !strings.Contains(out, i18n.T(i18n.JA, "cli.vcs.nothing")) {
		t.Fatalf("送る事実が無いときの扱いが違います: %d %q %v", code, out, got)
	}
}

// TestVCSSyncNonGitHubHostDoesNotCallGH は、GitHub 以外のホストの remote では gh を呼ばないことを確かめる。
// 対照に github.com と、GH_HOST に書いた GitHub Enterprise のホストでは呼ぶことを同じテストで見る。
func TestVCSSyncNonGitHubHostDoesNotCallGH(t *testing.T) {
	var got []map[string]any
	srv := vcsServer(t, &got)

	vcsFakeGit(t, "https://github.com/acme/app.git", true)
	gh := &vcsFakeGH{out: ghMergedJSON}
	vcsInstallGH(t, true, gh)
	if code, _, _ := runVCS(t, srv.URL, nil, "sync"); code != 0 || len(gh.calls) != 1 {
		t.Fatalf("前提が崩れています（github.com で gh を呼んでいません）: %v", gh.calls)
	}

	vcsFakeGit(t, "git@gitlab.example.com:group/sub/app.git", true)
	gl := &vcsFakeGH{out: ghMergedJSON}
	vcsInstallGH(t, true, gl)
	code, _, errOut := runVCS(t, srv.URL, nil, "sync")
	if code != 0 || len(gl.calls) != 0 {
		t.Fatalf("GitHub 以外のホストで gh を呼んでいます: %d %v", code, gl.calls)
	}
	if errOut != "" {
		t.Fatalf("GitHub 以外のホストで取れなかったことの行を出しています: %q", errOut)
	}
	if len(got) != 1 || got[0]["kind"] != "merge" || got[0]["source"] != "git" || got[0]["host"] != "gitlab.example.com" || got[0]["repo"] != "group/sub/app" {
		t.Fatalf("GitHub 以外のホストで git のマージの SHA だけを送っていません: %v", got)
	}

	// GH_HOST に書いた GitHub Enterprise のホストは gh で読む（--repo にホストを付ける）
	vcsFakeGit(t, "https://ghe.example.com/acme/app.git", true)
	ghe := &vcsFakeGH{out: strings.ReplaceAll(ghMergedJSON, "https://github.com/", "https://ghe.example.com/")}
	vcsInstallGH(t, true, ghe)
	if code, _, errOut := runVCS(t, srv.URL, map[string]string{"GH_HOST": "ghe.example.com"}, "sync"); code != 0 || len(ghe.calls) != 1 ||
		ghe.calls[0][3] != "--repo" || ghe.calls[0][4] != "ghe.example.com/acme/app" || got[0]["url"] != "https://ghe.example.com/acme/app/pull/12" {
		t.Fatalf("GH_HOST のホストを gh で読んでいません: %d %q %v %v", code, errOut, ghe.calls, got)
	}
}

// TestVCSRecordSendsManualExplicit は、record --pr が source manual・イシューの明示（サーバが link_by を explicit にする）で送り、
// CI の欄を持たないこと、--merge は手元の remote からホストを読むことを確かめる。
func TestVCSRecordSendsManualExplicit(t *testing.T) {
	var got []map[string]any
	srv := vcsServer(t, &got)
	code, out, errOut := runVCS(t, srv.URL, nil, "record", "DEMO-0001", "--pr", "https://github.com/acme/app/pull/34")
	if code != 0 {
		t.Fatalf("record --pr が失敗しました: %d %q", code, errOut)
	}
	f := got[0]
	if len(got) != 1 || f["kind"] != "pr_open" || f["source"] != "manual" || f["issue"] != "DEMO-0001" || f["pr_number"] != float64(34) ||
		f["host"] != "github.com" || f["repo"] != "acme/app" || f["url"] != "https://github.com/acme/app/pull/34" {
		t.Fatalf("record --pr の事実が違います: %v", got)
	}
	for _, k := range []string{"ci_state", "ci_detail", "head_sha", "link_by"} {
		if _, ok := f[k]; ok {
			t.Fatalf("record --pr が %s を送っています: %v", k, f)
		}
	}
	if !strings.Contains(out, "pr_open #34（manual）→ DEMO-0001（explicit）") {
		t.Fatalf("表示が違います: %q", out)
	}

	vcsFakeGit(t, "https://gitlab.example.com/group/app.git", false)
	if code, _, errOut := runVCS(t, srv.URL, nil, "record", "DEMO-0001", "--merge", vcsMerge); code != 0 || got[0]["kind"] != "merge" ||
		got[0]["source"] != "manual" || got[0]["merge_sha"] != vcsMerge || got[0]["host"] != "gitlab.example.com" {
		t.Fatalf("record --merge の事実が違います: %d %q %v", code, errOut, got)
	}

	for _, args := range [][]string{{"record", "DEMO-0001"}, {"record", "DEMO-0001", "--pr", "https://github.com/acme/app/pull/1", "--merge", vcsMerge},
		{"record", "DEMO-0001", "--pr", "https://github.com/acme/app"}} {
		got = nil
		if code, _, errOut := runVCS(t, srv.URL, nil, args...); code != 1 || got != nil || !strings.HasPrefix(errOut, "エラー:") {
			t.Fatalf("%v を拒んでいません: %d %q", args, code, errOut)
		}
	}
	// CI の結果を手入力する引数は持たない
	if code, _, _ := runVCS(t, srv.URL, nil, "record", "DEMO-0001", "--ci", "success"); code != 2 {
		t.Fatalf("--ci を受け付けています: %d", code)
	}
}

func TestParseVCSRemote(t *testing.T) {
	for in, want := range map[string]vcsRemote{
		"https://github.com/acme/app.git":           {"github.com", "acme/app"},
		"https://user@GitHub.com/acme/app/":         {"github.com", "acme/app"},
		"ssh://git@github.com:22/acme/app.git":      {"github.com", "acme/app"},
		"git@github.com:acme/app.git":               {"github.com", "acme/app"},
		"git@gitlab.example.com:group/sub/app.git":  {"gitlab.example.com", "group/sub/app"},
		"https://ghe.example.com:8443/acme/app.git": {"ghe.example.com", "acme/app"},
	} {
		if got, ok := parseVCSRemote(in); !ok || got != want {
			t.Errorf("%q → %v %v（期待 %v）", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "/srv/repo.git", `C:\repos\app`, "../app", "https://github.com/acme"} {
		if got, ok := parseVCSRemote(in); ok {
			t.Errorf("%q を remote として読んでいます: %v", in, got)
		}
	}
}

func TestParseVCSPRURL(t *testing.T) {
	r, n, ok := parseVCSPRURL("https://github.com/acme/app/pull/12")
	if !ok || r.Host != "github.com" || r.Repo != "acme/app" || n != 12 {
		t.Fatalf("GitHub の URL: %v %d %v", r, n, ok)
	}
	r, n, ok = parseVCSPRURL("https://gitlab.example.com/group/sub/app/-/merge_requests/7")
	if !ok || r.Host != "gitlab.example.com" || r.Repo != "group/sub/app" || n != 7 {
		t.Fatalf("GitLab の URL: %v %d %v", r, n, ok)
	}
	for _, in := range []string{"https://github.com/acme/app", "https://github.com/acme/app/pull/x", "ftp://github.com/acme/app/pull/1", "https://github.com/pull/1", "https://user:secret@github.com/acme/app/pull/1"} {
		if _, _, ok := parseVCSPRURL(in); ok {
			t.Errorf("%q を PR の URL として読んでいます", in)
		}
	}
}

func TestGHCIState(t *testing.T) {
	mk := func(s string) ghPR {
		var p ghPR
		if err := json.Unmarshal([]byte(`{"statusCheckRollup":`+s+`}`), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for in, want := range map[string]string{
		`[]`: "",
		`[{"name":"a","status":"COMPLETED","conclusion":"SUCCESS"},{"name":"b","status":"COMPLETED","conclusion":"SKIPPED"}]`: "success",
		`[{"name":"a","status":"COMPLETED","conclusion":"SUCCESS"},{"name":"b","status":"IN_PROGRESS"}]`:                      "pending",
		`[{"name":"a","status":"IN_PROGRESS"},{"name":"b","status":"COMPLETED","conclusion":"FAILURE"}]`:                      "failure",
		`[{"context":"c","state":"PENDING"}]`: "pending",
		`[{"context":"c","state":"ERROR"}]`:   "failure",
	} {
		if got, _ := ghCIState(mk(in)); got != want {
			t.Errorf("%s → %q（期待 %q）", in, got, want)
		}
	}
}

// TestVCSGitMergeSHAWithRealGit は実物の git で、マージコミットで取り込んだブランチはそのマージコミットを、早送りで取り込んだブランチは
// 先端を、取り込まれていないブランチは空を返すことを確かめる（取り込まれていない側が対照）。git が無い環境では省く。
func TestVCSGitMergeSHAWithRealGit(t *testing.T) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git がありません")
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(gitPath, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+dir)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "root")
	git("remote", "add", "origin", "https://github.com/acme/app.git")
	git("checkout", "-q", "-b", "feat")
	git("commit", "-q", "--allow-empty", "-m", "feat 1")
	featHead := git("rev-parse", "HEAD")
	git("checkout", "-q", "-b", "open", "main")
	git("commit", "-q", "--allow-empty", "-m", "open 1")
	git("checkout", "-q", "main")
	git("merge", "-q", "--no-ff", "-m", "merge feat", "feat")
	mergeSHA := git("rev-parse", "HEAD")
	git("checkout", "-q", "-b", "ff")
	git("commit", "-q", "--allow-empty", "-m", "ff 1")
	ffHead := git("rev-parse", "HEAD")
	git("checkout", "-q", "main")
	git("merge", "-q", "--ff-only", "ff")
	git("commit", "-q", "--allow-empty", "-m", "after")

	c := &Ctx{Root: dir}
	// 既定のブランチから切っただけでコミットの無いブランチ（早送りで取り込んだブランチと git では見分けられない）
	git("checkout", "-q", "-b", "fresh", "main")
	git("checkout", "-q", "main")
	git("commit", "-q", "--allow-empty", "-m", "after fresh")
	// 早送りの先端は返さない（fresh と同じ形なので）。マージコミットで取り込んだ feat だけが対照として SHA を返す
	for branch, want := range map[string]string{"feat": mergeSHA, "ff": "", "open": "", "fresh": ""} {
		git("checkout", "-q", branch)
		s, ok := c.vcsReadRepo()
		if !ok || s.Branch != branch || s.BaseRef != "refs/heads/main" || s.Remote.Host != "github.com" {
			t.Fatalf("%s: 手元の状態を読めません: %+v %v", branch, s, ok)
		}
		if got := c.vcsGitMergeSHA(s); got != want {
			t.Errorf("%s: マージの SHA %q（期待 %q。feat の先端 %s・ff の先端 %s）", branch, got, want, featHead, ffHead)
		}
	}
	git("checkout", "-q", "main")
	if s, ok := c.vcsReadRepo(); !ok || !s.OnBase || c.vcsGitMergeSHA(s) != "" {
		t.Fatalf("既定のブランチの上でマージの SHA を返しています: %+v", s)
	}
}

// TestVCSMessagesFollowLanguage は、取れなかったことの 1 行と送った結果の表示が、固定した言語（en）の文面で出ることを確かめる
// （ja の文面は上のテストが見る。言語を固定しないと期待値が環境で揺れる）。
func TestVCSMessagesFollowLanguage(t *testing.T) {
	vcsFakeGit(t, "https://github.com/acme/app.git", true)
	vcsInstallGH(t, false, &vcsFakeGH{})
	var got []map[string]any
	srv := vcsServer(t, &got)
	code, out, errOut := runVCS(t, srv.URL, map[string]string{"LOOPTRACK_LANG": "en"}, "sync")
	if code != 0 || strings.TrimSpace(errOut) != i18n.T(i18n.EN, "cli.vcs.gh_missing") || !strings.HasPrefix(errOut, "gh was not found") {
		t.Fatalf("英語の 1 行が出ていません: %d %q", code, errOut)
	}
	if !strings.Contains(out, "Recorded 1, already there 0") || !strings.Contains(out, "merge 222222222222 (git) -> DEMO-0001 (branch)") {
		t.Fatalf("英語の表示が違います: %q", out)
	}
}

// TestVCSCIDetailFitsServerLimit は、チェックが多く名前が長くても CI の detail がサーバの上限（16 KiB）に収まることを確かめる。
// 対照に、少ないチェックは落とさずに全部載ることも見る。
func TestVCSCIDetailFitsServerLimit(t *testing.T) {
	var few, many []vcsCheck
	for i := 0; i < 3; i++ {
		few = append(few, vcsCheck{Name: "check", State: "success"})
	}
	for i := 0; i < vcsMaxChecks; i++ {
		many = append(many, vcsCheck{Name: strings.Repeat("あ", vcsMaxCheckRunes), State: "failure"})
	}
	var got []vcsCheck
	if err := json.Unmarshal(vcsCIDetail(few), &got); err != nil || len(got) != 3 {
		t.Fatalf("前提が崩れています（少ないチェックが全部載っていません）: %v %v", got, err)
	}
	raw := vcsCIDetail(many)
	if len(raw) == 0 || len(raw) > 16*1024 {
		t.Fatalf("detail の大きさ %d がサーバの上限を超えるか空です", len(raw))
	}
	if err := json.Unmarshal(raw, &got); err != nil || len(got) == 0 || len(got) >= vcsMaxChecks {
		t.Fatalf("上限を超える分を落としていません: %d 件 %v", len(got), err)
	}
}

// TestVCSSyncOnBaseDoesNotCallGH は、既定のブランチの上では gh を呼ばず「読めなかった」の行も出さないことを確かめる。
// 対照に、同じテストの中で作業のブランチに戻すと gh を 1 回呼ぶことを見る。
func TestVCSSyncOnBaseDoesNotCallGH(t *testing.T) {
	vcsFakeGit(t, "https://github.com/acme/app.git", false)
	orig := gitOutput
	onBase := false
	gitOutput = func(dir string, args ...string) (string, error) {
		switch strings.Join(args, " ") {
		case "rev-parse --abbrev-ref HEAD":
			if onBase {
				return "main\n", nil
			}
		case "config --get branch.main.remote":
			return "origin\n", nil
		}
		return orig(dir, args...)
	}
	var got []map[string]any
	srv := vcsServer(t, &got)

	// 対照: 作業のブランチでは gh を呼ぶ
	ctl := &vcsFakeGH{out: ghMergedJSON}
	vcsInstallGH(t, true, ctl)
	if code, _, errOut := runVCS(t, srv.URL, nil, "sync"); code != 0 || len(ctl.calls) != 1 {
		t.Fatalf("前提が崩れています（作業のブランチで gh を呼んでいません）: %d %q %v", code, errOut, ctl.calls)
	}

	onBase, got = true, nil
	g := &vcsFakeGH{out: ghMergedJSON}
	vcsInstallGH(t, true, g)
	code, out, errOut := runVCS(t, srv.URL, nil, "sync")
	if code != 0 || len(g.calls) != 0 || errOut != "" || got != nil || !strings.Contains(out, i18n.T(i18n.JA, "cli.vcs.nothing")) {
		t.Fatalf("既定のブランチの上の扱いが違います: %d calls=%v err=%q out=%q %v", code, g.calls, errOut, out, got)
	}
}
