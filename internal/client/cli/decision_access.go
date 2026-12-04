package cli

// hook が判断の依頼の回答と期限切れを受け取る口。要求と応答の形だけを扱い、届け先・種類・ルールの規則はサーバの service にある。
// 注入の文もサーバ（pending の text）が利用者の言語で作る（MCP の応答に添える文と同じ）。

import (
	"net/http"
	"strconv"

	"github.com/howashoji/looptrack/internal/client/api"
)

// DecisionDeliveryItem は届いた依頼 1 件（hook は使わないが、応答の形を示すために残す欄）。
type DecisionDeliveryItem struct {
	ID int64 `json:"id"`
}

// DecisionDelivery は POST …/decisions/deliver の応答（hook が使う欄）。
type DecisionDelivery struct {
	Answers []DecisionDeliveryItem `json:"answers"`
	Expired []DecisionDeliveryItem `json:"expired"`
	Text    string                 `json:"text"`
}

// DecisionDeliver はこのセッションに未届の回答と期限切れを limit 件まで受け取る。サーバは届いた記録を先に付け、
// この要求で記録できたものだけを返すので、受け取ったものは必ず文脈に入れる（2 度目は届かない）。
// 経路の無い古いサーバでは timelineDo と同じく errTimelineUnsupported を返す（呼ぶ側は黙って飛ばす）。
func (m *MemoryAccess) DecisionDeliver(limit int) (*DecisionDelivery, error) {
	path, err := m.ctx.ProjectPath("/decisions/deliver?limit=" + strconv.Itoa(limit))
	if err != nil {
		return nil, err
	}
	var d DecisionDelivery
	if err := m.timelineDo(api.Request{Method: http.MethodPost, Path: path}, &d); err != nil {
		return nil, err
	}
	return &d, nil
}
