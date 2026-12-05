package domain

import "strings"

// MCPSessionPrefix は、MCP の接続 ID（Mcp-Session-Id）をセッション ID として使うときに付ける印。
// クライアントが名乗るセッション ID（X-Looptrack-Session。環境変数由来で、同じ AI の会話の間は変わらない）とは
// 種類が違うので、混ぜて比べない（同じ AI が CLI と MCP を併用すると、同じセッションでも値が違うため）。
const MCPSessionPrefix = "mcp-conn:"

// ComparableSessions は 2 つのセッション ID を「同じか違うか」で比べてよいかを返す。
// どちらかが分からない（空）か、種類が違う（片方だけが MCP の接続 ID）なら比べない
// （比べると、見分けられないものを「別のセッション」と決めつけてしまう）。
func ComparableSessions(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.HasPrefix(a, MCPSessionPrefix) == strings.HasPrefix(b, MCPSessionPrefix)
}
