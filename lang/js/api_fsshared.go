// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/vfs"
)

// SharedFolder is the one folder outside its own storage that wpmu.fs reaches for the client's
// own client-level extensions: written ~/.wpmu/objedit/<file>, it is <data folder>/objedit
// (Options.SharedDir) whatever the data folder really is. A path under it needs the capability
// fs:read:~/.wpmu/objedit (read, list) or fs:write:~/.wpmu/objedit (write, remove; covers read),
// declared in the manifest, and a realm that is official and client-level. No other path outside
// the package's own storage exists: not absolute paths, not ".." out of it.
const SharedFolder = "~/.wpmu/objedit"

// sharedPath splits a path under SharedFolder into the folder and the path inside it.
func sharedPath(p string) (shared, rel string, ok bool) {
	if p == SharedFolder {
		return SharedFolder, ".", true
	}
	if rest, found := strings.CutPrefix(p, SharedFolder+"/"); found {
		return SharedFolder, rest, true
	}
	return "", "", false
}

func (r *Realm) sharedFS(folder string, write bool) (vfs.FS, error) {
	if !r.clientLevel() || !r.owner.Official {
		return nil, fmt.Errorf("%w: %s is only for the client's own client-level extensions", errPermission, folder)
	}
	c := perm.FSRead(folder)
	if write {
		c = perm.FSWrite(folder)
	}
	if err := r.check(c); err != nil {
		return nil, err
	}
	dir := r.rt.rs.o.SharedDir
	if dir == "" {
		return nil, fmt.Errorf("%s is not available in this client", folder)
	}
	return vfs.NewDir(dir, vfs.Options{Create: true})
}
