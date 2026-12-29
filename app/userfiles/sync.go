// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package userfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// SyncFile is one file of the player's folder as cloud sync sees it (the web client's shape:
// platform/sync/sync.ts, Home).
type SyncFile struct {
	Path   string `json:"path"` // under the player's folder
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
	// Problem keeps a file where it is, on both sides: "too large", "unreadable" or "secret"
	// (it holds a saved password or key, which this app does not upload).
	Problem string `json:"problem,omitempty"`
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Scan lists and hashes the player's files.
func (a Area) Scan() ([]SyncFile, error) {
	out := []SyncFile{}
	err := filepath.WalkDir(a.User, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() || d.Name() == ".DS_Store" {
			return nil
		}
		if len(out) >= MaxEntries {
			return errors.New("there are too many files to sync")
		}
		rel, err := filepath.Rel(a.User, p)
		if err != nil {
			return err
		}
		f := SyncFile{Path: filepath.ToSlash(rel)}
		if st, err := d.Info(); err == nil {
			f.Size = st.Size()
		}
		if f.Size > MaxFile {
			f.Problem = "too large"
		} else if b, err := os.ReadFile(p); err != nil {
			f.Problem = "unreadable"
		} else if HoldsSecret(d.Name(), b) {
			f.Problem = "secret"
		} else {
			f.SHA256 = sum(b)
		}
		out = append(out, f)
		return nil
	})
	return out, err
}

// SyncRead is a file's content, for upload.
func (a Area) SyncRead(rel string) ([]byte, error) {
	full, st, err := a.find(Home + "/" + rel)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > MaxFile {
		return nil, errNotFound
	}
	b, err := os.ReadFile(full)
	if err == nil && HoldsSecret(st.Name(), b) {
		return nil, errors.New("it holds a saved password and is not uploaded")
	}
	return b, err
}

// Swap replaces a file with data (nil: removes it) only if its content still hashes to expect
// ("": only if there is no file). False, with nothing changed, otherwise.
func (a Area) Swap(rel, expect string, data []byte) (bool, error) {
	top, inner, err := clean(Home + "/" + rel)
	if err != nil || inner == "" {
		return false, errors.New("that is not a file name of this app")
	}
	full, err := a.real(top, inner)
	if err != nil {
		return false, err
	}
	have, err := os.ReadFile(full)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if expect != "" {
			return false, nil
		}
	case err != nil:
		return false, nil // a folder of that name, or it cannot be read
	default:
		if sum(have) != expect {
			return false, nil
		}
	}
	if data == nil {
		err := os.Remove(full)
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return err == nil, err
	}
	if len(data) > MaxFile {
		return false, errTooLarge
	}
	if err := writeFile(full, data); err != nil {
		return false, nil // something else is in the way
	}
	return true, nil
}

const syncStateFile = "sync-state.json"

// SyncState is what was kept after the last sync ("" before the first).
func (a Area) SyncState() (string, error) {
	b, err := os.ReadFile(filepath.Join(a.System, syncStateFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}

// SetSyncState keeps it.
func (a Area) SetSyncState(s string) error {
	if len(s) > MaxFile {
		return errTooLarge
	}
	return writeFile(filepath.Join(a.System, syncStateFile), []byte(s))
}
