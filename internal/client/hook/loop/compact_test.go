package loop

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// コンパクションの前後の hook（pre-compact-instructions・session-start-compact）。
// スタブの CLI が summary と show を返す。summary は LOOPTRACK_SESSION_ID を明示して呼ばれたときだけ答える。

const compactSID = "sess-compact"

func compactStub(s *sandbox, summary string, summaryExit int) string {
	body, _ := json.Marshal(map[string]any{"body": "# 題\n\n## 内容\n\n最初のイシューの内容\n\n## 受け入れ条件\n\n- [ ] 条件その 1\n- [ ] 条件その 2\n\n## コメント\n\nコメントの行\n"})
	noCrit, _ := json.Marshal(map[string]any{"body": "# 題\n\n## 内容\n\n条件の節が無い本文の行\n"})
	return stubCLI(s, "compact-cli",
		stubRule{Args: "summary --limit 0 --json", Env: "LOOPTRACK_SESSION_ID=" + compactSID, Out: summary, Exit: summaryExit},
		stubRule{Args: "show TST-0001 --json", Out: string(body)},
		stubRule{Args: "show TST-0003 --json", Out: string(noCrit)},
	)
}

const compactSummary = `{"in_progress":[` +
	`{"id":"TST-0001","title":"保存を直す","own_session":true},` +
	`{"id":"TST-0002","title":"別のセッションの作業","other_session":true},` +
	`{"id":"TST-0003","title":"条件の無いイシュー","own_session":true}]}`

func TestCompactHooks(t *testing.T) {
	cli := ""
	call := func(hook, source string) func(s *sandbox) call {
		return func(s *sandbox) call {
			in := map[string]any{"session_id": compactSID, "hook_event_name": map[string]string{"pre-compact-instructions": "PreCompact"}[hook]}
			if hook != "pre-compact-instructions" {
				in["hook_event_name"] = "SessionStart"
				in["source"] = source
			}
			b, _ := json.Marshal(in)
			return call{hook: hook, input: string(b),
				env: map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj"), "LOOPTRACK_LOOP_ISSUE_CLI": cli}}
		}
	}
	stdout := func(want []string, deny []string) func(*testing.T, *sandbox, got) {
		return func(t *testing.T, _ *sandbox, g got) {
			t.Helper()
			if g.out.Stdout == "" || strings.HasPrefix(strings.TrimSpace(g.out.Stdout), "{") {
				t.Fatalf("JSON でなく文そのものが標準出力に出るはず: %q%s", g.out.Stdout, g.why())
			}
			for _, w := range want {
				if !strings.Contains(g.out.Stdout, w) {
					t.Errorf("「%s」が無い:\n%s", w, g.out.Stdout)
				}
			}
			for _, w := range deny {
				if strings.Contains(g.out.Stdout, w) {
					t.Errorf("「%s」は出ないはず:\n%s", w, g.out.Stdout)
				}
			}
		}
	}
	scenario{name: "コンパクションの前後",
		setup: func(s *sandbox) {
			s.mkdir("proj")
			cli = compactStub(s, compactSummary, 0)
		},
		steps: []step{
			{name: "PreCompact: このセッションの着手中のイシューの ID を要約に残す指示（別のセッションのものは入れない）",
				mk: call("pre-compact-instructions", ""), want: stdout([]string{"TST-0001, TST-0003", "捨てた案", "決めたこと"}, []string{"TST-0002"})},
			{name: "PreCompact: コンパクションは止めない（decision も終了コード 2 も出さない）",
				mk: call("pre-compact-instructions", ""), want: func(t *testing.T, _ *sandbox, g got) {
					t.Helper()
					if g.out.ExitCode != 0 || g.out.Stderr != "" || strings.Contains(g.out.Stdout, "decision") {
						t.Errorf("止めないはず: %+v", g.out)
					}
				}},
			{name: "SessionStart（compact）: 着手中のイシューの題と受け入れ条件を入れ直す",
				mk: call("session-start-compact", "compact"),
				want: wantContext("SessionStart", []string{"TST-0001 保存を直す", "条件その 1", "条件その 2", "TST-0003"},
					[]string{"TST-0002", "コメントの行", "最初のイシューの内容"})},
			{name: "受け入れ条件の節が無いイシューは本文の先頭を入れる",
				mk:   call("session-start-compact", "compact"),
				want: wantContext("SessionStart", []string{"受け入れ条件」の節がありません", "条件の節が無い本文の行"}, nil)},
			{name: "SessionStart（startup）は何も出さない",
				mk: call("session-start-compact", "startup"), want: wantQuiet},
			{name: "resume も何も出さない", mk: call("session-start-compact", "resume"), want: wantQuiet},
			{name: "clear も何も出さない", mk: call("session-start-compact", "clear"), want: wantQuiet},
			{name: "サーバに届かないとき PreCompact は ID を除いた同じ指示を出す",
				do: func(s *sandbox) { cli = compactStub(s, "", 1) },
				mk: call("pre-compact-instructions", ""), want: stdout([]string{"捨てた案", "着手中のイシューがあれば"}, []string{"TST-0001"})},
			{name: "サーバに届かないとき SessionStart（compact）は確かめる手順を案内する",
				mk: call("session-start-compact", "compact"), want: wantContext("SessionStart", []string{"取得できませんでした", "looptrack issue summary"}, nil)},
		}}.run(t)
}

// 引き継ぎの新しい節は、compact の SessionStart でも session-start-memories が入れる（source を見ずに入れる）。
func TestCompactStillInjectsHandoff(t *testing.T) {
	scenario{name: "compact の SessionStart の引き継ぎ",
		setup: func(s *sandbox) {
			s.write(s.p("proj", ".claude", "memories", "handoff.md"), "# 引き継ぎ\n\n## 古い節\n\n古い行\n\n## 新しい節\n\n新しい申し送り\n")
		},
		steps: []step{{name: "source が compact でも引き継ぎが入る",
			mk: func(s *sandbox) call {
				return call{hook: "session-start-memories", input: `{"hook_event_name":"SessionStart","session_id":"s","source":"compact"}`,
					env: map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj")}}
			},
			want: wantContext("SessionStart", []string{"新しい申し送り"}, nil)}},
	}.run(t)
}

// 着手中のイシューが多いときは、本文を入れるのを compactMaxIssues 件までにし、残りは読み直しの案内にする。
func TestCompactManyIssues(t *testing.T) {
	var items []string
	var rules []stubRule
	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("TST-%04d", i)
		items = append(items, `{"id":"`+id+`","title":"題`+id+`","own_session":true}`)
		body, _ := json.Marshal(map[string]any{"body": "## 受け入れ条件\n\n- [ ] " + id + " の条件\n"})
		rules = append(rules, stubRule{Args: "show " + id + " --json", Out: string(body)})
	}
	summary := `{"in_progress":[` + strings.Join(items, ",") + `]}`
	rules = append([]stubRule{{Args: "summary --limit 0 --json", Env: "LOOPTRACK_SESSION_ID=" + compactSID, Out: summary}}, rules...)
	cli := ""
	scenario{name: "着手中が多い",
		setup: func(s *sandbox) { s.mkdir("proj"); cli = stubCLI(s, "many-cli", rules...) },
		steps: []step{{name: "4 件目からは題だけを出して読み直しを案内する（5 件とも ID と題は出る）",
			mk: func(s *sandbox) call {
				return call{hook: "session-start-compact", input: `{"hook_event_name":"SessionStart","session_id":"` + compactSID + `","source":"compact"}`,
					env: map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj"), "LOOPTRACK_LOOP_ISSUE_CLI": cli}}
			},
			want: wantContext("SessionStart", []string{"TST-0001 題TST-0001", "TST-0005 題TST-0005", "TST-0003 の条件",
				"looptrack issue show TST-0004"}, []string{"TST-0004 の条件", "TST-0005 の条件"})}},
	}.run(t)
}

// 時間切れの対照: 持ち時間より遅いサーバでも、取れた分（ID と題）は出る。出ないと、hook の打ち切りで結果が捨てられ、
// 再注入が丸ごと無くなったことに利用者が気づけない。
func TestCompactBudgetStillPrintsIDs(t *testing.T) {
	old := compactBudget
	compactBudget = 4 * time.Second
	t.Cleanup(func() { compactBudget = old })
	cli := ""
	// 5 件（本文を取るのは 3 件まで）。summary は 1 秒・本文は 1 件ごとに 6 秒かかる。持ち時間が無いと 1 + 3 × 3 = 10 秒かかり、
	// hook の打ち切り（9 秒）で結果が捨てられる。
	slowShow := func(s *sandbox) {
		var items []string
		rules := []stubRule{}
		for i := 1; i <= 5; i++ {
			id := fmt.Sprintf("TST-%04d", i)
			items = append(items, `{"id":"`+id+`","title":"題`+id+`","own_session":true}`)
			rules = append(rules, stubRule{Args: "show " + id + " --json", Out: `{"body":"## 受け入れ条件\n\n- [ ] 遅い条件\n"}`, SleepMS: 6000})
		}
		sum := `{"in_progress":[` + strings.Join(items, ",") + `]}`
		cli = stubCLI(s, "slow-show-cli", append([]stubRule{{Args: "summary --limit 0 --json", Env: "LOOPTRACK_SESSION_ID=" + compactSID, Out: sum, SleepMS: 1000}}, rules...)...)
	}
	slowSummary := func(s *sandbox) {
		cli = stubCLI(s, "slow-summary-cli",
			stubRule{Args: "summary --limit 0 --json", Env: "LOOPTRACK_SESSION_ID=" + compactSID, Out: compactSummary, SleepMS: 6000})
	}
	call := func(s *sandbox) call {
		return call{hook: "session-start-compact", input: `{"hook_event_name":"SessionStart","session_id":"` + compactSID + `","source":"compact"}`,
			env: map[string]string{"CLAUDE_PROJECT_DIR": s.p("proj"), "LOOPTRACK_LOOP_ISSUE_CLI": cli}}
	}
	within := func(t *testing.T, g got) {
		t.Helper()
		if g.elapsed >= 9*time.Second {
			t.Errorf("hook の打ち切り（9 秒）より前に終わるはず: %v", g.elapsed)
		}
	}
	scenario{name: "持ち時間", setup: func(s *sandbox) { s.mkdir("proj") },
		steps: []step{
			{name: "本文が遅くても ID と題は出し、受け入れ条件は読み直しを案内する", do: slowShow, mk: call,
				want: func(t *testing.T, s *sandbox, g got) {
					wantContext("SessionStart", []string{"TST-0001 題TST-0001", "TST-0005 題TST-0005", "looptrack issue show TST-0001"}, []string{"遅い条件"})(t, s, g)
					within(t, g)
				}},
			{name: "summary が遅いときは取得できなかった旨を出す（何も出さないことはしない）", do: slowSummary, mk: call,
				want: func(t *testing.T, s *sandbox, g got) {
					wantContext("SessionStart", []string{"取得できませんでした"}, nil)(t, s, g)
					within(t, g)
				}},
		}}.run(t)
}
