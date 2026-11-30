package hookio

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// logRunOpts は記録つきの RunOptions（置き場は path）。mode は HookLogEnv の値（"" なら設定しない）。
func logRunOpts(t *testing.T, mode string, path string) RunOptions {
	t.Helper()
	kv := []string{"CLAUDECODE", "1"}
	if mode != "" {
		kv = append(kv, HookLogEnv, mode)
	}
	opts, _, err := ParseArgs([]string{"--agent", "claude-code"}, envOf(kv...))
	if err != nil {
		t.Fatal(err)
	}
	opts.Parse.GitRoot = func(string) string { return "" }
	opts.Parse.Getwd = func() string { return "/w" }
	opts.HookName = "pre-tool-git-guard"
	opts.LogPath = func(Event) string { return path }
	opts.Now = func() time.Time { return time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC) }
	return opts
}

func readLogLines(t *testing.T, path string) []map[string]any {
	t.Helper()
	// main の記録に、error と timeout を別に書く記録（ErrorLogPath）を足して読む
	return readOnly(t, path, ErrorLogPath(path))
}

// readOnly は paths のうち読めたファイルの行を順に返す（どれも読めなければ失敗）。1 つのファイルだけを見たいときはそれだけを渡す。
func readOnly(t *testing.T, paths ...string) []map[string]any {
	t.Helper()
	var b []byte
	var err error
	found := false
	for _, p := range paths {
		x, e := os.ReadFile(p)
		if e != nil {
			err = e
			continue
		}
		found = true
		b = append(b, x...)
	}
	if !found {
		t.Fatalf("記録が読めない: %v", err)
	}
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		m := map[string]any{}
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("JSONL の 1 行として読めない: %q: %v", l, err)
		}
		out = append(out, m)
	}
	return out
}

const logPreToolInput = `{"hook_event_name":"PreToolUse","session_id":"sess-1","agent_id":"sub-9","tool_name":"Bash","tool_input":{"command":"git reset --hard"}}`

func denyWithKind(Event) (Result, error) {
	return Result{Deny: "止める理由の文面", Kind: "git-guard: reset_hard"}, nil
}

// TestHookLogModes は、HookLogEnv を設定しないと止めた判定（deny）は記録して pass は記録せず、"1" なら pass も記録し、
// "0" なら deny も記録せず置き場のディレクトリも作らないこと。"0" と "1" 以外の値は設定しないときと同じに読む。
// どの場合も出力と終了コードは記録の有無で変わらない。記録する側と記録しない側を同じテストで確かめる。
// deny の記録は 7 欄の値の完全一致と、コマンド・理由の文面・入力の鍵が入らないことまで見る。
func TestHookLogModes(t *testing.T) {
	pass := func(Event) (Result, error) { return Result{}, nil }
	cases := []struct {
		name, mode string
		h          Handler
		want       string // 記録される判定の語（"" なら置き場も作らない）
	}{
		{"既定の deny は記録する", "", denyWithKind, DecisionDeny},
		{"既定の pass は記録しない", "", pass, ""},
		{"1 なら pass も記録する", "1", pass, DecisionPass},
		{"1 でも deny は記録する", "1", denyWithKind, DecisionDeny},
		{"0 なら deny も記録しない", "0", denyWithKind, ""},
		{"0 と 1 以外の値は既定と同じ（deny）", "true", denyWithKind, DecisionDeny},
		{"0 と 1 以外の値は既定と同じ（pass）", "yes", pass, ""},
	}
	var baseOut bytes.Buffer
	baseCode := Run(strings.NewReader(logPreToolInput), &baseOut, nil, logRunOpts(t, "0", filepath.Join(t.TempDir(), "x", "hook-log.jsonl")), denyWithKind)
	if !strings.Contains(baseOut.String(), `"permissionDecision":"deny"`) {
		t.Fatalf("前提が崩れています（本体の deny が出ていない）: %q", baseOut.String())
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "state", ".looptrack-freshness")
			path := filepath.Join(dir, "hook-log.jsonl")
			var out bytes.Buffer
			code := Run(strings.NewReader(logPreToolInput), &out, nil, logRunOpts(t, c.mode, path), c.h)
			if code != 0 {
				t.Errorf("exit %d", code)
			}
			if c.want == DecisionDeny && (code != baseCode || out.String() != baseOut.String()) {
				t.Errorf("記録の有無で出力が変わった: %d %q / %d %q", code, out.String(), baseCode, baseOut.String())
			}
			if c.want == "" {
				if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("記録しないはずなのに置き場ができた: %v", err)
				}
				return
			}
			lines := readLogLines(t, path)
			if len(lines) != 1 || lines[0]["decision"] != c.want {
				t.Fatalf("記録 %v, want decision %s の 1 行", lines, c.want)
			}
			if c.want != DecisionDeny {
				return
			}
			// deny の 1 行は 7 欄だけで、どの欄も想定の値（欄を足すと落ちる）
			want := map[string]any{
				"ts": "2026-09-29T12:00:00Z", "hook": "pre-tool-git-guard", "event": "PreToolUse", "decision": "deny",
				"session": "sess-1", "subagent": "sub-9", "kind": "git-guard: reset_hard",
			}
			for k, v := range want {
				if lines[0][k] != v {
					t.Errorf("%s = %v, want %v", k, lines[0][k], v)
				}
			}
			if len(lines[0]) != len(want) {
				t.Errorf("項目が想定の外にある: %v", lines[0])
			}
			b, _ := os.ReadFile(path)
			for _, leak := range []string{"git reset", "止める理由", "tool_input", "command"} {
				if strings.Contains(string(b), leak) {
					t.Errorf("記録に %q が入った: %s", leak, b)
				}
			}
		})
	}
}

// TestHookLogDefaultDecisions は、既定で記録する判定が deny・ask・block・error・timeout・panic で、
// update・context・system・pass は記録しないこと（判定の語ごとに Run を通して確かめる）。
func TestHookLogDefaultDecisions(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		noBlock bool
		timeout time.Duration
		h       Handler
		logged  bool
	}{
		{"deny", logPreToolInput, false, 0, denyWithKind, true},
		{"ask", logPreToolInput, false, 0, func(Event) (Result, error) { return Result{Ask: "a", Kind: "k"}, nil }, true},
		{"block", `{"hook_event_name":"Stop","session_id":"s"}`, false, 0, func(Event) (Result, error) { return Result{Block: "b"}, nil }, true},
		{"error", logPreToolInput, false, 0, func(Event) (Result, error) { return Result{}, errors.New("失敗") }, true},
		{"timeout", logPreToolInput, false, 20 * time.Millisecond, func(Event) (Result, error) {
			time.Sleep(300 * time.Millisecond)
			return Result{}, nil
		}, true},
		{"panic", logPreToolInput, false, 0, func(Event) (Result, error) { panic("壊れた") }, true},
		{"update", logPreToolInput, false, 0, func(Event) (Result, error) { return Result{UpdatedInput: `{"command":"ls"}`}, nil }, false},
		{"context", `{"hook_event_name":"SessionStart","session_id":"s"}`, false, 0, func(Event) (Result, error) { return Result{Context: "c"}, nil }, false},
		{"system", logPreToolInput, true, 0, denyWithKind, false},
		{"pass", logPreToolInput, false, 0, func(Event) (Result, error) { return Result{}, nil }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "hook-log.jsonl")
			opts := logRunOpts(t, "", path)
			opts.Render.NoBlock = c.noBlock
			opts.Timeout = c.timeout
			Run(strings.NewReader(c.input), &bytes.Buffer{}, &bytes.Buffer{}, opts, c.h)
			_, err := os.Stat(path)
			if c.logged {
				if lines := readLogLines(t, path); len(lines) != 1 || lines[0]["decision"] != c.name {
					t.Errorf("既定で記録されない: %v", lines)
				}
				return
			}
			if err == nil {
				t.Errorf("既定で記録された: %v", readLogLines(t, path))
			}
			// 対照: 同じ判定が 1 なら記録される（判定の語が想定どおりで、記録の経路が生きている）
			all := filepath.Join(t.TempDir(), "all.jsonl")
			opts = logRunOpts(t, "1", all)
			opts.Render.NoBlock = c.noBlock
			Run(strings.NewReader(c.input), &bytes.Buffer{}, &bytes.Buffer{}, opts, c.h)
			if lines := readLogLines(t, all); len(lines) != 1 || lines[0]["decision"] != c.name {
				t.Errorf("前提が崩れています（1 で記録した判定の語が %v）", lines)
			}
		})
	}
}

// TestHookLogDecisions は、判定の語が実際に出す形（Normalize の後）と、エラー・時間切れ・panic から決まること。
func TestHookLogDecisions(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		noBlock bool
		timeout time.Duration
		h       Handler
		want    string
		kind    string
	}{
		{"deny", logPreToolInput, false, 0, denyWithKind, DecisionDeny, "git-guard: reset_hard"},
		{"NoBlock なら system（理由の種類は残す）", logPreToolInput, true, 0, denyWithKind, DecisionSystem, "git-guard: reset_hard"},
		{"ask", logPreToolInput, false, 0, func(Event) (Result, error) { return Result{Ask: "a", Kind: "k"}, nil }, DecisionAsk, "k"},
		{"通過（Kind だけでは pass・kind は書かない）", logPreToolInput, false, 0, func(Event) (Result, error) { return Result{Kind: "k"}, nil }, DecisionPass, ""},
		{"Stop の block", `{"hook_event_name":"Stop","session_id":"s"}`, false, 0, func(Event) (Result, error) { return Result{Block: "b", Kind: "markup"}, nil }, DecisionBlock, "markup"},
		{"文脈", `{"hook_event_name":"SessionStart","session_id":"s"}`, false, 0, func(Event) (Result, error) { return Result{Context: "c"}, nil }, DecisionContext, ""},
		{"本体のエラー", logPreToolInput, false, 0, func(Event) (Result, error) { return Result{Deny: "x", Kind: "k"}, errors.New("失敗") }, DecisionError, ""},
		{"panic", logPreToolInput, false, 0, func(Event) (Result, error) { panic("壊れた") }, DecisionPanic, ""},
		{"時間切れ", logPreToolInput, false, 20 * time.Millisecond, func(Event) (Result, error) {
			time.Sleep(300 * time.Millisecond)
			return Result{Deny: "遅い"}, nil
		}, DecisionTimeout, ""},
		{"読めない入力", "{not json", false, 0, denyWithKind, DecisionError, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "hook-log.jsonl")
			opts := logRunOpts(t, "1", path)
			opts.Render.NoBlock = c.noBlock
			opts.Timeout = c.timeout
			if code := Run(strings.NewReader(c.input), &bytes.Buffer{}, &bytes.Buffer{}, opts, c.h); code != 0 {
				t.Errorf("exit %d", code)
			}
			lines := readLogLines(t, path)
			if len(lines) != 1 {
				t.Fatalf("行数 %d", len(lines))
			}
			if lines[0]["decision"] != c.want {
				t.Errorf("decision = %v, want %s", lines[0]["decision"], c.want)
			}
			if got, _ := lines[0]["kind"].(string); got != c.kind {
				t.Errorf("kind = %q, want %q", got, c.kind)
			}
		})
	}
}

// TestHookLogFailOpen は、置き場に書けない（置き場のパスの途中がふつうのファイル）ときも、出力と終了コードが
// 記録なしのときと同じであること。
func TestHookLogFailOpen(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "state")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(blocker, ".looptrack-freshness", "hook-log.jsonl")
	for _, c := range []struct {
		name  string
		input string
		h     Handler
	}{
		{"deny", logPreToolInput, denyWithKind},
		{"通過", logPreToolInput, func(Event) (Result, error) { return Result{}, nil }},
		{"panic", logPreToolInput, func(Event) (Result, error) { panic("壊れた") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			var wantOut, wantErr, gotOut, gotErr bytes.Buffer
			wantCode := Run(strings.NewReader(c.input), &wantOut, &wantErr, logRunOpts(t, "0", bad), c.h)
			gotCode := Run(strings.NewReader(c.input), &gotOut, &gotErr, logRunOpts(t, "1", bad), c.h)
			if gotCode != wantCode || gotOut.String() != wantOut.String() || gotErr.String() != wantErr.String() {
				t.Errorf("書けない置き場で出力が変わった: %d %q %q / want %d %q %q",
					gotCode, gotOut.String(), gotErr.String(), wantCode, wantOut.String(), wantErr.String())
			}
			if _, err := os.Stat(bad); err == nil {
				t.Error("書けないはずの置き場に書けた（前提が崩れています）")
			}
		})
	}
	// 対照: 同じ入力で、書ける置き場なら記録される（書き込みの経路が生きている）
	good := filepath.Join(dir, "ok", "hook-log.jsonl")
	Run(strings.NewReader(logPreToolInput), &bytes.Buffer{}, nil, logRunOpts(t, "", good), denyWithKind)
	if len(readLogLines(t, good)) != 1 {
		t.Error("書ける置き場で記録されない（前提が崩れています）")
	}
}

// TestHookLogRotate は、追記すると HookLogMax を超えるときに 1 世代だけ .1 へ回すこと（前の .1 は消える）。
func TestHookLogRotate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hook-log.jsonl")
	old := bytes.Repeat([]byte("o"), HookLogMax-10)
	if err := os.WriteFile(path, old, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".1", []byte("older"), 0o644); err != nil {
		t.Fatal(err)
	}
	Run(strings.NewReader(logPreToolInput), &bytes.Buffer{}, nil, logRunOpts(t, "", path), denyWithKind)
	b1, err := os.ReadFile(path + ".1")
	if err != nil || !bytes.Equal(b1, old) {
		t.Errorf(".1 が回す前のファイルでない（%d バイト・%v）", len(b1), err)
	}
	if lines := readLogLines(t, path); len(lines) != 1 || lines[0]["decision"] != DecisionDeny {
		t.Errorf("回した後の記録: %v", lines)
	}
	// 上限に届かないうちは回さない（対照）
	Run(strings.NewReader(logPreToolInput), &bytes.Buffer{}, nil, logRunOpts(t, "", path), denyWithKind)
	if lines := readLogLines(t, path); len(lines) != 2 {
		t.Errorf("上限の前で回した: %d 行", len(lines))
	}
	if b, _ := os.ReadFile(path + ".1"); !bytes.Equal(b, old) {
		t.Error("上限の前に .1 が変わった")
	}
}

// TestHookLogDefaultStaysBounded は、既定の範囲で回し続けても、置き場のファイルが本体と <名前>.1 の 2 つから増えず、
// どちらも HookLogMax を超えないこと（既定で入にしても置き場が増え続けない）。
func TestHookLogDefaultStaysBounded(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hook-log.jsonl")
	for round := 0; round < 3; round++ {
		// 上限の手前まで埋めてから既定の範囲で 1 回動かすと、回して新しい本体に 1 行だけ書く
		if err := os.WriteFile(path, bytes.Repeat([]byte("o"), HookLogMax-10), 0o644); err != nil {
			t.Fatal(err)
		}
		Run(strings.NewReader(logPreToolInput), &bytes.Buffer{}, nil, logRunOpts(t, "", path), denyWithKind)
		ents, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(ents) != 2 {
			t.Fatalf("回 %d: 置き場のファイル %d 個（本体と .1 の 2 つのはず）", round, len(ents))
		}
		for _, e := range ents {
			fi, err := e.Info()
			if err != nil || fi.Size() > HookLogMax {
				t.Errorf("回 %d: %s が上限を超えた（%v）", round, e.Name(), err)
			}
		}
		if lines := readLogLines(t, path); len(lines) != 1 {
			t.Fatalf("前提が崩れています（回した後の本体が 1 行でない: %d 行）", len(lines))
		}
	}
}

// TestHookLogReadOnlyDirFailOpen は、置き場のディレクトリが読み取り専用で書けないとき、既定の範囲でも
// 出力と終了コードが記録しないとき（HookLogEnv=0）と同じであること（記録の失敗で hook の判定を変えない）。
func TestHookLogReadOnlyDirFailOpen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ではディレクトリの読み取り専用を chmod で作れない")
	}
	dir := filepath.Join(t.TempDir(), "ro")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	path := filepath.Join(dir, "hook-log.jsonl")
	if f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o644); err == nil {
		_ = f.Close()
		t.Skip("読み取り専用のディレクトリに書けた（root で動いている）")
	}
	for _, h := range []Handler{denyWithKind, func(Event) (Result, error) { panic("壊れた") }} {
		var wantOut, wantErr, gotOut, gotErr bytes.Buffer
		wantCode := Run(strings.NewReader(logPreToolInput), &wantOut, &wantErr, logRunOpts(t, "0", path), h)
		gotCode := Run(strings.NewReader(logPreToolInput), &gotOut, &gotErr, logRunOpts(t, "", path), h)
		if gotCode != wantCode || gotOut.String() != wantOut.String() || gotErr.String() != wantErr.String() {
			t.Errorf("書けない置き場で出力が変わった: %d %q / want %d %q", gotCode, gotOut.String(), wantCode, wantOut.String())
		}
		if _, err := os.Stat(path); err == nil {
			t.Error("書けないはずの置き場に書けた（前提が崩れています）")
		}
	}
}

// TestHookLogRecordFields は、記録の 1 行の型（logRecord）が 7 欄だけで、JSON のキーが決めた名前と順にそろうこと。
// 値が空なら書かない欄（omitempty）を足しても、実際の 1 行を見る検査では落ちないので、型から直接数える。
func TestHookLogRecordFields(t *testing.T) {
	want := []string{"ts", "hook", "event", "decision", "session", "subagent", "kind"}
	rt := reflect.TypeOf(logRecord{})
	var got []string
	for i := 0; i < rt.NumField(); i++ {
		name, _, _ := strings.Cut(rt.Field(i).Tag.Get("json"), ",")
		got = append(got, name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("記録の欄 %v, want %v（欄を足すときはコマンド・プロンプト・理由の文面・パスが入らないかを確かめてから、この一覧を直す）", got, want)
	}
}

// TestResultKindNotRendered は、Kind が出力の JSON に出ず、Normalize・IsZero に影響しないこと。
func TestResultKindNotRendered(t *testing.T) {
	ev := Event{Agent: ClaudeCode, Name: PreToolUse}
	with := Render(ev, Result{Deny: "d", Kind: "secrets: show .env"}, RenderOptions{})
	without := Render(ev, Result{Deny: "d"}, RenderOptions{})
	if with != without {
		t.Errorf("Kind で出力が変わった: %q / %q", with.Stdout, without.Stdout)
	}
	if strings.Contains(with.Stdout, "secrets") || strings.Contains(with.Stdout, "kind") {
		t.Errorf("出力に Kind が出た: %s", with.Stdout)
	}
	if n := Normalize(ClaudeCode, PreToolUse, Result{Ask: "a", Kind: "k"}, RenderOptions{}); n.Kind != "" || n != (Result{Ask: "a"}) {
		t.Errorf("Normalize が Kind を持ち越した: %+v", n)
	}
	if !(Result{Kind: "k"}).IsZero() {
		t.Error("Kind だけの Result は何もしない Result")
	}
	if (Result{Ask: "a", Kind: "k"}).IsZero() {
		t.Error("前提が崩れています（Ask のある Result が空と見なされた）")
	}
	if out := Render(ev, Result{Kind: "k"}, RenderOptions{}); out != (Output{}) {
		t.Errorf("Kind だけの Result で何か出た: %+v", out)
	}
	b, _ := json.Marshal(Result{Deny: "d", Kind: "k"})
	if strings.Contains(string(b), `"k"`) {
		t.Errorf("Result の JSON に Kind が出た: %s", b)
	}
}

// TestErrorLogPath は、error と timeout の記録の置き場が main の隣の別のファイルになること（拡張子が無くても main と別の名前）。
func TestErrorLogPath(t *testing.T) {
	cases := []struct{ in, want string }{
		{filepath.Join("d", ".looptrack-freshness", "hook-log.jsonl"), filepath.Join("d", ".looptrack-freshness", "hook-log-errors.jsonl")},
		{filepath.Join("d", "x"), filepath.Join("d", "x-errors")},
		{"", ""},
	}
	for _, c := range cases {
		got := ErrorLogPath(c.in)
		if got != c.want {
			t.Errorf("ErrorLogPath(%q) = %q, want %q", c.in, got, c.want)
		}
		if c.in != "" && got == c.in {
			t.Errorf("ErrorLogPath(%q) が main と同じ", c.in)
		}
	}
}

// TestHookLogErrorsDoNotPushOutDeny は、error を上限まで書き続けても main の記録（deny の行）が残り回らないこと。
// error と timeout は別のファイルへ書き、そちらが同じ上限と 1 世代で回る。対照として、deny は main へ書く。
// 壊すと（error を main へ戻すと）main が回って deny の行が消え、落ちる。
func TestHookLogErrorsDoNotPushOutDeny(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hook-log.jsonl")
	errPath := ErrorLogPath(path)
	failing := func(Event) (Result, error) { return Result{Failure: "x: unreachable"}, nil }

	Run(strings.NewReader(logPreToolInput), &bytes.Buffer{}, nil, logRunOpts(t, "", path), denyWithKind)
	mainBefore, err := os.ReadFile(path)
	if err != nil || len(mainBefore) == 0 {
		t.Fatalf("前提が崩れています（deny が main に書かれていない）: %v", err)
	}
	for round := 0; round < 3; round++ {
		// error の記録を上限の手前まで埋めてから 1 回動かすと、error の記録だけが回る
		if err := os.WriteFile(errPath, bytes.Repeat([]byte("e"), HookLogMax-10), 0o644); err != nil {
			t.Fatal(err)
		}
		Run(strings.NewReader(logPreToolInput), &bytes.Buffer{}, nil, logRunOpts(t, "", path), failing)
		if lines := readOnly(t, errPath); len(lines) != 1 || lines[0]["decision"] != DecisionError {
			t.Fatalf("回 %d: error の記録 %v", round, lines)
		}
		if fi, err := os.Stat(errPath + ".1"); err != nil || fi.Size() != int64(HookLogMax-10) {
			t.Errorf("回 %d: error の記録が .1 へ回っていない（%v）", round, err)
		}
	}
	mainAfter, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(mainBefore, mainAfter) {
		t.Errorf("error を書いたら main の記録が変わった: %v", err)
	}
	if _, err := os.Stat(path + ".1"); err == nil {
		t.Error("error のせいで main が回った")
	}
	if fi, err := os.Stat(errPath); err != nil || fi.Size() > HookLogMax {
		t.Errorf("error の記録が上限を超えた: %v", err)
	}
}

// TestHookLogTimeoutGoesToErrorFile は、timeout も error と同じ別のファイルへ書くこと。
// panic・deny・ask・block と、HookLogEnv=1 のときの pass は main のまま（対照）。
func TestHookLogTimeoutGoesToErrorFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hook-log.jsonl")
	opts := logRunOpts(t, "1", path)
	order := []string{DecisionTimeout, DecisionPanic, DecisionDeny, DecisionAsk, DecisionBlock, DecisionPass, DecisionError}
	for _, d := range order {
		(&hookLog{opts: opts, decision: d, kind: "k"}).write()
	}
	got := func(p string) (out []string) {
		for _, m := range readOnly(t, p) {
			out = append(out, m["decision"].(string))
		}
		return
	}
	if g := got(ErrorLogPath(path)); !reflect.DeepEqual(g, []string{DecisionTimeout, DecisionError}) {
		t.Errorf("error の記録 %v, want [timeout error]", g)
	}
	if g := got(path); !reflect.DeepEqual(g, []string{DecisionPanic, DecisionDeny, DecisionAsk, DecisionBlock, DecisionPass}) {
		t.Errorf("main の記録 %v, want [panic deny ask block pass]", g)
	}
}
