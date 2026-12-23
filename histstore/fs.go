// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import "io"

// FS is the file abstraction the store runs on. Open uses the operating system's files, OpenFS
// any other implementation (the in-memory MemFS for tests, blockfs for the browser build); one
// implementation of the store serves all of them. Names are slash-separated and relative to the
// FS root ("", "." and "a/b" forms); a missing file is reported with an error that satisfies
// errors.Is(err, fs.ErrNotExist).
type FS interface {
	// MkdirAll creates dir and its parents.
	MkdirAll(dir string) error
	// OpenFile opens name for reading and writing, creating it when create is set.
	OpenFile(name string, create bool) (File, error)
	// ReadFile reads a whole file.
	ReadFile(name string) ([]byte, error)
	// WriteFileAtomic replaces name with data so a crash leaves the old or the new content, never a
	// mixture (write a temporary, sync, rename).
	WriteFileAtomic(name string, data []byte) error
	// Rename moves oldName over newName.
	Rename(oldName, newName string) error
	// Remove deletes one file.
	Remove(name string) error
	// RemoveAll deletes name and everything under it (no error when it is missing).
	RemoveAll(name string) error
	// ReadDir lists the entries of dir (an error when dir does not exist).
	ReadDir(dir string) ([]DirEntry, error)
	// SyncDir makes dir's entries (creations, renames, removals) durable. It may do nothing where
	// the platform has no such notion.
	SyncDir(dir string) error
	// Lock takes an exclusive lock on name (creating it), non-blocking: ErrInUse when held. The
	// lock is released by Close or by the death of the process.
	Lock(name string) (io.Closer, error)
}

// DirEntry is one entry of ReadDir.
type DirEntry struct {
	Name  string
	IsDir bool
}

// File is an open file. Writes are positional: the store tracks its own append offset.
type File interface {
	io.ReaderAt
	io.WriterAt
	io.Closer
	// Sync forces the data to the physical disk (fsync).
	Sync() error
	Truncate(size int64) error
	Size() (int64, error)
}
