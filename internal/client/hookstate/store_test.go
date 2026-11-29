package hookstate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
)

// testEnv は一時ディレクトリだけを置き場にする環境（実際の状態の置き場に書かない）。
func testEnv(t *testing.T, project string) env.Env {
	t.Helper()
	home := t.TempDir()
	return env.FromMap(map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, "cfg"), "APPDATA": filepath.Join(home, "appdata"),
		"LOOPTRACK_API_URL": "https://issues.example.invalid/lt", "LOOPTRACK_PROJECT": project,
	})
}

// withProject は e の置き場のまま、プロジェクトだけを替えた環境。
func withProject(e env.Env, project string) env.Env {
	return env.Overlay(e, map[string]string{"LOOPTRACK_PROJECT": project})
}

func doc(t *testing.T, s string) *jsonorder.Object {
	t.Helper()
	o, err := jsonorder.DecodeObject([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return o
}

const fullSummary = `{
 "in_progress": [
  {"id": "DEMO-0001", "own_session": true, "change_scope": {"touch": ["internal/domain/**"], "avoid": ["internal/store/migrations/**"]}},
  {"id": "DEMO-0002", "own_session": true},
  {"id": "DEMO-0003", "own_session": true, "change_scope": null},
  {"id": "DEMO-0004", "other_session": true, "change_scope": {"touch": ["x/**"], "avoid": []}},
  {"id": "DEMO-0005"}
 ],
 "irreversible_commands": [
  {"pattern": "^deploy/deploy\\.sh\\b", "decision": "deny", "message": "本番に出ます"},
  {"pattern": "^gh release create\\b", "decision": "", "message": ""}
 ]
}`

func key(e env.Env) string {
	base, _ := e.Setting(env.APIURL)
	project, _ := e.Setting(env.Project)
	return usagesnap.ProjectKey(base, project)
}

// TestPlacementUnderStateDir は、写しが usagesnap.StateDir の下の決まった名前に置かれること。
func TestPlacementUnderStateDir(t *testing.T) {
	e := testEnv(t, "demo")
	dir := usagesnap.StateDir(e)
	if dir == "" || !strings.HasPrefix(dir, e.Get("HOME")) {
		t.Fatalf("置き場が一時ディレクトリの中にありません（前提が崩れています）: %q", dir)
	}
	k := key(e)
	if k == "" {
		t.Fatal("鍵が解けません（前提が崩れています）")
	}
	SaveFromSummary(e, "sess/1:a", doc(t, fullSummary))
	TouchChanged(e)
	RecordRefreshFailure(e, time.Now())
	for _, p := range []string{
		filepath.Join(dir, "project-rules", k+".json"),
		filepath.Join(dir, "session-scope", k, "sess_1_a.json"),
		filepath.Join(dir, "session-scope", k, "changed"),
		filepath.Join(dir, "session-scope", k, "refresh-failure"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("写しがありません: %s: %v", p, err)
		}
	}
	// 一時ファイルが残らない
	ents, _ := os.ReadDir(filepath.Join(dir, "session-scope", k))
	for _, d := range ents {
		if strings.HasPrefix(d.Name(), ".tmp-") {
			t.Errorf("一時ファイルが残っています: %s", d.Name())
		}
	}
}

// TestSaveAndRead は、ルールと own_session の項目だけが写しに入り、読み戻せること。
func TestSaveAndRead(t *testing.T) {
	e := testEnv(t, "demo")
	SaveFromSummary(e, "s1", doc(t, fullSummary))
	rules, known := Rules(e)
	if !known || len(rules) != 2 {
		t.Fatalf("ルール: known=%v %+v", known, rules)
	}
	if rules[0] != (Rule{Pattern: `^deploy/deploy\.sh\b`, Decision: "deny", Message: "本番に出ます"}) || rules[1].Decision != "" {
		t.Errorf("ルールの中身: %+v", rules)
	}
	sc, ok := SessionScope(e, "s1")
	if !ok {
		t.Fatal("セッションの写しが読めません")
	}
	if sc.FetchedAt.IsZero() {
		t.Error("fetched_at が空")
	}
	if len(sc.Issues) != 3 {
		t.Fatalf("own_session の 3 件だけが入るはず: %+v", sc.Issues)
	}
	first := sc.Issues[0]
	if first.ID != "DEMO-0001" || first.ChangeScope == nil || len(first.ChangeScope.Touch) != 1 || first.ChangeScope.Touch[0] != "internal/domain/**" ||
		len(first.ChangeScope.Avoid) != 1 || first.ChangeScope.Avoid[0] != "internal/store/migrations/**" {
		t.Errorf("1 件目: %+v", first)
	}
	if sc.Issues[1].ID != "DEMO-0002" || sc.Issues[1].ChangeScope != nil || sc.Issues[2].ID != "DEMO-0003" || sc.Issues[2].ChangeScope != nil {
		t.Errorf("change_scope の無い項目と null の項目は nil: %+v %+v", sc.Issues[1], sc.Issues[2])
	}
	// セッションが空なら、セッションの写しは書かない（ルールは書く）
	e2 := testEnv(t, "demo")
	SaveFromSummary(e2, "", doc(t, fullSummary))
	if _, ok := SessionScope(e2, ""); ok {
		t.Error("セッションが空でも写しを書いています")
	}
	if _, known := Rules(e2); !known {
		t.Error("セッションが空でもルールの写しは書くはず")
	}
}

// TestKeyPerProject は、鍵がプロジェクトごとに分かれること（対照: 書いたプロジェクトでは読める）。
func TestKeyPerProject(t *testing.T) {
	a := testEnv(t, "alpha")
	b := withProject(a, "beta")
	if key(a) == key(b) {
		t.Fatal("鍵が同じです（前提が崩れています）")
	}
	SaveFromSummary(a, "s1", doc(t, fullSummary))
	if _, known := Rules(a); !known {
		t.Fatal("対照: 書いたプロジェクトで読めません（前提が崩れています）")
	}
	if _, ok := SessionScope(a, "s1"); !ok {
		t.Fatal("対照: 書いたプロジェクトでセッションの写しが読めません（前提が崩れています）")
	}
	if _, known := Rules(b); known {
		t.Error("別のプロジェクトのルールが見えています")
	}
	if _, ok := SessionScope(b, "s1"); ok {
		t.Error("別のプロジェクトのセッションの写しが見えています")
	}
	// プロジェクトか URL が無ければ何も書かず、何も読まない
	none := env.Overlay(a, map[string]string{"LOOPTRACK_PROJECT": ""})
	SaveFromSummary(none, "s1", doc(t, fullSummary))
	if _, known := Rules(none); known {
		t.Error("プロジェクトが無いのにルールが読めています")
	}
}

// TestRulesFieldAbsentLeavesCopy は、irreversible_commands の欄が無い応答（古いサーバ）ではルールの写しに触らないこと。
// 対照として、欄がある応答では同じ写しが書き換わることを同じテストで見る。
func TestRulesFieldAbsentLeavesCopy(t *testing.T) {
	e := testEnv(t, "demo")
	SaveFromSummary(e, "s1", doc(t, fullSummary))
	p := rulesFile(e)
	before, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	SaveFromSummary(e, "s1", doc(t, `{"in_progress": []}`))
	after, _ := os.ReadFile(p)
	if !bytes.Equal(before, after) {
		t.Errorf("欄の無い応答で写しが変わりました:\n%s\n%s", before, after)
	}
	// 対照: 欄があれば書き換わる
	SaveFromSummary(e, "s1", doc(t, `{"in_progress": [], "irreversible_commands": [{"pattern":"^x","decision":"ask","message":"m"}]}`))
	changed, _ := os.ReadFile(p)
	if bytes.Equal(before, changed) {
		t.Fatal("対照: 欄のある応答でも写しが変わりません（前提が崩れています）")
	}
	if rules, known := Rules(e); !known || len(rules) != 1 || rules[0].Pattern != "^x" {
		t.Errorf("書き換えた写し: %v %+v", known, rules)
	}
}

// TestRulesEmptyArrayWritesEmpty は、欄が空の配列なら 0 件の写しを書き、Rules が known=true で 0 件を返すこと。
func TestRulesEmptyArrayWritesEmpty(t *testing.T) {
	e := testEnv(t, "demo")
	if _, known := Rules(e); known {
		t.Fatal("写しが無いのに known です（前提が崩れています）")
	}
	SaveFromSummary(e, "s1", doc(t, fullSummary))
	SaveFromSummary(e, "s1", doc(t, `{"in_progress": [], "irreversible_commands": []}`))
	rules, known := Rules(e)
	if !known || rules == nil || len(rules) != 0 {
		t.Errorf("空の写し: known=%v %#v", known, rules)
	}
}

// TestStaleFollowsChanged は、Stale が写しの有無と changed の更新時刻で変わること。
func TestStaleFollowsChanged(t *testing.T) {
	e := testEnv(t, "demo")
	if !Stale(e, "s1") {
		t.Error("写しが無ければ Stale")
	}
	SaveFromSummary(e, "s1", doc(t, fullSummary))
	if Stale(e, "s1") {
		t.Error("changed が無く写しがあれば Stale ではない")
	}
	p := scopeFile(e, "s1")
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, past, past); err != nil {
		t.Fatal(err)
	}
	TouchChanged(e)
	if !Stale(e, "s1") {
		t.Error("changed が写しより新しければ Stale")
	}
	// 写しを取り直せば、Stale ではなくなる
	SaveFromSummary(e, "s1", doc(t, fullSummary))
	future := time.Now().Add(time.Minute)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
	if Stale(e, "s1") {
		t.Error("写しが changed より新しければ Stale ではない")
	}
	// 更新時刻の刻みが粗いファイルシステムでは、写しを書いた直後に打った印が写しと同じ時刻になる。同じ時刻は古い扱い
	// （古い写しのまま期限まで判定しない）。時刻はそろえて書くので、動いている機械の刻みに依らない。
	ch := filepath.Join(filepath.Dir(p), "changed")
	same := time.Now().Truncate(time.Second)
	for _, f := range []string{p, ch} {
		if err := os.Chtimes(f, same, same); err != nil {
			t.Fatal(err)
		}
	}
	if !Stale(e, "s1") {
		t.Error("写しと changed が同じ時刻なら Stale")
	}
	// 対照: 取り直して写しが次の刻み（1 秒後）に進めば、Stale ではなくなる（編集のたびに取り直し続けない）
	next := same.Add(time.Second)
	if err := os.Chtimes(p, next, next); err != nil {
		t.Fatal(err)
	}
	if Stale(e, "s1") {
		t.Error("写しが changed より 1 秒新しければ Stale ではない")
	}
	// 別のセッションは写しが無いので Stale（印はセッションを問わない）
	if !Stale(e, "s2") {
		t.Error("別のセッションの写しは無いので Stale")
	}
}

// TestRecentFailure は、取り直しの失敗が直近 60 秒のときだけ RecentFailure が true になること。
func TestRecentFailure(t *testing.T) {
	e := testEnv(t, "demo")
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if RecentFailure(e, now) {
		t.Error("記録が無ければ false")
	}
	RecordRefreshFailure(e, now)
	for _, c := range []struct {
		d    time.Duration
		want bool
	}{{0, true}, {59 * time.Second, true}, {60 * time.Second, false}, {10 * time.Minute, false}, {-time.Second, false}} {
		if got := RecentFailure(e, now.Add(c.d)); got != c.want {
			t.Errorf("失敗から %v: got %v want %v", c.d, got, c.want)
		}
	}
}

// TestPruneOldScopes は、セッションの写しを書いたときに 7 日より古い写しが消えること。
// 対照として、7 日に満たない写しと印のファイル（changed・refresh-failure）は残ることを同じテストで見る。
func TestPruneOldScopes(t *testing.T) {
	e := testEnv(t, "demo")
	SaveFromSummary(e, "old", doc(t, fullSummary))
	SaveFromSummary(e, "recent", doc(t, fullSummary))
	TouchChanged(e)
	RecordRefreshFailure(e, time.Now())
	root := scopeRoot(e)
	old := time.Now().Add(-8 * 24 * time.Hour)
	recent := time.Now().Add(-6 * 24 * time.Hour)
	for name, at := range map[string]time.Time{"old.json": old, "recent.json": recent, "changed": old, "refresh-failure": old} {
		if err := os.Chtimes(filepath.Join(root, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	SaveFromSummary(e, "now", doc(t, fullSummary))
	if _, err := os.Stat(filepath.Join(root, "old.json")); !os.IsNotExist(err) {
		t.Errorf("7 日より古い写しが残っています: %v", err)
	}
	for _, name := range []string{"recent.json", "now.json", "changed", "refresh-failure"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Errorf("消してはいけないものが消えました: %s: %v", name, err)
		}
	}
}

// TestBrokenCopyIsAbsent は、壊れた JSON の写しを「写しが無い」と同じに扱うこと（対照: 壊す前は読める）。
func TestBrokenCopyIsAbsent(t *testing.T) {
	e := testEnv(t, "demo")
	SaveFromSummary(e, "s1", doc(t, fullSummary))
	if _, known := Rules(e); !known {
		t.Fatal("対照: 壊す前のルールが読めません（前提が崩れています）")
	}
	if _, ok := SessionScope(e, "s1"); !ok || Stale(e, "s1") {
		t.Fatal("対照: 壊す前のセッションの写しが読めません（前提が崩れています）")
	}
	RecordRefreshFailure(e, time.Now())
	for _, p := range []string{rulesFile(e), scopeFile(e, "s1"), filepath.Join(scopeRoot(e), failureFile)} {
		if err := os.WriteFile(p, []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if rules, known := Rules(e); known || rules != nil {
		t.Errorf("壊れたルールの写し: known=%v %+v", known, rules)
	}
	if _, ok := SessionScope(e, "s1"); ok {
		t.Error("壊れたセッションの写しが読めています")
	}
	if !Stale(e, "s1") {
		t.Error("壊れたセッションの写しは Stale")
	}
	if RecentFailure(e, time.Now()) {
		t.Error("壊れた失敗の記録は「記録が無い」")
	}
}

// TestWriteFailureIsSilent は、置き場に書けなくてもエラーや panic にならず、何も読めないままであること。
// 対照として、書ける置き場では同じ操作で写しが読めることを同じテストで見る。
func TestWriteFailureIsSilent(t *testing.T) {
	ok := testEnv(t, "demo")
	SaveFromSummary(ok, "s1", doc(t, fullSummary))
	if _, known := Rules(ok); !known {
		t.Fatal("対照: 書ける置き場で写しが読めません（前提が崩れています）")
	}
	e := testEnv(t, "demo")
	dir := usagesnap.StateDir(e)
	// 置き場の位置にふつうのファイルを置き、ディレクトリを作れなくする
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	SaveFromSummary(e, "s1", doc(t, fullSummary))
	TouchChanged(e)
	RecordRefreshFailure(e, time.Now())
	if _, known := Rules(e); known {
		t.Error("書けない置き場でルールが読めています")
	}
	if _, ok := SessionScope(e, "s1"); ok {
		t.Error("書けない置き場でセッションの写しが読めています")
	}
	if RecentFailure(e, time.Now()) {
		t.Error("書けない置き場で失敗の記録が読めています")
	}
	SaveFromSummary(e, "s1", nil) // 応答が無くても落ちない
}

// TestScopeKey は、session_id をファイル名にする規則（鮮度ガードの器と同じ）。
func TestScopeKey(t *testing.T) {
	long := strings.Repeat("a", 200)
	for in, want := range map[string]string{
		"abc-123_X.y": "abc-123_X.y", "a/b:c": "a_b_c", "": "_nosession", "...": "_nosession", ".x.": "x",
		"日本": "__", long: strings.Repeat("a", 128),
	} {
		if got := scopeKey(in); got != want {
			t.Errorf("scopeKey(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestStaleAfterScopeMaxAge は、印が無くても書いてから ScopeMaxAge より経った写しを古い扱いにすること。
// 対照として、期限の中の写しは古い扱いにしないことを同じテストで見る。ルールの写し（Rules）は期限の影響を受けない。
// 経過は写しの fetched_at を過去に書いて作る（時計の分解能や待つ時間に依らない）。
func TestStaleAfterScopeMaxAge(t *testing.T) {
	e := testEnv(t, "demo")
	SaveFromSummary(e, "s1", doc(t, fullSummary))
	if Stale(e, "s1") {
		t.Fatal("書いたばかりの写しが古い扱いです（前提が崩れています）")
	}
	sc, ok := SessionScope(e, "s1")
	if !ok {
		t.Fatal("写しを読めません（前提が崩れています）")
	}
	sc.FetchedAt = time.Now().Add(-ScopeMaxAge - time.Minute)
	b, err := json.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	writeAtomic(scopeFile(e, "s1"), b)
	if !Stale(e, "s1") {
		t.Error("期限を過ぎた写しが古い扱いになりません")
	}
	if _, known := Rules(e); !known {
		t.Error("ルールの写しが期限で読めなくなりました")
	}
}

// TestScopeFromSummary は、応答から own_session の項目だけを読み、写しに書く形と同じになること。
// 対照として、in_progress の無い応答と nil は ok が false になることを同じテストで見る。
func TestScopeFromSummary(t *testing.T) {
	sc, ok := ScopeFromSummary(doc(t, fullSummary))
	if !ok || len(sc.Issues) != 3 || sc.Issues[0].ID != "DEMO-0001" || sc.Issues[0].ChangeScope == nil || sc.Issues[1].ChangeScope != nil {
		t.Fatalf("読んだ範囲: %v %+v", ok, sc)
	}
	e := testEnv(t, "demo")
	SaveFromSummary(e, "s1", doc(t, fullSummary))
	saved, _ := SessionScope(e, "s1")
	if len(saved.Issues) != len(sc.Issues) {
		t.Errorf("写しと読んだ範囲の件数が違います: %d / %d", len(saved.Issues), len(sc.Issues))
	}
	if _, ok := ScopeFromSummary(doc(t, `{"irreversible_commands":[]}`)); ok {
		t.Error("in_progress の無い応答で ok が true です")
	}
	if _, ok := ScopeFromSummary(nil); ok {
		t.Error("nil で ok が true です")
	}
}
