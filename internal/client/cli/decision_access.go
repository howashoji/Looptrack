package cli

// hook が判断の依頼の回答と期限切れを受け取る口。要求と応答の形だけを扱い、届け先・種類・ルールの規則はサーバの service にある。
// 注入の文もサーバ（pending の text）が利用者の言語で作る（MCP の応答に添える文と同じ）。

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/howashoji/looptrack/internal/client/api"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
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

// DecisionPromptAnswer は質問のツールで利用者が選んだ答え（選択肢の文字列）を、依頼 id の回答として送る（経路 prompt）。
// 問いの文と複数選択かどうかは判定の材料として添えるだけで、依頼を出したセッションか・回答者本人か・依頼から作った形の問いか・
// 選択肢と同じ文字列かはサーバが見る。セッション ID は要求のヘッダで送る。
func (m *MemoryAccess) DecisionPromptAnswer(id int64, option, question string, multiSelect bool) error {
	return m.decisionPromptAnswer(id, option, question, multiSelect, true)
}

// DecisionPromptCheck は DecisionPromptAnswer と同じ要求を、古いサーバへの送り直しをせずに送る。書き出しの崩れた問い
// （domain.DecisionPromptNearMissIDs）に使う。新しいサーバは問いの形で拒んで正しい書き出しを返し、問いの形を見ない古いサーバに
// 答えだけを送り直すと崩れた問いの答えまで記録されてしまうため。
func (m *MemoryAccess) DecisionPromptCheck(id int64, option, question string, multiSelect bool) error {
	return m.decisionPromptAnswer(id, option, question, multiSelect, false)
}

func (m *MemoryAccess) decisionPromptAnswer(id int64, option, question string, multiSelect, retryOld bool) error {
	path, err := m.ctx.ProjectPath("/decisions/" + strconv.FormatInt(id, 10) + "/prompt-answer")
	if err != nil {
		return err
	}
	body := jsonorder.NewObject().Set("option", option).Set("question", question)
	if multiSelect {
		body.Set("multi_select", true)
	}
	err = m.timelineDo(api.Request{Method: http.MethodPost, Path: path, Body: body}, nil)
	// 問いの文を受けない古いサーバ（2.0.0-rc.3）は知らない欄を 400 invalid_json で拒むので、そのときだけ答えだけで送り直す。
	// 古いサーバは問いの形も複数選択も見ないので、送り直しても今までの判定より緩むことは無い。
	// 新しいサーバは形の正しい本文を invalid_json で拒まないので、ここで判定を飛ばす道にはならない
	var ae *api.Error
	if retryOld && errors.As(err, &ae) && ae.Status == http.StatusBadRequest && ae.Code == "invalid_json" {
		return m.timelineDo(api.Request{Method: http.MethodPost, Path: path, Body: jsonorder.NewObject().Set("option", option)}, nil)
	}
	return err
}

// DecisionPromptPreCheck は質問のツールの問い（問いの文・並べる選択肢の label・複数選択か）を、利用者に見せる前に依頼 id と照合する。
// サーバは経路 prompt の回答と同じ判定を通し、何も記録しない。経路の無い古いサーバでは timelineDo と同じく errTimelineUnsupported を返す
// （照合の要求を回答の経路へ送り直すことはしない。送り直すと見せる前の問いの答えが記録されてしまう）。
func (m *MemoryAccess) DecisionPromptPreCheck(id int64, question string, options []string, multiSelect bool) error {
	path, err := m.ctx.ProjectPath("/decisions/" + strconv.FormatInt(id, 10) + "/prompt-check")
	if err != nil {
		return err
	}
	body := jsonorder.NewObject().Set("question", question)
	if len(options) > 0 {
		body.Set("options", options)
	}
	if multiSelect {
		body.Set("multi_select", true)
	}
	return m.timelineDo(api.Request{Method: http.MethodPost, Path: path, Body: body}, nil)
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
