// SPDX-License-Identifier: GPL-3.0-or-later

//go:build wpmu_nodb

package store

import "time"

// Version is empty: this build has no database.
const Version = ""

// Memory is the path OpenConn opens as a private in-memory database.
const Memory = ":memory:"

// ConnOptions configure OpenConn (see the SQLite build).
type ConnOptions struct {
	ReadOnly     bool
	BusyTimeout  time.Duration
	ResetCursors bool
}

// Conn is never opened in this build.
type Conn struct{}

// Cursor is never made in this build.
type Cursor struct{}

// Error is SQLite's message for a failed call (never returned in this build).
type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// OpenConn returns ErrNoDB: this build has no database.
func OpenConn(path string, o ConnOptions) (*Conn, error) { return nil, ErrNoDB }

func (c *Conn) Run(query string, args ...any) (*Cursor, error) { return nil, ErrNoDB }
func (c *Conn) Exec(script string) error                       { return ErrNoDB }
func (c *Conn) Changes() (int64, error)                        { return 0, ErrNoDB }
func (c *Conn) LastInsertID() (int64, error)                   { return 0, ErrNoDB }
func (c *Conn) Close() error                                   { return nil }

func (k *Cursor) Columns() []string            { return nil }
func (k *Cursor) DeclTypes() ([]string, error) { return nil, ErrNoDB }
func (k *Cursor) Next() (bool, error)          { return false, ErrNoDB }
func (k *Cursor) Row() []any                   { return nil }
func (k *Cursor) Close() error                 { return nil }
func (k *Cursor) Ended() bool                  { return true }

// FirstStatement returns query unchanged in this build.
func FirstStatement(query string) string { return query }
