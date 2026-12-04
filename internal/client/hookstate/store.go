// Package hookstate は、summary の応答から hook が読む写しを手元に置く（作業ツリーをまたいで同じ置き場）。
//
// 置き場は usagesnap.StateDir（資格情報と同じ looptrack の置き場）の下で、鍵は usagesnap.ProjectKey（API の URL と
// プロジェクトの組）。作業ツリーごとに分かれる鮮度ガードの器は使わない（worktree をまたげないため）。
//
//   - project-rules/<鍵>.json: プロジェクト別ルールの「取り消せないコマンド」の写し（{fetched_at, irreversible}）
//   - session-scope/<鍵>/<セッションの器>.json: そのセッションが着手中のイシューと変更範囲の写し（{fetched_at, issues}）
//   - session-scope/<鍵>/changed: 更新時刻だけを使う「着手中のものが変わった」印（セッションを問わない）
//   - session-scope/<鍵>/refresh-failure: 取り直しに最後に失敗した時刻
//   - project-vcs/<鍵>: プロジェクト別ルール vcs.facts の写し（"1" が入・"0" が切）
//
// 書けなくてもエラーにしない（hook を止めない）。読めない・壊れた写しは「写しが無い」と同じに扱う。
package hookstate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
)

const (
	rulesDir    = "project-rules"
	vcsDir      = "project-vcs"
	scopeDir    = "session-scope"
	changedFile = "changed"
	failureFile = "refresh-failure"
	// NoSession は session_id が取れない環境（Codex 等）の器の名前。
	NoSession      = "_nosession"
	staleScopeAge  = 7 * 24 * time.Hour // 鮮度ガードの器と同じ日数
	recentFailure  = 60 * time.Second
	maxScopeKeyLen = 128
)

// Rule は取り消せないコマンドのルールの 1 件（pattern は正規表現。decision は "" か "ask" か "deny"）。
type Rule struct {
	Pattern  string `json:"pattern"`
	Decision string `json:"decision"`
	Message  string `json:"message"`
}

// ChangeScope はイシューの変更範囲（触る・触らない）。
type ChangeScope struct {
	Touch []string `json:"touch"`
	Avoid []string `json:"avoid"`
}

// GatePending は工程の型ごとのゲートが求める人の承認の段をまだ通っていない印（summary の gate_pending）。
type GatePending struct {
	Flow  string `json:"flow"`
	Stage string `json:"stage"`
}

// ScopeIssue は着手中のイシューの 1 件。ChangeScope が nil なら節が無い。GatePending が nil なら承認を待っていない。
type ScopeIssue struct {
	ID          string       `json:"id"`
	ChangeScope *ChangeScope `json:"change_scope"`
	GatePending *GatePending `json:"gate_pending,omitempty"`
}

// Scope はセッションが着手中のイシューの写し。
type Scope struct {
	FetchedAt time.Time    `json:"fetched_at"`
	Issues    []ScopeIssue `json:"issues"`
}

type rulesDoc struct {
	FetchedAt    time.Time `json:"fetched_at"`
	Irreversible []Rule    `json:"irreversible"`
}

// projectKey は置き場の鍵（API の URL かプロジェクトが無ければ ""）。
func projectKey(e env.Env) string {
	base, _ := e.Setting(env.APIURL)
	project, _ := e.Setting(env.Project)
	return usagesnap.ProjectKey(base, project)
}

func rulesFile(e env.Env) string {
	dir, key := usagesnap.StateDir(e), projectKey(e)
	if dir == "" || key == "" {
		return ""
	}
	return filepath.Join(dir, rulesDir, key+".json")
}

func vcsFile(e env.Env) string {
	dir, key := usagesnap.StateDir(e), projectKey(e)
	if dir == "" || key == "" {
		return ""
	}
	return filepath.Join(dir, vcsDir, key)
}

func scopeRoot(e env.Env) string {
	dir, key := usagesnap.StateDir(e), projectKey(e)
	if dir == "" || key == "" {
		return ""
	}
	return filepath.Join(dir, scopeDir, key)
}

func scopeFile(e env.Env, sid string) string {
	root := scopeRoot(e)
	if root == "" {
		return ""
	}
	return filepath.Join(root, ScopeKey(sid)+".json")
}

var scopeUnsafe = regexp.MustCompile(`[^A-Za-z0-9_.-]`)

// ScopeKey は session_id をファイル名・ディレクトリ名にする（パスとして安全な文字だけにする）。
// 鮮度ガード（internal/client/hook/core）の器の名前も同じ規則で作る。
func ScopeKey(sid string) string {
	rs := []rune(scopeUnsafe.ReplaceAllString(sid, "_"))
	if len(rs) > maxScopeKeyLen {
		rs = rs[:maxScopeKeyLen]
	}
	key := strings.Trim(string(rs), ".")
	if key == "" {
		return NoSession
	}
	return key
}

// writeAtomic は同じディレクトリの一時ファイルに書いてから置き換える（失敗は黙って捨てる）。
func writeAtomic(p string, b []byte) {
	if p == "" {
		return
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return
	}
	tmp := f.Name()
	_, werr := f.Write(b)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
	}
}

// SaveFromSummary は summary の応答 doc から写しを書く。
//   - irreversible_commands が配列であればルールの写しを書く（空の配列なら 0 件の写し）。欄が無い古いサーバでは触らない。
//   - vcs.facts の写しを書く。サーバは入のときだけ vcs_facts: true を返すので、欄が無ければ切（経路を持たない古いサーバも切と同じ）。
//   - sid が空でなければ、in_progress のうち own_session が真の項目をそのセッションの写しに書き、7 日より古い写しを消す。
func SaveFromSummary(e env.Env, sid string, doc *jsonorder.Object) {
	if doc == nil {
		return
	}
	now := time.Now().UTC()
	vcs := "0"
	if v, _ := doc.Get("vcs_facts"); v == true {
		vcs = "1"
	}
	writeAtomic(vcsFile(e), []byte(vcs))
	if x, ok := doc.Get("irreversible_commands"); ok {
		if arr, isArr := x.([]any); isArr {
			saveRules(e, now, arr)
		}
	}
	if sid == "" {
		return
	}
	sc, ok := ScopeFromSummary(doc)
	if !ok {
		return
	}
	sc.FetchedAt = now
	p := scopeFile(e, sid)
	if p == "" {
		return
	}
	b, err := json.Marshal(sc)
	if err != nil {
		return
	}
	writeAtomic(p, b)
	pruneScopes(filepath.Dir(p), now)
}

// ScopeFromSummary は summary の応答 doc から、要求のセッションが着手中（own_session）の項目と変更範囲を読む
// （FetchedAt は読んだ時刻）。in_progress が無ければ ok が false。写しを書く SaveFromSummary と、写しを書けなかったときの
// hook の判定が同じ読み方を通る。
func ScopeFromSummary(doc *jsonorder.Object) (Scope, bool) {
	if doc == nil {
		return Scope{}, false
	}
	x, ok := doc.Get("in_progress")
	if !ok {
		return Scope{}, false
	}
	arr, _ := x.([]any)
	sc := Scope{FetchedAt: time.Now().UTC(), Issues: []ScopeIssue{}}
	for _, it := range arr {
		o, _ := it.(*jsonorder.Object)
		if o == nil {
			continue
		}
		if own, _ := get(o, "own_session").(bool); !own {
			continue
		}
		id := jsonorder.Str(get(o, "id"))
		if id == "" {
			continue
		}
		sc.Issues = append(sc.Issues, ScopeIssue{ID: id, ChangeScope: changeScopeOf(get(o, "change_scope")), GatePending: gatePendingOf(get(o, "gate_pending"))})
	}
	return sc, true
}

func get(o *jsonorder.Object, k string) any {
	v, _ := o.Get(k)
	return v
}

func saveRules(e env.Env, now time.Time, arr []any) {
	doc := rulesDoc{FetchedAt: now, Irreversible: []Rule{}}
	for _, it := range arr {
		o, _ := it.(*jsonorder.Object)
		if o == nil {
			continue
		}
		doc.Irreversible = append(doc.Irreversible, Rule{
			Pattern:  jsonorder.Str(get(o, "pattern")),
			Decision: jsonorder.Str(get(o, "decision")),
			Message:  jsonorder.Str(get(o, "message")),
		})
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return
	}
	writeAtomic(rulesFile(e), b)
}

// changeScopeOf は change_scope の値（{touch, avoid} か null）を読む。オブジェクトでなければ nil（節が無い）。
func changeScopeOf(v any) *ChangeScope {
	o, _ := v.(*jsonorder.Object)
	if o == nil {
		return nil
	}
	return &ChangeScope{Touch: strs(get(o, "touch")), Avoid: strs(get(o, "avoid"))}
}

// gatePendingOf は gate_pending の値（{flow, stage} か無し）を読む。段が空なら nil。
func gatePendingOf(v any) *GatePending {
	o, _ := v.(*jsonorder.Object)
	if o == nil {
		return nil
	}
	g := &GatePending{Flow: jsonorder.Str(get(o, "flow")), Stage: jsonorder.Str(get(o, "stage"))}
	if g.Stage == "" {
		return nil
	}
	return g
}

func strs(v any) []string {
	arr, _ := v.([]any)
	out := []string{}
	for _, x := range arr {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// pruneScopes は dir のセッションの写し（*.json）のうち、更新時刻が 7 日より古いものを消す。
func pruneScopes(dir string, now time.Time) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, d := range ents {
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".json") {
			continue
		}
		fi, err := d.Info()
		if err != nil {
			continue
		}
		if now.Sub(fi.ModTime()) > staleScopeAge {
			_ = os.Remove(filepath.Join(dir, d.Name()))
		}
	}
}

// Rules はルールの写し。写しが無い・読めないときは known が false（0 件の写しなら known が true で 0 件）。
func Rules(e env.Env) ([]Rule, bool) {
	p := rulesFile(e)
	if p == "" {
		return nil, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var doc rulesDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, false
	}
	if doc.Irreversible == nil {
		doc.Irreversible = []Rule{}
	}
	return doc.Irreversible, true
}

// VCSFacts はプロジェクト別ルール vcs.facts の写し（入なら true）。写しが無い・読めないときは切と同じ false
// （hook は入と分かっているときだけ `vcs sync` の子を起こす。summary を一度も取れていない端末では何も起こさない）。
func VCSFacts(e env.Env) bool {
	p := vcsFile(e)
	if p == "" {
		return false
	}
	b, err := os.ReadFile(p)
	return err == nil && strings.TrimSpace(string(b)) == "1"
}

// SessionScope はセッション sid の写し。写しが無い・読めないときは ok が false。
func SessionScope(e env.Env, sid string) (Scope, bool) {
	p := scopeFile(e, sid)
	if p == "" {
		return Scope{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Scope{}, false
	}
	var sc Scope
	if err := json.Unmarshal(b, &sc); err != nil {
		return Scope{}, false
	}
	return sc, true
}

// TouchChanged は「着手中のものが変わった」印の更新時刻を今にする（書けなくてもエラーにしない）。
func TouchChanged(e env.Env) {
	root := scopeRoot(e)
	if root == "" {
		return
	}
	p := filepath.Join(root, changedFile)
	writeAtomic(p, nil)
	now := time.Now()
	_ = os.Chtimes(p, now, now)
}

// ScopeMaxAge はセッションの写しの期限（書いてからこれより経てば Stale が true）。Web の画面や別の端末で本文・状態を
// 変えたとき、古い範囲で判定し続ける時間の上限になる。テストが差し替える。
var ScopeMaxAge = 10 * time.Minute

// Stale はセッション sid の写しが無いか、changed の印より古いか同じ時刻か、書いてから ScopeMaxAge より経ったとき true。
func Stale(e env.Env, sid string) bool {
	p := scopeFile(e, sid)
	if p == "" {
		return true
	}
	st, err := os.Stat(p)
	if err != nil {
		return true
	}
	sc, ok := SessionScope(e, sid)
	if !ok {
		return true
	}
	if time.Since(sc.FetchedAt) > ScopeMaxAge {
		return true
	}
	ch, err := os.Stat(filepath.Join(filepath.Dir(p), changedFile))
	if err != nil {
		return false
	}
	// 同じ時刻は古い扱いにする。更新時刻の刻みが粗いファイルシステム（Windows の 15 ms 前後・1 秒の刻みのもの）では、
	// 写しを書いた直後に打った印が写しと同じ時刻になり、Before では古い写しのまま期限（ScopeMaxAge）まで判定してしまう。
	// 取り直した写しが印と同じ刻みに入ったときも古い扱いが続くが、次の取り直しで写しが後の刻みに進むので止まる。
	return !st.ModTime().After(ch.ModTime())
}

// RecordRefreshFailure は取り直しに失敗した時刻 now を書く（書けなくてもエラーにしない）。
func RecordRefreshFailure(e env.Env, now time.Time) {
	root := scopeRoot(e)
	if root == "" {
		return
	}
	writeAtomic(filepath.Join(root, failureFile), []byte(now.UTC().Format(time.RFC3339Nano)))
}

// RecentFailure は、最後の取り直しの失敗が now の直前 60 秒以内のとき true（記録が無い・読めなければ false）。
func RecentFailure(e env.Env, now time.Time) bool {
	root := scopeRoot(e)
	if root == "" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(root, failureFile))
	if err != nil {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
	if err != nil {
		return false
	}
	d := now.Sub(at)
	return d >= 0 && d < recentFailure
}
