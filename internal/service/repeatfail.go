package service

import (
	"context"
	"strings"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 同じ検証コマンドの連続失敗の知らせ（DESIGN.md §9-3-4「同じ失敗の繰り返し」）。
// 判定は domain.RepeatFailures の 1 か所で、REST・MCP・CLI はどれも RecordVerify の戻り（VerifyRecord.RepeatNotice）を載せるだけ。
// 拒否はしない（記録は残り、Done の判定も変えない）。しきい値に達していなければ空で、応答はこれまでと同じ。

// repeatNotice は、いま記録した verify（記録の確定の後に読む）で連続失敗がしきい値以上になったコマンドの知らせを返す。
// 着手時の赤の記録（red）には付けない。lang は応答の言語。
// 記録を読めなかったときは、確定済みの verify をエラーにせず、回数を読めなかったことを知らせにする（黙って空にしない）。
func (s *Service) repeatNotice(ctx context.Context, lang i18n.Lang, rules *domain.Rules, issueID int64, displayID string, red bool) string {
	if red {
		return ""
	}
	events, err := store.RepeatEvents(ctx, s.DB, issueID)
	if err != nil {
		return i18n.T(lang, "service.verify.repeat.unreadable", "id", displayID)
	}
	return repeatNoticeText(lang, displayID, domain.RepeatFailures(events, rules.RepeatFailThreshold()))
}

// repeatNoticeText は知らせの文面（しきい値に達したコマンドが無ければ空）。
func repeatNoticeText(lang i18n.Lang, displayID string, hits []domain.RepeatFailure) string {
	if len(hits) == 0 {
		return ""
	}
	lines := []string{i18n.T(lang, "service.verify.repeat.head", "id", displayID)}
	for _, h := range hits {
		lines = append(lines, i18n.T(lang, "service.verify.repeat.line", "command", inlineCode(h.Command), "count", h.Count))
	}
	lines = append(lines, i18n.T(lang, "service.verify.repeat.next", "id", displayID))
	return strings.Join(lines, "\n")
}
