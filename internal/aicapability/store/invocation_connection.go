package store

import (
	"context"
	"database/sql"
	"time"

	"gorm.io/gorm"
)

type terminalKey struct {
	owner   *GormInvocationRecorder
	org, id string
}

// ReserveInvocationTerminal takes one connection before dispatch, after the
// route reads. No transaction or uncommitted model fact crosses the network.
func (r *GormInvocationRecorder) ReserveInvocationTerminal(ctx context.Context, org, id string) (context.Context, func(), error) {
	pool, err := r.db.DB()
	if err != nil {
		return nil, nil, err
	}
	wait, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	conn, err := pool.Conn(wait)
	if err != nil {
		return nil, nil, err
	}
	return context.WithValue(ctx, terminalKey{r, org, id}, conn), func() { _ = conn.Close() }, nil
}

// InvocationTerminalDB keeps the terminal write, authoritative readback and
// any same-pool settlement on the reserved connection. Each owner still
// opens its own transaction. A separate commercial pool is never redirected.
func (r *GormInvocationRecorder) InvocationTerminalDB(ctx context.Context, org, id string, db *gorm.DB) *gorm.DB {
	conn, ok := ctx.Value(terminalKey{r, org, id}).(*sql.Conn)
	if !ok || db.Statement.ConnPool != r.db.Statement.ConnPool {
		return db
	}
	bound := db.WithContext(ctx)
	bound.Statement.ConnPool = conn
	return bound
}
