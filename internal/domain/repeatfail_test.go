package domain

import (
	"reflect"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/i18n"
)

// 同じ検証コマンドの連続失敗（DESIGN.md §9-3-4「同じ失敗の繰り返し」）の判定。
// どのケースも、条件を 1 つ外すと結果が変わる組み立てにしてある（kind の区別・ok での戻し・In Review での戻し・しきい値の境目）。

func repeatFailRun(statuses ...string) RepeatEvent {
	cmds := []string{"go test ./...", "make lint"}
	e := RepeatEvent{Kind: "verify"}
	for i, s := range statuses {
		e.Results = append(e.Results, VerifyRunResult{Command: cmds[i], Status: s})
	}
	return e
}

func repeatFailRed(statuses ...string) RepeatEvent {
	e := repeatFailRun(statuses...)
	e.Kind = "verify_red"
	return e
}

func repeatFailStatus(to string) RepeatEvent { return RepeatEvent{Kind: "status", To: to} }

// xx は同じコマンド x が 2 行ある通常の記録。
func repeatFailDup(a, b string) RepeatEvent {
	return RepeatEvent{Kind: "verify", Results: []VerifyRunResult{{Command: "x", Status: a}, {Command: "x", Status: b}}}
}

func repeatFailX(n int) []RepeatFailure { return []RepeatFailure{{Command: "x", Count: n}} }

func TestRepeatFailures(t *testing.T) {
	lint := func(n int) []RepeatFailure { return []RepeatFailure{{Command: "make lint", Count: n}} }
	cases := []struct {
		name      string
		events    []RepeatEvent
		threshold int
		want      []RepeatFailure
	}{
		// しきい値の境目: 2 回は出ず、3 回で出る（>= を > にすると 3 回が落ち、しきい値を 2 と取り違えると 2 回が落ちる）
		{"2 回はしきい値 3 に届かない", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail")}, 3, nil},
		{"3 回で出る", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail")}, 3, lint(3)},
		{"しきい値 2 なら 2 回で出る", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail")}, 2, lint(2)},
		{"timeout も失敗として数える", []RepeatEvent{repeatFailRun("ok", "timeout"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "timeout")}, 3, lint(3)},
		// kind の区別: 赤を数えると 3 回になって出る
		{"着手時の赤は数えない", []RepeatEvent{repeatFailRed("ok", "fail"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail")}, 3, nil},
		{"赤を何回挟んでも連続は切れない", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailRed("ok", "ok"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail")}, 3, lint(3)},
		// ok での戻し: 戻さないと 3 回になって出る
		{"ok が挟まると戻る", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailRun("ok", "ok"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail")}, 3, nil},
		{"skipped は切らず数えない", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailRun("ok", "skipped"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail")}, 3, lint(3)},
		{"skipped だけでは増えない", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailRun("ok", "skipped"), repeatFailRun("ok", "fail")}, 3, nil},
		// In Review での戻し: 戻さないと 3 回になって出る。ほかの状態への遷移では戻さない
		{"In Review で戻る", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailStatus("In Review"), repeatFailStatus("In Progress"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail")}, 3, nil},
		{"In Review 以外の遷移では戻らない", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailStatus("In Progress"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail")}, 3, lint(3)},
		// いま記録した verify で失敗したコマンドだけを並べる
		{"いまの記録で通ったコマンドは出さない", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "ok")}, 3, nil},
		{"当たったコマンドを全部並べる", []RepeatEvent{repeatFailRun("fail", "fail"), repeatFailRun("timeout", "fail"), repeatFailRun("fail", "fail")}, 3,
			[]RepeatFailure{{Command: "go test ./...", Count: 3}, {Command: "make lint", Count: 3}}},
		{"最後が赤ならその前の通常の記録で判定する", []RepeatEvent{repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail"), repeatFailRun("ok", "fail"), repeatFailRed("ok", "fail")}, 3, lint(3)},
		{"記録が無い", nil, 3, nil},
		// 同じ記録に同じコマンドが 2 行: 失敗が 1 行でもあれば失敗、行の並び順には依らない。失敗が無く ok があれば戻る
		{"x:ok と x:fail の並びは失敗", []RepeatEvent{repeatFailDup("ok", "fail"), repeatFailDup("ok", "fail"), repeatFailDup("ok", "fail")}, 3, repeatFailX(3)},
		{"x:fail と x:ok の並びも失敗", []RepeatEvent{repeatFailDup("fail", "ok"), repeatFailDup("fail", "ok"), repeatFailDup("fail", "ok")}, 3, repeatFailX(3)},
		{"x:ok と x:ok は戻る", []RepeatEvent{repeatFailDup("fail", "fail"), repeatFailDup("fail", "fail"), repeatFailDup("ok", "ok"), repeatFailDup("ok", "fail")}, 3, nil},
		{"x:skipped と x:skipped は切らない", []RepeatEvent{repeatFailDup("fail", "fail"), repeatFailDup("skipped", "skipped"), repeatFailDup("fail", "ok"), repeatFailDup("ok", "timeout")}, 3, repeatFailX(3)},
	}
	for _, c := range cases {
		if got := RepeatFailures(c.events, c.threshold); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestParseRulesRepeatFailThreshold(t *testing.T) {
	// 起きる側: 1 未満と整数でない値は拒否する
	for _, raw := range []string{`{"verify":{"repeat_fail_threshold":0}}`, `{"verify":{"repeat_fail_threshold":-1}}`,
		`{"verify":{"repeat_fail_threshold":2.5}}`, `{"verify":{"repeat_fail_threshold":"3"}}`, `{"verify":{"repeat_fail_threshold":201}}`} {
		if _, err := ParseRules([]byte(raw)); err == nil {
			t.Errorf("通った: %s", raw)
		} else if raw == `{"verify":{"repeat_fail_threshold":0}}` && !strings.Contains(i18n.Text(i18n.JA, err), "verify.repeat_fail_threshold は 1 以上の整数にしてください") {
			t.Errorf("文面: %v", i18n.Text(i18n.JA, err))
		} else if raw == `{"verify":{"repeat_fail_threshold":201}}` && !strings.Contains(i18n.Text(i18n.JA, err), "verify.repeat_fail_threshold は 200 以下の整数にしてください") {
			t.Errorf("上限の文面: %v", i18n.Text(i18n.JA, err))
		}
	}
	// 起きない側: 1 以上の整数は通り、その値になる。省略・ルールなしは既定の 3
	r, err := ParseRules([]byte(`{"verify":{"repeat_fail_threshold":1}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.RepeatFailThreshold(); got != 1 {
		t.Errorf("1 を設定: %d", got)
	}
	if r, err := ParseRules([]byte(`{"verify":{"repeat_fail_threshold":200}}`)); err != nil || r.RepeatFailThreshold() != MaxRepeatFailThreshold || MaxRepeatFailThreshold != 200 {
		t.Errorf("上限ちょうどの 200: %v", err)
	}
	r, err = ParseRules([]byte(`{"verify":{"require_on_close":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	var none *Rules
	if r.RepeatFailThreshold() != DefaultRepeatFailThreshold || none.RepeatFailThreshold() != DefaultRepeatFailThreshold || DefaultRepeatFailThreshold != 3 {
		t.Errorf("既定: %d %d", r.RepeatFailThreshold(), none.RepeatFailThreshold())
	}
}
