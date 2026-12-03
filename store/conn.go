// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nodb

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"modernc.org/libc"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Version is the SQLite library's version.
const Version = sqlite3.SQLITE_VERSION

// Conn is one connection to one database file, for a script that drives SQL itself (Mudlet's
// luasql.sqlite3, the native wpmu.db): statements run in order on the one connection, a
// transaction spans calls (BEGIN and COMMIT are SQL like any other), several cursors may be open
// at once, and the connection reports SQLite's own row counts, row ids and error messages. It
// runs under the store's safety rules (safe.go). A Conn may be used from one goroutine at a time;
// Close may come from any.
type Conn struct {
	o ConnOptions

	mu     sync.Mutex
	db     *sql.DB
	c      *sql.Conn
	open   map[*Cursor]struct{}
	closed bool
}

// ConnOptions configure OpenConn.
type ConnOptions struct {
	// ReadOnly opens the file without write access; it must exist.
	ReadOnly bool
	// BusyTimeout is how long a statement waits for a lock another connection holds before it
	// fails with "database is locked" (0: it fails at once, as SQLite does by default).
	BusyTimeout time.Duration
	// ResetCursors makes a new cursor let go of its statement until its first Next, which then
	// runs the query again from its start: LuaSQL's sqlite3 driver does this, so a cursor that has
	// not fetched holds no lock.
	ResetCursors bool
}

// Memory is the path OpenConn opens as a private in-memory database.
const Memory = ":memory:"

// OpenConn opens (creating it unless ReadOnly) the database file at path, or a private in-memory
// database for Memory. It uses SQLite's default rollback journal, so the file is the whole
// database once the connection is closed.
func OpenConn(path string, o ConnOptions) (*Conn, error) {
	params := fmt.Sprintf("_pragma=busy_timeout(%d)", o.BusyTimeout.Milliseconds())
	if o.ReadOnly {
		params += "&mode=ro"
	}
	db := openSQL(fileDSN(path, params))
	db.SetMaxOpenConns(1)
	c, err := db.Conn(context.Background())
	if err != nil {
		db.Close()
		return nil, sqlError(err)
	}
	return &Conn{o: o, db: db, c: c, open: map[*Cursor]struct{}{}}, nil
}

var errClosed = errors.New("store: connection is closed")

func (c *Conn) conn() (*sql.Conn, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, errClosed
	}
	return c.c, nil
}

// Run runs the first statement of query: SQLite's statement boundary, so the text after its first
// complete statement is ignored, as sqlite3_prepare_v2 leaves a tail. A statement that returns
// columns (SELECT, a PRAGMA that answers) gives a Cursor, even when it has no rows; any other
// statement runs to its end and gives a nil Cursor (Changes then counts its rows).
func (c *Conn) Run(query string, args ...any) (*Cursor, error) {
	sc, err := c.conn()
	if err != nil {
		return nil, err
	}
	query = FirstStatement(query)
	rows, err := sc.QueryContext(context.Background(), query, args...)
	if err != nil {
		return nil, sqlError(err)
	}
	cols, err := rows.Columns()
	if err != nil {
		rows.Close()
		return nil, sqlError(err)
	}
	if len(cols) == 0 {
		// it ran when it was queried; Next finishes it (and reports a failure of its last step)
		rows.Next()
		err := rows.Err()
		rows.Close()
		return nil, sqlError(err)
	}
	k := &Cursor{c: c, query: query, args: args, cols: cols, rows: rows}
	if c.o.ResetCursors {
		rows.Close()
		k.rows = nil
	}
	c.mu.Lock()
	c.open[k] = struct{}{}
	c.mu.Unlock()
	return k, nil
}

// Exec runs every statement of script in turn, stopping at the first that fails (sqlite3_exec):
// "COMMIT;BEGIN".
func (c *Conn) Exec(script string) error {
	sc, err := c.conn()
	if err != nil {
		return err
	}
	_, err = sc.ExecContext(context.Background(), script)
	return sqlError(err)
}

func (c *Conn) one(q string) (int64, error) {
	sc, err := c.conn()
	if err != nil {
		return 0, err
	}
	var n int64
	err = sc.QueryRowContext(context.Background(), q).Scan(&n)
	return n, sqlError(err)
}

// Changes is the number of rows the last INSERT, UPDATE or DELETE changed (sqlite3_changes; a
// statement of another kind leaves it as it was).
func (c *Conn) Changes() (int64, error) { return c.one("SELECT changes()") }

// LastInsertID is the rowid of the last row inserted on this connection (0 before any).
func (c *Conn) LastInsertID() (int64, error) { return c.one("SELECT last_insert_rowid()") }

// Close closes the connection and every cursor still open on it; a transaction in progress is
// rolled back. Closing a closed Conn does nothing.
func (c *Conn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	open := c.open
	c.open = nil
	c.mu.Unlock()
	for k := range open {
		k.release()
	}
	return errors.Join(c.c.Close(), c.db.Close())
}

// Cursor is the result of a statement that returns columns.
type Cursor struct {
	c     *Conn
	query string
	args  []any
	cols  []string
	decl  []string
	rows  *sql.Rows // nil before the first Next with ResetCursors
	row   []any
	ended bool
}

// Columns are the result's column names (sqlite3_column_name).
func (k *Cursor) Columns() []string { return k.cols }

// DeclTypes are the columns' declared types as the table's definition spells them
// (sqlite3_column_decltype); "" for a column that is an expression.
func (k *Cursor) DeclTypes() ([]string, error) {
	if k.decl != nil {
		return k.decl, nil
	}
	sc, err := k.c.conn()
	if err != nil {
		return nil, err
	}
	var info []sqlite.ColumnInfo
	err = sc.Raw(func(dc any) error {
		ci, ok := dc.(interface {
			ColumnInfo(string) ([]sqlite.ColumnInfo, error)
		})
		if !ok {
			return errors.New("store: the SQLite driver does not describe columns")
		}
		var err error
		info, err = ci.ColumnInfo(k.query)
		return err
	})
	if err != nil {
		return nil, sqlError(err)
	}
	k.decl = make([]string, len(k.cols))
	for i := range k.decl {
		if i < len(info) {
			k.decl[i] = info[i].DeclType
		}
	}
	return k.decl, nil
}

// Next moves to the next row: false at the end (the cursor is then finished and closed, as it is
// when a step fails).
func (k *Cursor) Next() (bool, error) {
	if k.ended {
		return false, nil
	}
	if k.rows == nil {
		sc, err := k.c.conn()
		if err != nil {
			k.finish()
			return false, err
		}
		rows, err := sc.QueryContext(context.Background(), k.query, k.args...)
		if err != nil {
			k.finish()
			return false, sqlError(err)
		}
		k.rows = rows
	}
	if !k.rows.Next() {
		err := k.rows.Err()
		k.finish()
		return false, sqlError(err)
	}
	vals := make([]any, len(k.cols))
	ptrs := make([]any, len(vals))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := k.rows.Scan(ptrs...); err != nil {
		k.finish()
		return false, sqlError(err)
	}
	for i, v := range vals {
		if t, ok := v.(time.Time); ok {
			vals[i] = sqliteTime(t)
		}
	}
	k.row = vals
	return true, nil
}

// Row is the current row: int64, float64, string, []byte or nil for each column.
func (k *Cursor) Row() []any { return k.row }

// Close lets go of the statement; closing a finished cursor does nothing.
func (k *Cursor) Close() error {
	if k.ended {
		return nil
	}
	return k.finish()
}

// Ended reports whether the cursor is finished (closed, or past its last row).
func (k *Cursor) Ended() bool { return k.ended }

func (k *Cursor) finish() error {
	err := k.release()
	k.c.mu.Lock()
	delete(k.c.open, k)
	k.c.mu.Unlock()
	return err
}

func (k *Cursor) release() error {
	k.ended, k.row = true, nil
	if k.rows == nil {
		return nil
	}
	err := k.rows.Close()
	k.rows = nil
	return err
}

// sqliteTime writes back a value the driver read as a time (TEXT in a column declared DATE,
// DATETIME or TIMESTAMP) in SQLite's own form, "YYYY-MM-DD HH:MM:SS[.SSS]" in UTC, which is what
// datetime() stores; a value stored in another form comes back in this one.
func sqliteTime(t time.Time) string {
	t = t.UTC()
	if t.Nanosecond() == 0 {
		return t.Format("2006-01-02 15:04:05")
	}
	return t.Format("2006-01-02 15:04:05.000")
}

// FirstStatement is query up to the end of its first complete statement (sqlite3_complete), or all
// of it when no statement in it is complete.
func FirstStatement(query string) string {
	end := strings.IndexByte(query, ';')
	if end < 0 || strings.TrimSpace(query[end+1:]) == "" {
		return query
	}
	tls := libc.NewTLS()
	defer tls.Close()
	for end >= 0 {
		if complete(tls, query[:end+1]) {
			return query[:end+1]
		}
		next := strings.IndexByte(query[end+1:], ';')
		if next < 0 {
			break
		}
		end += next + 1
	}
	return query
}

func complete(tls *libc.TLS, s string) bool {
	p, err := libc.CString(s)
	if err != nil {
		return false
	}
	defer libc.Xfree(tls, p)
	return sqlite3.Xsqlite3_complete(tls, p) != 0
}
