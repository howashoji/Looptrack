package testutil

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/migrations"
)

// schemaShapeSet は schemaShape の行を集合で返す。
func schemaShapeSet(t *testing.T, db *sql.DB, schema string) map[string]bool {
	t.Helper()
	lines, err := schemaShape(context.Background(), db, schema)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, l := range lines {
		out[l] = true
	}
	return out
}

// shapeDiff は片方にしかない行を並べる。同じ形なら空。
func shapeDiff(a, b map[string]bool) []string {
	var d []string
	for k := range a {
		if !b[k] {
			d = append(d, "雛形だけ: "+k)
		}
	}
	for k := range b {
		if !a[k] {
			d = append(d, "Migrate だけ: "+k)
		}
	}
	return d
}

func requireMySQL(t *testing.T) {
	t.Helper()
	if os.Getenv("LOOPTRACK_TEST_DSN") == "" || Dialect() == "" {
		skipWithoutDB(t)
		t.Skip("LOOPTRACK_TEST_DSN が未設定のため MySQL の雛形のテストを省略")
	}
}

// TestMySQLTemplateMatchesMigrate は、雛形から作った DB と全マイグレーションを流した DB が
// information_schema の上で同じ形（表・列・索引・外部キー・制約・適用記録）であることを確かめる。
func TestMySQLTemplateMatchesMigrate(t *testing.T) {
	requireMySQL(t)
	fromTemplate, tmplName, _ := migrated(t)
	fresh, freshName, _ := emptyMySQLDB(t)
	if _, err := store.Migrate(context.Background(), fresh, migrations.FS); err != nil {
		t.Fatal(err)
	}
	a := schemaShapeSet(t, fromTemplate, tmplName)
	b := schemaShapeSet(t, fresh, freshName)
	// 比べる対象が空だと、何も比べずに一致する。外部キーと適用記録が読めていることも確かめる。
	for _, kind := range []string{"table|", "column|", "index|", "fk_column|", "fk_rule|", "migration|"} {
		n := 0
		for k := range b {
			if strings.HasPrefix(k, kind) {
				n++
			}
		}
		if n == 0 {
			t.Fatalf("前提が崩れています: Migrate した DB から %s の行が 1 つも読めない", strings.TrimSuffix(kind, "|"))
		}
	}
	if d := shapeDiff(a, b); len(d) != 0 {
		t.Fatalf("雛形から作った DB と Migrate した DB の形が違う（%d 行）:\n%s", len(d), strings.Join(d, "\n"))
	}
	// 雛形から作った DB に Migrate を流しても、適用するものが無い。
	applied, err := store.Migrate(context.Background(), fromTemplate, migrations.FS)
	if err != nil || len(applied) != 0 {
		t.Fatalf("雛形から作った DB への Migrate = %v, %v（適用 0 件を期待）", applied, err)
	}
}

// TestMySQLTemplateShapeDetectsDifference は対照として、形が違えば比較が差を出すことを確かめる
// （外部キーが欠けたとき・列が増えたとき・適用記録が欠けたとき）。
func TestMySQLTemplateShapeDetectsDifference(t *testing.T) {
	requireMySQL(t)
	ref, refName, _ := migrated(t)
	base := schemaShapeSet(t, ref, refName)

	cases := []struct {
		name  string
		alter func(t *testing.T, db *sql.DB, schema string)
		want  string
	}{
		{"外部キーが欠ける（CREATE TABLE … LIKE で作ったときと同じ）", func(t *testing.T, db *sql.DB, schema string) {
			var table, fk string
			if err := db.QueryRow(`SELECT TABLE_NAME, CONSTRAINT_NAME FROM information_schema.REFERENTIAL_CONSTRAINTS
WHERE CONSTRAINT_SCHEMA = ? ORDER BY TABLE_NAME, CONSTRAINT_NAME LIMIT 1`, schema).Scan(&table, &fk); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("ALTER TABLE `" + table + "` DROP FOREIGN KEY `" + fk + "`"); err != nil {
				t.Fatal(err)
			}
		}, "fk_rule|"},
		{"列が増える", func(t *testing.T, db *sql.DB, _ string) {
			if _, err := db.Exec("ALTER TABLE schema_migrations ADD COLUMN extra_col INT NULL"); err != nil {
				t.Fatal(err)
			}
		}, "column|schema_migrations|extra_col"},
		{"適用記録が欠ける", func(t *testing.T, db *sql.DB, _ string) {
			if _, err := db.Exec("DELETE FROM schema_migrations ORDER BY version DESC LIMIT 1"); err != nil {
				t.Fatal(err)
			}
		}, "migration|"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, name, _ := migrated(t)
			if d := shapeDiff(base, schemaShapeSet(t, db, name)); len(d) != 0 {
				t.Fatalf("前提が崩れています: 変える前から形が違う:\n%s", strings.Join(d, "\n"))
			}
			tc.alter(t, db, name)
			d := shapeDiff(base, schemaShapeSet(t, db, name))
			found := false
			for _, l := range d {
				if strings.Contains(l, tc.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("形を変えたのに比較が %q を含む差を出さない（差 %d 行）:\n%s", tc.want, len(d), strings.Join(d, "\n"))
			}
		})
	}
}
