package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

// dbLeaks は name の DB が雛形から作った直後と違うところを並べる（行・適用記録・AUTO_INCREMENT・権限・形）。
func dbLeaks(t *testing.T, admin *sql.DB, name string) []string {
	t.Helper()
	ctx := context.Background()
	tmpl, err := mysqlTemplate(testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, table := range tmpl.tableNames {
		if table == "schema_migrations" {
			continue
		}
		var has bool
		if err := admin.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM `"+name+"`.`"+table+"`)").Scan(&has); err != nil {
			t.Fatal(err)
		}
		if has {
			out = append(out, "行が残っている: "+table)
		}
	}
	var n int
	var maxV sql.NullInt64
	if err := admin.QueryRowContext(ctx, "SELECT COUNT(*), MAX(version) FROM `"+name+"`.schema_migrations").Scan(&n, &maxV); err != nil {
		t.Fatal(err)
	}
	if last := tmpl.migrations[len(tmpl.migrations)-1].version; n != len(tmpl.migrations) || maxV.Int64 != last {
		out = append(out, fmt.Sprintf("適用記録が違う: %d 行・最大 %d（雛形は %d 行・最大 %d）", n, maxV.Int64, len(tmpl.migrations), last))
	}
	ai, err := autoIncrements(ctx, admin, name)
	if err != nil {
		t.Fatal(err)
	}
	for table, v := range ai {
		if v != tmpl.autoIncrement[table] {
			out = append(out, fmt.Sprintf("AUTO_INCREMENT が違う: %s %d（雛形は %d）", table, v, tmpl.autoIncrement[table]))
		}
	}
	if p, err := dbPrivileges(ctx, admin, name); err != nil {
		t.Fatal(err)
	} else if p != 0 {
		out = append(out, fmt.Sprintf("権限が残っている: %d 行", p))
	}
	shape, err := schemaShape(ctx, admin, name)
	if err != nil {
		t.Fatal(err)
	}
	if !sameLines(withoutMigrations(shape), tmpl.shape) {
		out = append(out, "形が違う")
	}
	return out
}

func hasLeak(leaks []string, prefix string) bool {
	for _, l := range leaks {
		if strings.HasPrefix(l, prefix) {
			return true
		}
	}
	return false
}

// newTestPool は使い回しを有効にした置き場を作り、テストの終わりに中の DB を全部消す。
func newTestPool(t *testing.T) *dbPool {
	t.Helper()
	requireMySQL(t)
	p := &dbPool{enabled: true}
	t.Cleanup(p.close)
	return p
}

func dbExists(t *testing.T, admin *sql.DB, name string) bool {
	t.Helper()
	var n int
	if err := admin.QueryRow("SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?", name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// TestMySQLPoolResetsRowsAndAutoIncrement は、前のテストが入れた行・適用記録・進めた AUTO_INCREMENT が
// 使い回した次のテストに持ち越されないことを確かめる。対照として、汚した直後の DB では dbLeaks がそれぞれを見つける。
func TestMySQLPoolResetsRowsAndAutoIncrement(t *testing.T) {
	p := newTestPool(t)
	var first string
	t.Run("汚す", func(t *testing.T) {
		db, name, _ := p.open(t)
		first = name
		for i := range 3 {
			if _, err := db.Exec("INSERT INTO projects (slug, prefix, width, name) VALUES (?, ?, 4, ?)", fmt.Sprintf("p%d", i), fmt.Sprintf("P%d", i), "x"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec("INSERT INTO schema_migrations (version, name) VALUES (9999, '9999_extra.sql')"); err != nil {
			t.Fatal(err)
		}
		leaks := dbLeaks(t, p.admin, name)
		for _, want := range []string{"行が残っている: projects", "適用記録が違う", "AUTO_INCREMENT が違う: projects"} {
			if !hasLeak(leaks, want) {
				t.Fatalf("前提が崩れています: 汚した DB で dbLeaks が %q を見つけない（%v）", want, leaks)
			}
		}
	})
	t.Run("次のテスト", func(t *testing.T) {
		db, name, _ := p.open(t)
		if name != first {
			t.Fatalf("前提が崩れています: DB が使い回されていない（%s の次に %s。消した理由 %v）", first, name, p.dropped)
		}
		if leaks := dbLeaks(t, p.admin, name); len(leaks) != 0 {
			t.Fatalf("前のテストの状態が持ち越された: %v", leaks)
		}
		var id int64
		if _, err := db.Exec("INSERT INTO projects (slug, prefix, width, name) VALUES ('q', 'Q', 4, 'x')"); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow("SELECT id FROM projects WHERE slug = 'q'").Scan(&id); err != nil || id != 1 {
			t.Fatalf("使い回した DB の最初の projects.id = %d, %v（1 を期待）", id, err)
		}
	})
	if p.created != 1 || p.reused != 1 {
		t.Fatalf("作った %d 個・使い回した %d 回（1 と 1 を期待）", p.created, p.reused)
	}
}

// TestMySQLPoolDropsWhatItCannotReset は、揃えられない持ち越し（権限・接続・形・DB の照合順序）が残った DB を
// 使い回さずに DROP することを確かめる。それぞれ、残した状態を dbLeaks か接続の数が見つけることも対照として確かめる。
func TestMySQLPoolDropsWhatItCannotReset(t *testing.T) {
	cases := []struct {
		reason string
		dirty  func(t *testing.T, p *dbPool, db *sql.DB, name string, c *mysql.Config)
	}{
		{"権限が残っている", func(t *testing.T, p *dbPool, _ *sql.DB, name string, _ *mysql.Config) {
			user := "im_pool_" + name[len(name)-6:]
			if _, err := p.admin.Exec("CREATE USER '" + user + "'@'%' IDENTIFIED BY 'x0Aa1!x0Aa1!'"); err != nil {
				t.Fatal(err)
			}
			// open の後に t.Cleanup で消すと DB を戻す判定より先に動くので、汚す側のテストが終わった後に親が消す。
			pendingUsers = append(pendingUsers, user)
			for _, stmt := range []string{
				"GRANT SELECT ON " + name + ".* TO '" + user + "'@'%'",
				"GRANT INSERT ON " + name + ".projects TO '" + user + "'@'%'",
			} {
				if _, err := p.admin.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			}
			if !hasLeak(dbLeaks(t, p.admin, name), "権限が残っている") {
				t.Fatal("前提が崩れています: GRANT の後で dbLeaks が権限を見つけない")
			}
		}},
		{"形が変わった", func(t *testing.T, p *dbPool, db *sql.DB, name string, _ *mysql.Config) {
			if _, err := db.Exec("ALTER TABLE projects ADD COLUMN extra_col INT NULL"); err != nil {
				t.Fatal(err)
			}
			if !hasLeak(dbLeaks(t, p.admin, name), "形が違う") {
				t.Fatal("前提が崩れています: 列を足した後で dbLeaks が形の違いを見つけない")
			}
		}},
		{"形が変わった", func(t *testing.T, p *dbPool, _ *sql.DB, name string, _ *mysql.Config) {
			if _, err := p.admin.Exec("ALTER DATABASE " + name + " COLLATE utf8mb4_general_ci"); err != nil {
				t.Fatal(err)
			}
			if !hasLeak(dbLeaks(t, p.admin, name), "形が違う") {
				t.Fatal("前提が崩れています: DB の照合順序を変えた後で dbLeaks が形の違いを見つけない")
			}
		}},
		{"接続が残っている", func(t *testing.T, _ *dbPool, _ *sql.DB, _ string, c *mysql.Config) {
			other, err := sql.Open("mysql", c.FormatDSN())
			if err != nil {
				t.Fatal(err)
			}
			if err := other.Ping(); err != nil {
				t.Fatal(err)
			}
			pendingDBs = append(pendingDBs, other)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.reason, func(t *testing.T) {
			pendingUsers, pendingDBs = nil, nil
			p := newTestPool(t)
			var first string
			t.Run("汚す", func(t *testing.T) {
				db, name, c := p.open(t)
				first = name
				tc.dirty(t, p, db, name, c)
			})
			for _, o := range pendingDBs {
				o.Close()
			}
			for _, u := range pendingUsers {
				p.admin.Exec("DROP USER '" + u + "'@'%'") //nolint:errcheck
			}
			if p.dropped[tc.reason] != 1 {
				t.Fatalf("理由 %q で消した数 = %d（1 を期待。消した理由 %v）", tc.reason, p.dropped[tc.reason], p.dropped)
			}
			if dbExists(t, p.admin, first) {
				t.Fatalf("揃えられない DB %s が消えていない", first)
			}
			t.Run("次のテスト", func(t *testing.T) {
				_, name, _ := p.open(t)
				if name == first {
					t.Fatalf("揃えられない DB %s が使い回された", first)
				}
				if leaks := dbLeaks(t, p.admin, name); len(leaks) != 0 {
					t.Fatalf("新しく作った DB に持ち越しがある: %v", leaks)
				}
			})
		})
	}
}

// 汚す側のテストが残した利用者と接続。DB を戻す判定（give）の後で片付ける。
var (
	pendingUsers []string
	pendingDBs   []*sql.DB
)

// TestMySQLPoolDisabledDrops は、Run を通らない（使い回しが無効の）ときに使い終わった DB を DROP することを確かめる。
func TestMySQLPoolDisabledDrops(t *testing.T) {
	requireMySQL(t)
	p := &dbPool{}
	t.Cleanup(p.close)
	var first string
	t.Run("使う", func(t *testing.T) {
		_, first, _ = p.open(t)
	})
	if dbExists(t, p.admin, first) || p.dropped["使い回しが無効"] != 1 || len(p.free) != 0 {
		t.Fatalf("使い回しが無効なのに DB %s が残っている（消した理由 %v・置き場 %v）", first, p.dropped, p.free)
	}
}

// 使い終わった時点で接続が残っていても、締切までに閉じれば使い回す。
// 対照として、同じ形で接続を閉じないと「接続が残っている」で消すことも確かめる。
func TestMySQLPoolWaitsForClosingConnections(t *testing.T) {
	for _, closeIt := range []bool{true, false} {
		name := "締切までに閉じる"
		if !closeIt {
			name = "閉じない（対照）"
		}
		t.Run(name, func(t *testing.T) {
			p := newTestPool(t)
			p.connWait = 3 * time.Second
			var other *sql.DB
			var first string
			t.Run("使う", func(t *testing.T) {
				_, n, c := p.open(t)
				first = n
				var err error
				if other, err = sql.Open("mysql", c.FormatDSN()); err != nil {
					t.Fatal(err)
				}
				if err := other.Ping(); err != nil {
					t.Fatal(err)
				}
				if closeIt {
					// 後片付け（reset）が接続を数え始めてから閉じる。
					time.AfterFunc(300*time.Millisecond, func() { other.Close() })
				}
			})
			if !closeIt {
				other.Close()
			}
			if closeIt {
				if len(p.dropped) != 0 {
					t.Fatalf("締切までに閉じた接続のある DB を消した（理由 %v）", p.dropped)
				}
				if !dbExists(t, p.admin, first) {
					t.Fatalf("使い回せる DB %s が消えている", first)
				}
			} else if p.dropped["接続が残っている"] != 1 {
				t.Fatalf("前提が崩れています: 閉じない接続のある DB を「接続が残っている」で消していない（理由 %v）", p.dropped)
			}
		})
	}
}
