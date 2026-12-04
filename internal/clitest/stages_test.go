package clitest

import "github.com/howashoji/looptrack/internal/i18n"

// looptrack issue stages <ID>（工程の段階）。段の判定はサーバの 1 か所なので、偽 API はその結果（段階の応答か 422）を返すだけ。
// CLI は段ごとに通ったか・いまの段・到達した段・根拠（表と ID）を描く。

const (
	// 機能の工程。解決案は回答の根拠、赤は自己申告の verify、CI は証跡の源が無い段
	stagesFeatureJSON = `{"id":"DEMO-0001","flow":"feature","flow_source":"type","current":"design","reached":"red","stages":[` +
		`{"key":"solution","passed":true,"available":true,"evidence":[{"table":"decision_request_events","id":41,"at":"2026-12-02T01:00:00Z","via":"web"}]},` +
		`{"key":"design","passed":false,"available":true,"evidence":[]},` +
		`{"key":"red","passed":true,"available":true,"evidence":[{"table":"issue_events","id":9001,"at":"2026-12-02T02:30:00Z","via":"mcp","self_reported":true}]},` +
		`{"key":"implement","passed":false,"available":true,"evidence":[]},` +
		`{"key":"green","passed":false,"available":true,"evidence":[]},` +
		`{"key":"ci","passed":false,"available":false,"evidence":[]},` +
		`{"key":"pr","passed":false,"available":false,"evidence":[]},` +
		`{"key":"merge","passed":false,"available":false,"evidence":[]}]}`
	// ラベルで型を決めた bug の工程（いまの段も到達した段もある）
	stagesLabelJSON = `{"id":"DEMO-0002","flow":"bug","flow_source":"label","current":"green","reached":"fix","stages":[` +
		`{"key":"red","passed":true,"available":true,"evidence":[{"table":"issue_events","id":12,"at":"2026-12-02T03:00:00Z","via":"cli"}]},` +
		`{"key":"fix","passed":true,"available":true,"evidence":[{"table":"timeline_events","id":7,"at":"2026-12-02T04:00:00Z","via":"cli"},` +
		`{"table":"timeline_events","id":8,"at":"2026-12-02T04:10:00Z","via":"cli"}]},` +
		`{"key":"green","passed":false,"available":true,"evidence":[]},` +
		`{"key":"ci","passed":false,"available":false,"evidence":[]},` +
		`{"key":"merge","passed":false,"available":false,"evidence":[]}]}`
	// 段を持たないイシュー（epic）
	stagesEpicJSON = `{"id":"DEMO-0003","flow":"","flow_source":"type","current":"","reached":"","stages":[]}`
)

func stagesCases() []Case {
	return []Case{
		{Name: "stages/ok", Args: []string{"stages", "DEMO-0001"}, Routes: []Route{r("GET", pIssue1+"/stages", ok(stagesFeatureJSON))}},
		{Name: "stages/json", Args: []string{"stages", "DEMO-0001", "--json"}, Routes: []Route{r("GET", pIssue1+"/stages", ok(stagesFeatureJSON))}},
		{Name: "stages/label", Args: []string{"stages", "DEMO-0002"}, Routes: []Route{r("GET", "/api/v1/issues/DEMO-0002/stages", ok(stagesLabelJSON))}},
		{Name: "stages/no-flow", Args: []string{"stages", "DEMO-0003"}, Routes: []Route{r("GET", "/api/v1/issues/DEMO-0003/stages", ok(stagesEpicJSON))}},
		// ルールで切られたプロジェクト（サーバの 422 の文面をそのまま出す）
		{Name: "stages/off", Args: []string{"stages", "DEMO-0001"},
			Routes: []Route{r("GET", pIssue1+"/stages", ErrorResponse(422, "stages_off", i18n.T(i18n.JA, "service.err.stages.off", "slug", "demo", "key", "stages.view")))}},
		// 経路を持たない古いサーバ（偽 API の外れは 404 unknown_api）
		{Name: "stages/unsupported", Args: []string{"stages", "DEMO-0001"}},
		{Name: "stages/no-id", Args: []string{"stages"}},
	}
}
