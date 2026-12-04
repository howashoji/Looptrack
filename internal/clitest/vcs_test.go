package clitest

import "github.com/howashoji/looptrack/internal/i18n"

// looptrack vcs sync / record / show（PR・CI・マージの事実）。
//
// 事実の検査・イシューへの結び付け・ルール vcs.facts はサーバ（service）の 1 か所なので、偽 API はその結果（記録の応答か 422）を
// 返すだけ。gh を差し替える試験は、プロセスの中で gh と git を差し替える internal/client/cli の vcs_test.go にある。
// ここでは gh も git も要らない経路（record --pr・show・リポジトリの外の sync）の要求と表示を golden に残す。

const pVCSFacts = "/api/v1/projects/demo/vcs/facts"

const (
	// record --pr の応答（イシューを明示したのでサーバが link_by を explicit にした）
	vcsRecordJSON = `{"recorded":1,"duplicates":0,"unlinked":0,"facts":[{"issues":["DEMO-0001"],"link_by":"explicit","event_ids":[31],"added":[true]}]}`
	// 同じ事実が既にあった
	vcsRecordDupJSON = `{"recorded":0,"duplicates":1,"unlinked":0,"facts":[{"issues":["DEMO-0001"],"link_by":"explicit","event_ids":[31],"added":[false]}]}`
	// イシュー 1 件の記録（PR が 1 件・CI・マージ）
	vcsShowJSON = `{"id":"DEMO-0001","project":"demo","events":[` +
		`{"id":31,"issue":"DEMO-0001","kind":"pr_open","host":"github.com","repo":"acme/app","pr_number":12,"url":"https://github.com/acme/app/pull/12","source":"manual","link_by":"explicit","observed_at":"2026-12-03T01:00:00Z","actor":"alice","via":"cli","created_at":"2026-12-03T01:00:00Z"},` +
		`{"id":32,"issue":"DEMO-0001","kind":"ci","host":"github.com","repo":"acme/app","pr_number":12,"head_sha":"3333333333333333333333333333333333333333","ci_state":"success","source":"gh","link_by":"branch","observed_at":"2026-12-03T02:00:00Z","actor":"alice","via":"cli","created_at":"2026-12-03T02:00:00Z"},` +
		`{"id":33,"issue":"DEMO-0001","kind":"merge","host":"github.com","repo":"acme/app","merge_sha":"2222222222222222222222222222222222222222","source":"git","link_by":"branch","observed_at":"2026-12-03T03:00:00Z","actor":"alice","via":"cli","created_at":"2026-12-03T03:00:00Z"}],` +
		`"summary":{"prs":[{"host":"github.com","repo":"acme/app","number":12,"url":"https://github.com/acme/app/pull/12","state":"open","event_id":31,"at":"2026-12-03T01:00:00Z","source":"manual"}],` +
		`"ci":{"head_sha":"3333333333333333333333333333333333333333","state":"success","event_id":32,"at":"2026-12-03T02:00:00Z","source":"gh"},` +
		`"merge":{"sha":"2222222222222222222222222222222222222222","event_id":33,"at":"2026-12-03T03:00:00Z","source":"git"},` +
		`"merge_sha":"2222222222222222222222222222222222222222"}}`
	vcsShowEmptyJSON = `{"id":"DEMO-0002","project":"demo","events":[],"summary":{"prs":[],"ci":null,"merge":null,"merge_sha":""}}`
)

func vcsCases() []Case {
	pr := []string{"record", "DEMO-0001", "--pr", "https://github.com/acme/app/pull/12"}
	return []Case{
		{Name: "vcs/help", Group: "vcs", Args: []string{"-h"}},
		{Name: "vcs-record/help", Group: "vcs", Args: []string{"record", "-h"}},
		{Name: "vcs-record/pr", Group: "vcs", Args: pr, Routes: []Route{r("POST", pVCSFacts, ok(vcsRecordJSON))}},
		{Name: "vcs-record/pr-json", Group: "vcs", Args: append(append([]string(nil), pr...), "--json"), Routes: []Route{r("POST", pVCSFacts, ok(vcsRecordJSON))}},
		{Name: "vcs-record/duplicate", Group: "vcs", Args: pr, Routes: []Route{r("POST", pVCSFacts, ok(vcsRecordDupJSON))}},
		// GitLab の URL（入れ子のグループと /-/merge_requests/N）
		{Name: "vcs-record/gitlab", Group: "vcs", Args: []string{"record", "DEMO-0001", "--pr", "https://gitlab.example.com/group/sub/app/-/merge_requests/7"},
			Routes: []Route{r("POST", pVCSFacts, ok(vcsRecordJSON))}},
		// ルールで切られたプロジェクト（サーバの 422 の文面をそのまま出す）
		{Name: "vcs-record/off", Group: "vcs", Args: pr,
			Routes: []Route{r("POST", pVCSFacts, ErrorResponse(422, "vcs_off", i18n.T(i18n.JA, "service.err.vcs.off", "slug", "demo", "key", "vcs.facts")))}},
		// 経路を持たない古いサーバ（偽 API の外れは 404 unknown_api）
		{Name: "vcs-record/unsupported", Group: "vcs", Args: pr},
		// 引数の誤りは送らずに止める
		{Name: "vcs-record/none", Group: "vcs", Args: []string{"record", "DEMO-0001"}},
		{Name: "vcs-record/bad-url", Group: "vcs", Args: []string{"record", "DEMO-0001", "--pr", "https://github.com/acme/app"}},
		// CI の結果を手で入れる引数は無い
		{Name: "vcs-record/ci-arg", Group: "vcs", Args: []string{"record", "DEMO-0001", "--ci", "success"}},
		{Name: "vcs-show/ok", Group: "vcs", Args: []string{"show", "DEMO-0001"}, Routes: []Route{r("GET", pIssue1+"/vcs", ok(vcsShowJSON))}},
		{Name: "vcs-show/json", Group: "vcs", Args: []string{"show", "DEMO-0001", "--json"}, Routes: []Route{r("GET", pIssue1+"/vcs", ok(vcsShowJSON))}},
		{Name: "vcs-show/empty", Group: "vcs", Args: []string{"show", "DEMO-0002"}, Routes: []Route{r("GET", "/api/v1/issues/DEMO-0002/vcs", ok(vcsShowEmptyJSON))}},
		{Name: "vcs-show/off", Group: "vcs", Args: []string{"show", "DEMO-0001"},
			Routes: []Route{r("GET", pIssue1+"/vcs", ErrorResponse(422, "vcs_off", i18n.T(i18n.JA, "service.err.vcs.off", "slug", "demo", "key", "vcs.facts")))}},
		{Name: "vcs-show/unsupported", Group: "vcs", Args: []string{"show", "DEMO-0001"}},
		// git のリポジトリの外: 送る事実が無く、要求を出さずに 0 で終わる（gh も呼ばない）
		{Name: "vcs-sync/no-repo", Group: "vcs", Args: []string{"sync"}},
	}
}
