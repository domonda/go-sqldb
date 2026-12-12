package pqconn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/domonda/go-sqldb"
)

// Driver is the database/sql driver name used for PostgreSQL connections.
const Driver = "postgres"

// Connect establishes a new [sqldb.Connection] using the passed config
// and github.com/lib/pq as driver implementation.
// The returned connection also implements [sqldb.ListenerConnection]
// and [sqldb.ConnPinner].
// The connection is pinged with the passed context and only returned
// when there was no error from the ping.
func Connect(ctx context.Context, config *sqldb.Config) (sqldb.Connection, error) {
	if config.Driver != Driver {
		return nil, fmt.Errorf(`invalid driver %q, expected %q`, config.Driver, Driver)
	}

	db, err := connectConfig(config).Connect(ctx)
	if err != nil {
		return nil, err
	}

	if config.ReadOnly {
		// transaction_read_only should be on via the default_transaction_read_only startup parameter
		var readOnlyMode string
		err = db.QueryRowContext(ctx,
			/*sql*/ `SHOW transaction_read_only`,
		).Scan(&readOnlyMode)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("failed to check read-only mode: %w", err), db.Close())
		}
		if readOnlyMode != "on" {
			return nil, errors.Join(errors.New("read-only mode is not enabled"), db.Close())
		}
	}

	return &connection{db: db, config: config}, nil
}

// connectConfig returns a shallow copy of config with PostgreSQL startup
// parameters derived from config fields (such as default_transaction_read_only=on
// when ReadOnly is true) so every connection opened by the pool inherits them,
// without mutating the caller's Config or its Extra map.
func connectConfig(config *sqldb.Config) *sqldb.Config {
	if !config.ReadOnly {
		return config
	}
	cfg := *config
	cfg.Extra = make(map[string]string, len(config.Extra)+1)
	for k, v := range config.Extra {
		if strings.EqualFold(k, "default_transaction_read_only") {
			continue
		}
		cfg.Extra[k] = v
	}
	cfg.Extra["default_transaction_read_only"] = "on"
	return &cfg
}

// MustConnect creates a new sqldb.Connection using the passed sqldb.Config
// and github.com/lib/pq as driver implementation.
// The connection is pinged with the passed context and only returned
// when there was no error from the ping.
// Errors are panicked.
func MustConnect(ctx context.Context, config *sqldb.Config) sqldb.Connection {
	conn, err := Connect(ctx, config)
	if err != nil {
		panic(err)
	}
	return conn
}

type connection struct {
	QueryFormatter
	QueryBuilder

	db     *sql.DB
	config *sqldb.Config

	listenerMtx sync.RWMutex
	listener    *listener
}

func (conn *connection) Config() *sqldb.Config {
	return conn.config
}

func (conn *connection) Ping(ctx context.Context, timeout time.Duration) error {
	if timeout > 0 {
		var cancel func()
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return conn.db.PingContext(ctx)
}

func (conn *connection) Stats() sql.DBStats {
	return conn.db.Stats()
}

func (conn *connection) Exec(ctx context.Context, query string, args ...any) error {
	wrapArrayArgs(args)
	_, err := conn.db.ExecContext(ctx, query, args...)
	if err != nil {
		return wrapKnownErrors(err)
	}
	return nil
}

func (conn *connection) ExecRowsAffected(ctx context.Context, query string, args ...any) (int64, error) {
	wrapArrayArgs(args)
	result, err := conn.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, wrapKnownErrors(err)
	}
	return result.RowsAffected()
}

func (conn *connection) Query(ctx context.Context, query string, args ...any) sqldb.Rows {
	wrapArrayArgs(args)
	sqlRows, err := conn.db.QueryContext(ctx, query, args...)
	if err != nil {
		return sqldb.NewErrRows(wrapKnownErrors(err))
	}
	return rows{sqlRows}
}

func (conn *connection) Prepare(ctx context.Context, query string) (sqldb.Stmt, error) {
	s, err := conn.db.PrepareContext(ctx, query)
	if err != nil {
		return nil, wrapKnownErrors(err)
	}
	return stmt{query, s}, nil
}

func (*connection) DefaultIsolationLevel() sql.IsolationLevel {
	return sql.LevelReadCommitted // postgres default
}

func (conn *connection) Transaction() sqldb.TransactionState {
	return sqldb.TransactionState{
		ID:   0,
		Opts: nil,
	}
}

func (conn *connection) Begin(ctx context.Context, id uint64, opts *sql.TxOptions) (sqldb.Connection, error) {
	if id == 0 {
		return nil, errors.New("transaction ID must not be zero")
	}
	tx, err := conn.db.BeginTx(ctx, opts)
	if err != nil {
		return nil, wrapKnownErrors(err)
	}
	return newTransaction(conn, tx, opts, id), nil
}

func (conn *connection) Commit() error {
	return sqldb.ErrNotWithinTransaction
}

func (conn *connection) Rollback() error {
	return sqldb.ErrNotWithinTransaction
}

func (conn *connection) ListenOnChannel(channel string, onNotify sqldb.OnNotifyFunc, onUnlisten sqldb.OnUnlistenFunc) (err error) {
	return conn.getOrCreateListener().listenOnChannel(channel, onNotify, onUnlisten)
}

func (conn *connection) UnlistenChannel(channel string) (err error) {
	return conn.getListenerOrNil().unlistenChannel(channel)
}

func (conn *connection) IsListeningOnChannel(channel string) bool {
	return conn.getListenerOrNil().isListeningOnChannel(channel)
}

func (conn *connection) Close() error {
	conn.getListenerOrNil().close()
	return conn.db.Close()
}
