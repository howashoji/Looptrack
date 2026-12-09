package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/howashoji/looptrack/internal/store"
)

// Run はパッケージの TestMain から呼び、そのプロセスの中で MySQL の使い捨ての DB を使い回す。
//
//	func TestMain(m *testing.M) { os.Exit(testutil.Run(m)) }
//
// 使い回すと、テストが終わった DB を DROP せずに全表の行を消し、AUTO_INCREMENT を雛形の値に戻して次のテストに渡す。
// 表を作って DROP するより 1 件あたり 1 秒前後速い。持ち越しを揃えられない DB（接続や権限が残っている・形が変わった）は
// これまでどおり DROP する。プロセスの終わりに使い回しの DB を全部 DROP するので、Run を通らないパッケージでは
// 使い回さない（後片付けの機会が無いまま DB が残るため）。
func Run(m *testing.M) int {
	defaultPool.mu.Lock()
	defaultPool.enabled = true
	defaultPool.mu.Unlock()
	code := m.Run()
	defaultPool.close()
	return code
}

var defaultPool = &dbPool{}

// dbPool はプロセスの中で使い回す DB の置き場。
type dbPool struct {
	mu      sync.Mutex
	enabled bool
	free    []string
	admin   *sql.DB // DB 名なし。後片付けの専用で、foreign_key_checks を切り information_schema の統計を毎回読む
	created int
	reused  int
	dropped map[string]int // 使い回さずに DROP した数（理由ごと）
	// connWait は、使い終わった DB に接続が残っているときに数え直す締切。0 なら defaultConnWait。
	connWait time.Duration
}

// defaultConnWait は接続が消えるのを待つ締切。テストが Close した接続は、サーバのスレッドが
// 一覧（PROCESSLIST）から消えるまで少し残る。負荷が高いと数えた時点でまだ残っていて、使い回せる DB を消していた。
const defaultConnWait = 2 * time.Second

// open は使い捨ての DB を 1 つ渡す。使い回せる DB があればそれを、無ければ雛形から作る。
// テストが終わると、使い回すなら行を消して置き場に戻し、使い回さないなら DROP する。
func (p *dbPool) open(t testing.TB) (*sql.DB, string, *mysql.Config) {
	t.Helper()
	cfg := testDSN(t)
	tmpl, err := mysqlTemplate(cfg)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := p.adminDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	var name string
	if n := len(p.free); n > 0 {
		name, p.free = p.free[n-1], p.free[:n-1]
		p.reused++
	}
	p.mu.Unlock()
	if name == "" {
		name, err = createMySQLDB(admin, "im_test_")
		if err != nil {
			t.Fatal(err)
		}
		c := cfg.Clone()
		c.DBName = name
		if err := tmpl.apply(c); err != nil {
			admin.Exec("DROP DATABASE " + name) //nolint:errcheck
			t.Fatal(err)
		}
		p.mu.Lock()
		p.created++
		p.mu.Unlock()
	}
	c := cfg.Clone()
	c.DBName = name
	db, err := sql.Open("mysql", c.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	// テストの接続を閉じてから戻す。t.Cleanup は後に登録したものから動くので、
	// この DB を使って後から登録された後片付け（AppDB の DROP USER など）はこれより先に済む。
	t.Cleanup(func() {
		db.Close()
		p.give(name, tmpl)
	})
	return db, name, c
}

// give はテストが使い終わった DB を、揃えられれば置き場に戻し、揃えられなければ DROP する。
func (p *dbPool) give(name string, tmpl *schemaTemplate) {
	p.mu.Lock()
	enabled, admin := p.enabled, p.admin
	p.mu.Unlock()
	reason := "使い回しが無効"
	if enabled {
		reason = p.reset(context.Background(), admin, name, tmpl)
	}
	if reason == "" {
		p.mu.Lock()
		p.free = append(p.free, name)
		p.mu.Unlock()
		return
	}
	admin.Exec("DROP DATABASE " + name) //nolint:errcheck
	p.mu.Lock()
	if p.dropped == nil {
		p.dropped = map[string]int{}
	}
	p.dropped[reason]++
	p.mu.Unlock()
}

// reset は name の DB を雛形から作った直後と同じ状態に戻す。戻せないときはその理由を返す（空なら戻せた）。
// 行と AUTO_INCREMENT は戻す。接続・権限・形（表・列・索引・外部キー・トリガなど）が残っているときは戻さずに理由を返す。
func (p *dbPool) reset(ctx context.Context, admin *sql.DB, name string, tmpl *schemaTemplate) string {
	wait := p.connWait
	if wait == 0 {
		wait = defaultConnWait
	}
	deadline := time.Now().Add(wait)
	for {
		var conns int
		if err := admin.QueryRowContext(ctx, "SELECT COUNT(*) FROM information_schema.PROCESSLIST WHERE DB = ?", name).Scan(&conns); err != nil {
			return "接続を数えられない"
		}
		if conns == 0 {
			break
		}
		if time.Now().After(deadline) {
			return "接続が残っている"
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n, err := dbPrivileges(ctx, admin, name); err != nil || n != 0 {
		return "権限が残っている"
	}
	shape, err := schemaShape(ctx, admin, name)
	if err != nil {
		return "形を読めない"
	}
	if !sameLines(withoutMigrations(shape), tmpl.shape) {
		return "形が変わった"
	}
	tx, err := admin.BeginTx(ctx, nil)
	if err != nil {
		return "行を消せない"
	}
	defer tx.Rollback() //nolint:errcheck
	for _, table := range tmpl.tableNames {
		if _, err := tx.ExecContext(ctx, "DELETE FROM `"+name+"`.`"+table+"`"); err != nil {
			return "行を消せない"
		}
	}
	q, args := tmpl.migrationsInsert("`" + name + "`.schema_migrations")
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return "適用記録を写せない"
	}
	if err := tx.Commit(); err != nil {
		return "行を消せない"
	}
	ai, err := autoIncrements(ctx, admin, name)
	if err != nil {
		return "AUTO_INCREMENT を読めない"
	}
	for table, v := range ai {
		want, ok := tmpl.autoIncrement[table]
		if !ok {
			return "形が変わった"
		}
		if v == want {
			continue
		}
		if _, err := admin.ExecContext(ctx, fmt.Sprintf("ALTER TABLE `%s`.`%s` AUTO_INCREMENT = %d", name, table, want)); err != nil {
			return "AUTO_INCREMENT を戻せない"
		}
	}
	return ""
}

// close は置き場の DB を全部 DROP し、使い回しの件数を標準エラーに 1 行出す。
func (p *dbPool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.admin == nil {
		return
	}
	for _, name := range p.free {
		p.admin.Exec("DROP DATABASE " + name) //nolint:errcheck
	}
	p.free = nil
	var reasons []string
	for r, n := range p.dropped {
		reasons = append(reasons, fmt.Sprintf("%s %d", r, n))
	}
	sort.Strings(reasons)
	fmt.Fprintf(os.Stderr, "testutil: MySQL の使い捨ての DB を新しく作った %d 個・使い回した %d 回・使い回さずに消した %d 個（%s）\n",
		p.created, p.reused, sum(p.dropped), strings.Join(reasons, "・"))
	p.admin.Close()
	p.admin = nil
}

func (p *dbPool) adminDB(cfg *mysql.Config) (*sql.DB, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.admin != nil {
		return p.admin, nil
	}
	ac := cfg.Clone()
	ac.DBName = ""
	ac.Params = map[string]string{}
	for k, v := range cfg.Params {
		ac.Params[k] = v
	}
	ac.Params["foreign_key_checks"] = "0"
	ac.Params["information_schema_stats_expiry"] = "0"
	db, err := sql.Open("mysql", ac.FormatDSN())
	if err != nil {
		return nil, err
	}
	p.admin = db
	return db, nil
}

func sum(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

// testDSN は LOOPTRACK_TEST_DSN の設定（DB 名なし）を返す。無ければ省略する。
func testDSN(t testing.TB) *mysql.Config {
	t.Helper()
	dsn := os.Getenv("LOOPTRACK_TEST_DSN")
	if dsn == "" {
		t.Skip("LOOPTRACK_TEST_DSN が未設定のため DB を使うテストを省略（deploy/dev/compose.yaml を参照）")
	}
	cfg, err := store.NormalizeDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// dbPrivileges は name の DB を指す権限（mysql.db・tables_priv・columns_priv・procs_priv の行）の数を返す。
// GRANT の DB 名の _ は \_ と書かれることもあるので、両方の形で数える。
func dbPrivileges(ctx context.Context, q queryer, name string) (int, error) {
	esc := strings.ReplaceAll(name, "_", `\_`)
	var n int
	err := q.QueryRowContext(ctx, `SELECT
  (SELECT COUNT(*) FROM mysql.db WHERE Db IN (?, ?)) +
  (SELECT COUNT(*) FROM mysql.tables_priv WHERE Db IN (?, ?)) +
  (SELECT COUNT(*) FROM mysql.columns_priv WHERE Db IN (?, ?)) +
  (SELECT COUNT(*) FROM mysql.procs_priv WHERE Db IN (?, ?))`,
		name, esc, name, esc, name, esc, name, esc).Scan(&n)
	return n, err
}

// autoIncrements は name の DB の AUTO_INCREMENT を持つ表ごとの次の値を返す。
// information_schema の統計は既定で 1 日キャッシュされるので、information_schema_stats_expiry=0 の接続で読むこと。
func autoIncrements(ctx context.Context, q queryer, name string) (map[string]int64, error) {
	rows, err := q.QueryContext(ctx, "SELECT TABLE_NAME, AUTO_INCREMENT FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND AUTO_INCREMENT IS NOT NULL", name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var t string
		var v int64
		if err := rows.Scan(&t, &v); err != nil {
			return nil, err
		}
		out[t] = v
	}
	return out, rows.Err()
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// shapeQueries は DB の形を information_schema から読む問い合わせ。? は DB 名。
// 件数や AUTO_INCREMENT のような中身で変わる値は読まない（AUTO_INCREMENT は autoIncrements で別に見る）。
var shapeQueries = []struct{ name, query string }{
	{"schema", `SELECT DEFAULT_CHARACTER_SET_NAME, DEFAULT_COLLATION_NAME FROM information_schema.SCHEMATA WHERE SCHEMA_NAME = ?`},
	{"table", `SELECT TABLE_NAME, TABLE_TYPE, ENGINE, TABLE_COLLATION, CREATE_OPTIONS, TABLE_COMMENT
FROM information_schema.TABLES WHERE TABLE_SCHEMA = ?`},
	{"column", `SELECT TABLE_NAME, COLUMN_NAME, ORDINAL_POSITION, COLUMN_DEFAULT, IS_NULLABLE, COLUMN_TYPE,
  CHARACTER_SET_NAME, COLLATION_NAME, EXTRA, GENERATION_EXPRESSION, COLUMN_COMMENT
FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ?`},
	{"index", `SELECT TABLE_NAME, INDEX_NAME, SEQ_IN_INDEX, COLUMN_NAME, NON_UNIQUE, SUB_PART, INDEX_TYPE,
  EXPRESSION, IS_VISIBLE, COLLATION
FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = ?`},
	{"fk_column", `SELECT CONSTRAINT_NAME, TABLE_NAME, COLUMN_NAME, ORDINAL_POSITION, REFERENCED_TABLE_SCHEMA = TABLE_SCHEMA,
  REFERENCED_TABLE_NAME, REFERENCED_COLUMN_NAME
FROM information_schema.KEY_COLUMN_USAGE WHERE TABLE_SCHEMA = ? AND REFERENCED_TABLE_NAME IS NOT NULL`},
	{"fk_rule", `SELECT CONSTRAINT_NAME, TABLE_NAME, REFERENCED_TABLE_NAME, UPDATE_RULE, DELETE_RULE, MATCH_OPTION
FROM information_schema.REFERENTIAL_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = ?`},
	{"constraint", `SELECT TABLE_NAME, CONSTRAINT_NAME, CONSTRAINT_TYPE, ENFORCED
FROM information_schema.TABLE_CONSTRAINTS WHERE TABLE_SCHEMA = ?`},
	{"check", `SELECT CONSTRAINT_NAME, CHECK_CLAUSE FROM information_schema.CHECK_CONSTRAINTS WHERE CONSTRAINT_SCHEMA = ?`},
	{"trigger", `SELECT TRIGGER_NAME, EVENT_OBJECT_TABLE, ACTION_TIMING, EVENT_MANIPULATION, ACTION_STATEMENT
FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = ?`},
	{"routine", `SELECT ROUTINE_NAME, ROUTINE_TYPE FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ?`},
	{"event", `SELECT EVENT_NAME FROM information_schema.EVENTS WHERE EVENT_SCHEMA = ?`},
	{"migration", "SELECT version, name FROM `%s`.schema_migrations"},
}

// schemaShape は DB の形を「種類|値|値…」の行で返す（並びは整列済み）。DB 名は行に入れないので、別の名前の DB どうしを比べられる。
func schemaShape(ctx context.Context, q queryer, schema string) ([]string, error) {
	var out []string
	for _, sq := range shapeQueries {
		var rows *sql.Rows
		var err error
		if strings.Contains(sq.query, "%s") {
			rows, err = q.QueryContext(ctx, fmt.Sprintf(sq.query, schema))
		} else {
			rows, err = q.QueryContext(ctx, sq.query, schema)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", sq.name, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			return nil, err
		}
		for rows.Next() {
			vals := make([]sql.NullString, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				rows.Close()
				return nil, err
			}
			parts := []string{sq.name}
			for _, v := range vals {
				if v.Valid {
					parts = append(parts, v.String)
				} else {
					parts = append(parts, "<NULL>")
				}
			}
			out = append(out, strings.Join(parts, "|"))
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(out)
	return out, nil
}

func withoutMigrations(lines []string) []string {
	var out []string
	for _, l := range lines {
		if !strings.HasPrefix(l, "migration|") {
			out = append(out, l)
		}
	}
	return out
}

func sameLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
