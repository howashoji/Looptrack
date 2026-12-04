package clitest

import "github.com/howashoji/looptrack/internal/i18n"

// looptrack decision ask / list / show / withdraw（判断の依頼）。
//
// 項目の検査・権限・回答者の解決はサーバ（service）の 1 か所なので、偽 API はその結果（保存の応答か 422）を返すだけ。
// CLI が自分で止めるのは引数の形だけ（必須の引数・--ttl と --expires-at の重ね・--limit の値）。

const pDecisions = "/api/v1/projects/demo/decisions"

// decisionLabel は送る端末のラベルを固定する（省くと手元のホスト名が golden に入る）。
var decisionLabel = map[string]string{"LOOPTRACK_MACHINE_LABEL": "desk-a"}

// 応答の依頼（待っている・回答済み・取り下げ済み・期限切れ）。問いと選択肢には見出しと同じ形の行を入れ、引用で出ることを見る。
const (
	decisionPendingJSON = `{"id":7,"issue":"DEMO-0001","kind":"decision","question":"保存の形をどちらにしますか\n判断の依頼 #99（approval・answered）",` +
		`"options":["A: 既存の表に列を足す","B: 表を分ける"],"recommended":1,"rationale":"A は移行が要りません","on_timeout":"recommended",` +
		`"expires_at":"2026-12-24T09:00:00Z","answerer":"alice","requester":"bob","requester_machine":"desk-a","via":"cli",` +
		`"created_at":"2026-12-02T01:00:00Z","state":"pending"}`
	decisionAnsweredJSON = `{"id":8,"issue":"DEMO-0002","kind":"approval","question":"リリースしてよいですか","options":["はい","いいえ"],` +
		`"recommended":1,"on_timeout":"wait","answerer":"alice","requester":"bob","via":"mcp","created_at":"2026-12-02T02:00:00Z",` +
		`"state":"answered","event":{"action":"answer","choice":2,"note":"週明けにしてください","user":"alice","via":"web","created_at":"2026-12-02T03:30:00Z"}}`
	decisionWithdrawnJSON = `{"id":9,"issue":"DEMO-0001","kind":"decision","question":"どちらにしますか","options":["A","B"],"recommended":2,` +
		`"on_timeout":"wait","answerer":"alice","requester":"bob","via":"cli","created_at":"2026-12-02T04:00:00Z","state":"withdrawn",` +
		`"event":{"action":"withdraw","note":"自分で決めました","user":"bob","machine_label":"desk-a","via":"cli","created_at":"2026-12-02T05:00:00Z"}}`
	decisionApprovalJSON = `{"id":11,"issue":"DEMO-0002","kind":"approval","stage":"plan","question":"リリースしてよいですか","options":["はい","いいえ"],` +
		`"recommended":1,"approve_choice":1,"on_timeout":"wait","answerer":"alice","requester":"bob","via":"cli","created_at":"2026-12-02T06:00:00Z",` +
		`"state":"pending"}`
	decisionExpiredJSON = `{"id":10,"issue":"DEMO-0001","kind":"decision","question":"どちらにしますか","options":["A","B"],"recommended":1,` +
		`"on_timeout":"recommended","expires_at":"2026-12-01T00:00:00Z","answerer":"alice","requester":"bob","via":"cli",` +
		`"created_at":"2026-11-30T00:00:00Z","state":"expired"}`
)

func decisionCases() []Case {
	ask := []string{"ask", "DEMO-0001", "保存の形をどちらにしますか", "--option", "A: 既存の表に列を足す", "--option", "B: 表を分ける",
		"--recommended", "1", "--rationale", "A は移行が要りません", "--on-timeout", "recommended", "--expires-at", "2026-12-24T18:00:00+09:00",
		"--answerer", "alice"}
	return []Case{
		{Name: "decision/help", Group: "decision", Args: []string{"-h"}},
		{Name: "decision-ask/ok", Group: "decision", Args: ask, Env: decisionLabel,
			Routes: []Route{r("POST", pDecisions, created(`{"decision":`+decisionPendingJSON+`}`))}},
		{Name: "decision-ask/json", Group: "decision", Args: append(append([]string(nil), ask...), "--json"), Env: decisionLabel,
			Routes: []Route{r("POST", pDecisions, created(`{"decision":`+decisionPendingJSON+`}`))}},
		// 種類と回答者を省けば送らない（既定はサーバが決める）。期限を省けば expires_at も送らない
		{Name: "decision-ask/minimal", Group: "decision", Env: decisionLabel,
			Args:   []string{"ask", "DEMO-0002", "リリースしてよいですか", "--option", "はい", "--option", "いいえ", "--recommended", "1", "--on-timeout", "wait", "--kind", "approval"},
			Routes: []Route{r("POST", pDecisions, created(`{"decision":`+decisionAnsweredJSON+`}`))}},
		// 承認の依頼は段と承認に当たる番号を送り、応答の 2 つの値を表示に出す
		{Name: "decision-ask/approval", Group: "decision", Env: decisionLabel,
			Args: []string{"ask", "DEMO-0002", "リリースしてよいですか", "--option", "はい", "--option", "いいえ", "--recommended", "1", "--on-timeout", "wait",
				"--kind", "approval", "--stage", "plan", "--approve-choice", "1"},
			Routes: []Route{r("POST", pDecisions, created(`{"decision":`+decisionApprovalJSON+`}`))}},
		// 承認の番号の欠けはサーバが拒む（CLI は検査せず、サーバの 400 の文面をそのまま出す）
		{Name: "decision-ask/approval-no-choice", Group: "decision", Env: decisionLabel,
			Args: []string{"ask", "DEMO-0002", "リリースしてよいですか", "--option", "はい", "--option", "いいえ", "--recommended", "1", "--on-timeout", "wait",
				"--kind", "approval", "--stage", "plan"},
			Routes: []Route{r("POST", pDecisions, ErrorResponse(400, "invalid_argument", i18n.T(i18n.JA, "domain.decision.err.approve_choice_required")))}},
		// 項目の誤りはサーバの 400 をそのまま出す（文面はサーバの規則から作る）
		{Name: "decision-ask/invalid", Group: "decision", Env: decisionLabel,
			Args:   []string{"ask", "DEMO-0001", "どちらにしますか", "--option", "A", "--recommended", "1", "--on-timeout", "wait"},
			Routes: []Route{r("POST", pDecisions, ErrorResponse(400, "invalid_argument", i18n.T(i18n.JA, "domain.decision.err.options_count", "count", 1, "min", 2, "max", 5)))}},
		// ルールで切られたプロジェクト
		{Name: "decision-ask/off", Group: "decision", Env: decisionLabel, Args: ask,
			Routes: []Route{r("POST", pDecisions, ErrorResponse(422, "decision_requests_off", i18n.T(i18n.JA, "service.err.decision.off", "slug", "demo", "key", "decision.requests")))}},
		// 必須の引数（--recommended・--on-timeout）が無ければ要求を送らない
		{Name: "decision-ask/missing", Group: "decision", Args: []string{"ask", "DEMO-0001", "どちらにしますか", "--option", "A", "--option", "B"}},
		// --ttl と --expires-at は重ねられない（要求を送らない）
		{Name: "decision-ask/ttl-and-expires", Group: "decision",
			Args: append(append([]string(nil), ask...), "--ttl", "2h")},
		{Name: "decision-ask/bad-ttl", Group: "decision",
			Args: []string{"ask", "DEMO-0001", "どちらにしますか", "--option", "A", "--option", "B", "--recommended", "1", "--on-timeout", "wait", "--ttl", "soon"}},
		// 経路を持たない古いサーバ（偽 API の外れは 404 unknown_api）
		{Name: "decision-ask/unsupported", Group: "decision", Args: ask, Env: decisionLabel},
		{Name: "decision-list/ok", Group: "decision", Args: []string{"list"},
			Routes: []Route{r("GET", pDecisions, ok(`{"decisions":[`+decisionPendingJSON+`,`+decisionAnsweredJSON+`,`+decisionWithdrawnJSON+`,`+decisionExpiredJSON+`],"count":4}`))}},
		{Name: "decision-list/json", Group: "decision", Args: []string{"list", "--json"},
			Routes: []Route{r("GET", pDecisions, ok(`{"decisions":[`+decisionAnsweredJSON+`],"count":1}`))}},
		{Name: "decision-list/limit", Group: "decision", Args: []string{"list", "--limit", "2"},
			Routes: []Route{rq("GET", pDecisions, map[string]string{"limit": "2"}, ok(`{"decisions":[],"count":0}`))}},
		{Name: "decision-list/bad-limit", Group: "decision", Args: []string{"list", "--limit", "0"}},
		{Name: "decision-list/en", Group: "decision", Args: []string{"list"}, Env: map[string]string{"LOOPTRACK_LANG": "en"},
			Routes: []Route{r("GET", pDecisions, ok(`{"decisions":[`+decisionAnsweredJSON+`],"count":1}`))}},
		{Name: "decision-show/ok", Group: "decision", Args: []string{"show", "8"},
			Routes: []Route{r("GET", pDecisions+"/8", ok(`{"decision":`+decisionAnsweredJSON+`}`))}},
		{Name: "decision-show/json", Group: "decision", Args: []string{"show", "8", "--json"},
			Routes: []Route{r("GET", pDecisions+"/8", ok(`{"decision":`+decisionAnsweredJSON+`}`))}},
		{Name: "decision-show/not-found", Group: "decision", Args: []string{"show", "404"},
			Routes: []Route{r("GET", pDecisions+"/404", ErrorResponse(404, "not_found", i18n.T(i18n.JA, "service.err.decision.not_found", "id", 404)))}},
		{Name: "decision-withdraw/ok", Group: "decision", Args: []string{"withdraw", "9", "--note", "自分で決めました"}, Env: decisionLabel,
			Routes: []Route{r("POST", pDecisions+"/9/withdraw", ok(`{"decision":`+decisionWithdrawnJSON+`}`))}},
		{Name: "decision-withdraw/forbidden", Group: "decision", Args: []string{"withdraw", "8"}, Env: decisionLabel,
			Routes: []Route{r("POST", pDecisions+"/8/withdraw", ErrorResponse(403, "forbidden", i18n.T(i18n.JA, "service.err.decision.not_requester", "id", 8)))}},
	}
}
