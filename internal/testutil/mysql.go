// Package testutil はテスト用の補助（使い捨てのデータベース等）。
package testutil

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-sql-driver/mysql"

	"github.com/howashoji/looptrack/deploy"
	"github.com/howashoji/looptrack/internal/store"
	"github.com/howashoji/looptrack/migrations"
)

// テストの DB は環境変数で選ぶ:
//
//	LOOPTRACK_TEST_DB=mysql   LOOPTRACK_TEST_DSN（DB 名なし・管理者権限）の MySQL に使い捨ての DB を作る（LOOPTRACK_TEST_DSN が無ければ省略）
//	LOOPTRACK_TEST_DB=sqlite  一時ディレクトリの SQLite のファイル（外部サービス不要）
//	LOOPTRACK_TEST_DB=skip    DB を使うテストを省略する
//	未設定             LOOPTRACK_TEST_DSN があれば mysql、無ければ sqlite
//
// 例（deploy/dev/compose.yaml）:
//
//	LOOPTRACK_TEST_DSN='root:imdev@tcp(127.0.0.1:13306)/?parseTime=true' go test ./...      # MySQL
//	LOOPTRACK_TEST_DB=sqlite go test ./...                                                   # SQLite
const (
	DialectMySQL  = "mysql"
	DialectSQLite = "sqlite"
)

// Dialect はテストで使う DB の種類（DialectMySQL / DialectSQLite）を返す。省略するときは "" を返す。
func Dialect() string {
	switch os.Getenv("LOOPTRACK_TEST_DB") {
	case DialectMySQL:
		return DialectMySQL
	case DialectSQLite:
		return DialectSQLite
	case "skip", "none":
		return ""
	}
	if os.Getenv("LOOPTRACK_TEST_DSN") != "" {
		return DialectMySQL
	}
	return DialectSQLite
}

// SQLite はテストの DB が SQLite かを返す。
func SQLite() bool { return Dialect() == DialectSQLite }

func skipWithoutDB(t testing.TB) string {
	t.Helper()
	d := Dialect()
	switch {
	case d == "":
		t.Skip("LOOPTRACK_TEST_DB=skip のため DB を使うテストを省略")
	case d == DialectMySQL && os.Getenv("LOOPTRACK_TEST_DSN") == "":
		t.Skip("LOOPTRACK_TEST_DSN が未設定のため DB を使うテストを省略（deploy/dev/compose.yaml を参照）")
	}
	return d
}

// MigratedDB は使い捨ての DB をマイグレーション済みで返す（DB の種類は Dialect）。
func MigratedDB(t testing.TB) *sql.DB {
	t.Helper()
	if skipWithoutDB(t) == DialectSQLite {
		db, _ := sqliteDB(t)
		return db
	}
	db, _, _ := migrated(t)
	return db
}

// AppDB は MigratedDB と同じ使い捨ての DB に、本番と同じ権限（deploy/grants.sql）のアプリ用ユーザーを作り、
// 管理者の接続とアプリ用ユーザーの接続を返す。サーバをアプリ用ユーザーで動かし、権限不足を統合テストで検出するため。
// SQLite には利用者の権限が無いので、同じファイルへの別の接続を 2 つ返す（追記専用はトリガで担保する）。
func AppDB(t testing.TB) (admin, app *sql.DB) {
	t.Helper()
	if skipWithoutDB(t) == DialectSQLite {
		admin, path := sqliteDB(t)
		app, err := store.Open(store.SQLitePrefix + path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { app.Close() })
		return admin, app
	}
	admin, name, cfg := migrated(t)
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	user, pass := "im_app_"+hex.EncodeToString(b[:3]), hex.EncodeToString(b)+"Aa1!"
	if _, err := admin.Exec("CREATE USER '" + user + "'@'%' IDENTIFIED BY '" + pass + "'"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("DROP USER '" + user + "'@'%'") })
	grants := strings.NewReplacer("im.", name+".", "'im_app'@'%'", "'"+user+"'@'%'").Replace(deploy.GrantsSQL)
	for _, stmt := range store.SplitStatements(grants) {
		if _, err := admin.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	c := cfg.Clone()
	c.User, c.Passwd = user, pass
	app, err := sql.Open("mysql", c.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	return admin, app
}

// sqliteDB は一時ディレクトリに SQLite のファイルを作り、マイグレーション済みの接続とファイルのパスを返す。
func sqliteDB(t testing.TB) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "im.db")
	db, err := store.Open(store.SQLitePrefix + path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() }) // TempDir の削除より先に閉じる（Cleanup は後に登録したものから動く）
	if _, err := store.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return db, path
}

// migrated は使い捨ての MySQL の DB を、雛形（mysqlTemplate）の表と適用記録を写した状態で返す。
// 全マイグレーションを毎回流すと 1 件あたり 2 秒前後かかり、DB を使うテストが数百件あるパッケージでは
// 所要のほとんどを占める。雛形の定義から表を作れば 1 件あたり 1 秒前後になり、TestMain が Run を通した
// パッケージでは使い終わった DB の行を消して使い回すので、さらに速い（mysql_pool.go）。
// 雛形と Migrate の結果が同じ形であることは mysql_template_test.go が、使い回しで前のテストの行や設定が
// 持ち越されないことは mysql_pool_test.go が確かめる。
// Migrate そのものを確かめるテストは、この関数を通らずに自分で Migrate を呼ぶ。
func migrated(t testing.TB) (*sql.DB, string, *mysql.Config) {
	t.Helper()
	return defaultPool.open(t)
}

// emptyMySQLDB は空の使い捨ての MySQL の DB を作り、接続・DB 名・その DB を指す設定を返す。
// 後片付けは t.Cleanup で行う。
func emptyMySQLDB(t testing.TB) (*sql.DB, string, *mysql.Config) {
	t.Helper()
	dsn := os.Getenv("LOOPTRACK_TEST_DSN")
	if dsn == "" {
		t.Skip("LOOPTRACK_TEST_DSN が未設定のため DB を使うテストを省略（deploy/dev/compose.yaml を参照）")
	}
	cfg, err := store.NormalizeDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	root, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	name, err := createMySQLDB(root, "im_test_")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Exec("DROP DATABASE " + name) })
	c := cfg.Clone()
	c.DBName = name
	db, err := sql.Open("mysql", c.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, name, c
}

// createMySQLDB は prefix に乱数を付けた名前で空の DB を作り、その名前を返す。
// 名前に乱数を入れるのは、同じ MySQL を使う並行するテストのプロセスどうしでぶつけないため。
func createMySQLDB(root *sql.DB, prefix string) (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	name := prefix + hex.EncodeToString(b)
	if _, err := root.Exec("CREATE DATABASE " + name + " CHARACTER SET utf8mb4 COLLATE utf8mb4_bin"); err != nil {
		return "", err
	}
	return name, nil
}

// schemaTemplate は全マイグレーションを流した DB の表の定義と適用記録。
type schemaTemplate struct {
	tables        []string // SHOW CREATE TABLE の文（外部キーを含む）。CREATE TABLE … LIKE は外部キーを写さないので使わない
	tableNames    []string
	migrations    []migrationRow
	shape         []string         // schemaShape から適用記録の行を除いたもの
	autoIncrement map[string]int64 // AUTO_INCREMENT を持つ表ごとの次の値
}

// migrationsInsert は適用記録の行を target の表に入れる文と引数を返す。
func (s *schemaTemplate) migrationsInsert(target string) (string, []any) {
	var b strings.Builder
	args := make([]any, 0, 3*len(s.migrations))
	b.WriteString("INSERT INTO " + target + " (version, name, applied_at) VALUES ")
	for i, r := range s.migrations {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("(?, ?, ?)")
		args = append(args, r.version, r.name, r.appliedAt)
	}
	return b.String(), args
}

type migrationRow struct {
	version   int64
	name      string
	appliedAt string
}

var (
	templateOnce sync.Once
	templateVal  *schemaTemplate
	templateErr  error
)

// mysqlTemplate はプロセスごとに 1 回だけ雛形を作って返す。
// 雛形の DB は定義を読み終えたらすぐ消すので、プロセスが終わっても残らない（途中で殺されたときだけ
// im_test_tmpl_ で始まる DB が残り、ほかの使い捨ての DB と同じ手順で消せる）。
func mysqlTemplate(c *mysql.Config) (*schemaTemplate, error) {
	templateOnce.Do(func() { templateVal, templateErr = buildMySQLTemplate(c) })
	return templateVal, templateErr
}

func buildMySQLTemplate(c *mysql.Config) (_ *schemaTemplate, err error) {
	ctx := context.Background()
	rc := c.Clone()
	rc.DBName = ""
	root, err := sql.Open("mysql", rc.FormatDSN())
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name, err := createMySQLDB(root, "im_test_tmpl_")
	if err != nil {
		return nil, err
	}
	defer func() {
		if _, derr := root.Exec("DROP DATABASE " + name); derr != nil && err == nil {
			err = derr
		}
	}()
	tc := c.Clone()
	tc.DBName = name
	tc.Params = map[string]string{}
	for k, v := range c.Params {
		tc.Params[k] = v
	}
	tc.Params["information_schema_stats_expiry"] = "0" // AUTO_INCREMENT をキャッシュでなく実物で読む
	db, err := sql.Open("mysql", tc.FormatDSN())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if _, err := store.Migrate(ctx, db, migrations.FS); err != nil {
		return nil, fmt.Errorf("雛形の DB へのマイグレーション: %w", err)
	}

	// 表の定義しか写さないので、表のほかの物（ビュー・トリガ・ルーチン・イベント）があれば黙って欠けないように止める。
	var others int
	if err := db.QueryRowContext(ctx, `SELECT
  (SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE <> 'BASE TABLE') +
  (SELECT COUNT(*) FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = DATABASE()) +
  (SELECT COUNT(*) FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = DATABASE()) +
  (SELECT COUNT(*) FROM information_schema.EVENTS WHERE EVENT_SCHEMA = DATABASE())`).Scan(&others); err != nil {
		return nil, err
	}
	if others != 0 {
		return nil, fmt.Errorf("雛形の DB に表のほかの物（ビュー・トリガ・ルーチン・イベント）が %d 個ある。testutil の雛形はそれを写さないので、写す処理を足すこと", others)
	}

	rows, err := db.QueryContext(ctx, "SELECT TABLE_NAME FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() ORDER BY TABLE_NAME")
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	tmpl := &schemaTemplate{}
	for _, n := range names {
		var tn, stmt string
		if err := db.QueryRowContext(ctx, "SHOW CREATE TABLE `"+n+"`").Scan(&tn, &stmt); err != nil {
			return nil, err
		}
		tmpl.tables = append(tmpl.tables, stmt)
		tmpl.tableNames = append(tmpl.tableNames, n)
		if n == "schema_migrations" {
			continue
		}
		// 写すのは適用記録の行だけなので、マイグレーションがほかの表に行を入れたら止める。
		var has bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM `"+n+"`)").Scan(&has); err != nil {
			return nil, err
		}
		if has {
			return nil, fmt.Errorf("マイグレーションの後の表 %s に行がある。testutil の雛形は schema_migrations の行しか写さないので、写す処理を足すこと", n)
		}
	}
	mrows, err := db.QueryContext(ctx, "SELECT version, name, CAST(applied_at AS CHAR) FROM schema_migrations ORDER BY version")
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var r migrationRow
		if err := mrows.Scan(&r.version, &r.name, &r.appliedAt); err != nil {
			return nil, err
		}
		tmpl.migrations = append(tmpl.migrations, r)
	}
	if err := mrows.Err(); err != nil {
		return nil, err
	}
	if len(tmpl.migrations) == 0 {
		return nil, fmt.Errorf("雛形の DB の schema_migrations が空")
	}
	shape, err := schemaShape(ctx, db, name)
	if err != nil {
		return nil, err
	}
	tmpl.shape = withoutMigrations(shape)
	if tmpl.autoIncrement, err = autoIncrements(ctx, db, name); err != nil {
		return nil, err
	}
	return tmpl, nil
}

// apply は c の指す空の DB に雛形の表を作り、適用記録の行を写す。
// 外部キーが先に作られていない表を指すことがあるので、作る間だけ foreign_key_checks を切った専用の接続を使う
// （接続ごとの設定なので、テストが使う接続には残らない）。
func (s *schemaTemplate) apply(c *mysql.Config) error {
	ac := c.Clone()
	ac.Params = map[string]string{}
	for k, v := range c.Params {
		ac.Params[k] = v
	}
	ac.Params["foreign_key_checks"] = "0"
	db, err := sql.Open("mysql", ac.FormatDSN())
	if err != nil {
		return err
	}
	defer db.Close()
	for _, stmt := range s.tables {
		if _, err := db.Exec(stmt); err != nil {
			return fmt.Errorf("雛形の表を作る: %w", err)
		}
	}
	q, args := s.migrationsInsert("schema_migrations")
	if _, err := db.Exec(q, args...); err != nil {
		return fmt.Errorf("雛形の適用記録を写す: %w", err)
	}
	return nil
}

// SQLiteDB は使い捨ての SQLite の DB をマイグレーション済みで返す（Dialect によらない）。
// MySQL と SQLite で同じ結果になるかを 1 回の実行で比べるテストが、MySQLDB と対で使う。
// LOOPTRACK_TEST_DB=skip のときは省略する。
func SQLiteDB(t testing.TB) *sql.DB {
	t.Helper()
	if Dialect() == "" {
		skipWithoutDB(t)
	}
	db, _ := sqliteDB(t)
	return db
}

// MySQLDB は使い捨ての MySQL の DB をマイグレーション済みで返す（Dialect によらない）。
// LOOPTRACK_TEST_DSN が無いとき・LOOPTRACK_TEST_DB=skip のときは省略する（SQLite に落とさない）。
func MySQLDB(t testing.TB) *sql.DB {
	t.Helper()
	if Dialect() == "" {
		skipWithoutDB(t)
	}
	db, _, _ := migrated(t) // LOOPTRACK_TEST_DSN が無ければ migrated が省略する
	return db
}
