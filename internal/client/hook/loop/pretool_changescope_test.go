package loop

// pre-tool-scope-guard の変更範囲の確認（pretool_changescope.go）。写しは hookstate の置き場（sandbox の HOME の下）に
// テストが直接書き、取り直しの応答はスタブの CLI（testdata/stubcli）が返す `looptrack issue summary --limit 0 --json` で与える。

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	clientenv "github.com/howashoji/looptrack/internal/client/env"
	"github.com/howashoji/looptrack/internal/client/hookstate"
	"github.com/howashoji/looptrack/internal/client/jsonorder"
	"github.com/howashoji/looptrack/internal/client/usagesnap"
)

const csSession = "s1"

// csVars は hook とテストが同じ写しの置き場を見るための環境（sandbox の中だけを置き場にする）。
func csVars(s *sandbox) map[string]string {
	home := s.p("home")
	return map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": filepath.Join(home, "cfg"), "APPDATA": filepath.Join(home, "appdata"),
		"LOOPTRACK_API_URL": "https://issues.example.invalid/lt", "LOOPTRACK_PROJECT": "demo",
	}
}

// csSave は summary の応答（in_progress の JSON の配列）からこのセッションの写しを書く。
func csSave(s *sandbox, inProgress string) {
	s.t.Helper()
	o, err := jsonorder.DecodeObject([]byte(`{"in_progress":` + inProgress + `}`))
	if err != nil {
		s.t.Fatal(err)
	}
	e := clientenv.FromMap(csVars(s))
	hookstate.SaveFromSummary(e, csSession, o)
	if _, ok := hookstate.SessionScope(e, csSession); !ok {
		s.t.Fatal("写しを書けません（前提が崩れています）")
	}
}

// csScopeDir は写しの置き場（hookstate の session-scope/<鍵>）。
func csScopeDir(s *sandbox) string {
	e := clientenv.FromMap(csVars(s))
	return filepath.Join(usagesnap.StateDir(e), "session-scope", usagesnap.ProjectKey(e.Value(clientenv.APIURL), e.Value(clientenv.Project)))
}

// csChanged は「着手中のものが変わった」印を打つ。写し（あれば）の時刻を 1 分戻し、印のほうが確実に新しくなるようにする
// （印を先の時刻にすると、取り直して書いた写しまで印より古くなる）。
func csChanged(s *sandbox) {
	s.t.Helper()
	e := clientenv.FromMap(csVars(s))
	if cp := filepath.Join(csScopeDir(s), csSession+".json"); s.exists(cp) {
		s.touch(cp, time.Now().Add(-time.Minute))
	}
	hookstate.TouchChanged(e)
	// 印は 1 秒戻す（写しの 1 分前よりは新しい）。同じ時刻は古い扱いなので、更新時刻の刻みが粗い機械で
	// 取り直した写しが印と同じ刻みに入ると、取り直した後も古い扱いに見える
	s.touch(filepath.Join(csScopeDir(s), "changed"), time.Now().Add(-time.Second))
	if !hookstate.Stale(e, csSession) {
		s.t.Fatal("印を打っても写しが古い扱いになりません（前提が崩れています）")
	}
}

func csOwn(id, scope string) string {
	if scope == "" {
		return `{"id":"` + id + `","own_session":true}`
	}
	return `{"id":"` + id + `","own_session":true,"change_scope":` + scope + `}`
}

func csList(items ...string) string { return "[" + strings.Join(items, ",") + "]" }

func TestChangeScopeGuard(t *testing.T) {
	setup := func(s *sandbox) {
		s.git("init", "-q", s.p("proj"))
		s.git("-C", s.p("proj"), "commit", "-q", "--allow-empty", "-m", "init")
		s.git("-C", s.p("proj"), "worktree", "add", "-q", s.p("proj", ".claude", "worktrees", "wt"))
	}
	// edit は Edit・Write などの呼び出し（file_path は proj からの相対か絶対）。extra は環境と入力の上書き
	type opt struct {
		tool    string
		sid     string
		agentID string
		key     string // file_path 以外の鍵（notebook_path）
		raw     bool   // file_path をそのまま渡す（相対パス）
		env     map[string]string
		noAPI   bool
	}
	edit := func(rel string, o opt) func(*sandbox) call {
		return func(s *sandbox) call {
			env := csVars(s)
			env["CLAUDE_PROJECT_DIR"] = s.p("proj")
			if o.noAPI {
				delete(env, "LOOPTRACK_API_URL")
			}
			for k, v := range o.env {
				env[k] = v
			}
			tool := o.tool
			if tool == "" {
				tool = "Edit"
			}
			sid := o.sid
			if sid == "" {
				sid = csSession
			}
			p := rel
			if !o.raw {
				p = s.p(append([]string{"proj"}, strings.Split(rel, "/")...)...)
			}
			key := o.key
			if key == "" {
				key = "file_path"
			}
			in := map[string]any{"session_id": sid, "cwd": s.p("proj"), "hook_event_name": "PreToolUse", "tool_name": tool,
				"tool_input": map[string]any{key: p, "old_string": "a", "new_string": "b", "content": "x"}}
			if o.agentID != "" {
				in["agent_id"] = o.agentID
				in["agent_type"] = "general-purpose"
			}
			return call{hook: "pre-tool-scope-guard", env: env, input: jsonInput(in)}
		}
	}
	askWith := func(words ...string) func(*testing.T, *sandbox, got) {
		return func(t *testing.T, s *sandbox, g got) {
			t.Helper()
			wantAsk(t, s, g)
			for _, w := range words {
				if !strings.Contains(g.res.Ask, w) {
					t.Errorf("確認の文に「%s」が無い:\n%s", w, g.res.Ask)
				}
			}
		}
	}
	quiet := wantQuiet
	save := func(items ...string) func(*sandbox) { return func(s *sandbox) { csSave(s, csList(items...)) } }
	domainOnly := `{"touch":["internal/domain/**"],"avoid":[]}`

	scenario{name: "触るの外は確認し、中は通す（同じ手順の中で両方）", setup: setup, steps: []step{
		{name: "触る internal/domain/** で web.go は確認", do: save(csOwn("DEMO-0001", domainOnly)),
			mk: edit("internal/server/web.go", opt{}), want: askWith("[変更範囲]", "internal/server/web.go", "DEMO-0001: internal/domain/**")},
		{name: "同じ写しで domain/date.go は通す", mk: edit("internal/domain/date.go", opt{}), want: quiet},
		{name: "Write も同じ", mk: edit("internal/server/web.go", opt{tool: "Write"}), want: wantAsk},
		{name: "MultiEdit も同じ", mk: edit("internal/server/web.go", opt{tool: "MultiEdit"}), want: wantAsk},
		{name: "NotebookEdit も同じ", mk: edit("internal/server/a.ipynb", opt{tool: "NotebookEdit", key: "notebook_path"}), want: wantAsk},
		{name: "相対パスも同じ", mk: edit("internal/server/web.go", opt{raw: true}), want: wantAsk},
		{name: "Bash の書き込みは見ない（既知の穴）", mk: func(s *sandbox) call {
			c := edit("x", opt{})(s)
			c.input = jsonInput(map[string]any{"session_id": csSession, "cwd": s.p("proj"), "tool_name": "Bash",
				"tool_input": map[string]any{"command": "echo x > internal/server/web.go"}})
			return c
		}, want: quiet},
		{name: "ルートの下の別の作業ツリーでも、その作業ツリーの最上位から照合する（外は確認）",
			mk: edit(".claude/worktrees/wt/internal/server/web.go", opt{}), want: askWith("internal/server/web.go")},
		{name: "ルートの下の別の作業ツリーの中は通す", mk: edit(".claude/worktrees/wt/internal/domain/date.go", opt{}), want: quiet},
		{name: "API の URL が無い構成では見ない", mk: edit("internal/server/web.go", opt{noAPI: true}), want: quiet},
	}}.run(t)

	scenario{name: "触らないはどの触るより先に効く", setup: setup, steps: []step{
		{name: "migrations は確認", do: save(csOwn("DEMO-0001", `{"touch":["internal/**"],"avoid":["internal/store/migrations/**"]}`)),
			mk: edit("internal/store/migrations/0012.sql", opt{}), want: askWith("DEMO-0001", "internal/store/migrations/**")},
		{name: "同じ写しで internal/store/x.go は通す", mk: edit("internal/store/x.go", opt{}), want: quiet},
		{name: "別のイシューの触るに当たっていても確認する",
			do: save(csOwn("DEMO-0001", `{"touch":["internal/**"],"avoid":["internal/store/migrations/**"]}`),
				csOwn("DEMO-0002", `{"touch":["internal/store/migrations/**"],"avoid":[]}`)),
			mk: edit("internal/store/migrations/0012.sql", opt{}), want: wantAsk},
		{name: "触るが空のイシュー（触らないだけ）があれば、触らない以外は通す",
			do:   save(csOwn("DEMO-0001", domainOnly), csOwn("DEMO-0002", `{"touch":[],"avoid":["docs/**"]}`)),
			mk:   edit("internal/server/web.go", opt{}),
			want: quiet},
		{name: "括弧を含むパスの触らない（route group）は確認する",
			do: save(csOwn("DEMO-0001", `{"touch":["app/**"],"avoid":["app/(admin)/**","app/[id]/**"]}`)),
			mk: edit("app/(admin)/page.tsx", opt{}), want: askWith("app/(admin)/**")},
		{name: "角括弧を含むディレクトリ名の触らないも確認する", mk: edit("app/[id]/page.tsx", opt{}), want: askWith("app/[id]/**")},
		{name: "対照: 同じ写しで app/public/page.tsx は通す", mk: edit("app/public/page.tsx", opt{}), want: quiet},
		{name: "末尾の /** の無い角括弧のディレクトリ名の触らないも配下で確認する",
			do: save(csOwn("DEMO-0001", `{"touch":["app/**"],"avoid":["app/[id]"]}`)),
			mk: edit("app/[id]/page.tsx", opt{}), want: askWith("app/[id]")},
	}}.run(t)

	scenario{name: "節の無い着手中・着手中が無い・外したパスは通す", setup: setup, steps: []step{
		{name: "対照: 範囲のあるイシューだけなら web.go は確認", do: save(csOwn("DEMO-0001", domainOnly)),
			mk: edit("internal/server/web.go", opt{}), want: wantAsk},
		{name: "節の無いイシューが 1 件加わると通す", do: save(csOwn("DEMO-0001", domainOnly), csOwn("DEMO-0002", "")),
			mk: edit("internal/server/web.go", opt{}), want: quiet},
		{name: "change_scope が null の項目も節が無いのと同じ", do: save(csOwn("DEMO-0001", domainOnly), csOwn("DEMO-0002", "null")),
			mk: edit("internal/server/web.go", opt{}), want: quiet},
		{name: "着手中が 0 件なら通す", do: save(), mk: edit("internal/server/web.go", opt{}), want: quiet},
		{name: "own_session の無い項目は対象にしない",
			do: save(`{"id":"DEMO-0003","change_scope":` + domainOnly + `}`), mk: edit("internal/server/web.go", opt{}), want: quiet},
		{name: "引き継ぎのファイルは確認しない", do: save(csOwn("DEMO-0001", domainOnly)),
			mk: edit(".claude/memories/handoff.md", opt{}), want: quiet},
		{name: "looptrack の状態ファイル（.looptrack-freshness）は確認しない", mk: edit(".claude/.looptrack-freshness/project.json", opt{}), want: quiet},
		{name: "本文の作業コピー（.looptrack-work）は確認しない", mk: edit(".claude/.looptrack-work/ABC-0001.md", opt{}), want: quiet},
		{name: "完了のマーカー（handoff-pending.d）は確認しない", mk: edit(".claude/handoff-pending.d/s1", opt{}), want: quiet},
		{name: "タスクモードの記録（task-mode.d）は確認しない", mk: edit(".claude/task-mode.d/s1", opt{}), want: quiet},
		{name: "記憶の置き場の MEMORY.md は確認しない", mk: edit(".claude/memories/MEMORY.md", opt{}), want: quiet},
		{name: "記憶の置き場の外の MEMORY.md は確認する", mk: edit("docs/MEMORY.md", opt{}), want: wantAsk},
		{name: ".claude/settings.json は確認する", mk: edit(".claude/settings.json", opt{}), want: wantAsk},
		{name: ".claude/hooks/ の下は確認する", mk: edit(".claude/hooks/x.sh", opt{}), want: wantAsk},
		{name: ".codex/config.toml は確認する", mk: edit(".codex/config.toml", opt{}), want: wantAsk},
		{name: "触らないの下の MEMORY.md は確認する",
			do: save(csOwn("DEMO-0001", `{"touch":["internal/**"],"avoid":["internal/store/migrations/**"]}`)),
			mk: edit("internal/store/migrations/MEMORY.md", opt{}), want: askWith("internal/store/migrations/**")},
		{name: "LOOPTRACK_LOOP_STATE_DIR を明示すればその下は確認しない", mk: func(s *sandbox) call {
			return edit("var/state/x.json", opt{env: map[string]string{"LOOPTRACK_LOOP_STATE_DIR": s.p("proj", "var", "state")}})(s)
		}, want: quiet},
		{name: "対照: LOOPTRACK_LOOP_STATE_DIR の外は確認する", mk: func(s *sandbox) call {
			return edit("var/other/x.json", opt{env: map[string]string{"LOOPTRACK_LOOP_STATE_DIR": s.p("proj", "var", "state")}})(s)
		}, want: wantAsk},
		{name: "範囲を戻す", do: save(csOwn("DEMO-0001", domainOnly))},
		{name: "LOOPTRACK_LOOP_HANDOFF_FILE の引き継ぎも確認しない", mk: func(s *sandbox) call {
			return edit("notes/handoff.md", opt{env: map[string]string{"LOOPTRACK_LOOP_HANDOFF_FILE": s.p("proj", "notes", "handoff.md")}})(s)
		}, want: quiet},
		{name: "対照: 外したパスと同じ写しで web.go は確認", mk: edit("internal/server/web.go", opt{}), want: wantAsk},
	}}.run(t)

	scenario{name: "サブエージェントは親と同じ session_id なら同じ判定", setup: setup, steps: []step{
		{name: "agent_id 付き・同じ session_id は確認", do: save(csOwn("DEMO-0001", domainOnly)),
			mk: edit("internal/server/web.go", opt{agentID: "a1b2c3d4e5f6a7b8c"}), want: wantAsk},
		{name: "agent_id 付き・同じ session_id で範囲の中は通す", mk: edit("internal/domain/date.go", opt{agentID: "a1b2c3d4e5f6a7b8c"}), want: quiet},
		{name: "session_id が違えば（写しが無い・サーバも無い）通す", mk: edit("internal/server/web.go", opt{sid: "s2"}), want: quiet},
	}}.run(t)

	stubCLIExe(t) // go が無ければここから下を省略
	summary := func(items ...string) string {
		return `{"in_progress":` + csList(items...) + `,"in_review":[],"ready":[],"ready_total":0,"counts":{}}`
	}
	withCLI := func(rel string, rules ...stubRule) func(*sandbox) call {
		return func(s *sandbox) call {
			cli := stubCLI(s, "issue-cli", append(rules, stubRule{Exit: 9, Err: "想定外の呼び出し"})...)
			return edit(rel, opt{env: map[string]string{"LOOPTRACK_LOOP_ISSUE_CLI": cli}})(s)
		}
	}
	serverScope := `{"touch":["internal/server/**"],"avoid":[]}`
	fresh := stubRule{Args: "summary --limit 0 --json", Env: "LOOPTRACK_SESSION_ID=" + csSession, Out: summary(csOwn("DEMO-0001", serverScope))}
	down := stubRule{Args: "summary --limit 0 --json", Exit: 1, Err: "サーバに接続できません"}
	scenario{name: "印が新しければ取り直し、届かなければ古い写しで判定する", setup: setup, steps: []step{
		{name: "印が無ければ取り直さない（スタブは呼ばれると失敗する）", do: save(csOwn("DEMO-0001", domainOnly)),
			mk: withCLI("internal/server/web.go"), want: wantAsk},
		{name: "印が新しい: 取り直した新しい範囲（internal/server/**）で web.go を通す", do: csChanged,
			mk: withCLI("internal/server/web.go", fresh), want: all(quiet, func(t *testing.T, s *sandbox, _ got) {
				if hookstate.Stale(clientenv.FromMap(csVars(s)), csSession) {
					t.Error("取り直した後も写しが古い扱いです（写しを書き直していない）")
				}
			})},
		{name: "取り直した写しで date.go は確認（印は無いので取り直さない）", mk: withCLI("internal/domain/date.go"), want: wantAsk},
		{name: "印が新しく、サーバが落ちている: 古い写しで判定する（date.go は確認）", do: csChanged,
			mk: withCLI("internal/domain/date.go", down), want: all(wantAsk, func(t *testing.T, s *sandbox, _ got) {
				if !hookstate.RecentFailure(clientenv.FromMap(csVars(s)), time.Now()) {
					t.Error("取り直しの失敗の時刻が残っていません")
				}
			})},
		{name: "失敗の直後は取り直さない（スタブは呼ばれると失敗する）", mk: withCLI("internal/server/web.go"), want: quiet},
	}}.run(t)

	scenario{name: "写しが無いとき", setup: setup, steps: []step{
		{name: "サーバにも届かなければ何も出さずに通す", mk: withCLI("internal/server/web.go", down), want: quiet},
		{name: "古いサーバ（change_scope の無い応答）では通す", do: func(s *sandbox) {
			_ = os.Remove(filepath.Join(csScopeDir(s), "refresh-failure"))
		}, mk: withCLI("internal/server/web.go", stubRule{Args: "summary --limit 0 --json", Out: summary(csOwn("DEMO-0001", ""))}),
			want: all(quiet, func(t *testing.T, s *sandbox, _ got) {
				// スタブが呼ばれて応答が使われたこと（写しは応答から書かれる。呼ばれなければ写しは無く、失敗の時刻が残る）
				e := clientenv.FromMap(csVars(s))
				sc, ok := hookstate.SessionScope(e, csSession)
				if !ok || len(sc.Issues) != 1 || sc.Issues[0].ID != "DEMO-0001" || sc.Issues[0].ChangeScope != nil {
					t.Errorf("古いサーバの応答から写しが書かれていません（スタブが呼ばれていない）: %v %+v", ok, sc)
				}
				if hookstate.RecentFailure(e, time.Now()) {
					t.Error("取り直しが失敗として記録されました（スタブが呼ばれていない）")
				}
			})},
		{name: "対照: 新しいサーバの範囲では確認する", do: csChanged,
			mk: withCLI("internal/domain/date.go", fresh), want: wantAsk},
	}}.run(t)
}

// TestChangeScopeCopyExpires は、印が無くても写しが hookstate.ScopeMaxAge より古ければ取り直すこと。
// 対照として、期限の中では取り直さない（スタブは呼ばれると失敗する）ことを同じテストで見る。
// 経過は写しの fetched_at を過去に書いて作る（時計の分解能や待つ時間に依らない）。
func TestChangeScopeCopyExpires(t *testing.T) {
	stubCLIExe(t)
	setup := func(s *sandbox) {
		s.git("init", "-q", s.p("proj"))
		s.git("-C", s.p("proj"), "commit", "-q", "--allow-empty", "-m", "init")
	}
	run := func(rel string, rules ...stubRule) func(*sandbox) call {
		return func(s *sandbox) call {
			cli := stubCLI(s, "issue-cli", append(rules, stubRule{Exit: 9, Err: "想定外の呼び出し"})...)
			env := csVars(s)
			env["CLAUDE_PROJECT_DIR"] = s.p("proj")
			env["LOOPTRACK_LOOP_ISSUE_CLI"] = cli
			return call{hook: "pre-tool-scope-guard", env: env, input: jsonInput(map[string]any{"session_id": csSession, "cwd": s.p("proj"),
				"hook_event_name": "PreToolUse", "tool_name": "Edit",
				"tool_input": map[string]any{"file_path": s.p("proj", rel), "old_string": "a", "new_string": "b"}})}
		}
	}
	fresh := stubRule{Args: "summary --limit 0 --json", Env: "LOOPTRACK_SESSION_ID=" + csSession,
		Out: `{"in_progress":` + csList(csOwn("DEMO-0001", `{"touch":["internal/server/**"],"avoid":[]}`)) + `,"in_review":[],"ready":[],"ready_total":0,"counts":{}}`}
	scenario{name: "写しの期限", setup: setup, steps: []step{
		{name: "期限の中では取り直さず、古い範囲で web.go を確認する", do: func(s *sandbox) {
			csSave(s, csList(csOwn("DEMO-0001", `{"touch":["internal/domain/**"],"avoid":[]}`)))
		}, mk: run("internal/server/web.go"), want: wantAsk},
		{name: "期限を過ぎれば取り直し、新しい範囲で web.go を通す", do: func(s *sandbox) {
			past := time.Now().Add(-hookstate.ScopeMaxAge - time.Minute).UTC().Format(time.RFC3339Nano)
			s.write(filepath.Join(csScopeDir(s), csSession+".json"), `{"fetched_at":"`+past+`","issues":[{"id":"DEMO-0001","change_scope":{"touch":["internal/domain/**"],"avoid":[]}}]}`)
			if !hookstate.Stale(clientenv.FromMap(csVars(s)), csSession) {
				s.t.Fatal("過去の時刻の写しが古い扱いになりません（前提が崩れています）")
			}
		}, mk: run("internal/server/web.go", fresh), want: wantQuiet},
	}}.run(t)
}

// TestChangeScopeCopyUnwritable は、写しを書けない（状態の置き場に書けない）ときに、取り直した応答をそのまま判定に使うこと。
// 対照として、取り直す前（印が無い）は古い写しで判定することを同じテストで見る。
func TestChangeScopeCopyUnwritable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ディレクトリの書き込みの権限を外せない（chmod が効かない）ため省略")
	}
	stubCLIExe(t)
	setup := func(s *sandbox) {
		s.git("init", "-q", s.p("proj"))
		s.git("-C", s.p("proj"), "commit", "-q", "--allow-empty", "-m", "init")
	}
	run := func(rel string, rules ...stubRule) func(*sandbox) call {
		return func(s *sandbox) call {
			cli := stubCLI(s, "issue-cli", append(rules, stubRule{Exit: 9, Err: "想定外の呼び出し"})...)
			env := csVars(s)
			env["CLAUDE_PROJECT_DIR"] = s.p("proj")
			env["LOOPTRACK_LOOP_ISSUE_CLI"] = cli
			return call{hook: "pre-tool-scope-guard", env: env, input: jsonInput(map[string]any{"session_id": csSession, "cwd": s.p("proj"),
				"hook_event_name": "PreToolUse", "tool_name": "Edit",
				"tool_input": map[string]any{"file_path": s.p("proj", rel), "old_string": "a", "new_string": "b"}})}
		}
	}
	fresh := stubRule{Args: "summary --limit 0 --json", Env: "LOOPTRACK_SESSION_ID=" + csSession,
		Out: `{"in_progress":` + csList(csOwn("DEMO-0001", `{"touch":["internal/server/**"],"avoid":[]}`)) + `,"in_review":[],"ready":[],"ready_total":0,"counts":{}}`}
	scenario{name: "写しを書けない", setup: setup, steps: []step{
		{name: "対照: 印が無ければ古い写しで web.go を確認する", do: func(s *sandbox) {
			csSave(s, csList(csOwn("DEMO-0001", `{"touch":["internal/domain/**"],"avoid":[]}`)))
		}, mk: run("internal/server/web.go"), want: wantAsk},
		{name: "印が新しく写しを書けない: 取り直した応答の範囲で web.go を通す", do: func(s *sandbox) {
			csChanged(s)
			dir := csScopeDir(s)
			if err := os.Chmod(dir, 0o500); err != nil {
				s.t.Fatal(err)
			}
			s.t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			if f, err := os.CreateTemp(dir, "probe-*"); err == nil {
				_ = f.Close()
				s.t.Skip("権限を外しても書けた（root で走っている）ため省略")
			}
		}, mk: run("internal/server/web.go", fresh), want: wantQuiet},
	}}.run(t)
}

// TestChangeScopeTouchOnMCP は、MCP の next と set_status の後に「変わった」印を打ち、ほかのツールでは打たないこと。
func TestChangeScopeTouchOnMCP(t *testing.T) {
	run := func(tool string) func(*sandbox) call {
		return func(s *sandbox) call {
			env := csVars(s)
			env["CLAUDE_PROJECT_DIR"] = s.p("proj")
			return call{hook: "post-work-complete-handoff-mark", env: env, input: jsonInput(map[string]any{
				"session_id": csSession, "cwd": s.p("proj"), "hook_event_name": "PostToolUse", "tool_name": tool,
				"tool_input": map[string]any{"id": "DEMO-0001", "status": "In Progress"}, "tool_response": map[string]any{"text": "ok"}})}
		}
	}
	stale := func(want bool) func(*testing.T, *sandbox, got) {
		return func(t *testing.T, s *sandbox, _ got) {
			t.Helper()
			if got := hookstate.Stale(clientenv.FromMap(csVars(s)), csSession); got != want {
				t.Errorf("写しが古い扱い = %v、期待 %v", got, want)
			}
		}
	}
	reset := func(s *sandbox) {
		_ = os.Remove(filepath.Join(csScopeDir(s), "changed"))
		csSave(s, csList(csOwn("DEMO-0001", `{"touch":["a/**"],"avoid":[]}`)))
	}
	setup := func(s *sandbox) { s.git("init", "-q", s.p("proj")) }
	scenario{name: "MCP の next・set_status は印を打つ", setup: setup, steps: []step{
		{name: "対照: 読むだけのツールは打たない", do: reset, mk: run("mcp__looptrack__get_issue"), want: stale(false)},
		{name: "next", do: reset, mk: run("mcp__looptrack__next"), want: stale(true)},
		{name: "set_status", do: reset, mk: run("mcp__looptrack__set_status"), want: stale(true)},
		{name: "Copilot の綴り（<サーバ>-set_status）", do: reset, mk: run("looptrack-set_status"), want: stale(true)},
		{name: "mcp_<サーバ>_next の綴り", do: reset, mk: run("mcp_looptrack_next"), want: stale(true)},
		{name: "update_issue（本文を直す）", do: reset, mk: run("mcp__looptrack__update_issue"), want: stale(true)},
		{name: "Copilot の綴り（<サーバ>-update_issue）", do: reset, mk: run("looptrack-update_issue"), want: stale(true)},
	}}.run(t)
}
