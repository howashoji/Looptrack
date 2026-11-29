package service

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/domain"
	"github.com/howashoji/looptrack/internal/i18n"
)

// 連続失敗の回数を読めなかったときも、確定済みの verify の記録をエラーにせず、読めなかったことを知らせにする。
func TestRepeatNoticeUnreadable(t *testing.T) {
	e := newAttachEnv(t)
	it := e.redIssue(e.demo, "task", redBody)
	// 対照: 読めるときは 3 回目で回数の知らせになる（読めなかった文ではない）
	var last *VerifyRecord
	for i := 0; i < 3; i++ {
		rec, err := e.s.RecordVerify(e.ctx, e.editor, e.demo, it.Row.ID, e.verifyIn(e.demo, it, "ok", "fail"), i18n.JA)
		if err != nil {
			t.Fatal(err)
		}
		last = rec
	}
	if !strings.Contains(last.RepeatNotice, "- `make b`: 3 回続けて失敗") || strings.Contains(last.RepeatNotice, "読めませんでした") {
		t.Fatalf("前提が崩れています（読めるときの知らせ）:\n%s", last.RepeatNotice)
	}
	// 起きる側: DB を閉じて読む関数を失敗させる。空ではなく、読めなかったことを伝える文を返す
	if err := e.app.Close(); err != nil {
		t.Fatal(err)
	}
	got := e.s.repeatNotice(e.ctx, i18n.JA, nil, it.Row.ID, it.Item.ID, false)
	if got != it.Item.ID+" の検証コマンドの連続失敗の回数を読めませんでした（verify の記録は残っています）。同じ失敗が続いていないかを確かめてください。" {
		t.Errorf("読めなかったときの知らせ: %q", got)
	}
	if en := e.s.repeatNotice(e.ctx, i18n.EN, nil, it.Row.ID, it.Item.ID, false); !strings.HasPrefix(en, "Could not read how many times in a row") {
		t.Errorf("英語: %q", en)
	}
	// 赤の記録には読まずに何も付けない
	if r := e.s.repeatNotice(e.ctx, i18n.JA, nil, it.Row.ID, it.Item.ID, true); r != "" {
		t.Errorf("赤に付いた: %q", r)
	}
}

// 形の合わない detail（JSON としては正しいが読めない）の古い記録が 1 件あっても、飛ばして残りで数える。
// MySQL の JSON 列は壊れた JSON を受け付けないので、形の合わない JSON で「読めない記録」を作る。
func TestRepeatNoticeSkipsUnreadableRecord(t *testing.T) {
	e := newAttachEnv(t)
	it := e.redIssue(e.demo, "task", redBody)
	for _, det := range []string{`{"results":"壊れた記録"}`, `{"to":5}`} {
		kind := "verify"
		if det == `{"to":5}` {
			kind = "status"
		}
		if _, err := e.admin.ExecContext(e.ctx, `INSERT INTO issue_events (project_id, issue_id, kind, via, detail) VALUES (?, ?, ?, 'cli', ?)`,
			e.demo.ID, it.Row.ID, kind, det); err != nil {
			t.Fatal(err)
		}
	}
	var notices []string
	for i := 0; i < 3; i++ {
		rec, err := e.s.RecordVerify(e.ctx, e.editor, e.demo, it.Row.ID, e.verifyIn(e.demo, it, "ok", "fail"), i18n.JA)
		if err != nil {
			t.Fatal(err)
		}
		notices = append(notices, rec.RepeatNotice)
	}
	// 起きない側: 2 回目までは知らせも「読めなかった」も出ない。起きる側: 3 回目で回数の知らせ
	if notices[0] != "" || notices[1] != "" {
		t.Errorf("2 回目までに出た: %q", notices[:2])
	}
	if !strings.Contains(notices[2], "- `make b`: 3 回続けて失敗") || strings.Contains(notices[2], "読めませんでした") {
		t.Errorf("壊れた記録の後の 3 回目:\n%s", notices[2])
	}
}

// repeatFailInsert は kind verify の記録を直接まとめて入れる（statuses は古い順。make a は ok、make b がその値）。
// at は base から 1 件ごとに 1 秒ずつ進める。sameAt なら全部を同じ時刻にして、並びを id だけで決めさせる。
func (e *attachEnv) repeatFailInsert(it *Issue, base time.Time, sameAt bool, statuses ...string) {
	e.t.Helper()
	var q strings.Builder
	q.WriteString("INSERT INTO issue_events (project_id, issue_id, at, kind, via, detail) VALUES ")
	args := []any{}
	for i, st := range statuses {
		if i > 0 {
			q.WriteString(", ")
		}
		q.WriteString("(?, ?, ?, 'verify', 'cli', ?)")
		at := base.Add(time.Duration(i) * time.Second)
		if sameAt {
			at = base
		}
		args = append(args, e.demo.ID, it.Row.ID, at,
			fmt.Sprintf(`{"body_sha256":"x","ok":false,"passed":1,"failed":1,"results":[{"command":"make a","status":"ok"},{"command":"make b","status":%q}]}`, st))
	}
	if _, err := e.admin.ExecContext(e.ctx, q.String(), args...); err != nil {
		e.t.Fatal(err)
	}
}

// 読む記録は新しい側の 200 件だけで、古い順に並べ直して数える（store.RepeatEvents の LIMIT と並べ直し）。
func TestRepeatNoticeReadsNewest200InOrder(t *testing.T) {
	e := newAttachEnv(t)
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	// 上限: 201 件の失敗。新しい側の 200 件だけを数えるので 200 回（全部を読むと 201 回）
	many := e.redIssue(e.demo, "task", redBody)
	fails := make([]string, domain.MaxRepeatFailThreshold+1)
	for i := range fails {
		fails[i] = "fail"
	}
	e.repeatFailInsert(many, base, false, fails...)
	if n := e.s.repeatNotice(e.ctx, i18n.JA, nil, many.Row.ID, many.Item.ID, false); !strings.Contains(n, "- `make b`: 200 回続けて失敗") {
		t.Errorf("201 件の失敗:\n%s", n)
	}
	// 上限の逆の形: 古い側の 1 件だけが ok で、新しい側の 200 件が失敗。どちらの読み方でも 200 回（対照）
	okFirst := e.redIssue(e.demo, "task", redBody)
	fails[0] = "ok"
	e.repeatFailInsert(okFirst, base, false, fails...)
	if n := e.s.repeatNotice(e.ctx, i18n.JA, nil, okFirst.Row.ID, okFirst.Item.ID, false); !strings.Contains(n, "- `make b`: 200 回続けて失敗") {
		t.Errorf("古い側が ok:\n%s", n)
	}
	// 並べ直しと同じ時刻の並び: 失敗・失敗・ok・失敗 を同じ時刻で入れる（並びは id だけで決まる）。
	// 古い順なら最後の ok の後の 1 回、新しい順のままなら 2 回になる。しきい値 1 で回数を見る
	order := e.redIssue(e.demo, "task", redBody)
	e.repeatFailInsert(order, base, true, "fail", "fail", "ok", "fail")
	one := e.withRules(e.demo, `{"verify":{"require_evidence":false,"repeat_fail_threshold":1}}`)
	rules, err := rulesOf(one)
	if err != nil {
		t.Fatal(err)
	}
	if n := e.s.repeatNotice(e.ctx, i18n.JA, rules, order.Row.ID, order.Item.ID, false); !strings.Contains(n, "- `make b`: 1 回続けて失敗") {
		t.Errorf("失敗・失敗・ok・失敗:\n%s", n)
	}
}
