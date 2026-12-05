package loop

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/agentdirs"
	"github.com/howashoji/looptrack/internal/hookio"
	"github.com/howashoji/looptrack/internal/i18n"
)

// 引き継ぎを「誰が書いたか」の判定（LOOPTRACK_LOOP_HANDOFF_WRITER）。
//
//   - session（既定・file バックエンドのみ）: 引き継ぎの本文に**印が 1 つでもあれば**、
//     **このセッションの印**で判定する。印が 1 つも無いファイルは mtime と同じに扱う（後方互換）。
//   - mtime: 最終更新時刻だけで判定する（以前の挙動）。
//
// 本体の作業ツリーに 1 本だけ置く形にしたので、引き継ぎのファイルは全セッション・全作業ツリーで同じ 1 つになった。
// 最終更新時刻だけで見ると、**ほかのセッションが書いただけで自分のマーカーが「更新済み」として畳まれ**、
// 自分の引き継ぎは黙って書かれないまま終わる。逆に、自分の申し送りを同じディレクトリの別のファイルに書いた
// セッションは「更新していない」と差し戻される。どちらも時刻からは書き手が分からないことが原因なので、
// **本文に書き手の印を入れてもらい、その印で判定する**（印の入った行は skill session-handoff が案内し、
// 作業完了のときと差し戻しのときに hook が実物の行をそのまま示す）。
const (
	writerSession = "session"
	writerMtime   = "mtime"
)

func handoffWriterMode(e *Env) string {
	if trimSpace(e.env("LOOPTRACK_LOOP_HANDOFF_WRITER")) == writerMtime {
		return writerMtime
	}
	return writerSession
}

// writerMark は引き継ぎの本文に入れてもらう、このセッションの印。
func writerMark(sid string) string { return writerMarkPrefix + sid + writerMarkSuffix }

// 印の形（見出しと閉じ）。印は 2 通りある。
//
//	<!-- looptrack:session <ID> -->                      時刻なし（古い形）
//	<!-- looptrack:session <ID> <RFC3339> -->            時刻つき
//
// なぜ時刻が要るか: 引き継ぎは全セッションで同じ 1 ファイルなので、ほかのセッションが追記するだけで
// ファイルの更新時刻は進む。「ファイルが完了より新しい」＋「自分の印がある」の 2 つだけで見ると、
// **一度書いた印が以後ずっと「今回も書いた証拠」として働く**（印自体は時刻を持たないので、いつ書かれたかが分からない）。
// 時刻つきの印なら、その時刻を完了のイベントと比べられる。
//
// **読める側（この判定）を先に入れ、書く側（追記の CLI）を後から時刻つきに切り替える。** 逆順にすると、
// 判定が印の全体の完全一致で見ている間に印の末尾が変わり、**印を書いたセッションが一斉に差し戻される**。
// しかも判定側のテストは自分の形の印しか与えないので、**テストは緑のまま**その状態になる。
//
// writerMarkPrefix は「どのセッションの印かを問わず、印が入っているか」を見るのにも使う。
//
// **この 2 つが、印の形の唯一の定義。** 書く側（handoff append / compact --drop-marks）も、
// 自分で同じ文字列を持たずにここを参照する（2 か所に置くと、片方を変えただけで判定が黙って外れる）。
// 重複が戻っていないことは TestWriterMarkLiteralDefinedOnce が原本を走査して確かめる。
const (
	writerMarkPrefix = "<!-- looptrack:session "
	writerMarkSuffix = " -->"
)

// writerMarkAt は時刻つきの印（新しい形）。書く側を切り替えるときに使う。
//
// 形を 1 か所に集めておく（書く側と読む側が別々に形を持つと、片方を変えただけで判定が黙って外れる）。
func writerMarkAt(sid string, t time.Time) string {
	return writerMarkPrefix + sid + " " + t.Format(time.RFC3339) + writerMarkSuffix
}

// writerMarkTimes は本文にある、このセッションの印を読む。
//
// 返すのは、時刻つきの印の時刻（複数可）と、時刻の無い印があったか。
// 時刻として読めない中身（知らない形）は印として数えない。
func writerMarkTimes(text, sid string) ([]time.Time, bool) {
	var times []time.Time
	timeless := false
	head := writerMarkPrefix + sid
	for i := 0; ; {
		j := strings.Index(text[i:], head)
		if j < 0 {
			return times, timeless
		}
		i += j + len(head)
		// ID の直後は必ず空白（別のセッションの ID の先頭一致を弾く。`<ID>` と `<ID>-2` は別物）
		if i >= len(text) || text[i] != ' ' {
			continue
		}
		line := text[i:]
		if nl := strings.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl]
		}
		k := strings.Index(line, writerMarkSuffix)
		if k < 0 {
			continue // 同じ行で閉じていないものは印ではない
		}
		switch mid := trimSpace(line[:k]); {
		case mid == "":
			timeless = true
		default:
			if ts, err := time.Parse(time.RFC3339, mid); err == nil {
				times = append(times, ts)
			}
		}
	}
}

// handoffHasAnyWriterMark は引き継ぎのファイルに（どのセッションのものでもよいので）印が入っているかを返す。
//
// 印を知らない既存のプロジェクトの引き継ぎには 1 つも入っていないので、そこでは厳密な判定に切り替えない
// （切り替えると、配布物を更新しただけで、普通に更新しても差し戻されるようになる）。
// 印を使い始めたプロジェクト（＝誰かが 1 度でも印を書いたファイル）だけが厳密になる。
func handoffHasAnyWriterMark(ev hookio.Event, e *Env) bool {
	t, err := readText(handoffFile(ev, e))
	return err == nil && strings.Contains(t, writerMarkPrefix)
}

// freshByWriterMark は「このセッションが今回の完了より後に書いたか」で鮮度を判定する。
//
// 見るのは引き継ぎのファイルと、同じディレクトリのほかの記憶（*.md）。判定は印の形で分かれる。
//
//   - 時刻つきの印: その**印の時刻**が完了のイベントより後なら「更新済み」。ほかのセッションの追記で
//     ファイルの更新時刻だけが進んでも、過去に書いた自分の印は通らない。
//     比べる相手は**秒に丸めた**完了の時刻。印は RFC3339（秒まで）なので、完了と同じ秒に書いた印は
//     切り捨てで完了より前に見える。丸めずに比べると、**完了の直後に書いたセッションだけが差し戻される**
//     （再現しにくく、原因も見えない）。
//   - 時刻の無い印（古い形）: 従来どおり、**ファイルの更新時刻**が完了より後なら「更新済み」
//     （印がいつ書かれたかは分からないので、これ以上は言えない。後方互換のために残す）。
//
// どちらの印も無い・印はあるが完了より古いときは「古い」。
func freshByWriterMark(ev hookio.Event, e *Env, lang i18n.Lang, sid string, pendMT time.Time) (bool, string) {
	h := handoffFile(ev, e)
	cands := []string{h}
	for _, p := range globMD(memoriesDir(ev, e, "")) {
		if realpath(p) != realpath(h) {
			cands = append(cands, p)
		}
	}
	for _, p := range cands {
		st, err := os.Stat(p)
		// 印は本文にあるので、ファイルが完了より古ければ印も古い（書けば更新時刻は必ず進む）
		if err != nil || !st.Mode().IsRegular() || st.ModTime().Before(pendMT) {
			continue
		}
		t, err := readText(p)
		if err != nil {
			continue
		}
		times, timeless := writerMarkTimes(t, sid)
		fresh := timeless
		// 印は秒までなので、完了の時刻も秒に丸めて比べる（同じ秒の書き込みを落とさない）
		pendSec := pendMT.Truncate(time.Second)
		for _, ts := range times {
			if !ts.Before(pendSec) {
				fresh = true
			}
		}
		if !fresh {
			continue
		}
		return true, i18n.T(lang, "loop.handoff.where.mark", "path", p, "time", st.ModTime().Local().Format("2006-01-02 15:04:05"))
	}
	return false, i18n.T(lang, "loop.handoff.where.nomark", "path", h, "mark", writerMark(sid))
}

// handoffTargets は鮮度の判定で見るファイル（先頭が代表。どれも無いときはこれを「ありません」と出す）。
//
//   - file: handoffFile（本体の作業ツリーで解決済み）の 1 つ。
//   - auto-memory: LOOPTRACK_LOOP_HANDOFF_MEMORY_DIR があればその 1 つ。無ければ**本体のルート**と**いまのルート**の 2 つ。
//     記憶の置き場は AI が自分の作業ディレクトリから決めるので、作業ツリーの中では別の MEMORY.md に書かれる。
//     本体だけを見ると「書いたのに差し戻す」ことになる。
func handoffTargets(ev hookio.Event, e *Env, backend, r string) []string {
	if backend != "auto-memory" {
		return []string{handoffFile(ev, e)}
	}
	if mem := e.env("LOOPTRACK_LOOP_HANDOFF_MEMORY_DIR"); mem != "" {
		return []string{filepath.Join(e.abs(mem), "MEMORY.md")}
	}
	home := e.env("HOME")
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	projects := agentdirs.ClaudeProjectsDir(e.env, home)
	if projects == "" { // HOME も CLAUDE_CONFIG_DIR も決められない環境。以前と同じく相対の形にする（実在しないので「ありません」と出る）
		projects = filepath.Join(agentdirs.ClaudeDirName, "projects")
	}
	var out []string
	seen := map[string]bool{}
	for _, d := range []string{memoriesRoot(ev, e), r} {
		p := filepath.Join(projects, agentdirs.ClaudeSlug(realpath(d)), "memory", "MEMORY.md")
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}
