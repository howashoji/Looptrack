package server

import (
	"encoding/json"
	"strings"
	"testing"
)

// 本文の「## 変更範囲」節が next の応答と summary の in_progress に change_scope として載る。
// 節の無いイシューではキーそのものが無い（hook はキーの無い項目を「節が無い」と読み、何も確認しない）。
func TestChangeScopeOnNextAndSummary(t *testing.T) {
	l := newLoopsEnv(t)
	l.ed.header["X-Looptrack-Session"] = "s-B"
	const body = "## 内容\n\n説明\n\n## 変更範囲\n- 触る: `internal/domain/**`, ../x/**\n- 触らない: internal/store/migrations/**\n\n## 受け入れ条件\n\n- [ ] 通る\n"
	a := l.create("範囲のある作業", map[string]any{"priority": "P0", "body": body})
	b := l.create("範囲の無い作業", map[string]any{"priority": "P1"})

	next := func() (map[string]any, string) {
		t.Helper()
		var raw map[string]any
		l.ed.json(200, "POST", "/projects/"+l.pr.Slug+"/next", map[string]any{}, &raw)
		text, _ := raw["text"].(string)
		return raw, text
	}
	// 節の無い b だけが着手中: next の応答に change_scope のキーが無く、文面にも見出しが無い（対照）
	l.status(b, "In Progress")
	raw, text := next()
	if iss, _ := raw["issue"].(map[string]any); iss["id"] != b {
		t.Fatalf("next は %s を返すはず: %v", b, raw["issue"])
	}
	if _, has := raw["change_scope"]; has {
		t.Errorf("節の無いイシューの next に change_scope がある: %v", raw["change_scope"])
	}
	if strings.Contains(text, "変更範囲") {
		t.Errorf("節の無いイシューの文面に変更範囲がある:\n%s", text)
	}
	l.status(b, "Todo")

	// 節のある a: next の応答に touch・avoid・problems が載り、文面に見出しと 2 行と読めなかった語の理由が出る
	l.status(a, "In Progress")
	raw, text = next()
	if iss, _ := raw["issue"].(map[string]any); iss["id"] != a {
		t.Fatalf("next は %s を返すはず: %v", a, raw["issue"])
	}
	b2, _ := json.Marshal(raw["change_scope"])
	var sc changeScopeJSON
	if err := json.Unmarshal(b2, &sc); err != nil {
		t.Fatal(err)
	}
	if strings.Join(sc.Touch, ",") != "internal/domain/**" || strings.Join(sc.Avoid, ",") != "internal/store/migrations/**" || len(sc.Problems) != 1 {
		t.Errorf("next の change_scope: %+v", sc)
	}
	for _, w := range []string{"── 変更範囲", "触る: internal/domain/**", "触らない: internal/store/migrations/**", "Bash での書き込みは見ません", "「../x/**」"} {
		if !strings.Contains(text, w) {
			t.Errorf("next の文面に「%s」が無い:\n%s", w, text)
		}
	}

	// summary: a には change_scope が付き、節の無い b（In Progress に戻す）にはキーが無い
	l.status(b, "In Progress")
	var res struct {
		InProgress []map[string]any `json:"in_progress"`
	}
	l.ed.json(200, "GET", "/projects/"+l.pr.Slug+"/summary", nil, &res)
	seen := map[string]bool{}
	for _, it := range res.InProgress {
		id, _ := it["id"].(string)
		seen[id] = true
		cs, has := it["change_scope"]
		switch id {
		case a:
			m, _ := cs.(map[string]any)
			if m == nil || len(m["touch"].([]any)) != 1 || len(m["avoid"].([]any)) != 1 {
				t.Errorf("summary の %s の change_scope: %v", a, cs)
			}
			if _, hasP := m["problems"]; hasP {
				t.Errorf("summary の change_scope に problems は載せない: %v", m)
			}
		case b:
			if has {
				t.Errorf("summary の %s（節が無い）に change_scope がある: %v", b, cs)
			}
		}
	}
	if !seen[a] || !seen[b] {
		t.Fatalf("summary の in_progress に %s と %s が無い: %v", a, b, res.InProgress)
	}

	// 着手していないセッション（s-A）の summary: own_session でない項目には本文を読まず change_scope を付けない
	l.ed.header["X-Looptrack-Session"] = "s-A"
	res.InProgress = nil
	l.ed.json(200, "GET", "/projects/"+l.pr.Slug+"/summary", nil, &res)
	for _, it := range res.InProgress {
		if it["id"] == a {
			if _, has := it["change_scope"]; has || it["own_session"] == true {
				t.Errorf("着手していないセッションの summary の %s に change_scope が付いた: %v", a, it)
			}
		}
	}

	// MCP の project_summary（s-B）: REST と同じ処理で、a には change_scope が付き b にはキーが無い
	m := l.e.mcpAs(l.ed.token, map[string]string{"X-Looptrack-Project": l.pr.Slug, "X-Looptrack-Session": "s-B"})
	_, sc2 := m.call("project_summary", map[string]any{}, false)
	raw2, _ := json.Marshal(sc2["in_progress"])
	var mcpItems []map[string]any
	if err := json.Unmarshal(raw2, &mcpItems); err != nil || len(mcpItems) == 0 {
		t.Fatalf("project_summary の in_progress を読めない: %v %s", err, raw2)
	}
	got := map[string]bool{}
	for _, it := range mcpItems {
		_, has := it["change_scope"]
		got[it["id"].(string)] = has
	}
	if !got[a] || got[b] {
		t.Errorf("project_summary の change_scope（a は付き b は無いはず）: %v", got)
	}
}

// 節の無いイシューを返す next は、自分のほかの着手中のイシューに節があるときだけ、範囲が効かなくなることを知らせる。
func TestNextChangeScopeMissingNote(t *testing.T) {
	l := newLoopsEnv(t)
	l.ed.header["X-Looptrack-Session"] = "s-B"
	x := l.create("範囲のある作業", map[string]any{"priority": "P2", "body": "## 変更範囲\n- 触る: internal/domain/**\n"})
	y := l.create("範囲の無い作業", map[string]any{"priority": "P0"})
	next := func() map[string]any {
		t.Helper()
		var raw map[string]any
		l.ed.json(200, "POST", "/projects/"+l.pr.Slug+"/next", map[string]any{}, &raw)
		return raw
	}
	// 対照: 節の無い y だけが着手中なら知らせない
	l.status(y, "In Progress")
	if raw := next(); raw["change_scope_notice"] != nil || strings.Contains(raw["text"].(string), "範囲も確認されません") {
		t.Errorf("ほかに着手中が無いのに知らせが出た: %v", raw["change_scope_notice"])
	}
	// 節のある x も着手中: y を返す next が x の範囲も効かなくなることを知らせる
	l.status(x, "In Progress")
	raw := next()
	if iss, _ := raw["issue"].(map[string]any); iss["id"] != y {
		t.Fatalf("next は %s を返すはず: %v", y, raw["issue"])
	}
	note, _ := raw["change_scope_notice"].(string)
	if !strings.Contains(note, y) || !strings.Contains(note, x) || !strings.Contains(raw["text"].(string), note) {
		t.Errorf("知らせ（%s と %s を含み文面にも出るはず）: %q\n%s", y, x, note, raw["text"])
	}
}

// 知らせの対象は hook の判定と同じく、要求のセッションが着手したもの（own_session）だけ。
// セッション ID の無い経路（画面など）で着手したものは hook が見ないので、返しても・ほかにあっても知らせない。
func TestNextChangeScopeMissingNoteOwnSessionOnly(t *testing.T) {
	l := newLoopsEnv(t)
	l.ed.header["X-Looptrack-Session"] = "s-B"
	x := l.create("範囲のある作業", map[string]any{"priority": "P2", "body": "## 変更範囲\n- 触る: internal/domain/**\n"})
	y := l.create("範囲の無い作業", map[string]any{"priority": "P0"})
	z := l.create("範囲のある別の作業", map[string]any{"priority": "P3", "body": "## 変更範囲\n- 触る: kit/**\n"})
	l.status(x, "In Progress") // s-B が着手（own_session）
	delete(l.ed.header, "X-Looptrack-Session")
	l.status(y, "In Progress") // セッション ID の無い着手（hook の写しに入らない）
	l.status(z, "In Progress")
	l.ed.header["X-Looptrack-Session"] = "s-B"
	var raw map[string]any
	l.ed.json(200, "POST", "/projects/"+l.pr.Slug+"/next", map[string]any{}, &raw)
	if iss, _ := raw["issue"].(map[string]any); iss["id"] != y {
		t.Fatalf("next は %s を返すはず（前提が崩れています）: %v", y, raw["issue"])
	}
	if raw["change_scope_notice"] != nil {
		t.Errorf("hook が見ない着手を返したのに知らせが出た: %v", raw["change_scope_notice"])
	}
	// 返すのが s-B の着手（節なし）なら知らせる。挙げるのは s-B の着手（x）だけで、セッション ID の無い着手（z）は挙げない
	l.status(y, "Todo")
	w := l.create("範囲の無い自分の作業", map[string]any{"priority": "P1"})
	l.status(w, "In Progress")
	raw = nil
	l.ed.json(200, "POST", "/projects/"+l.pr.Slug+"/next", map[string]any{}, &raw)
	if iss, _ := raw["issue"].(map[string]any); iss["id"] != w {
		t.Fatalf("next は %s を返すはず（前提が崩れています）: %v", w, raw["issue"])
	}
	note, _ := raw["change_scope_notice"].(string)
	if !strings.Contains(note, x) || strings.Contains(note, z) {
		t.Errorf("知らせは %s を挙げ %s を挙げないはず: %q", x, z, note)
	}
}

// 知らせの対象と summary の own_session は同じ判定（service.StartRelation）を通る。REST の summary で own_session が付き
// 節のあるイシューだけが next の知らせに挙がることを、同じ着手の並びで確かめる。
// MCP で合鍵なしに next したとき（接続 ID のセッション）は、CLI のセッションの着手と比べられないので知らせが出ない。
func TestChangeScopeNoticeMatchesOwnSession(t *testing.T) {
	l := newLoopsEnv(t)
	l.ed.header["X-Looptrack-Session"] = "s-B"
	a := l.create("範囲のある自分の作業", map[string]any{"priority": "P2", "body": "## 変更範囲\n- 触る: internal/domain/**\n"})
	b := l.create("範囲のある画面の作業", map[string]any{"priority": "P3", "body": "## 変更範囲\n- 触る: kit/**\n"})
	c := l.create("範囲の無い自分の作業", map[string]any{"priority": "P0"})
	l.status(a, "In Progress")
	l.status(c, "In Progress")
	delete(l.ed.header, "X-Looptrack-Session")
	l.status(b, "In Progress") // セッション ID の無い着手
	l.ed.header["X-Looptrack-Session"] = "s-B"

	var sum struct {
		InProgress []map[string]any `json:"in_progress"`
	}
	l.ed.json(200, "GET", "/projects/"+l.pr.Slug+"/summary", nil, &sum)
	var raw map[string]any
	l.ed.json(200, "POST", "/projects/"+l.pr.Slug+"/next", map[string]any{}, &raw)
	if iss, _ := raw["issue"].(map[string]any); iss["id"] != c {
		t.Fatalf("next は %s を返すはず（前提が崩れています）: %v", c, raw["issue"])
	}
	note, _ := raw["change_scope_notice"].(string)
	if note == "" {
		t.Fatal("知らせが出ません（前提が崩れています）")
	}
	checked := 0
	for _, it := range sum.InProgress {
		id, _ := it["id"].(string)
		if id == c {
			if it["own_session"] != true {
				t.Errorf("返したイシュー %s が own_session でない: %v", c, it)
			}
			continue
		}
		own := it["own_session"] == true
		_, scoped := it["change_scope"]
		if want := own && scoped; strings.Contains(note, id) != want {
			t.Errorf("%s: own_session=%v change_scope=%v なのに知らせに挙がる=%v: %q", id, own, scoped, !want, note)
		}
		checked++
	}
	if checked != 2 || !strings.Contains(note, a) || strings.Contains(note, b) {
		t.Errorf("確かめた件数 %d・知らせ %q（%s を挙げ %s を挙げないはず）", checked, note, a, b)
	}

	// MCP で合鍵なし（接続 ID のセッション）の next: 着手のセッション（s-B）と比べられないので、どれも自分の着手に数えず知らせない
	m := l.e.mcpAs(l.ed.token, map[string]string{"X-Looptrack-Project": l.pr.Slug})
	text, _ := m.call("next", map[string]any{}, false)
	if !strings.Contains(text, c) {
		t.Fatalf("MCP の next が %s を返していません（前提が崩れています）:\n%s", c, text)
	}
	if strings.Contains(text, "範囲も確認されません") {
		t.Errorf("合鍵の無い MCP の next に知らせが出た:\n%s", text)
	}
}
