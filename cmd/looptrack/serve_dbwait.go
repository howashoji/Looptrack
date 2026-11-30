package main

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"strconv"
	"syscall"
	"time"

	"github.com/go-sql-driver/mysql"

	"github.com/howashoji/looptrack/internal/i18n"
	"github.com/howashoji/looptrack/internal/store"
)

// serve の起動では、MySQL がまだ受け付けていない間（ホストの再起動の直後に Docker の MySQL より先に
// looptrack.service が起動したときなど）だけ、上限つきで接続を待ち直す。待っても直らない失敗
// （認証の失敗・DB が無い・DSN の誤り）と SQLite はすぐに失敗で終える。管理のサブコマンドは openDB のまま待たない。

// dbWaitEnv は待つ上限（秒）を決める環境変数。空なら defaultDBWait、0 なら待たない。
const dbWaitEnv = "LOOPTRACK_DB_WAIT_SEC"

const (
	defaultDBWait = 60 * time.Second
	// dbWaitInterval は待ち直しの間隔。dbPingTimeout は 1 回の接続の試みの上限で、届かない宛先への
	// 接続が OS の既定（数十秒）まで延びて上限を大きく越えないようにする。
	dbWaitInterval = 3 * time.Second
	dbPingTimeout  = 10 * time.Second
	// maxDBWaitSec は上限の上限（1 日）。大きすぎる値は time.Duration があふれて負になり、黙って待たなくなるので拒む。
	maxDBWaitSec = 86400
)

// dbWaitFromEnv は LOOPTRACK_DB_WAIT_SEC を読む。0 以上 maxDBWaitSec 以下の整数（秒）だけを受け付ける。
func dbWaitFromEnv(getenv func(string) string) (time.Duration, error) {
	v := getenv(dbWaitEnv)
	if v == "" {
		return defaultDBWait, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > maxDBWaitSec {
		return 0, i18n.Errorf("cmd.err.db_wait_value", "value", v, "max", maxDBWaitSec)
	}
	return time.Duration(n) * time.Second, nil
}

// openDBForServe は serve の openDB。MySQL への接続が一時的な理由で失敗した間だけ待ち直す。
func openDBForServe(logger *slog.Logger) (*sql.DB, error) {
	limit, err := dbWaitFromEnv(os.Getenv)
	if err != nil {
		return nil, err
	}
	dsn := os.Getenv("LOOPTRACK_DSN")
	if dsn == "" {
		return nil, i18n.Errorf("cmd.err.no_dsn")
	}
	db, err := store.Open(dsn)
	if err != nil {
		return nil, err
	}
	w := serveDBWaiter(db, limit, logger)
	if err := w.wait(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// serveDBWaiter は serve の待ち方を組み立てる。SQLite はファイルを開くだけで、待っても結果は変わらないので待たない。
func serveDBWaiter(db *sql.DB, limit time.Duration, logger *slog.Logger) dbWaiter {
	if store.IsSQLite(db) {
		limit = 0
	}
	return dbWaiter{
		ping:     db.PingContext,
		now:      time.Now,
		sleep:    time.Sleep,
		limit:    limit,
		interval: dbWaitInterval,
		timeout:  dbPingTimeout,
		logger:   logger,
		lang:     cmdLang(),
	}
}

// dbWaiter は Ping を上限つきで待ち直す。時計・眠り・Ping はテストで差し替える。
type dbWaiter struct {
	ping     func(context.Context) error
	now      func() time.Time
	sleep    func(time.Duration)
	limit    time.Duration // 0 なら待たない
	interval time.Duration
	timeout  time.Duration // 1 回の Ping の上限（0 なら付けない）
	logger   *slog.Logger
	lang     i18n.Lang
}

func (w dbWaiter) pingOnce(ctx context.Context) error {
	if w.timeout <= 0 {
		return w.ping(ctx)
	}
	c, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	return w.ping(c)
}

func (w dbWaiter) wait(ctx context.Context) error {
	start := w.now()
	err := w.pingOnce(ctx)
	if err == nil || w.limit <= 0 || !transientDBError(err) {
		return err
	}
	attempts := 1
	for {
		elapsed := w.now().Sub(start)
		if elapsed >= w.limit {
			return i18n.Wrapf(err, "cmd.err.db_wait_timeout",
				"sec", int(w.limit/time.Second), "attempts", attempts)
		}
		w.logger.Warn(i18n.T(w.lang, "cmd.serve.db_waiting",
			"elapsed", int(elapsed/time.Second), "sec", int(w.limit/time.Second)),
			"attempt", attempts, "reason", err.Error())
		d := w.interval
		if rest := w.limit - elapsed; rest < d {
			d = rest
		}
		w.sleep(d)
		err = w.pingOnce(ctx)
		attempts++
		if err == nil {
			w.logger.Info(i18n.T(w.lang, "cmd.serve.db_ready", "attempts", attempts),
				"elapsed_sec", int(w.now().Sub(start)/time.Second))
			return nil
		}
		if !transientDBError(err) {
			return err
		}
	}
}

// transientDBError は、待てば直る見込みのある接続の失敗かを返す。
//
// 数えるもの（go-sql-driver/mysql v1.10.1 の実物で確かめた形）:
//   - 接続の拒否・届かない: connector.Connect は net.Dialer の誤り（*net.OpError。中身は *os.SyscallError の errno）を
//     そのまま返す。数える errno は transientErrno（拒否・リセット・宛先や網に届かない・時間切れ・unix ソケットがまだ無い）。
//     MySQL のコンテナが上がる前はこれになる。
//   - 接続の途中の切断: Docker のポート転送は MySQL の準備ができる前から受け付けて、すぐ切る。
//     packets.go の readPacket は「unexpected EOF」をログに出して mysql.ErrInvalidConn を返す。
//     閉じた接続への Ping は driver.ErrBadConn を返す。io.EOF・io.ErrUnexpectedEOF も同じ類に数える。
//   - 時間切れ: 1 回の Ping に付けた締切（context.DeadlineExceeded）と net.Error の Timeout。
//
// 数えないもの: サーバが返した誤り（*mysql.MySQLError。認証の失敗 1045・DB が無い 1049 など）と、
// 名前が引けない宛先（*net.DNSError の IsNotFound）と、errno を持たない dial の誤り（ポート番号の誤りの
// *net.AddrError・知らない網の net.UnknownNetworkError）。どれも DSN の誤りで、待っても直らない。
func transientDBError(err error) bool {
	if err == nil {
		return false
	}
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return false
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return dnsErr.IsTemporary || dnsErr.IsTimeout
	}
	if errors.Is(err, mysql.ErrInvalidConn) || errors.Is(err, driver.ErrBadConn) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && transientErrno(errno) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
