package hookio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// HookLogEnv は hook の判定の記録の範囲を決める環境変数。
//
// 既定（未設定・"0" と "1" 以外の値）は、止めた・確かめた・差し戻した判定と内部の失敗（deny・ask・block・error・
// timeout・panic）だけを記録する。"1" なら pass などを含むすべての判定を、"0" なら何も記録しない（ファイルも作らない）。
// pass を既定で外すのは、記録が 1 世代しか回らず、pass の行が止めた判定の行を早く押し出すため。
// 誤検知かどうかは、記録のセッション ID を手がかりに会話の記録と突き合わせて判断する。
const HookLogEnv = "LOOPTRACK_LOOP_HOOK_LOG"

// HookLogMode は記録の範囲（HookLogEnv の値から ParseArgs が決める）。ゼロ値は記録しない
// （ParseArgs を通さずに RunOptions を組んだ呼び出しが、黙って書き始めないようにする）。
type HookLogMode int

const (
	HookLogOff      HookLogMode = iota // 何も記録しない（HookLogEnv=0）
	HookLogFailures                    // 既定。defaultLogged の判定だけを記録する
	HookLogAll                         // すべての判定を記録する（HookLogEnv=1）
)

// hookLogModeOf は HookLogEnv の値の読み方（"1" と "0" だけを特別に読み、ほかは未設定と同じ既定）。
func hookLogModeOf(v string) HookLogMode {
	switch v {
	case "1":
		return HookLogAll
	case "0":
		return HookLogOff
	}
	return HookLogFailures
}

// HookLogMax は記録のファイルの上限（バイト）。超えたら 1 世代だけ <名前>.1 へ回す（前の .1 は消える）。
const HookLogMax = 1 << 20

// ErrorLogPath は、内部の失敗（error）と時間切れ（timeout）の判定を書く記録のパス（main の記録 path の隣）。
// サーバやリモートに届かない状態が続くと同じ error の行が積み重なる。同じファイルに書くと、上限（HookLogMax）で
// 古い deny と ask の行を先に押し出してしまうため、別のファイルにして、それぞれが同じ上限と 1 世代で回る。
// 名前は main の名前から決める（hook-log.jsonl → hook-log-errors.jsonl。.jsonl が無ければ -errors を後ろに付ける）。
func ErrorLogPath(path string) string {
	if path == "" {
		return ""
	}
	if base, ok := strings.CutSuffix(path, ".jsonl"); ok {
		return base + "-errors.jsonl"
	}
	return path + "-errors"
}

// separateLogged は decision を main の記録でなく ErrorLogPath のほうへ書く判定か（panic は main のまま）。
func separateLogged(decision string) bool {
	return decision == DecisionError || decision == DecisionTimeout
}

// 判定の語（記録の decision）。Render が実際に出す形（Normalize の後）から決める。
const (
	DecisionDeny    = "deny"
	DecisionBlock   = "block"
	DecisionAsk     = "ask"
	DecisionUpdate  = "update"
	DecisionContext = "context"
	DecisionSystem  = "system"
	DecisionPass    = "pass"
	DecisionError   = "error"
	DecisionTimeout = "timeout"
	DecisionPanic   = "panic"
)

// defaultLogged は既定（HookLogFailures）で記録する判定の語。panic は内部の失敗なので error と同じ側に置く。
// update・context・system・pass は止めも差し戻しもしない出力なので、HookLogAll のときだけ記録する。
var defaultLogged = map[string]bool{
	DecisionDeny: true, DecisionAsk: true, DecisionBlock: true,
	DecisionError: true, DecisionTimeout: true, DecisionPanic: true,
}

// logged は mode のときに decision を記録するか。
func (m HookLogMode) logged(decision string) bool {
	switch m {
	case HookLogAll:
		return true
	case HookLogFailures:
		return defaultLogged[decision]
	}
	return false
}

// logRecord は記録の 1 行。
//
// **コマンドの文字列・プロンプトの本文・理由の文面・パスは入れない**（秘密が混ざらないようにするため）。
// kind は hook がコード中の定数から選んだ語（Result.Kind）だけで、入力から切り出した文字列は入らない。
// session・subagent・event は入力から来るので、記号を落として長さを切る（logID）。
type logRecord struct {
	TS       string `json:"ts"`
	Hook     string `json:"hook"`
	Event    string `json:"event"`
	Decision string `json:"decision"`
	Session  string `json:"session,omitempty"`
	Subagent string `json:"subagent,omitempty"`
	Kind     string `json:"kind,omitempty"`
}

var logIDDrop = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

// logID は入力から来た識別子を記録に書ける形にする（英数字と _ . - だけ・64 文字まで）。
// セッション ID は UUID の形なので、ふつうはそのまま残る。
func logID(s string) string {
	s = logIDDrop.ReplaceAllString(s, "")
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// decisionOf は、Render が実際に出す形（Normalize の後）の判定の語。
func decisionOf(n Result) string {
	switch {
	case n.Deny != "":
		return DecisionDeny
	case n.Block != "":
		return DecisionBlock
	case n.Ask != "":
		return DecisionAsk
	case n.UpdatedInput != "":
		return DecisionUpdate
	case n.Context != "":
		return DecisionContext
	case n.SystemMessage != "":
		return DecisionSystem
	}
	return DecisionPass
}

// hookLog は Run の 1 回分の記録（Run の最後に 1 行だけ書く）。
type hookLog struct {
	opts     RunOptions
	ev       Event
	parsed   bool
	decision string
	kind     string
}

// write は記録を 1 行追記する。記録の範囲の外・判定が決まっていない・置き場が分からないときは何もしない。
// 書き込みの失敗（ディレクトリを作れない・開けない・回せない）は捨てる（fail-open。hook の出力と終了コードは変えない）。
func (l *hookLog) write() {
	defer func() { _ = recover() }() // 記録の失敗で hook の終了コードを変えない
	o := l.opts
	if l.decision == "" || !o.HookLog.logged(l.decision) || o.LogPath == nil {
		return
	}
	ev := l.ev
	if !l.parsed {
		ev = FromMap(map[string]any{}, o.Parse) // 入力が読めなかったとき。置き場の解決（作業ディレクトリ）にだけ使う
	}
	path := o.LogPath(ev)
	if path == "" {
		return
	}
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	event := string(ev.Name)
	if ev.Name == Other || ev.Name == "" {
		event = logID(ev.RawName)
	}
	if !l.parsed {
		event = logID(o.Parse.Event)
	}
	rec := logRecord{
		TS:       now().Format(time.RFC3339),
		Hook:     logID(o.HookName),
		Event:    event,
		Decision: l.decision,
		Kind:     l.kind,
	}
	if l.parsed {
		rec.Session = logID(ev.SessionID)
		rec.Subagent = logID(ev.SubagentID)
	}
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	if separateLogged(l.decision) {
		path = ErrorLogPath(path)
	}
	appendLog(path, append(b, '\n'))
}

// appendLog は path に line を追記する。追記すると HookLogMax を超えるなら、先に path を path.1 へ回す（1 世代だけ）。
// 回せなかったときは追記しない（回せないまま追記すると、本体が上限を越えて大きくなり続ける）。
// 並行する hook が同じ瞬間に上限を越えると、後の hook が回したばかりの path.1 を消して 1 世代を失うことがある。
// 診断用の記録で hook の判定には響かないので、ロックを足さずに許している。
func appendLog(path string, line []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	if fi, err := os.Stat(path); err == nil && fi.Size()+int64(len(line)) > HookLogMax {
		_ = os.Remove(path + ".1") // Windows の Rename は上書きしない
		if err := os.Rename(path, path+".1"); err != nil {
			return
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(line)
	_ = f.Close()
}
