package store

import (
	"context"
	"encoding/json"

	"github.com/howashoji/looptrack/internal/domain"
)

// RepeatEvents はイシューの verify・verify_red・status の記録を古い順に返す（DESIGN.md §9-3-4「同じ失敗の繰り返し」）。
// 判定（domain.RepeatFailures）に要るもの（コマンドの文字列と結果・状態の遷移先）だけを読む。
// どの kind を数えるか・In Review で区切るかは domain の 1 か所で決める（ここでは読み分けない）。
// 読むのは新しい順に domain.MaxRepeatFailThreshold 件までで、古い順に並べ直して返す（上限の理由はその定数の注釈）。
// detail を JSON として読めない記録は飛ばして残りで数える。知らせは助言なので、壊れた記録が 1 件あるだけで
// そのイシューの知らせが以後ずっと「読めなかった」にならないようにする。
func RepeatEvents(ctx context.Context, q execQuerier, issueID int64) ([]domain.RepeatEvent, error) {
	rows, err := q.QueryContext(ctx, `SELECT kind, detail FROM issue_events
 WHERE issue_id = ? AND kind IN ('verify', 'verify_red', 'status')
 ORDER BY at DESC, id DESC
 LIMIT ?`, issueID, domain.MaxRepeatFailThreshold)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RepeatEvent
	for rows.Next() {
		var kind string
		var detail []byte
		if err := rows.Scan(&kind, &detail); err != nil {
			return nil, err
		}
		ev := domain.RepeatEvent{Kind: kind}
		switch {
		case len(detail) == 0: // detail の無い古い記録は、遷移先も結果も無いものとして読む
		case kind == "status":
			var d struct {
				To string `json:"to"`
			}
			if err := json.Unmarshal(detail, &d); err != nil {
				continue
			}
			ev.To = d.To
		default:
			var d VerifyDetail
			if err := json.Unmarshal(detail, &d); err != nil {
				continue
			}
			for _, r := range d.Results {
				ev.Results = append(ev.Results, domain.VerifyRunResult{Command: r.Command, Status: r.Status})
			}
		}
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 { // 新しい順に読んだものを古い順にする
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
