// SPDX-License-Identifier: GPL-3.0-or-later

// Package store is SQLite storage: one database file per owner, in its own folder, plus a small
// key/value table in the same file (docs/design/03-go-client-api.md, store; decision R3).
//
// Build tags: none = modernc.org/sqlite (pure Go, no cgo); wpmu_nodb = no database: Open
// returns ErrNoDB and OpenKV falls back to a JSON file.
//
// store does file I/O and is not loop-owned. Script calls run on core's store workers through
// Async and resume on the loop (02-concurrency.md rule 2, decision C22).
package store
