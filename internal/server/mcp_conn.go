package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// agentOf は clientInfo.name（または User-Agent）から AI の種類を判定する。
// Claude Code は "claude-code"、Codex は "codex-mcp-client"（rmcp）を名乗る。
// GitHub Copilot: VS Code は productService.nameLong（"Visual Studio Code" / "Visual Studio Code - Insiders" / "Code - OSS"。
// microsoft/vscode の src/vs/workbench/contrib/mcp/common/mcpServerRequestHandler.ts）、Copilot CLI は "github-copilot-developer"
// （github/copilot-cli の issue #432 の保守者のコメント。公式文書には無い）。Copilot CLI 1.0.86 の実物は "copilot-cli" を名乗った
// （2026-09-19 の実測。名前に copilot を含むので copilot と判定する）。VS Code は実物では未確認。
// VS Code の MCP の接続は Copilot のエージェントモード（Chat）が使うので copilot とみなす（Codex・Claude Code の VS Code 拡張は自分の名前を名乗る）。
func agentOf(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "claude-code") || strings.Contains(n, "claude code") || strings.Contains(n, "claude_code"):
		return agentClaudeCode
	case strings.Contains(n, "codex"):
		return agentCodex
	// GitHub Copilot: CLI は "copilot-cli"（1.0.86 の実物）か "github-copilot-developer"（copilot-cli#432）、VS Code は productService.nameLong
	// （"Visual Studio Code"・"Visual Studio Code - Insiders"・ソースからのビルドは "Code - OSS"。mcpServer.ts）。
	case strings.Contains(n, "copilot") || strings.HasPrefix(n, "visual studio code") || strings.HasPrefix(n, "code - oss") || n == "vscode":
		return agentCopilot
	}
	return agentOther
}

// agentLabel は AI の呼び名。製品の名前は訳さず、総称だけを利用者の言語で出す。
func agentLabel(lang i18n.Lang, agent string) string {
	switch agent {
	case agentClaudeCode:
		return "Claude Code"
	case agentCodex:
		return "Codex"
	case agentCopilot:
		return "GitHub Copilot"
	case agentOther:
		return i18n.T(lang, "server.mcp.setup.agent.other")
	}
	return i18n.T(lang, "server.mcp.setup.agent.unknown")
}

// setupMCPLang は setup / prompt の経路の言語。MCP のツールは http.Request を持たないので、
// SDK が渡すヘッダと利用者（分かっていれば）を langFor（lang.go）へ渡す。判定は書き分けない。
// 接続設定がヘッダを持てなくても、利用者の設定があればその言語になる。
func setupMCPLang(extra *mcp.RequestExtra, p *principal) i18n.Lang {
	explicit, accept := "", ""
	if extra != nil && extra.Header != nil {
		explicit, accept = extra.Header.Get(langHeader), extra.Header.Get("Accept-Language")
	}
	return langFor("", explicit, userLang(p), accept)
}

// needsHook は導入済みの判定にフックからの通知を求める AI か（フックの仕組みがある AI）。
// Copilot は .github/hooks/*.json の SessionStart（VS Code・Copilot CLI とも文書で確認。Copilot CLI は実物でも確認済み）で通知する。
func needsHook(agent string) bool {
	return agent == agentClaudeCode || agent == agentCodex || agent == agentCopilot
}

// ---------------------------------------------------------------- 接続の記録

// principalOfContext は MCP の認証（RequireBearerToken）が context に置いた利用者。
func principalOfContext(ctx context.Context) *principal {
	ti := auth.TokenInfoFromContext(ctx)
	if ti == nil {
		return nil
	}
	p, _ := ti.Extra["principal"].(*principal)
	return p
}

func principalOfExtra(extra *mcp.RequestExtra) *principal {
	if extra == nil || extra.TokenInfo == nil {
		return nil
	}
	p, _ := extra.TokenInfo.Extra["principal"].(*principal)
	return p
}

// initializeOf は JSON-RPC の本文（単体・バッチ）から接続の始まりを探す。
// 2026-07-28 より前のプロトコルは initialize の params から、それ以降（SEP-2575）は接続を張らずに
// server/discover を送ってくるので、その params の _meta から同じものを読む
// （新しいプロトコルのクライアントは initialize を送らないため、これを見ないと接続の記録も Mcp-Session-Id も作られない）。
func initializeOf(body []byte) (clientName, clientVersion, protocol string, ok bool) {
	type initParams struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"clientInfo"`
		Meta struct {
			ProtocolVersion string `json:"io.modelcontextprotocol/protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"io.modelcontextprotocol/clientInfo"`
		} `json:"_meta"`
	}
	type msg struct {
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	var msgs []msg
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if json.Unmarshal(trimmed, &msgs) != nil {
			return
		}
	} else {
		var m msg
		if json.Unmarshal(trimmed, &m) != nil {
			return
		}
		msgs = []msg{m}
	}
	for _, m := range msgs {
		if m.Method != "initialize" && m.Method != "server/discover" {
			continue
		}
		var p initParams
		_ = json.Unmarshal(m.Params, &p)
		if m.Method == "server/discover" { // SEP-2575: clientInfo とプロトコルの版は params の _meta に載る
			return p.Meta.ClientInfo.Name, p.Meta.ClientInfo.Version, p.Meta.ProtocolVersion, true
		}
		return p.ClientInfo.Name, p.ClientInfo.Version, p.ProtocolVersion, true
	}
	return
}

// recordMCPConnections は SDK のハンドラの前で接続を記録する（認証の後に置く）。
//   - POST の initialize: 接続 ID を発行して clientInfo を記録し、応答ヘッダ Mcp-Session-Id で渡す
//     （stateless の SDK は ID を発行しない。クライアントは以後の要求にこのヘッダを付ける。SDK はヘッダを無視する）
//   - それ以外の POST: 接続の最終利用時刻を進める
//   - DELETE: 接続の終了を記録して 204（stateless の SDK は 405 を返すため、ここで受ける）
func (s *Server) recordMCPConnections(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set(mcpBaseHeader, s.publicBase(r)+s.cfg.BasePath)
		p := principalOfContext(r.Context())
		if p == nil {
			next.ServeHTTP(w, r)
			return
		}
		sid := strings.TrimSpace(r.Header.Get(mcpSessionHeader))
		switch r.Method {
		case http.MethodDelete:
			if sid != "" {
				if err := store.CloseMCPConnection(r.Context(), s.db, sid, p.User.ID, s.cfg.Now()); err != nil {
					s.cfg.Logger.Warn("mcp connection close", "err", err)
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
		case http.MethodPost:
			body, err := io.ReadAll(io.LimitReader(r.Body, maxMCPPeek+1))
			if err != nil {
				http.Error(w, "failed to read body", http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(body), r.Body))
			if name, version, protocol, ok := initializeOf(body); ok && len(body) <= maxMCPPeek {
				id := make([]byte, 16)
				if _, err := rand.Read(id); err == nil {
					conn := store.MCPConnection{ID: hex.EncodeToString(id), UserID: p.User.ID, TokenID: p.TokenID, ClientName: name,
						ClientVersion: version, Agent: agentOf(name), ProtocolVersion: protocol,
						Project: strings.TrimSpace(r.Header.Get("X-Looptrack-Project")), UserAgent: r.UserAgent()}
					if err := store.InsertMCPConnection(r.Context(), s.db, conn); err != nil {
						s.cfg.Logger.Warn("mcp connection", "err", err)
					} else {
						w.Header().Set(mcpSessionHeader, conn.ID)
					}
				}
			} else if sid != "" {
				if err := store.TouchMCPConnection(r.Context(), s.db, sid, p.User.ID, s.cfg.Now()); err != nil {
					s.cfg.Logger.Warn("mcp connection touch", "err", err)
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// clientJSON は接続してきた AI。Source は判定の根拠（request: 要求の _meta・connection: 接続時の initialize・user-agent・空は不明）。
type clientJSON struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Agent   string `json:"agent"`
	Source  string `json:"source"`
}

// mcpClient は要求の clientInfo（新しいプロトコル）→ 接続の記録（Mcp-Session-Id）→ User-Agent の順に AI を判定する。
func (s *Server) mcpClient(ctx context.Context, extra *mcp.RequestExtra, info *mcp.Implementation, userID int64) clientJSON {
	if info != nil && info.Name != "" {
		return clientJSON{Name: info.Name, Version: info.Version, Agent: agentOf(info.Name), Source: "request"}
	}
	if extra == nil || extra.Header == nil {
		return clientJSON{}
	}
	if sid := strings.TrimSpace(extra.Header.Get(mcpSessionHeader)); sid != "" {
		c, err := store.MCPConnectionByID(ctx, s.db, sid, userID)
		// 名乗り（clientInfo）の無い接続は判定に使わない。SEP-2575 の clientInfo は任意なので、
		// 名前の無い行で User-Agent の判定を潰さないようにする（潰すと Copilot が other に倒れ、
		// 計測を有効にしていない利用者の操作まで付与の対象になる。service.UsageTarget）
		if err == nil && c.ClientName != "" {
			return clientJSON{Name: c.ClientName, Version: c.ClientVersion, Agent: c.Agent, Source: "connection"}
		}
		if !errors.Is(err, store.ErrNotFound) {
			s.cfg.Logger.Warn("mcp connection lookup", "err", err)
		}
	}
	if ua := extra.Header.Get("User-Agent"); ua != "" && agentOf(ua) != agentOther {
		return clientJSON{Name: ua, Agent: agentOf(ua), Source: "user-agent"}
	}
	return clientJSON{}
}
