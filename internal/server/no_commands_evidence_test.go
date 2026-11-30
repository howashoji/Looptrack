package server

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/client/cli"
	clienv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
)

// 検証コマンドが無い bug を、添付も verify の記録も無いまま In Review か Done にすると注意が返る
// （止めない。判定は domain.NoCommandsEvidenceNotice、呼ぶのは service.checkEvidence の 1 か所）。
// 「出ない」側（添付がある・verify の記録がある・着手時の赤だけがある・bug 以外・検証コマンドがある）は、同じテストの中で「出る」側と並べて見る。

const noCmdBody = "説明だけ"

func (a *attachAPIEnv) createTyped(title, typ, body string) string {
	a.t.Helper()
	var created struct {
		Issue issueDetailJSON `json:"issue"`
	}
	a.ed.json(201, "POST", "/projects/"+a.pr.Slug+"/issues", map[string]any{"title": title, "type": typ, "body": body}, &created)
	return created.Issue.ID
}

type statusRes struct {
	To             string   `json:"to"`
	EvidenceNotice string   `json:"evidence_notice"`
	Messages       []string `json:"messages"`
}

func (a *attachAPIEnv) restStatus(id, status, lang string) statusRes {
	a.t.Helper()
	var res statusRes
	a.ed.json(200, "POST", "/issues/"+id+"/status", map[string]any{"status": status}, &res, "Accept-Language", lang)
	return res
}

func noCmdWant(lang i18n.Lang, id, status string) string {
	return i18n.T(lang, "domain.rules.no_commands_evidence_notice", "id", id, "status", status, "command", domain.VerifyCommand(id))
}

func TestNoCommandsEvidenceNoticeREST(t *testing.T) {
	a := newAttachAPIEnv(t)
	if a.pr.Rules != nil {
		t.Fatalf("前提が崩れています: ルールの無いプロジェクトで確かめるはずが rules=%s", a.pr.Rules)
	}

	// 出る側: 節なし・添付なし・verify なしの bug を In Review → Done（日本語）
	id := a.createTyped("節なしの bug", "bug", noCmdBody)
	res := a.restStatus(id, "In Review", "ja")
	if res.To != "In Review" {
		t.Fatalf("注意だけのはずが遷移を止めた: %+v", res)
	}
	if res.EvidenceNotice != noCmdWant(i18n.JA, id, "In Review") || !slicesContains(res.Messages, noCmdWant(i18n.JA, id, "In Review")) {
		t.Errorf("In Review の注意（ja）:\n got %+v\nwant %q", res, noCmdWant(i18n.JA, id, "In Review"))
	}
	if !strings.Contains(res.EvidenceNotice, "looptrack issue attach "+id) || !strings.Contains(res.EvidenceNotice, "looptrack issue verify "+id+" --attach-output") {
		t.Errorf("注意に消し方のコマンドが無い: %q", res.EvidenceNotice)
	}
	res = a.restStatus(id, "Done", "ja")
	if res.To != "Done" || res.EvidenceNotice != noCmdWant(i18n.JA, id, "Done") {
		t.Errorf("Done の注意（ja）: %+v", res)
	}
	if o := a.overrideRules(id); len(o) != 0 {
		t.Errorf("注意なのに上書きが残った: %v", o)
	}

	// 出る側（英語）
	idEN := a.createTyped("節なしの bug（英語）", "bug", noCmdBody)
	res = a.restStatus(idEN, "In Review", "en")
	if res.EvidenceNotice != noCmdWant(i18n.EN, idEN, "In Review") || !strings.HasPrefix(res.EvidenceNotice, "Note: "+idEN+" (bug) is now In Review") {
		t.Errorf("In Review の注意（en）: %+v", res)
	}

	// 出ない側: In Progress への遷移（対象の状態ではない）
	idProg := a.createTyped("着手", "bug", noCmdBody)
	if res := a.restStatus(idProg, "In Progress", "ja"); res.EvidenceNotice != "" {
		t.Errorf("In Progress で注意が出た: %+v", res)
	}

	// 出ない側: 添付がある
	idAtt := a.createTyped("添付あり", "bug", noCmdBody)
	a.mustUpload(idAtt, "go-test.log", "text/plain", []byte("ok\n"))
	if res := a.restStatus(idAtt, "In Review", "ja"); res.To != "In Review" || res.EvidenceNotice != "" {
		t.Errorf("添付があるのに注意が出た: %+v", res)
	}

	// 節を書いて記録した後に節を消す（記録は本文の版を問わないので、残った記録だけが判定に効く）
	dropSection := func(id string) {
		t.Helper()
		var d issueDetailJSON
		a.ed.json(200, "GET", "/issues/"+id, nil, &d)
		section := "## 検証コマンド\n\n```bash\ngo test ./...\n# コメント行は読まない\nmake lint\n```\n"
		dropped := strings.Replace(d.Markdown, section, "", 1)
		if dropped == d.Markdown {
			t.Fatalf("前提が崩れています: 本文に検証コマンドの節が見つからない: %q", d.Markdown)
		}
		a.ed.json(200, "PATCH", "/issues/"+id, map[string]any{"markdown": dropped}, nil, "If-Match", jsonInt(d.Version))
		a.ed.json(200, "GET", "/issues/"+id, nil, &d)
		if strings.Contains(d.Markdown, "## 検証コマンド") {
			t.Fatalf("前提が崩れています: 節を消したはずの本文に節が残っている: %q", d.Markdown)
		}
	}

	// 出ない側: verify の記録がある
	idVer := a.createTyped("verify あり", "bug", verifyBody)
	a.evidenceRecord(idVer, nil)
	dropSection(idVer)
	if res := a.restStatus(idVer, "In Review", "ja"); res.To != "In Review" || res.EvidenceNotice != "" {
		t.Errorf("verify の記録があるのに注意が出た: %+v", res)
	}

	// 出ない側: 着手時の赤（verify_red）の記録だけがある。対照として、同じ手順で赤を残さない bug には出る
	idRed := a.createTyped("赤だけ", "bug", verifyBody)
	var p verifyPlanJSON
	a.ed.json(200, "GET", "/issues/"+idRed+"/verify", nil, &p)
	a.ed.json(201, "POST", "/issues/"+idRed+"/verify/red", map[string]any{"body_sha256": p.BodySHA256, "results": results(p.Commands, "ok", "fail")}, nil)
	dropSection(idRed)
	if res := a.restStatus(idRed, "In Review", "ja"); res.To != "In Review" || res.EvidenceNotice != "" {
		t.Errorf("着手時の赤の記録があるのに注意が出た: %+v", res)
	}
	idNoRed := a.createTyped("赤なし（対照）", "bug", verifyBody)
	dropSection(idNoRed)
	if res := a.restStatus(idNoRed, "In Review", "ja"); res.EvidenceNotice != noCmdWant(i18n.JA, idNoRed, "In Review") {
		t.Errorf("対照（赤なし・節を消した bug）に注意が出ない: %+v", res)
	}

	// 出る側: 節はあるがコマンドが 0 行（コメントだけ）。文面は節の有無でなくコマンドの有無で言う
	idEmpty := a.createTyped("節だけ", "bug", "説明\n\n## 検証コマンド\n\n```bash\n# コメントだけ\n```\n")
	res = a.restStatus(idEmpty, "In Review", "ja")
	if res.To != "In Review" || res.EvidenceNotice != noCmdWant(i18n.JA, idEmpty, "In Review") {
		t.Errorf("コマンド 0 行の節の bug の注意: %+v", res)
	}
	if !strings.Contains(res.EvidenceNotice, "検証コマンドが無く") || strings.Contains(res.EvidenceNotice, "節が無く") {
		t.Errorf("コマンド 0 行の節なのに文面が節の有無で言っている: %q", res.EvidenceNotice)
	}

	// 出ない側: bug 以外
	for _, typ := range []string{"task", "requirement"} {
		other := a.createTyped("bug 以外", typ, noCmdBody)
		if res := a.restStatus(other, "In Review", "ja"); res.EvidenceNotice != "" {
			t.Errorf("%s で注意が出た: %+v", typ, res)
		}
	}

	// 節のあるイシューは今の関門のまま: In Review は通り注意も無い・Done は verify_evidence_required で拒否
	idSec := a.createTyped("節あり", "bug", verifyBody)
	if res := a.restStatus(idSec, "In Review", "ja"); res.To != "In Review" || res.EvidenceNotice != "" {
		t.Errorf("節のある bug の In Review: %+v", res)
	}
	a.ed.rule("verify_evidence_required", "POST", "/issues/"+idSec+"/status", map[string]any{"status": "Done"})
}

func TestNoCommandsEvidenceNoticeMCP(t *testing.T) {
	a := newAttachAPIEnv(t)
	m := a.mcpAs(a.ed.token, map[string]string{"X-Looptrack-Project": a.pr.Slug})
	id := a.createTyped("MCP", "bug", noCmdBody)
	text, data := m.call("set_status", map[string]any{"id": id, "status": "In Review"}, false)
	want := noCmdWant(i18n.JA, id, "In Review")
	if !strings.Contains(text, want) || data["evidence_notice"] != want {
		t.Errorf("MCP の注意: %s %v", text, data)
	}
	// 対照: 添付があれば出ない
	idAtt := a.createTyped("MCP 添付あり", "bug", noCmdBody)
	a.mustUpload(idAtt, "go-test.log", "text/plain", []byte("ok\n"))
	text, data = m.call("set_status", map[string]any{"id": idAtt, "status": "In Review"}, false)
	if strings.Contains(text, "looptrack issue attach "+idAtt) || data["evidence_notice"] != nil {
		t.Errorf("MCP: 添付があるのに注意が出た: %s %v", text, data)
	}
}

func TestNoCommandsEvidenceNoticeCLI(t *testing.T) {
	a := newAttachAPIEnv(t)
	runCLI := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errb bytes.Buffer
		vars := clienv.FromMap(map[string]string{"LOOPTRACK_API_URL": a.srv.URL + "/im", "LOOPTRACK_PROJECT": a.pr.Slug, "LOOPTRACK_TOKEN": a.ed.token,
			"LOOPTRACK_LANG": "ja", "HOME": t.TempDir(), "CLAUDE_PROJECT_DIR": t.TempDir()})
		code := cli.Main(args, cli.IO{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errb}, vars)
		return code, out.String(), errb.String()
	}
	id := a.createTyped("CLI", "bug", noCmdBody)
	code, stdout, stderr := runCLI("status", id, "In Review")
	if code != 0 || !strings.Contains(stdout, noCmdWant(i18n.JA, id, "In Review")) {
		t.Errorf("CLI の注意: exit %d・stdout %q・stderr %q", code, stdout, stderr)
	}
	// 対照: looptrack issue attach で添付した後は出ない
	idAtt := a.createTyped("CLI 添付あり", "bug", noCmdBody)
	file := filepath.Join(t.TempDir(), "go-test.log")
	if err := os.WriteFile(file, []byte("ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runCLI("attach", idAtt, file); code != 0 {
		t.Fatalf("CLI attach: exit %d・%s", code, stderr)
	}
	code, stdout, stderr = runCLI("status", idAtt, "In Review")
	if code != 0 || strings.Contains(stdout, "looptrack issue attach "+idAtt) {
		t.Errorf("CLI: 添付があるのに注意が出た: exit %d・stdout %q・stderr %q", code, stdout, stderr)
	}
}
