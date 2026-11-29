package service

import (
	"context"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// 着手時の赤（DESIGN.md §9-3-4）。記録の検査と保存は RecordVerify と同じ recordVerify を通り、kind と文面だけが違う。

// RecordVerifyRed は「着手時の赤」（変更の前に検証コマンドが失敗したこと）を、コメントと issue_events kind verify_red として
// 1 トランザクションで残す（CLI の looptrack issue verify <ID> --expect-fail と MCP の report_verify の expect_fail。DESIGN.md §9-3-4）。
// 検査と detail の形は RecordVerify と同じ。違いは次の 3 つ:
// ① 失敗（fail か timeout）が 1 行も無ければ 400 verify_red_none_failed（何も記録しない）
// ② 添付は受け取らない（エビデンスの網が読むのは通常の verify の記録だけなので、付けても働かない）
// ③ kind が verify_red なので、直近の verify（LastVerify・require_on_close・require_evidence・next の表示）には混ざらない。
func (s *Service) RecordVerifyRed(ctx context.Context, a Actor, p store.Project, issueID int64, in VerifyInput, lang i18n.Lang) (*VerifyRecord, error) {
	if len(in.Attachments) > 0 {
		return nil, errm(Invalid, "invalid_argument", i18n.M("service.err.invalid.red_attachments"))
	}
	return s.recordVerify(ctx, a, p, issueID, in, lang, true)
}

// verifyRedComment は着手時の赤のコメントの文面（「検証コマンド（着手時の赤）: 2 件中 1 件が失敗（…）」）。
// 通常の verify の記録と見分けられるよう、見出しの注記の先頭に「着手時の赤」を置く。行の形は verifyComment と同じ。
func verifyRedComment(lang i18n.Lang, d store.VerifyDetail) string {
	counts := i18n.T(lang, "service.verify.comment.red_counts", "total", len(d.Results), "failed", redCount(d.Results))
	return verifyCommentWith(lang, d, []string{i18n.T(lang, "service.verify.comment.red")}, counts)
}

// redCount は赤として数える結果（fail と timeout）の件数。
func redCount(results []store.VerifyResult) int {
	n := 0
	for _, r := range results {
		if domain.RedStatus(r.Status) {
			n++
		}
	}
	return n
}
