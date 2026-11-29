package hookio

import (
	"context"
	"sync"
)

// 内部の失敗で通したことを、hook の判定の記録へ伝える口。
//
// hook の本体は、ファイルを読めない・git やサーバに届かないときも AI の操作を止めずに続ける（fail-open）。
// そのとき本体が error を返すと Run は何も出さないので、知らせや後続の判定まで消える。かといって何もせずに続けると、
// 記録には正常な「該当なし」と同じ pass しか残らず、失敗の回が集計に 1 件も出ない。
// そこで本体は判定をそのまま続け、失敗したことだけを NoteFailure で控える。Run はその回の記録を error にし、
// kind に控えの語を書く。標準出力・終了コード・stderr は変えない。
//
// 止める判定（deny・block・ask）が出た回は、hook が役割を果たしたので記録を変えない（判定の語と kind のまま）。
// 設定が無い（サーバの URL が無い・git のリポジトリでない・ファイルがまだ無い）ことは失敗ではないので控えない。

type failureKey struct{}

type failureNote struct {
	mu   sync.Mutex
	kind string
}

// WithFailureNote は ctx に失敗の控えを載せる。戻りの関数は控えた語（無ければ ""）を返す。
// hook の枠（loop と core の Main）が本体を呼ぶ前に 1 回だけ使い、本体の Result に Failed で写す。
// 本体が並行に動かす部分（合成の hook）も同じ ctx から作った ctx を使うので、同じ控えに残る。
func WithFailureNote(ctx context.Context) (context.Context, func() string) {
	n := &failureNote{}
	return context.WithValue(ctx, failureKey{}, n), func() string {
		n.mu.Lock()
		defer n.mu.Unlock()
		return n.kind
	}
}

// NoteFailure は、本体が内部の失敗で役割の一部か全部を果たせないまま続けることを控える。
// kind は記録の kind に書く語で、**必ずコード中の定数**にする（Result.Kind と同じ。入力から切り出した文字列を入れない）。
// 形は "<hook の略>: <種類>"（例 "remote-sync: fetch_failed"）。最初の 1 つだけを残す。ctx に控えが無ければ何もしない。
func NoteFailure(ctx context.Context, kind string) {
	if ctx == nil || kind == "" {
		return
	}
	n, ok := ctx.Value(failureKey{}).(*failureNote)
	if !ok || n == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.kind == "" {
		n.kind = kind
	}
}

// Failed は r に失敗の語 kind を付けた Result（r.Failure が既にあるか kind が空なら r のまま）。
// 出力には何も足さない（Failure は記録にだけ使う）。
func (r Result) Failed(kind string) Result {
	if r.Failure == "" {
		r.Failure = kind
	}
	return r
}

// failedDecision は、本体が失敗を控えた回の記録の判定の語と kind。止める判定が出た回は変えない。
func failedDecision(decision, kind, failure string) (string, string) {
	if failure == "" {
		return decision, kind
	}
	switch decision {
	case DecisionDeny, DecisionBlock, DecisionAsk:
		return decision, kind
	}
	return DecisionError, failure
}
