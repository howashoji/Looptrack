package store

import "context"

// PurgeStale は期限切れのセッション・古いログイン試行の記録・使われなくなった MCP 接続の記録を消す。
// 文は 1 つずつ実行し、失敗しても残りの文を続ける。失敗は 1 文ずつ warn に渡す（ログに出すかは呼ぶ側が決める）。
func PurgeStale(ctx context.Context, q execQuerier, warn func(error)) {
	for _, stmt := range []string{
		// 「ログインしたままにする」のセッション（persistent）は無操作では消さず、期限切れだけで消す
		"DELETE FROM web_sessions WHERE expires_at < CURRENT_TIMESTAMP(6) OR (persistent = FALSE AND last_seen_at < CURRENT_TIMESTAMP(6) - INTERVAL 12 HOUR)",
		"DELETE FROM login_attempts WHERE at < CURRENT_TIMESTAMP(6) - INTERVAL 30 DAY",
		"DELETE FROM mcp_connections WHERE last_seen_at < CURRENT_TIMESTAMP(6) - INTERVAL 30 DAY",
	} {
		if _, err := q.ExecContext(ctx, stmt); err != nil {
			warn(err)
		}
	}
}
