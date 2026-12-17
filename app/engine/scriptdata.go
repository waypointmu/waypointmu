package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"time"

	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/pkg/itemtree"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/store"
)

// scriptdata.go: what scripts keep per world. One item tree per world (pkg/itemtree), the same
// tree behind native Lua's wpmu.items, JavaScript's wpmu.items and the Mudlet layer's perm*
// functions (waypointmu docs/design/03, "Item trees"); and native Lua's wpmu.db, a SQLite file per
// name in a folder per world and owner (03, "store"; 16, 3.3), laid out as wpmu lays it out in
// the shared data folder.

var (
	_ lua.ItemTreeHost = luaHost{}
	_ lua.DBHost       = luaHost{}
)

// itemTree is world's item tree, made on first use and kept while the engine runs (the Mudlet
// layer reads the saved profile into it when it starts and saves it from there).
func (e *Engine) itemTree(world string) *itemtree.Tree {
	if world == "" {
		return nil
	}
	if e.items == nil {
		e.items = map[string]*itemtree.Tree{}
	}
	t := e.items[world]
	if t == nil {
		t = itemtree.New()
		e.items[world] = t
	}
	return t
}

// ItemTree implements lang/lua.ItemTreeHost.
func (h luaHost) ItemTree(world string) *itemtree.Tree { return h.e.itemTree(world) }

// dbBusyTimeout: scripts' databases run on the loop for now (waypointmu docs/design/03, "store",
// the Phase 1 exception), so a lock is waited for briefly.
const dbBusyTimeout = time.Second

// scriptDBDir is the folder of owner's databases in world: <data>/db/<world>/<owner>.
func scriptDBDir(data, world, owner string) string {
	return filepath.Join(data, "db", mpkg.SafeWorld(world), safeOwner(owner))
}

// safeOwner is owner as a folder name; one that had to change ("pkg:<name>", capitals) gets a
// short hash of the original so two owners never share a folder.
func safeOwner(owner string) string {
	safe := mpkg.SafeWorld(owner)
	if safe != owner {
		sum := sha256.Sum256([]byte(owner))
		safe += "-" + hex.EncodeToString(sum[:4])
	}
	return safe
}

// openScriptDB opens one of a script's databases (the name was checked by lang/lua).
func openScriptDB(data, world, owner, name string) (*store.Conn, error) {
	o := store.ConnOptions{BusyTimeout: dbBusyTimeout}
	if name == store.Memory {
		return store.OpenConn(store.Memory, o)
	}
	dir := scriptDBDir(data, world, owner)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return store.OpenConn(filepath.Join(dir, name+".sqlite"), o)
}

// OpenDB implements lang/lua.DBHost (wpmu.db.open).
func (h luaHost) OpenDB(world, owner, name string) (*store.Conn, error) {
	return openScriptDB(h.e.data, world, owner, name)
}
