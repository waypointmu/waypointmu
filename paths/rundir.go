// SPDX-License-Identifier: GPL-3.0-or-later

package paths

import (
	"os"
	"path/filepath"
	"strconv"
)

// maxSockPath is the longest Unix socket path every supported system takes (macOS: 104 with the NUL).
const maxSockPath = 103

// RunDirFor is the folder a user's sockets live in: run/ under the data folder, so each account's
// are its own whoever installed the program. When that path is too long for a Unix socket (a long
// or networked home folder) a short private folder is used instead: wpmu/ under $XDG_RUNTIME_DIR
// (/run/user/<uid>, private to the user), else <tmp>/wpmu-<uid>. longest is the longest file name
// that will be made in it.
func RunDirFor(e Env, longest string) string {
	data := DataDirFor(e)
	dir := e.join(data, "run")
	if len(dir)+1+len(longest) <= maxSockPath {
		return dir
	}
	if x := e.env("XDG_RUNTIME_DIR"); x != "" && e.IsDir(x) {
		if short := e.join(x, "wpmu"); len(short)+1+len(longest) <= maxSockPath {
			return short
		}
	}
	return filepath.Join(os.TempDir(), "wpmu-"+strconv.Itoa(os.Getuid()))
}
