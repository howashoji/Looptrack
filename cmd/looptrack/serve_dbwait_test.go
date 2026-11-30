package main

import (
	"bytes"
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

func TestTransientDBError(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}
	for _, c := range []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"接続の拒否（dial の OpError）", refused, true},
		{"包まれた接続の拒否", fmt.Errorf("ping: %w", refused), true},
		{"dial の届かない宛先", &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: syscall.EHOSTUNREACH}}, true},
		{"途中の切断 ErrInvalidConn", mysql.ErrInvalidConn, true},
		{"driver.ErrBadConn", driver.ErrBadConn, true},
		{"io.EOF", io.EOF, true},
		{"io.ErrUnexpectedEOF", io.ErrUnexpectedEOF, true},
		{"接続のリセット", &net.OpError{Op: "read", Net: "tcp", Err: &os.SyscallError{Syscall: "read", Err: syscall.ECONNRESET}}, true},
		{"1 回の締切", context.DeadlineExceeded, true},
		{"認証の失敗 1045", &mysql.MySQLError{Number: 1045, Message: "Access denied"}, false},
		{"DB が無い 1049", &mysql.MySQLError{Number: 1049, Message: "Unknown database"}, false},
		{"名前が引けない宛先", &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "mysq1", IsNotFound: true}}, false},
		{"名前解決の一時的な失敗", &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "server misbehaving", Name: "mysql", IsTemporary: true}}, true},
		{"その他の誤り", errors.New("some other failure"), false},
	} {
		if got := transientDBError(c.err); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestDBWaitFromEnv(t *testing.T) {
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == dbWaitEnv {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct {
		v    string
		want time.Duration
	}{{"", 60 * time.Second}, {"0", 0}, {"5", 5 * time.Second}, {"120", 120 * time.Second}, {"86400", 86400 * time.Second}} {
		got, err := dbWaitFromEnv(env(c.v))
		if err != nil || got != c.want {
			t.Errorf("%q: got %v, %v want %v", c.v, got, err, c.want)
		}
	}
	for _, c := range []struct {
		v    string
		lang i18n.Lang
		want string
	}{
		{"-1", i18n.JA, "LOOPTRACK_DB_WAIT_SEC は 0 以上 86400 以下の整数（秒）で指定してください: -1"},
		{"1m", i18n.EN, "LOOPTRACK_DB_WAIT_SEC must be a whole number of seconds from 0 to 86400: 1m"},
		// time.Duration があふれて負になり、黙って待たなくなる値
		{"10000000000", i18n.EN, "LOOPTRACK_DB_WAIT_SEC must be a whole number of seconds from 0 to 86400: 10000000000"},
		{"86401", i18n.JA, "LOOPTRACK_DB_WAIT_SEC は 0 以上 86400 以下の整数（秒）で指定してください: 86401"},
	} {
		_, err := dbWaitFromEnv(env(c.v))
		if err == nil {
			t.Fatalf("%q: エラーにならない", c.v)
		}
		if got := i18n.Text(c.lang, err); got != c.want {
			t.Errorf("%q:\n got  %q\n want %q", c.v, got, c.want)
		}
	}
}

// fakeDB は Ping の結果を順に返し、眠りの分だけ時計を進める（秒単位の待ちをしない）。
type fakeDB struct {
	results []error
	calls   int
	clock   time.Time
	slept   []time.Duration
}

func (f *fakeDB) waiter(limit time.Duration, logs *bytes.Buffer) dbWaiter {
	f.clock = time.Unix(1_700_000_000, 0)
	return dbWaiter{
		ping: func(context.Context) error {
			i := f.calls
			f.calls++
			if i < len(f.results) {
				return f.results[i]
			}
			return f.results[len(f.results)-1]
		},
		now:      func() time.Time { return f.clock },
		sleep:    func(d time.Duration) { f.slept = append(f.slept, d); f.clock = f.clock.Add(d) },
		limit:    limit,
		interval: 3 * time.Second,
		logger:   slog.New(slog.NewJSONHandler(logs, nil)),
		lang:     i18n.EN,
	}
}

var refusedErr = &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}

func TestDBWaitRetriesUntilReady(t *testing.T) {
	var logs bytes.Buffer
	f := &fakeDB{results: []error{refusedErr, mysql.ErrInvalidConn, nil}}
	if err := f.waiter(60*time.Second, &logs).wait(context.Background()); err != nil {
		t.Fatalf("待ち直して成功するはず: %v", err)
	}
	if f.calls != 3 || len(f.slept) != 2 {
		t.Errorf("Ping %d 回・眠り %v（want 3 回・2 回）", f.calls, f.slept)
	}
	out := logs.String()
	if !strings.Contains(out, "Cannot connect to MySQL yet, retrying") || !strings.Contains(out, "connection refused") ||
		!strings.Contains(out, "Connected to MySQL (attempt 3)") {
		t.Errorf("待っていることと理由がログに残らない:\n%s", out)
	}
}

func TestDBWaitGivesUpWithReason(t *testing.T) {
	var logs bytes.Buffer
	f := &fakeDB{results: []error{refusedErr}}
	err := f.waiter(10*time.Second, &logs).wait(context.Background())
	if err == nil {
		t.Fatal("上限で失敗するはず")
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Errorf("最後の誤りを包んでいない: %v", err)
	}
	// 3+3+3+1 秒眠って上限の 10 秒に届く。上限を越えて眠らない
	var total time.Duration
	for _, d := range f.slept {
		total += d
	}
	if total != 10*time.Second || f.calls != 5 {
		t.Errorf("眠り %v（計 %v）・Ping %d 回（want 計 10s・5 回）", f.slept, total, f.calls)
	}
	for _, c := range []struct {
		lang i18n.Lang
		want string
	}{
		{i18n.JA, "MySQL に 10 秒（5 回）待っても接続できませんでした（上限は LOOPTRACK_DB_WAIT_SEC）: dial tcp: connect: connection refused"},
		{i18n.EN, "Could not connect to MySQL after waiting 10 s (5 attempts; the limit is LOOPTRACK_DB_WAIT_SEC): dial tcp: connect: connection refused"},
	} {
		if got := i18n.Text(c.lang, err); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.lang, got, c.want)
		}
	}
}

// 待たない側（一時的でない誤り・上限 0）。同じテストの中で、同じ組み立てで待つ側の対照を通す。
func TestDBWaitDoesNotWait(t *testing.T) {
	var logs bytes.Buffer
	// 対照: 一時的な誤りで上限があれば待ち直す（この経路が生きていることを先に確かめる）
	ctrl := &fakeDB{results: []error{refusedErr, nil}}
	if err := ctrl.waiter(60*time.Second, &logs).wait(context.Background()); err != nil || ctrl.calls != 2 || len(ctrl.slept) != 1 {
		t.Fatalf("前提が崩れています: 対照の待ち直しが起きない（err=%v Ping %d 回・眠り %v）", err, ctrl.calls, ctrl.slept)
	}

	auth := &mysql.MySQLError{Number: 1045, Message: "Access denied"}
	for _, c := range []struct {
		name    string
		results []error
		limit   time.Duration
		want    error
		calls   int
	}{
		{"認証の失敗", []error{auth}, 60 * time.Second, auth, 1},
		{"DB が無い", []error{&mysql.MySQLError{Number: 1049}}, 60 * time.Second, nil, 1},
		{"上限 0 なら一時的な誤りでも待たない", []error{refusedErr}, 0, refusedErr, 1},
		{"待つ途中で一時的でない誤りに変わったら止める", []error{refusedErr, auth}, 60 * time.Second, auth, 2},
	} {
		f := &fakeDB{results: c.results}
		err := f.waiter(c.limit, &logs).wait(context.Background())
		if err == nil {
			t.Errorf("%s: 失敗にならない", c.name)
			continue
		}
		if c.want != nil && err != c.want {
			t.Errorf("%s: 誤りを包まずにそのまま返すはず: %v", c.name, err)
		}
		if f.calls != c.calls {
			t.Errorf("%s: Ping %d 回（want %d）・眠り %v", c.name, f.calls, c.calls, f.slept)
		}
	}
}

// 実際の dial で作った誤りで判定を通す。DSN の誤り（ポート番号・網の名前）は待たず、閉じたポートへの接続は待つ。
func TestTransientDBErrorRealDial(t *testing.T) {
	// 対照: 閉じたポートへの実際の dial（ECONNREFUSED）は待つ側に入る
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	_, refused := net.DialTimeout("tcp", closed, 5*time.Second)
	var errno syscall.Errno
	if refused == nil || !(errors.As(refused, &errno) && transientErrno(errno)) && !isTimeout(refused) {
		// Windows の接続の拒否は WSAECONNREFUSED（10061）で返るので、errors.Is(syscall.ECONNREFUSED) では見ない
		t.Fatalf("前提が崩れています: 閉じたポート %s への dial が接続の拒否にならない: %v", closed, refused)
	}
	if !transientDBError(refused) {
		t.Errorf("閉じたポートへの dial は待つはず: %v", refused)
	}
	for _, c := range []struct{ network, addr, want string }{
		{"tcp", "127.0.0.1:99999", "invalid port"},
		{"tcpx", "127.0.0.1:3306", "unknown network"},
	} {
		_, err := net.DialTimeout(c.network, c.addr, 2*time.Second)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("前提が崩れています: %s %s の dial が %q の誤りにならない: %v", c.network, c.addr, c.want, err)
		}
		if transientDBError(err) {
			t.Errorf("DSN の誤り（%v）は待たないはず", err)
		}
	}
}

// 1 回の Ping の締切が効く（timeout が 0 なら締切を付けない）。
func TestDBWaitPingOnceTimeout(t *testing.T) {
	block := func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			return errors.New("no deadline")
		}
		<-ctx.Done()
		return ctx.Err()
	}
	w := dbWaiter{ping: block, timeout: time.Millisecond}
	err := w.pingOnce(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) || !transientDBError(err) {
		t.Errorf("締切で打ち切られて、待つ側の誤りになるはず: %v", err)
	}
	w.timeout = 0
	if err := w.pingOnce(context.Background()); err == nil || err.Error() != "no deadline" {
		t.Errorf("timeout 0 では締切を付けないはず: %v", err)
	}
}

// openDBForServe の経路: SQLite は待たない・DSN が空はすぐ失敗・環境変数が待ちの上限に効く。
func TestOpenDBForServe(t *testing.T) {
	t.Setenv("LOOPTRACK_LANG", "en")
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	t.Setenv("LOOPTRACK_DSN", "")
	t.Setenv(dbWaitEnv, "60")
	if _, err := openDBForServe(logger); err == nil || i18n.Text(i18n.EN, err) != i18n.T(i18n.EN, "cmd.err.no_dsn") {
		t.Errorf("DSN が空なら no_dsn ですぐ失敗するはず: %v", err)
	}

	t.Setenv("LOOPTRACK_DSN", "sqlite:"+filepath.Join(t.TempDir(), "im.db"))
	db, err := openDBForServe(logger)
	if err != nil {
		t.Fatalf("SQLite を開けない: %v", err)
	}
	if w := serveDBWaiter(db, 60*time.Second, logger); w.limit != 0 {
		t.Errorf("SQLite は待たないはず（limit %v）", w.limit)
	}
	db.Close()

	// MySQL の DSN（sql.Open は接続しない）では、環境変数の値がそのまま上限になる
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	ln.Close()
	t.Setenv("LOOPTRACK_DSN", "u:p@tcp("+closed+")/im?parseTime=true")
	limit, err := dbWaitFromEnv(os.Getenv)
	if err != nil || limit != 60*time.Second {
		t.Fatalf("前提が崩れています: %v %v", limit, err)
	}
	t.Setenv(dbWaitEnv, "7")
	limit, _ = dbWaitFromEnv(os.Getenv)
	mdb, err := store.Open(os.Getenv("LOOPTRACK_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	if w := serveDBWaiter(mdb, limit, logger); w.limit != 7*time.Second || w.timeout != dbPingTimeout || w.interval != dbWaitInterval {
		t.Errorf("上限が環境変数に従わない: limit %v timeout %v interval %v", w.limit, w.timeout, w.interval)
	}
	mdb.Close()

	// 0 なら閉じたポートでも待たずに接続の拒否で終える（実際の接続の試みを 1 回だけ通す）
	t.Setenv(dbWaitEnv, "0")
	start := time.Now()
	_, err = openDBForServe(logger)
	if err == nil || !transientDBError(err) {
		t.Errorf("接続の拒否で失敗するはず: %v", err)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("0 なのに待った: %v", d)
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
