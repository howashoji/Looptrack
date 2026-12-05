package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/relver"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/kit"
)

// ---------------------------------------------------------------- 配布物と導入状態

// distLatest は導入状態の比較に使う現在の配布物。kit は core と loop を別々に一式のハッシュ
// （bundleSHA256。.claude/.looptrack-kit.json の core / loop の bundle_sha256 と同じ計算）で比べる。CLI（looptrack）の古さは
// 通知の client.version で比べる。以前の配布スクリプトのハッシュの比較は撤去した。
type distLatest struct {
	Core, Loop string // kit/core・kit/loop 一式の bundleSHA256（その層が無ければ空）
	HasLoop    bool   // kit/loop/manifest.json がある（init --loop で入れられる）
	LoopHooks  int    // 問いの文面の本数（kit.LoopCounts。looptrack issue init の問いと同じ数え方）
	LoopRules  int
	LoopSkills int
}

func latestDist() (distLatest, error) {
	files, err := distFiles()
	if err != nil {
		return distLatest{}, err
	}
	var out distLatest
	core, loop := map[string]string{}, map[string]string{}
	bodies := map[string]string{} // kit/loop の本体（kit.LoopCounts が manifest の hook の項目を数える）
	for _, f := range files {
		switch {
		case strings.HasPrefix(f.Name, "kit/core/"):
			core[f.Name] = f.SHA256
		case strings.HasPrefix(f.Name, "kit/loop/"):
			loop[f.Name] = f.SHA256
			body := ""
			if f.Name == "kit/loop/manifest.json" {
				out.HasLoop = true
				b, err := distRead(f.Name)
				if err != nil {
					return distLatest{}, err
				}
				body = string(b)
			}
			bodies[f.Name] = body
		}
	}
	out.LoopHooks, out.LoopRules, out.LoopSkills = kit.LoopCounts(bodies)
	if len(core) > 0 {
		out.Core = bundleSHA256(core)
	}
	if len(loop) > 0 {
		out.Loop = bundleSHA256(loop)
	}
	return out, nil
}

// bundleSHA256 は「名前 ハッシュ」の行を名前順に並べたものの SHA-256。
func bundleSHA256(files map[string]string) string {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s %s\n", n, files[n])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// installStateJSON は 1 つの AI の導入状態。State: missing（通知が無い）/ no_hook（手動の通知だけでフックから届いていない）/
// stale（配布物より古いファイルがある）/ current（最新）。
type installStateJSON struct {
	Agent      string   `json:"agent"`
	State      string   `json:"state"`
	Source     string   `json:"source,omitempty"`
	StaleFiles []string `json:"stale_files"`
	Bundle     string   `json:"bundle_sha256,omitempty"`
	ReportedAt string   `json:"reported_at,omitempty"`
	HookAt     string   `json:"hook_at,omitempty"`
	Host       string   `json:"host,omitempty"`
	Workspace  string   `json:"workspace,omitempty"`
	// SelfRepo は looptrack 自身のリポジトリ（kit の正本）からの通知。kit の新旧は比べない
	SelfRepo      bool   `json:"self_repo,omitempty"`
	Message       string `json:"message"`
	UpdateCommand string `json:"update_command,omitempty"`
	// 導入セット（DESIGN.md §8）。Loop: installed / declined（辞退）/ none（未選択・通知が無い）。
	// StaleKit は一式のハッシュが現在の配布物と違う層（core / loop）。loop は installed のときだけ比べる
	Loop             string   `json:"loop"`
	LoopVersion      string   `json:"loop_version,omitempty"`
	LoopBundle       string   `json:"loop_bundle_sha256,omitempty"`
	LatestLoopBundle string   `json:"latest_loop_bundle_sha256,omitempty"`
	CoreBundle       string   `json:"core_bundle_sha256,omitempty"`
	LatestCoreBundle string   `json:"latest_core_bundle_sha256,omitempty"`
	StaleKit         []string `json:"stale_kit"`
	// 実行ファイル（looptrack）の版。LatestClient は配布ディレクトリの (os, arch) の最新、
	// MinClient は LOOPTRACK_CLIENT_MIN_VERSION。古さは版で決める（stale_files に "looptrack"）。
	// 版を送らない通知は 1.0.0 より前の CLI（撤去済み）の導入で、同じく古いものとして looptrack への置き換えを求める
	ClientVersion string `json:"client_version,omitempty"`
	ClientOS      string `json:"client_os,omitempty"`
	ClientArch    string `json:"client_arch,omitempty"`
	LatestClient  string `json:"latest_client_version,omitempty"`
	MinClient     string `json:"min_client_version,omitempty"`
}

// goClientName は looptrack の古さを stale_files に出すときの名前。
const goClientName = "looptrack"

// loopStateOf は通知の loop の状態（通知が無い・loop を送らない古い CLI は none）。
func loopStateOf(inst *store.AgentInstall) string {
	if inst != nil && (inst.LoopState == "installed" || inst.LoopState == "declined") {
		return inst.LoopState
	}
	return "none"
}

// selfRepoLoop は導入を「正本として扱う」か。looptrack 自身のリポジトリ（kit の正本）からの通知で、loop が
// none（未選択）か declined（辞退）のとき。正本では init がクライアントに拒否されるので loop を問わず・勧めず、
// .claude/ は kit を指して手で配線する。setup の問い（needLoopAsk）・文（loopPhrase）・辞退の勧め、guide の
// 「次に読むもの」（composeGuide）、prompt「loop」の選択（loopState）がこの判定だけを見る。installed の通知は通常どおり扱う。
func selfRepoLoop(selfRepo bool, loop string) bool {
	return selfRepo && (loop == "none" || loop == "declined")
}

// loopPhrase は導入済みの文に添える loop の状態。
func loopPhrase(lang i18n.Lang, st installStateJSON) string {
	if selfRepoLoop(st.SelfRepo, st.Loop) {
		// 未選択のまま問わない（needLoopAsk）。「setup の手順で問う」とも「辞退」とも書かない
		return i18n.T(lang, "server.mcp.setup.loop.self_repo")
	}
	switch st.Loop {
	case "installed":
		v := st.LoopVersion
		if v == "" && len(st.LoopBundle) >= 12 {
			v = st.LoopBundle[:12]
		}
		return i18n.T(lang, "server.mcp.setup.loop.installed", "version", orDash(v))
	case "declined":
		return i18n.T(lang, "server.mcp.setup.loop.declined")
	}
	return i18n.T(lang, "server.mcp.setup.loop.none")
}

func (s *Server) fmtTime(t time.Time) string { return t.In(s.svc.Loc).Format("2006-01-02 15:04") }

// evalInstall は通知（無ければ nil）と現在の配布物を比べる。
func (s *Server) evalInstall(lang i18n.Lang, pr store.Project, agent string, inst *store.AgentInstall, latest distLatest) installStateJSON {
	st := installStateJSON{Agent: agent, StaleFiles: []string{}, StaleKit: []string{},
		Loop: loopStateOf(inst), LatestCoreBundle: latest.Core, LatestLoopBundle: latest.Loop}
	label := agentLabel(lang, agent)
	if inst == nil {
		st.State = "missing"
		st.Message = i18n.T(lang, "server.mcp.setup.state.missing", "agent", label, "project", pr.Slug)
		return st
	}
	st.Source, st.Host, st.Workspace, st.SelfRepo = inst.Source, inst.Host, inst.Workspace, inst.SelfRepo
	if len(inst.Files) > 0 {
		// 今の CLI は files を送らない（古さは client.version と core / loop の控えで比べる）。空の files のハッシュ
		// （空の入力の SHA-256）を返すと、壊れた控えに見えて読み違えるので返さない
		st.Bundle = inst.BundleSHA256
	}
	st.ReportedAt = s.fmtTime(inst.ReportedAt)
	if inst.HookAt != nil {
		st.HookAt = s.fmtTime(*inst.HookAt)
	}
	if inst.ClientOS == "" {
		// 実行ファイルの版を送らない通知は、撤去した 1.0.0 より前の CLI の導入。その CLI は新しいサーバにつながらないので、
		// フックの有無・kit の控えに依らず、looptrack の取得 + init（hook の配線を looptrack に置き換える）を求める
		st.State = "stale"
		st.StaleFiles = append(st.StaleFiles, goClientName)
		st.UpdateCommand = refetchCommand(lang, st.SelfRepo)
		st.Message = i18n.T(lang, "server.mcp.setup.state.legacy_cli", "agent", label, "at", st.ReportedAt,
			"source", orDash(inst.Source), "command", st.UpdateCommand)
		return st
	}
	// 実行ファイルの版で比べる。比べられない版（dev など）は判定しない
	var why []string // 古さの理由（文面）
	st.ClientVersion, st.ClientOS, st.ClientArch = inst.ClientVersion, inst.ClientOS, inst.ClientArch
	st.LatestClient, st.MinClient = s.latestClient(inst.ClientOS, inst.ClientArch), s.cfg.ClientMinVersion
	if st.MinClient != "" && relver.Older(inst.ClientVersion, st.MinClient) {
		why = append(why, i18n.T(lang, "server.mcp.setup.stale.below_min", "version", st.MinClient))
	}
	if st.LatestClient != "" && relver.Older(inst.ClientVersion, st.LatestClient) {
		why = append(why, i18n.T(lang, "server.mcp.setup.stale.below_latest", "version", st.LatestClient))
	}
	if len(why) > 0 {
		st.StaleFiles = append(st.StaleFiles, goClientName)
	}
	// kit は層ごとに比べる。控えの無い通知（古い CLI）・配布物に無い層は比べない。loop は入っているときだけ。
	// looptrack 自身のリポジトリ（kit の正本）からの通知は比べない: 手元のほうが新しいのは当たり前で、
	// 促す init の再実行はクライアントが拒否し、--dir で押し通すと古い配布物が正本を上書きする
	st.CoreBundle, st.LoopBundle, st.LoopVersion = inst.CoreBundle, inst.LoopBundle, inst.LoopVersion
	if !st.SelfRepo {
		if inst.CoreBundle != "" && latest.Core != "" && inst.CoreBundle != latest.Core {
			st.StaleKit = append(st.StaleKit, "core")
		}
		if st.Loop == "installed" && inst.LoopBundle != "" && latest.Loop != "" && inst.LoopBundle != latest.Loop {
			st.StaleKit = append(st.StaleKit, "loop")
		}
	}
	switch {
	case needsHook(agent) && inst.HookAt == nil:
		st.State = "no_hook"
		st.Message = i18n.T(lang, "server.mcp.setup.state.no_hook", "agent", label, "project", pr.Slug,
			"approve", approveStep(lang, agent))
	case len(st.StaleFiles) > 0 || len(st.StaleKit) > 0:
		st.State = "stale"
		st.UpdateCommand, st.Message = goStaleMessage(lang, label, st, why)
	default:
		st.State = "current"
		dist := i18n.T(lang, "server.mcp.setup.state.dist_current", "version", orDash(st.ClientVersion))
		st.Message = i18n.T(lang, "server.mcp.setup.state.current", "agent", label, "dist", dist,
			"at", orDash(st.HookAt), "loop", loopPhrase(lang, st))
		if !needsHook(agent) {
			st.Message = i18n.T(lang, "server.mcp.setup.state.current_no_hook", "agent", label, "dist", dist, "at", st.ReportedAt)
		}
	}
	if st.SelfRepo {
		// 比べなかったことを黙らせない（本当に kit が古い別のプロジェクトと見分けが付かなくなる）
		st.Message = i18n.T(lang, "server.mcp.setup.state.self_repo", "message", st.Message)
	}
	return st
}

// goStaleMessage は Go 版（looptrack）の導入が古いときの案内と文面。返すのは (案内の文, 状態の文)。
// 案内は「setup ツールの手順（取得 + init の 1 つ）で直す」で、そのまま実行できるコマンドは載せない。この文は
// SessionStart の summary と MCP のツール結果の注記に出て、利用者の端末で実行されうる。利用者の端末には
// PATH の looptrack も LOOPTRACK_API_URL も無いことがあり、self-update や --url の無い init は CLI の既定
// （手元のローカルモード）に向く。取得 + init には期限つきの券の URL が要るので、券を発行する setup の手順で返す。
func goStaleMessage(lang i18n.Lang, label string, st installStateJSON, why []string) (string, string) {
	cmd := refetchCommand(lang, st.SelfRepo)
	for _, l := range st.StaleKit {
		why = append(why, i18n.T(lang, "server.mcp.setup.stale.kit", "layer", l))
	}
	msg := i18n.T(lang, "server.mcp.setup.state.stale", "agent", label, "version", orDash(st.ClientVersion),
		"os", st.ClientOS, "arch", orDash(st.ClientArch), "why", strings.Join(why, i18n.T(lang, "server.mcp.setup.sep.reason")),
		"at", st.ReportedAt, "command", cmd)
	return cmd, msg
}

// refetchCommand は古いときの案内（setup ツールの手順で直す）。looptrack 自身のリポジトリ（kit の正本）からの通知では、
// setup の手順は取得と置き換えだけで init を含まない（fetchStep）ので、案内も「取得と init をまとめた 1 つ」と書かない。
func refetchCommand(lang i18n.Lang, selfRepo bool) string {
	if selfRepo {
		return i18n.T(lang, "server.mcp.setup.update.refetch_self_repo")
	}
	return i18n.T(lang, "server.mcp.setup.update.refetch")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func approveStep(lang i18n.Lang, agent string) string {
	switch agent {
	case agentClaudeCode:
		return i18n.T(lang, "server.mcp.setup.approve.claude_code")
	case agentCodex:
		return i18n.T(lang, "server.mcp.setup.approve.codex")
	case agentCopilot:
		// VS Code は .github/hooks/*.json を既定で読む（Preview。組織の設定で無効のことがある）。Copilot CLI は信頼したフォルダだけ
		return i18n.T(lang, "server.mcp.setup.approve.copilot")
	}
	return ""
}

// installState は利用者のそのプロジェクトへの導入状態。agent が空（AI を判定できない）なら、
// 最新の導入が 1 つでもあればそれを、無ければ最も進んだものを返す。
func (s *Server) installState(ctx context.Context, lang i18n.Lang, userID int64, pr store.Project, agent string) (installStateJSON, error) {
	latest, err := latestDist()
	if err != nil {
		return installStateJSON{}, err
	}
	installs, err := store.AgentInstalls(ctx, s.db, userID, pr.ID)
	if err != nil {
		return installStateJSON{}, err
	}
	if agent != "" {
		for i := range installs {
			if installs[i].Agent == agent {
				return s.evalInstall(lang, pr, agent, &installs[i], latest), nil
			}
		}
		return s.evalInstall(lang, pr, agent, nil, latest), nil
	}
	rank := map[string]int{"current": 0, "stale": 1, "no_hook": 2, "missing": 3}
	best := s.evalInstall(lang, pr, "", nil, latest)
	for i := range installs {
		if st := s.evalInstall(lang, pr, installs[i].Agent, &installs[i], latest); rank[st.State] < rank[best.State] {
			best = st
		}
	}
	return best, nil
}
