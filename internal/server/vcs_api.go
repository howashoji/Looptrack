package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/service"
	"github.com/howashoji/looptrack/internal/store"
)

// PR・CI・マージの事実の REST と MCP。検査・イシューへの結び付け・権限・ルール（vcs.facts）は service の vcs_facts.go に
// 1 か所で置き、ここでは JSON の出し入れだけをする（判定を書かない）。
//
//	POST /api/v1/projects/{slug}/vcs/facts    手元の CLI と hook が読んだ事実を送る（editor 以上）
//	GET  /api/v1/issues/{id}/vcs              イシュー 1 件に結んだ事実の一覧と要約（?project= は他の /issues/{id} の経路と同じ）
//
// MCP は読み取りの issue_vcs だけを持ち、送るツールは持たない。vcs.facts が切のプロジェクトはどれも service の vcs_off で拒む。

// vcsFactJSON は送られる事実 1 件。
type vcsFactJSON struct {
	Kind       string          `json:"kind"`
	Host       string          `json:"host"`
	Repo       string          `json:"repo"`
	PRNumber   int64           `json:"pr_number"`
	URL        string          `json:"url"`
	HeadSHA    string          `json:"head_sha"`
	MergeSHA   string          `json:"merge_sha"`
	CIState    string          `json:"ci_state"`
	CIDetail   json.RawMessage `json:"ci_detail"`
	Source     string          `json:"source"`
	ObservedAt *time.Time      `json:"observed_at"`
	Branch     string          `json:"branch"`
	Title      string          `json:"title"`
	Subjects   []string        `json:"subjects"`
	Issue      string          `json:"issue"`
}

// vcsOutcomeJSON は事実 1 件の結果（issues が空なら結ぶ先が無く記録しなかった）。
type vcsOutcomeJSON struct {
	Issues   []string `json:"issues"`
	LinkBy   string   `json:"link_by,omitempty"`
	EventIDs []int64  `json:"event_ids"`
	Added    []bool   `json:"added"`
}

// apiPostVCSFacts は POST /projects/{slug}/vcs/facts。
func (s *Server) apiPostVCSFacts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Facts []vcsFactJSON `json:"facts"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	in := service.VCSFactsInput{Project: r.PathValue("slug"), Facts: make([]service.VCSFact, 0, len(req.Facts))}
	for _, f := range req.Facts {
		fact := service.VCSFact{Kind: f.Kind, Host: f.Host, Repo: f.Repo, PRNumber: f.PRNumber, URL: f.URL, HeadSHA: f.HeadSHA, MergeSHA: f.MergeSHA,
			CIState: f.CIState, Source: f.Source, Branch: f.Branch, Title: f.Title, Subjects: f.Subjects, Issue: f.Issue}
		if len(f.CIDetail) > 0 { // JSON の null の扱いは service の cleanVCSFact が決める
			fact.CIDetail = f.CIDetail
		}
		if f.ObservedAt != nil {
			fact.ObservedAt = *f.ObservedAt
		}
		in.Facts = append(in.Facts, fact)
	}
	res, err := s.svc.RecordVCSFacts(r.Context(), actor(r), in)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	facts := make([]vcsOutcomeJSON, 0, len(res.Facts))
	for _, f := range res.Facts {
		o := vcsOutcomeJSON{Issues: f.Issues, LinkBy: f.LinkBy, EventIDs: f.EventIDs, Added: f.Added}
		if o.Issues == nil {
			o.Issues, o.EventIDs, o.Added = []string{}, []int64{}, []bool{}
		}
		facts = append(facts, o)
	}
	writeJSON(w, http.StatusOK, map[string]any{"recorded": res.Recorded, "duplicates": res.Duplicates, "unlinked": res.Unlinked, "facts": facts})
}

// vcsEventJSON は記録の 1 行。
type vcsEventJSON struct {
	ID         int64           `json:"id"`
	Issue      string          `json:"issue"`
	Kind       string          `json:"kind"`
	Host       string          `json:"host"`
	Repo       string          `json:"repo"`
	PRNumber   int64           `json:"pr_number,omitempty"`
	URL        string          `json:"url,omitempty"`
	HeadSHA    string          `json:"head_sha,omitempty"`
	MergeSHA   string          `json:"merge_sha,omitempty"`
	CIState    string          `json:"ci_state,omitempty"`
	CIDetail   json.RawMessage `json:"ci_detail,omitempty"`
	Source     string          `json:"source"`
	LinkBy     string          `json:"link_by"`
	ObservedAt string          `json:"observed_at"`
	Actor      string          `json:"actor"`
	Via        string          `json:"via"`
	CreatedAt  string          `json:"created_at"`
}

type vcsPRJSON struct {
	Host     string `json:"host"`
	Repo     string `json:"repo"`
	Number   int64  `json:"number"`
	URL      string `json:"url,omitempty"`
	State    string `json:"state"`
	MergeSHA string `json:"merge_sha,omitempty"`
	EventID  int64  `json:"event_id"`
	At       string `json:"at"`
	Source   string `json:"source"`
}

type vcsCIJSON struct {
	HeadSHA string `json:"head_sha"`
	State   string `json:"state"`
	EventID int64  `json:"event_id"`
	At      string `json:"at"`
	Source  string `json:"source"`
}

type vcsMergeJSON struct {
	SHA     string `json:"sha"`
	EventID int64  `json:"event_id"`
	At      string `json:"at"`
	Source  string `json:"source"`
}

// issueVCSJSON はイシュー 1 件の事実（REST と MCP の issue_vcs で共通）。
type issueVCSJSON struct {
	ID      string         `json:"id"`
	Project string         `json:"project"`
	Events  []vcsEventJSON `json:"events"`
	Summary struct {
		PRs      []vcsPRJSON   `json:"prs"`
		CI       *vcsCIJSON    `json:"ci"`
		Merge    *vcsMergeJSON `json:"merge"`
		MergeSHA string        `json:"merge_sha"`
	} `json:"summary"`
}

func toVCSEventJSON(e store.VCSEvent) vcsEventJSON {
	return vcsEventJSON{ID: e.ID, Issue: e.IssueDisplay, Kind: e.Kind, Host: e.Host, Repo: e.Repo, PRNumber: e.PRNumber, URL: e.URL, HeadSHA: e.HeadSHA,
		MergeSHA: e.MergeSHA, CIState: e.CIState, CIDetail: e.CIDetail, Source: e.Source, LinkBy: e.LinkBy, ObservedAt: timelinePostTime(e.ObservedAt),
		Actor: e.ActorLogin, Via: e.Via, CreatedAt: timelinePostTime(e.CreatedAt)}
}

func toIssueVCSJSON(v service.IssueVCS) issueVCSJSON {
	out := issueVCSJSON{ID: v.Issue, Project: v.Project, Events: make([]vcsEventJSON, 0, len(v.Events))}
	for _, e := range v.Events {
		out.Events = append(out.Events, toVCSEventJSON(e))
	}
	out.Summary.PRs = make([]vcsPRJSON, 0, len(v.PRs))
	for _, p := range v.PRs {
		out.Summary.PRs = append(out.Summary.PRs, vcsPRJSON{Host: p.Host, Repo: p.Repo, Number: p.Number, URL: p.URL, State: p.State, MergeSHA: p.MergeSHA,
			EventID: p.EventID, At: timelinePostTime(p.At), Source: p.Source})
	}
	if v.CI != nil {
		out.Summary.CI = &vcsCIJSON{HeadSHA: v.CI.HeadSHA, State: v.CI.State, EventID: v.CI.EventID, At: timelinePostTime(v.CI.At), Source: v.CI.Source}
	}
	if v.Merge != nil {
		out.Summary.Merge = &vcsMergeJSON{SHA: v.Merge.SHA, EventID: v.Merge.EventID, At: timelinePostTime(v.Merge.At), Source: v.Merge.Source}
		out.Summary.MergeSHA = v.Merge.SHA
	}
	return out
}

// apiIssueVCS は GET /issues/{id}/vcs。
func (s *Server) apiIssueVCS(w http.ResponseWriter, r *http.Request) {
	pr, row, ok := s.issueFor(w, r, false)
	if !ok {
		return
	}
	v, err := s.svc.GetIssueVCS(r.Context(), actor(r), pr.Slug, row.DisplayID)
	if err != nil {
		s.serviceError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toIssueVCSJSON(*v))
}

// issueVCSText は MCP の結果に出す 1 件（要約の行）。時刻は UTC。
func issueVCSText(lang i18n.Lang, j issueVCSJSON) string {
	lines := []string{i18n.T(lang, "server.mcp.vcs.heading", "id", j.ID, "count", len(j.Events))}
	for _, p := range j.Summary.PRs {
		lines = append(lines, i18n.T(lang, "server.mcp.vcs.pr", "repo", p.Repo, "number", p.Number, "state", p.State, "source", p.Source, "at", p.At, "event", p.EventID))
	}
	if c := j.Summary.CI; c != nil {
		lines = append(lines, i18n.T(lang, "server.mcp.vcs.ci", "sha", c.HeadSHA, "state", c.State, "source", c.Source, "at", c.At, "event", c.EventID))
	}
	if m := j.Summary.Merge; m != nil {
		lines = append(lines, i18n.T(lang, "server.mcp.vcs.merge", "sha", m.SHA, "source", m.Source, "at", m.At, "event", m.EventID))
	}
	if len(j.Events) == 0 {
		lines = append(lines, i18n.T(lang, "server.mcp.vcs.none"))
	}
	return strings.Join(lines, "\n")
}

func (s *Server) addVCSMCPTools(srv *mcp.Server, lang i18n.Lang, ro *mcp.ToolAnnotations) {
	addTool(srv, lang, &mcp.Tool{Name: "issue_vcs", Annotations: ro, Description: i18n.T(lang, "server.mcp.tool.issue_vcs")},
		func(ctx context.Context, req *mcp.CallToolRequest, in issueIDArg) (*mcp.CallToolResult, any, error) {
			c, err := s.mcpCallOf(req)
			if err != nil {
				return nil, nil, err
			}
			pr, row, err := s.resolveIssue(ctx, c.lang, c.p.User, in.ID, in.Project, false)
			if err != nil {
				return nil, nil, s.toolError(c.lang, "issue_vcs", err)
			}
			v, err := s.svc.GetIssueVCS(ctx, c.actor, pr.Slug, row.DisplayID)
			if err != nil {
				return nil, nil, s.toolError(c.lang, "issue_vcs", err)
			}
			j := toIssueVCSJSON(*v)
			return result(issueVCSText(c.lang, j), j), nil, nil
		})
}
