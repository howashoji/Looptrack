package server

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
)

// 工程の段階の REST と MCP。段の判定は domain（stages.go）に、材料の読み出しと参加者・ルール（stages.view）の判定は
// service（stages.go）にあり、ここでは結果をそのまま JSON にするだけ（判定を書かない）。どの経路も読み取りだけ。
//
//	GET /api/v1/issues/{id}/stages            イシュー 1 件の段階（?project= は他の /issues/{id} の経路と同じ）
//	GET /api/v1/projects/{slug}/stages        In Progress のイシューの段階の一覧（status を書くなら In Progress だけ）
//
// MCP は issue_stages（1 件）を持つ。stages.view が切のプロジェクトはどれも service の stages_off で拒む。

// stageEvidenceJSON は段を通った根拠 1 件（表の名前と行の ID の組）。
type stageEvidenceJSON struct {
	Table        string `json:"table"`
	ID           int64  `json:"id"`
	At           string `json:"at"`
	Via          string `json:"via"`
	SelfReported bool   `json:"self_reported,omitempty"`
	// Source は PR・CI・マージの事実の出どころ（gh / git / manual。ほかの表の根拠では省く）
	Source string `json:"source,omitempty"`
}

// stageJSON は段 1 つの判定。
type stageJSON struct {
	Key       string              `json:"key"`
	Passed    bool                `json:"passed"`
	Available bool                `json:"available"`
	Evidence  []stageEvidenceJSON `json:"evidence"`
}

// issueStagesJSON はイシュー 1 件の段階（REST の 1 件・一覧の要素と MCP の issue_stages で共通）。
type issueStagesJSON struct {
	ID         string      `json:"id"`
	Flow       string      `json:"flow"`
	FlowSource string      `json:"flow_source"`
	Current    string      `json:"current"`
	Reached    string      `json:"reached"`
	Stages     []stageJSON `json:"stages"`
}

func toIssueStagesJSON(st service.IssueStages) issueStagesJSON {
	out := issueStagesJSON{ID: st.Issue, Flow: st.Flow, FlowSource: st.FlowSource, Current: st.Current, Reached: st.Reached,
		Stages: make([]stageJSON, 0, len(st.Stages))}
	for _, s := range st.Stages {
		j := stageJSON{Key: s.Key, Passed: s.Passed, Available: s.Available, Evidence: make([]stageEvidenceJSON, 0, len(s.Evidence))}
		for _, ev := range s.Evidence {
			j.Evidence = append(j.Evidence, stageEvidenceJSON{Table: ev.Table, ID: ev.ID, At: timelinePostTime(ev.At), Via: ev.Via, SelfReported: ev.SelfReported,
				Source: ev.Source})
		}
		out.Stages = append(out.Stages, j)
	}
	return out
}

// apiIssueStages は GET /issues/{id}/stages。
func (s *Server) apiIssueStages(w http.ResponseWriter, r *http.Request) {
	pr, row, ok := s.issueFor(w, r, false)
	if !ok {
		return
	}
	st, err := s.svc.GetIssueStages(r.Context(), actor(r), pr.Slug, row.DisplayID)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toIssueStagesJSON(*st))
}

// stagesListStatus は一覧が読める状態（service は In Progress のイシューだけを並べる）。
const stagesListStatus = "In Progress"

// apiProjectStages は GET /projects/{slug}/stages。
func (s *Server) apiProjectStages(w http.ResponseWriter, r *http.Request) {
	// 参加者とルールの判定（service）を先にし、status の検査はその後に置く（参加していない利用者には 404 を返す）
	list, err := s.svc.ListInProgressStages(r.Context(), actor(r), r.PathValue("slug"))
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	if st := r.URL.Query().Get("status"); st != "" && st != stagesListStatus {
		writeError(w, http.StatusBadRequest, "invalid_argument", i18n.T(reqLang(r), "server.api.err.stages_status", "status", st, "want", stagesListStatus))
		return
	}
	items := make([]issueStagesJSON, 0, len(list))
	for _, st := range list {
		items = append(items, toIssueStagesJSON(st))
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": stagesListStatus, "items": items, "count": len(items)})
}

// issueStagesText は MCP の結果に出す 1 件（段ごとに通ったか・根拠の表と ID）。時刻は UTC。
func issueStagesText(lang i18n.Lang, j issueStagesJSON) string {
	if j.Flow == "" {
		return i18n.T(lang, "server.mcp.stages.no_flow", "id", j.ID)
	}
	lines := []string{i18n.T(lang, "server.mcp.stages.heading", "id", j.ID, "flow", j.Flow, "source", j.FlowSource,
		"current", orDash(j.Current), "reached", orDash(j.Reached))}
	for _, st := range j.Stages {
		var mark string
		switch {
		case !st.Available:
			mark = i18n.T(lang, "server.mcp.stages.unavailable")
		case st.Passed:
			mark = i18n.T(lang, "server.mcp.stages.passed")
		default:
			mark = i18n.T(lang, "server.mcp.stages.not_passed")
		}
		evs := make([]string, 0, len(st.Evidence))
		for _, ev := range st.Evidence {
			e := ev.Table + "#" + strconv.FormatInt(ev.ID, 10) + " (" + ev.Via + ", " + ev.At
			if ev.Source != "" {
				e += ", source " + ev.Source
			}
			e += ")"
			if ev.SelfReported {
				e += " " + i18n.T(lang, "server.mcp.stages.self_reported")
			}
			evs = append(evs, e)
		}
		line := "- " + st.Key + ": " + mark
		if len(evs) > 0 {
			line += " " + strings.Join(evs, "; ")
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (s *Server) addStagesMCPTools(srv *mcp.Server, lang i18n.Lang, ro *mcp.ToolAnnotations) {
	addTool(srv, lang, &mcp.Tool{Name: "issue_stages", Annotations: ro, Description: i18n.T(lang, "server.mcp.tool.issue_stages")},
		func(ctx context.Context, req *mcp.CallToolRequest, in issueIDArg) (*mcp.CallToolResult, any, error) {
			c, err := s.mcpCallOf(req)
			if err != nil {
				return nil, nil, err
			}
			pr, row, err := s.resolveIssue(ctx, c.lang, c.p.User, in.ID, in.Project, false)
			if err != nil {
				return nil, nil, s.toolError(c.lang, "issue_stages", err)
			}
			st, err := s.svc.GetIssueStages(ctx, c.actor, pr.Slug, row.DisplayID)
			if err != nil {
				return nil, nil, s.toolError(c.lang, "issue_stages", err)
			}
			j := toIssueStagesJSON(*st)
			return result(issueStagesText(c.lang, j), j), nil, nil
		})
}
