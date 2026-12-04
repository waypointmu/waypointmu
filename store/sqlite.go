// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nodb

package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

type sqlDB struct{ db *sql.DB }

// Open opens (creating if needed) the SQLite database at path, under the store's safety rules
// (safe.go).
func Open(path string) (DB, error) { return OpenBusy(path, 5*time.Second) }

// OpenBusy is Open with how long a statement waits for a file another connection has locked
// before it fails with SQLITE_BUSY.
func OpenBusy(path string, busy time.Duration) (DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db := openSQL(fileDSN(path, fmt.Sprintf("_pragma=busy_timeout(%d)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", busy.Milliseconds())))
	db.SetMaxOpenConns(1) // one writer per file; calls are serialised on the store pool anyway
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &sqlDB{db}, nil
}

// Exec and Query report SQLite's own message for a failed statement (Error).
func (s *sqlDB) Exec(q string, args ...any) (Result, error) {
	r, err := s.db.Exec(q, args...)
	return r, sqlError(err)
}

func (s *sqlDB) Query(q string, args ...any) (*Rows, error) {
	r, err := s.db.Query(q, args...)
	return r, sqlError(err)
}

func (s *sqlDB) Close() error { return s.db.Close() }

type sqlKV struct {
	s     *sqlDB
	owned bool
}

// KVOf gives the key/value table inside db (created on first use).
func KVOf(db DB) (KV, error) {
	s, ok := db.(*sqlDB)
	if !ok {
		return nil, errors.New("store: KVOf needs a DB from Open")
	}
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS wpmu_kv (k TEXT PRIMARY KEY, v BLOB NOT NULL)`); err != nil {
		return nil, err
	}
	return &sqlKV{s: s}, nil
}

// OpenKV opens the key/value table of the store in an owner's folder.
func OpenKV(dir string) (KV, error) {
	db, err := Open(DBPath(dir))
	if err != nil {
		return nil, err
	}
	kv, err := KVOf(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	kv.(*sqlKV).owned = true
	return kv, nil
}

func (k *sqlKV) Get(key string) ([]byte, bool, error) {
	var v []byte
	err := k.s.db.QueryRow(`SELECT v FROM wpmu_kv WHERE k = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if v == nil {
		v = []byte{}
	}
	return v, true, nil
}

func (k *sqlKV) Set(key string, v []byte) error {
	if v == nil {
		v = []byte{}
	}
	_, err := k.s.db.Exec(`INSERT INTO wpmu_kv (k, v) VALUES (?, ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v`, key, v)
	return err
}

func (k *sqlKV) Delete(key string) error {
	_, err := k.s.db.Exec(`DELETE FROM wpmu_kv WHERE k = ?`, key)
	return err
}

func (k *sqlKV) Keys(prefix string) ([]string, error) {
	rows, err := k.s.db.Query(`SELECT k FROM wpmu_kv`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		if len(s) >= len(prefix) && s[:len(prefix)] == prefix {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out, rows.Err()
}

func (k *sqlKV) Close() error {
	if k.owned {
		return k.s.Close()
	}
	return nil
}
