package docscheck

import (
	"os/exec"
	"strings"
	"testing"
)

// クライアント側（hook・CLI・kitinit）はサーバの内部（service・store・auth・setupwiz）を取り込まない。
// 取り込むと、hook の実行ファイルの依存にサーバの全体が入る。
func TestClientPackagesDoNotDependOnServerInternals(t *testing.T) {
	roots := []string{
		"./internal/client/hook/core",
		"./internal/client/hook/loop",
		"./internal/client/cli",
		"./internal/client/kitinit",
	}
	forbidden := []string{
		"github.com/howashoji/looptrack/internal/service",
		"github.com/howashoji/looptrack/internal/store",
		"github.com/howashoji/looptrack/internal/auth",
		"github.com/howashoji/looptrack/internal/setupwiz",
	}
	listDeps := func(root string) map[string]bool {
		t.Helper()
		cmd := exec.Command("go", "list", "-deps", root)
		cmd.Dir = repoRoot
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list -deps %s: %v", root, err)
		}
		deps := map[string]bool{}
		for _, l := range strings.Fields(string(out)) {
			deps[l] = true
		}
		return deps
	}
	// 対照: サーバの依存には禁止の 4 つが全部入る（一覧の綴りを誤ると、クライアント側の検査が空振りで緑になる）
	server := listDeps("./internal/server")
	for _, f := range forbidden {
		if !server[f] {
			t.Fatalf("前提が崩れています: ./internal/server の依存に %s がありません（禁止の一覧の綴りを確かめてください）", f)
		}
	}
	for _, root := range roots {
		deps := listDeps(root)
		// 対照: 依存の一覧が空でないこと（go list が働いた証拠）
		if !deps["github.com/howashoji/looptrack/internal/domain"] && !deps["fmt"] {
			t.Fatalf("前提が崩れています: %s の依存の一覧が読めていません", root)
		}
		for _, f := range forbidden {
			if deps[f] {
				t.Errorf("%s の依存に %s が入っています", root, f)
			}
		}
	}
}
