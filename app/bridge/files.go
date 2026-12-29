// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/waypointmu/waypointmu/app/userfiles"
)

// transferDir is where exports are made and where the shell puts a file to import: under the
// temporary folder, which is the app's own.
const transferDir = "transfer"

func (b *Bridge) userFiles() (userfiles.Area, error) {
	if b.userDir == "" {
		return userfiles.Area{}, errors.New("this app has no file area")
	}
	return userfiles.Area{User: b.userDir, System: b.dataDir, Staging: filepath.Join(os.TempDir(), transferDir)}, nil
}

type fileArgs struct {
	Was  string `json:"was"`
	Text string `json:"text"`
	Path   string   `json:"path"`
	Paths  []string `json:"paths"`
	ID     string   `json:"id"`
	Expect string   `json:"expect"`
	// Data is base64 in syncSwap, where absent removes the file; text in syncStateSave.
	Data *string `json:"data"`
}

// files are the file area and cloud sync's three calls on the player's folder.
func (b *Bridge) files() map[string]func(json.RawMessage) (any, error) {
	with := func(f func(userfiles.Area, fileArgs) (any, error)) func(json.RawMessage) (any, error) {
		return take(func(a fileArgs) (any, error) {
			area, err := b.userFiles()
			if err != nil {
				return nil, err
			}
			return f(area, a)
		})
	}
	return map[string]func(json.RawMessage) (any, error){
		"filesList": with(func(f userfiles.Area, a fileArgs) (any, error) { return f.List(a.Path) }),
		"filesRead": with(func(f userfiles.Area, a fileArgs) (any, error) { return f.Read(a.Path) }),
		"filesEdit": with(func(f userfiles.Area, a fileArgs) (any, error) { return f.Editable(a.Path) }),
		"filesSave": with(func(f userfiles.Area, a fileArgs) (any, error) {
			ok, err := f.Save(a.Path, a.Was, a.Text)
			return map[string]bool{"saved": ok}, err
		}),
		"filesExport": with(func(f userfiles.Area, a fileArgs) (any, error) {
			return f.Export(a.Paths, time.Now())
		}),
		"filesImportCheck": with(func(f userfiles.Area, a fileArgs) (any, error) { return f.Check(a.Path) }),
		"filesImport":      with(func(f userfiles.Area, a fileArgs) (any, error) { return f.Import(a.Path, time.Now()) }),
		"filesBackups":     with(func(f userfiles.Area, _ fileArgs) (any, error) { return f.Backups(), nil }),
		"filesRestore":     with(func(f userfiles.Area, a fileArgs) (any, error) { return f.Restore(a.ID, time.Now()) }),

		// what both sides had at the last sync; the page's own record, kept out of the player's files
		"syncStateLoad": with(func(f userfiles.Area, _ fileArgs) (any, error) { return f.SyncState() }),
		"syncStateSave": with(func(f userfiles.Area, a fileArgs) (any, error) {
			if a.Data == nil {
				return nil, errArguments
			}
			return nil, f.SetSyncState(*a.Data)
		}),

		"syncScan": with(func(f userfiles.Area, _ fileArgs) (any, error) { return f.Scan() }),
		"syncRead": with(func(f userfiles.Area, a fileArgs) (any, error) {
			data, err := f.SyncRead(a.Path)
			if err != nil {
				return nil, err
			}
			return base64.StdEncoding.EncodeToString(data), nil
		}),
		"syncSwap": with(func(f userfiles.Area, a fileArgs) (any, error) {
			var data []byte
			if a.Data != nil {
				d, err := base64.StdEncoding.DecodeString(*a.Data)
				if err != nil {
					return nil, errArguments
				}
				data = append([]byte{}, d...) // empty is a file, nil a removal
			}
			return f.Swap(a.Path, a.Expect, data)
		}),
	}
}
