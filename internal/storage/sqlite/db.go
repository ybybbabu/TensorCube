package sqlite

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Store 使用 SQLite 实现用户认证和会话领域的持久化接口。
type Store struct {
	db *sql.DB
}

func retryBusy(ctx context.Context, operation func() error) error {
	const attempts = 6
	var err error
	for attempt := 0; attempt < attempts; attempt++ {
		err = operation()
		if !isBusyError(err) || attempt == attempts-1 {
			return err
		}
		delay := time.Duration(25*(1<<attempt)) * time.Millisecond
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
	return err
}

func isBusyError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "sqlite_busy") || strings.Contains(message, "database is locked") || strings.Contains(message, "database table is locked")
}

// Open 打开 SQLite 数据库并确保必要表结构存在。
func Open(databaseURL string) (*Store, error) {
	db, err := sql.Open("sqlite", withForeignKeys(databaseURL))
	if err != nil {
		return nil, err
	}
	// Run migrations on one connection so connection-local PRAGMA settings
	// apply consistently while tables are rebuilt.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := migrate(context.Background(), db); err != nil {
		_ = db.Close()
		return nil, err
	}
	// SQLite serializes writers, but repository reads may issue follow-up
	// queries while their parent rows are still open (for example, loading
	// conversation members while listing conversations). Keep a small pool
	// after migrations so those reads do not deadlock while busy_timeout and
	// retryBusy handle short writer contention.
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(4)
	return &Store{db: db}, nil
}

func withForeignKeys(databaseURL string) string {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return databaseURL
	}
	q := u.Query()
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "journal_mode(WAL)")
	// A deferred transaction (the driver default) reads first and upgrades to a
	// write lock on the first write. When another connection commits in between,
	// that upgrade fails immediately with SQLITE_BUSY — "database is locked
	// (517)" — and busy_timeout cannot resolve it, because the conflict is
	// between two snapshots, not a busy writer. BEGIN IMMEDIATE takes the write
	// lock up front, so concurrent writers queue on busy_timeout instead.
	q.Add("_txlock", "immediate")
	u.RawQuery = q.Encode()
	return u.String()
}

// Close 关闭底层数据库连接。
func (s *Store) Close() error {
	return s.db.Close()
}
