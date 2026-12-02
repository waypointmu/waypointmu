// SPDX-License-Identifier: GPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"

	"github.com/itsnotyoutoday/waypointmu/core"
)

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

// ErrNoDB is returned by Open in a wpmu_nodb build.
var ErrNoDB = errors.New("store: built without a database (wpmu_nodb)")

// File names inside an owner's folder.
const (
	DBFile   = "store.sqlite"
	JSONFile = "store.json" // wpmu_nodb KV
)

// DBPath is the database file for an owner's folder.
func DBPath(dir string) string { return filepath.Join(dir, DBFile) }

// Async runs store calls on core's store workers and posts results back to the loop.
type Async struct {
	Loop *core.Loop
	Src  core.Source
}

// Run runs work on a store worker; done runs on the loop.
func Run[T any](a Async, work func() (T, error), done func(T, error)) {
	core.AsyncKind(a.Loop, core.KindStore, a.Src, func(context.Context) (T, error) { return work() }, done)
}

func (a Async) Get(kv KV, key string, done func([]byte, bool, error)) {
	type r struct {
		v  []byte
		ok bool
	}
	Run(a, func() (r, error) { v, ok, err := kv.Get(key); return r{v, ok}, err }, func(x r, err error) { done(x.v, x.ok, err) })
}

func (a Async) Set(kv KV, key string, v []byte, done func(error)) {
	Run(a, func() (struct{}, error) { return struct{}{}, kv.Set(key, v) }, func(_ struct{}, err error) { done(err) })
}

func (a Async) Delete(kv KV, key string, done func(error)) {
	Run(a, func() (struct{}, error) { return struct{}{}, kv.Delete(key) }, func(_ struct{}, err error) { done(err) })
}

func (a Async) Keys(kv KV, prefix string, done func([]string, error)) {
	Run(a, func() ([]string, error) { return kv.Keys(prefix) }, done)
}

func (a Async) Exec(db DB, query string, args []any, done func(Result, error)) {
	Run(a, func() (Result, error) { return db.Exec(query, args...) }, done)
}
