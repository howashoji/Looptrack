package usagesnap

// Claude Code の人の発言のうち、content がブロックの並びになっている行の扱い。
// 以前の CLI はこの形を区間にしなかったので、記録（testdata/golden）とは比べず、期待値をここに書く。

import (
	"testing"

	"github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
)

const listHumanReminder = "<system-reminder>\n作業の規律\n</system-reminder>"

func humanList(ts string, blocks ...any) string {
	return claudeLine("user", ts, M{"origin": M{"kind": "human"}, "message": M{"role": "user", "content": blocks}})
}

func textBlock(s string) M { return M{"type": "text", "text": s} }

func imageBlock() M {
	return M{"type": "image", "source": M{"type": "base64", "media_type": "image/png", "data": "AAAA"}}
}

func assistantAt(ts, id string) string {
	return claudeLine("assistant", ts, M{"message": withID(id, claudeUsage(10, 0, 0, 5, ""))})
}

func collectClaude(t *testing.T, lines []string, sid string, sendPrompts bool) *jsonorder.Object {
	t.Helper()
	home := t.TempDir()
	path := writeClaudeTranscript(t, home, sid, lines)
	e := homeEnv(home)
	if sendPrompts {
		e = promptsEnv(t, home, "1", "")
	}
	p, err := CollectClaudeCode(path, sid, Options{WithSegments: true, Env: env.FromMap(e), Home: home})
	if err != nil {
		t.Fatal(err)
	}
	if p == nil {
		t.Fatal("payload が nil")
	}
	return p
}

// ブロックの並びの発言（system-reminder つき・画像つき・画像だけ）も、文字列の発言と同じく 1 区間になる。
// 同じ会話記録に置いた「区間にならない行」は増えない（質問の画面の回答・peer・task-notification・サブエージェント・
// system-reminder だけの並び）。区間になる側が 4 件そろうことが、ならない側を確かめるための対照になる。
func TestClaudeListFormHumanBecomesSegment(t *testing.T) {
	lines := []string{
		claudeLine("user", "2026-12-01T01:00:00.000Z", M{"origin": M{"kind": "human"}, "message": M{"role": "user", "content": "文字列の指示"}}),
		assistantAt("2026-12-01T01:00:30.000Z", "m1"),
		humanList("2026-12-01T01:02:00.000Z", textBlock(listHumanReminder), textBlock("並びの指示")),
		assistantAt("2026-12-01T01:02:30.000Z", "m2"),
		// ここから区間にならない行
		claudeLine("user", "2026-12-01T01:03:00.000Z", M{"toolUseResult": M{"answers": M{"q": "a"}},
			"message": M{"role": "user", "content": []any{M{"type": "tool_result", "tool_use_id": "t1", "content": "回答"}}}}),
		claudeLine("user", "2026-12-01T01:03:10.000Z", M{"origin": M{"kind": "human"},
			"message": M{"role": "user", "content": []any{M{"type": "tool_result", "tool_use_id": "t2", "content": "回答"}}}}),
		claudeLine("user", "2026-12-01T01:03:20.000Z", M{"origin": M{"kind": "peer"}, "message": M{"role": "user", "content": "ほかのセッションから"}}),
		claudeLine("user", "2026-12-01T01:03:30.000Z", M{"origin": M{"kind": "task-notification"}, "message": M{"role": "user", "content": "終了の知らせ"}}),
		claudeLine("user", "2026-12-01T01:03:40.000Z", M{"origin": M{"kind": "peer"},
			"message": M{"role": "user", "content": []any{textBlock("ほかのセッションの並び")}}}),
		claudeLine("user", "2026-12-01T01:03:50.000Z", M{"origin": M{"kind": "human"}, "isSidechain": true,
			"message": M{"role": "user", "content": []any{textBlock("サブエージェントへの指示")}}}),
		humanList("2026-12-01T01:03:55.000Z", textBlock(listHumanReminder)),
		humanList("2026-12-01T01:03:58.000Z"),
		assistantAt("2026-12-01T01:04:00.000Z", "m3"),
		// ここまで
		humanList("2026-12-01T01:05:00.000Z", imageBlock(), textBlock("画像つきの指示")),
		assistantAt("2026-12-01T01:05:30.000Z", "m4"),
		humanList("2026-12-01T01:07:00.000Z", imageBlock()),
		assistantAt("2026-12-01T01:07:30.000Z", "m5"),
	}
	p := collectClaude(t, lines, "sess-list", true)
	if got := segField(t, p, "kind"); got != `["human", "human", "human", "human"]` {
		t.Fatalf("区間の kind = %s（並びの発言 3 件が区間になり、区間にならない行は増えない）", got)
	}
	eq(t, p, `4`, "human", "pure")
	eq(t, p, `5`, "responses")
	// 応答は直前の発言の区間に付く（m3 は 2 つ目の区間）
	if got := segField(t, p, "responses"); got != `[1, 2, 1, 1]` {
		t.Errorf("区間ごとの応答数 = %s", got)
	}
	// 作業名は人の文面から作る（system-reminder を先頭に出さない）。画像だけの発言は文面なし
	if got := segField(t, p, "label"); got != `["文字列の指示", "並びの指示", "画像つきの指示", "(no text)"]` {
		t.Errorf("label = %s", got)
	}
}

// 最初の発言が並びの形でも、会話 ID は直す前と同じ値のままにする（最初の文字列の発言から作る。無ければセッション ID）。
// 直す前に送ったスナップショットと同じ会話として累計の差が取られるので、二重に数えない。
func TestClaudeListFormFirstUtteranceKeepsConversationID(t *testing.T) {
	second := "二つ目は文字列"
	lines := []string{
		humanList("2026-12-01T01:00:00.000Z", textBlock(listHumanReminder), textBlock("最初は並び")),
		assistantAt("2026-12-01T01:00:30.000Z", "m1"),
		claudeLine("user", "2026-12-01T01:02:00.000Z", M{"origin": M{"kind": "human"}, "message": M{"role": "user", "content": second}}),
		assistantAt("2026-12-01T01:02:30.000Z", "m2"),
	}
	p := collectClaude(t, lines, "sess-first-list", false)
	want := ConversationID("2026-12-01T01:02:00.000Z", &second, "sess-first-list")
	eq(t, p, `"`+want+`"`, "conversation_id")
	eq(t, p, `2`, "responses")
	if got := segField(t, p, "kind"); got != `["human", "human"]` {
		t.Errorf("区間の kind = %s（最初の並びの発言も区間になる）", got)
	}
	if got := segField(t, p, "responses"); got != `[1, 1]` {
		t.Errorf("区間ごとの応答数 = %s", got)
	}

	// 文字列の発言が 1 つも無い会話は、直す前と同じくセッション ID の先頭 8 文字
	only := []string{
		humanList("2026-12-01T02:00:00.000Z", textBlock(listHumanReminder), textBlock("並びだけ")),
		assistantAt("2026-12-01T02:00:30.000Z", "n1"),
	}
	p = collectClaude(t, only, "sess-only-list", false)
	eq(t, p, `"sess-onl"`, "conversation_id")
	eq(t, p, `1`, "human", "pure")
	if got := segField(t, p, "kind"); got != `["human"]` {
		t.Errorf("区間の kind = %s", got)
	}
}
