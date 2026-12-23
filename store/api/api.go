// SPDX-License-Identifier: GPL-3.0-or-later

// Package api holds the store's interfaces and plain types with no backend, so packages that
// must build for js/wasm (abi, lang/*) can name them without pulling in sqlite.
package api

import "database/sql"

// Result and Rows are database/sql's.
type (
	Result = sql.Result
	Rows   = sql.Rows
)

// DB is one database file per owner, in its folder.
type DB interface {
	Exec(query string, args ...any) (Result, error)
	Query(query string, args ...any) (*Rows, error)
	Close() error
}

// KV is a small key/value table in the owner's store.
type KV interface {
	Get(key string) ([]byte, bool, error)
	Set(key string, v []byte) error
	Delete(key string) error
	Keys(prefix string) ([]string, error) // sorted
	Close() error
}

// QueryAll reads every row of query: the column names, and each row's values (int64, float64,
// string, []byte or nil).
func QueryAll(db DB, query string, args ...any) (cols []string, rows [][]any, err error) {
	rs, err := db.Query(query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rs.Close()
	if cols, err = rs.Columns(); err != nil {
		return nil, nil, err
	}
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(vals))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return nil, nil, err
		}
		rows = append(rows, vals)
	}
	return cols, rows, rs.Err()
}
