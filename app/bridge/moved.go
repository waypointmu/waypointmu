// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"bytes"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// iOS gives an application's data a new folder name on an update or a reinstall, and everything in
// it moves along. Paths the client kept (a linked package, a package's library copy, the themes
// folder) then name a folder that is gone. They differ only in the container's id, so at every start
// the state files are brought to the current one, before anything reads them.
var containerDir = regexp.MustCompile(`/Containers/Data/Application/[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}`)

// stateLimit is the largest file looked at: state files are small.
const stateLimit = 8 << 20

// followContainer rewrites the container paths in the state files under dataDir. Elsewhere than in
// an iOS container it does nothing. Installed package copies, caches, history and logs are not
// state and are left as they are.
func followContainer(dataDir string) {
	now := containerDir.FindString(filepath.ToSlash(dataDir))
	if now == "" {
		return
	}
	_ = filepath.WalkDir(dataDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dataDir, p)
		if d.IsDir() {
			switch filepath.ToSlash(rel) {
			case "packages/library", "cache", "history", "logs", "reports":
				return filepath.SkipDir
			}
			return nil
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".json", ".bak", ".tf", ".rc", "":
		default:
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > stateLimit {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || bytes.IndexByte(b, 0) >= 0 {
			return nil
		}
		out := containerDir.ReplaceAll(b, []byte(now))
		if bytes.Equal(out, b) {
			return nil
		}
		tmp := p + ".moved"
		if err := os.WriteFile(tmp, out, info.Mode().Perm()); err != nil {
			slog.Warn("a saved path could not be updated", "file", rel, "err", err)
			return nil
		}
		if err := os.Rename(tmp, p); err != nil {
			slog.Warn("a saved path could not be updated", "file", rel, "err", err)
		}
		return nil
	})
}
