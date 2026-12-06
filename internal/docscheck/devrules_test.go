package docscheck

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// このリポジトリの .claude/rules（開発用の AI セッションが起動時に読む rules）が、kit/loop/rules の
// 日本語版だけを辿ることを確かめる。導入先には日本語版しか置かれないので、英語版（en/）まで読み込ませると
// 起動時の指示文が無駄に膨らむ。kit の rules を直したら開発のセッションにそのまま効く経路は、
// ファイル単位のシンボリックリンクで残してある。
//
// .claude/ は公開物に入らない（.gitattributes の export-ignore）ので、公開側の作業ツリーには無い。
// 無いときは検査の対象外として通す。

// reachableMD は root からシンボリックリンクを辿って届く .md の実体のパスを返す。
func reachableMD(t *testing.T, root string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if depth > 8 {
			t.Fatalf("%s: 入れ子が深すぎます", dir)
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range ents {
			p := filepath.Join(dir, e.Name())
			st, err := os.Stat(p) // リンクを辿る
			if err != nil {
				t.Errorf("%s: リンクが切れています: %v", p, err)
				continue
			}
			if st.IsDir() {
				walk(p, depth+1)
				continue
			}
			if strings.HasSuffix(e.Name(), ".md") {
				abs, err := filepath.Abs(p)
				if err != nil {
					t.Fatal(err)
				}
				real, err := filepath.EvalSymlinks(abs)
				if err != nil {
					t.Fatal(err)
				}
				out[real] = true
			}
		}
	}
	walk(root, 0)
	return out
}

func TestDevRulesFollowJapaneseKitRulesOnly(t *testing.T) {
	rulesDir := "../../.claude/rules"
	if _, err := os.Stat(rulesDir); err != nil {
		t.Skipf(".claude/rules がありません（公開物には入らないので対象外）: %v", err)
	}
	kitRules, err := filepath.EvalSymlinks("../../kit/loop/rules")
	if err != nil {
		t.Fatal(err)
	}
	kitRules, err = filepath.Abs(kitRules)
	if err != nil {
		t.Fatal(err)
	}
	enDir := filepath.Join(kitRules, "en") + string(filepath.Separator)

	// 対照: 日本語版が 1 本も数えられないなら、下の検査は空振りしている。
	want, err := filepath.Glob(filepath.Join(kitRules, "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(want) == 0 {
		t.Fatal("前提が崩れています: kit/loop/rules に日本語版の .md が 1 本もありません")
	}
	sort.Strings(want)

	reach := reachableMD(t, rulesDir)
	for _, w := range want {
		if !reach[w] {
			t.Errorf(".claude/rules から辿れません（kit/loop/rules に足したら .claude/rules/looptrack-loop にリンクを足す）: %s", w)
		}
	}
	for r := range reach {
		if strings.HasPrefix(r, enDir) {
			t.Errorf(".claude/rules が英語版を辿っています（起動時の指示文が膨らみます）: %s", r)
		}
	}
}
