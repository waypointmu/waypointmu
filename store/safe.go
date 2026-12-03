// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nodb

package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"

	"modernc.org/sqlite"
)

// Scripts write the SQL that runs on a store, so every connection the store opens is confined to
// its own file (docs/design/03-go-client-api.md, "store: SQLite only", Safety). The rules live on
// a driver of the store's own, so they hold for every physical connection database/sql opens,
// including one it opens again after a broken one:
//
//   - SQLite's authorizer refuses ATTACH of any file (ATTACH '' and ATTACH ':memory:', which make a
//     temporary or in-memory database, stay allowed: VACUUM attaches one itself), the functions
//     load_extension and fts3_tokenizer, and the pragmas that name host folders or rewrite the
//     schema by hand (temp_store_directory, data_store_directory, writable_schema);
//   - VACUUM INTO, which writes a copy of the database to a file it names, is refused by the same
//     ATTACH rule (SQLite attaches the target to write it);
//   - SQLite's defensive mode is on (no corrupting the file through the schema or journal);
//   - the file name never reaches SQLite as a URI a script could add parameters to (fileDSN).
//
// modernc.org/sqlite is built without extension loading; the authorizer refuses it again in case.

var safeDriver = func() *sqlite.Driver {
	d := &sqlite.Driver{}
	d.RegisterConnectionHook(func(c sqlite.ExecQuerierContext, _ string) error {
		r, ok := c.(sqlite.AuthorizerRegisterer)
		if !ok {
			return errors.New("store: the SQLite driver has no authorizer")
		}
		return r.RegisterAuthorizer(authorize)
	})
	return d
}()

// authorize is the authorizer every store connection runs under.
func authorize(action sqlite.AuthorizerActionCode, arg1, arg2, _, _ string) sqlite.AuthorizerReturnCode {
	switch action {
	case sqlite.AuthAttach:
		// arg1 is the file name; "" is a temporary database (and what VACUUM attaches)
		if arg1 == "" || arg1 == ":memory:" {
			return sqlite.AuthorizerOK
		}
		return sqlite.AuthorizerDeny
	case sqlite.AuthFunction:
		switch strings.ToLower(arg2) {
		case "load_extension", "fts3_tokenizer":
			return sqlite.AuthorizerDeny
		}
	case sqlite.AuthPragma:
		switch strings.ToLower(arg1) {
		case "temp_store_directory", "data_store_directory", "writable_schema":
			return sqlite.AuthorizerDeny
		}
	}
	return sqlite.AuthorizerOK
}

type safeConnector struct{ dsn string }

func (c safeConnector) Connect(context.Context) (driver.Conn, error) { return safeDriver.Open(c.dsn) }
func (c safeConnector) Driver() driver.Driver                        { return safeDriver }

// openSQL opens a database/sql handle on the safe driver.
func openSQL(dsn string) *sql.DB { return sql.OpenDB(safeConnector{dsn}) }

// fileDSN is the DSN for the database file path (or Memory) with the driver parameters params
// ("_pragma=...&mode=ro"). The path is a URI path with '%', '?' and '#' escaped, so no name can
// carry URI parameters of its own; defensive mode is always on.
func fileDSN(path, params string) string {
	if params != "" {
		params = "&" + params
	}
	if path == Memory {
		return ":memory:?_defensive=1" + params
	}
	var b strings.Builder
	b.WriteString("file:")
	p := strings.ReplaceAll(path, "\\", "/")
	if len(p) >= 2 && p[1] == ':' { // a Windows drive: file:/C:/...
		b.WriteByte('/')
	}
	for i := 0; i < len(p); i++ {
		switch c := p[i]; c {
		case '%', '?', '#':
			fmt.Fprintf(&b, "%%%02X", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteString("?_defensive=1" + params)
	return b.String()
}

// Error is SQLite's own message for a failed call (sqlite3_errmsg) and its extended result code.
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// sqlError turns the driver's error ("<errstr>: <errmsg> (<code>)") into an Error carrying
// SQLite's message alone; other errors are returned as they are.
func sqlError(err error) error {
	var se *sqlite.Error
	if !errors.As(err, &se) {
		return err
	}
	s := strings.TrimSuffix(se.Error(), " (SQLITE_BUSY)")
	s = strings.TrimSuffix(s, fmt.Sprintf(" (%d)", se.Code()))
	if i := strings.Index(s, ": "); i >= 0 {
		s = s[i+2:]
	}
	return &Error{Code: se.Code(), Msg: s}
}
