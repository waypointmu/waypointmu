// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"path"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/vfs"
)

// pkgDBDir is where packages' databases live in the world's Mudlet area.
const pkgDBDir = ".databases"

// pkgDatabase maps a package script's /profile/Database_<name>.db (and SQLite's journal beside
// it), the file Mudlet's db: keeps a database in, to the package's own namespace in the world's
// Mudlet area: <home>/.databases/<package>/. The user's own scripts keep Mudlet's place.
// (A path mapping only, so it stays in every build; the luasql driver itself is not in js/wasm.)
func (m *Layer) pkgDatabase(p string) (vfs.FS, string, bool) {
	name := m.pkgOf()
	if name == "" || m.opts.Home == nil || path.Dir(p) != HomeDir {
		return nil, "", false
	}
	base := path.Base(p)
	file := base
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		file = strings.TrimSuffix(file, suffix)
	}
	if !strings.HasPrefix(file, "Database_") || !strings.HasSuffix(file, ".db") {
		return nil, "", false
	}
	return m.opts.Home, pkgDBDir + "/" + escapeDirName(name) + "/" + base, true
}

// escapeDirName makes a package name one safe folder name: letters, digits, '-' and '_' stay,
// every other byte becomes %XX (so "." and ".." cannot occur, and the mapping is one to one).
func escapeDirName(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}
