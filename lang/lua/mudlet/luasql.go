// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"fmt"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/store"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

// luasql.sqlite3: LuaSQL 2.6.0's SQLite driver (the version Mudlet 5.1.2 bundles, which its DB.lua
// runs on), as a thin facade over store.Conn. Mudlet requires it at start-up into the global
// luasql. Same objects, methods, return values and "LuaSQL: " messages as ls_sqlite3.c and
// luasql.c, with these differences (docs/design/14-mudlet-functions.md, "luasql.sqlite3"):
//
//   - a path reaches a file only through the Mudlet file area, as io.open does (resolve): a
//     relative path is under /profile, anything outside /profile and the read-only library is
//     refused; ":memory:" opens a private in-memory database;
//   - a package's databases have a namespace of their own: /profile/Database_<name>.db, the path
//     Mudlet's db: opens, is <world data>/.databases/<package>/Database_<name>.db for a package's
//     scripts, consistently for io.exists, os.remove and lfs (pkgDatabase);
//   - every connection runs under the store's safety rules (no ATTACH of a file, no extension
//     loading, store/safe.go);
//   - a busy timeout (connect's third argument) is capped at maxBusyTimeout, and a world keeps at
//     most maxSQLConns connections open, because calls run on the loop in phase 1;
//   - gopher-lua has no __gc: a connection or cursor a script drops is closed when Go collects it
//     (runtime.AddCleanup), and every one still open is closed with the layer.

const (
	lsEnvType  = "SQLite3 environment"
	lsConnType = "SQLite3 connection"
	lsCurType  = "SQLite3 cursor"
	lsPrefix   = "LuaSQL: "

	maxBusyTimeout = time.Second
	maxSQLConns    = 64

	// pkgDBDir is where packages' databases live in the world's Mudlet area.
	pkgDBDir = ".databases"
)

type lsEnv struct{ closed bool }

type lsConn struct {
	c          *store.Conn
	closed     bool
	autoCommit bool
	cursors    int
}

type lsCursor struct {
	k        *store.Cursor
	conn     *lsConn
	closed   bool
	colnames *glua.LTable
	coltypes *glua.LTable
}

// sqlConns are the store connections the layer's scripts opened; a cleanup closes one that Go
// collected (on another goroutine, hence the lock).
type sqlConns struct {
	mu   sync.Mutex
	open map[*store.Conn]struct{}
}

func (s *sqlConns) add(c *store.Conn) {
	s.mu.Lock()
	if s.open == nil {
		s.open = map[*store.Conn]struct{}{}
	}
	s.open[c] = struct{}{}
	s.mu.Unlock()
}

func (s *sqlConns) close(c *store.Conn) {
	s.mu.Lock()
	delete(s.open, c)
	s.mu.Unlock()
	_ = c.Close()
}

func (s *sqlConns) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open)
}

// closeAll closes every connection (the layer closes or reloads).
func (s *sqlConns) closeAll() {
	s.mu.Lock()
	open := s.open
	s.open = nil
	s.mu.Unlock()
	for c := range open {
		_ = c.Close()
	}
}

// lsError raises msg as Lua's C libraries do: the message alone, without a position.
func lsError(L *glua.LState, msg string) {
	L.Error(glua.LString(msg), 0)
}

// lsArgError is luaL_argerror's message.
func lsArgError(L *glua.LState, n int, fname, msg string) {
	lsError(L, fmt.Sprintf("bad argument #%d to '%s' (%s)", n, fname, msg))
}

func luaTypeName(L *glua.LState, n int) string {
	if n > L.GetTop() {
		return "no value"
	}
	return L.Get(n).Type().String()
}

// lsCheckString is luaL_checklstring: a string, or a number as a string.
func lsCheckString(L *glua.LState, n int, fname string) string {
	switch v := L.Get(n).(type) {
	case glua.LString:
		return string(v)
	case glua.LNumber:
		return v.String()
	}
	lsArgError(L, n, fname, "string expected, got "+luaTypeName(L, n))
	return ""
}

// lsFail is luasql_faildirect: nil and the message.
func lsFail(L *glua.LState, err error) int {
	L.Push(glua.LNil)
	L.Push(glua.LString(lsPrefix + err.Error()))
	return 2
}

func (m *Layer) installLuaSQL() {
	L := m.L
	mts := map[string]*glua.LTable{}
	for _, name := range []string{lsEnvType, lsConnType, lsCurType} {
		mt := L.NewTable()
		mt.RawSetString("__index", mt)
		mt.RawSetString("__metatable", glua.LString(lsPrefix+"you're not allowed to get this metatable"))
		name := name
		// luasql_tostring, behind Mudlet's guardSelfMethod: only the object's own kind
		mt.RawSetString("__tostring", L.NewFunction(func(L *glua.LState) int {
			ud, ok := L.Get(1).(*glua.LUserData)
			if !ok || ud.Metatable != glua.LValue(mt) {
				lsArgError(L, 1, "?", name+" expected, got "+luaTypeName(L, 1))
			}
			state := fmt.Sprintf("%p", ud.Value)
			switch o := ud.Value.(type) {
			case *lsEnv:
				if o.closed {
					state = "closed"
				}
			case *lsConn:
				if o.closed {
					state = "closed"
				}
			case *lsCursor:
				if o.closed {
					state = "closed"
				}
			}
			L.Push(glua.LString(name + " (" + state + ")"))
			return 1
		}))
		mts[name] = mt
	}
	envMT, connMT, curMT := mts[lsEnvType], mts[lsConnType], mts[lsCurType]

	// checkudata is luaL_checkudata
	checkudata := func(L *glua.LState, fname, tname string, mt *glua.LTable) any {
		ud, ok := L.Get(1).(*glua.LUserData)
		if !ok || ud.Metatable != glua.LValue(mt) {
			lsArgError(L, 1, fname, tname+" expected, got "+luaTypeName(L, 1))
		}
		return ud.Value
	}
	getEnv := func(L *glua.LState, fname string) *lsEnv {
		e := checkudata(L, fname, lsEnvType, envMT).(*lsEnv)
		if e.closed {
			lsArgError(L, 1, fname, lsPrefix+"environment is closed")
		}
		return e
	}
	getConn := func(L *glua.LState, fname string) *lsConn {
		c := checkudata(L, fname, lsConnType, connMT).(*lsConn)
		if c.closed {
			lsArgError(L, 1, fname, lsPrefix+"connection is closed")
		}
		return c
	}
	getCur := func(L *glua.LState, fname string) *lsCursor {
		k := checkudata(L, fname, lsCurType, curMT).(*lsCursor)
		if k.closed {
			lsArgError(L, 1, fname, lsPrefix+"cursor is closed")
		}
		return k
	}
	newUD := func(v any, mt *glua.LTable) *glua.LUserData {
		ud := L.NewUserData()
		ud.Value = v
		L.SetMetatable(ud, mt)
		return ud
	}
	method := func(mt *glua.LTable, name string, f glua.LGFunction) { mt.RawSetString(name, L.NewFunction(f)) }

	// ---- cursor
	// cur_nullify: the cursor is closed and its connection counts one cursor fewer
	nullify := func(k *lsCursor) {
		k.closed = true
		k.conn.cursors--
		_ = k.k.Close()
	}
	push := func(L *glua.LState, v any) {
		switch x := v.(type) {
		case int64:
			L.Push(glua.LNumber(x))
		case float64:
			L.Push(glua.LNumber(x))
		case string:
			L.Push(glua.LString(x))
		case []byte:
			L.Push(glua.LString(x))
		default:
			L.Push(glua.LNil)
		}
	}
	method(curMT, "fetch", func(L *glua.LState) int {
		k := getCur(L, "fetch")
		ok, err := k.k.Next()
		if err != nil || !ok {
			nullify(k)
			if err != nil {
				return lsFail(L, err)
			}
			L.Push(glua.LNil)
			return 1
		}
		row := k.k.Row()
		if t, isTable := L.Get(2).(*glua.LTable); isTable {
			opts := "n"
			switch v := L.Get(3).(type) {
			case *glua.LNilType:
			case glua.LString:
				opts = string(v)
			case glua.LNumber:
				opts = v.String()
			default:
				lsArgError(L, 3, "fetch", "string expected, got "+luaTypeName(L, 3))
			}
			if strings.Contains(opts, "n") {
				for i, v := range row {
					push(L, v)
					t.RawSetInt(i+1, L.Get(-1))
					L.Pop(1)
				}
			}
			if strings.Contains(opts, "a") {
				for i, v := range row {
					key := k.colnames.RawGetInt(i + 1)
					if key == glua.LNil {
						lsError(L, "table index is nil")
					}
					push(L, v)
					t.RawSet(key, L.Get(-1))
					L.Pop(1)
				}
			}
			L.Push(t)
			return 1
		}
		for _, v := range row {
			push(L, v)
		}
		return len(row)
	})
	method(curMT, "close", func(L *glua.LState) int {
		k := checkudata(L, "close", lsCurType, curMT).(*lsCursor)
		if k.closed {
			L.Push(glua.LFalse)
			return 1
		}
		nullify(k)
		L.Push(glua.LTrue)
		return 1
	})
	method(curMT, "__gc", func(L *glua.LState) int {
		if k := checkudata(L, "__gc", lsCurType, curMT).(*lsCursor); !k.closed {
			nullify(k)
		}
		return 0
	})
	method(curMT, "getcolnames", func(L *glua.LState) int {
		L.Push(getCur(L, "getcolnames").colnames)
		return 1
	})
	method(curMT, "getcoltypes", func(L *glua.LState) int {
		k := getCur(L, "getcoltypes")
		if k.coltypes == nil {
			k.coltypes = L.NewTable()
			if decl, err := k.k.DeclTypes(); err == nil {
				for i, d := range decl {
					if d != "" {
						k.coltypes.RawSetInt(i+1, glua.LString(d))
					}
				}
			}
		}
		L.Push(k.coltypes)
		return 1
	})

	// ---- connection
	closeConn := func(L *glua.LState, c *lsConn) {
		if c.cursors > 0 {
			lsError(L, lsPrefix+"there are open cursors")
		}
		c.closed = true
		m.sqls.close(c.c)
	}
	method(connMT, "close", func(L *glua.LState) int {
		c := checkudata(L, "close", lsConnType, connMT).(*lsConn)
		if c.closed {
			L.Push(glua.LFalse)
			return 1
		}
		closeConn(L, c)
		L.Push(glua.LTrue)
		return 1
	})
	method(connMT, "__gc", func(L *glua.LState) int {
		if c := checkudata(L, "__gc", lsConnType, connMT).(*lsConn); !c.closed {
			closeConn(L, c)
		}
		return 0
	})
	method(connMT, "escape", func(L *glua.LState) int {
		s := lsCheckString(L, 2, "escape")
		if i := strings.IndexByte(s, 0); i >= 0 {
			s = s[:i] // sqlite3_mprintf("%q") reads a C string
		}
		L.Push(glua.LString(strings.ReplaceAll(s, "'", "''")))
		return 1
	})
	method(connMT, "execute", func(L *glua.LState) int {
		c := getConn(L, "execute")
		q := lsCheckString(L, 2, "execute")
		k, err := c.c.Run(q)
		if err != nil {
			return lsFail(L, err)
		}
		if k == nil {
			n, err := c.c.Changes()
			if err != nil {
				return lsFail(L, err)
			}
			L.Push(glua.LNumber(n))
			return 1
		}
		cur := &lsCursor{k: k, conn: c, colnames: L.NewTable()}
		for i, name := range k.Columns() {
			cur.colnames.RawSetInt(i+1, glua.LString(name))
		}
		c.cursors++
		runtime.AddCleanup(cur, func(k *store.Cursor) { _ = k.Close() }, k)
		L.Push(newUD(cur, curMT))
		return 1
	})
	endTx := func(fname, sql string) {
		method(connMT, fname, func(L *glua.LState) int {
			c := getConn(L, fname)
			q := sql
			if !c.autoCommit {
				q += ";BEGIN"
			}
			if err := c.c.Exec(q); err != nil {
				return lsFail(L, err)
			}
			L.Push(glua.LTrue)
			return 1
		})
	}
	endTx("commit", "COMMIT")
	endTx("rollback", "ROLLBACK")
	method(connMT, "setautocommit", func(L *glua.LState) int {
		c := getConn(L, "setautocommit")
		if glua.LVAsBool(L.Get(2)) {
			c.autoCommit = true
			_ = c.c.Exec("ROLLBACK") // undo the open transaction; errors ignored
		} else {
			c.autoCommit = false
			if err := c.c.Exec("BEGIN"); err != nil {
				lsError(L, lsPrefix+err.Error())
			}
		}
		L.Push(glua.LTrue)
		return 1
	})
	method(connMT, "getlastautoid", func(L *glua.LState) int {
		c := getConn(L, "getlastautoid")
		id, _ := c.c.LastInsertID()
		L.Push(glua.LNumber(id))
		return 1
	})

	// ---- environment
	method(envMT, "connect", func(L *glua.LState) int {
		getEnv(L, "connect")
		readOnly := false
		if b, ok := L.Get(4).(glua.LBool); ok {
			readOnly = bool(b)
		}
		src := lsCheckString(L, 2, "connect")
		o := store.ConnOptions{ReadOnly: readOnly, ResetCursors: true}
		if ms, ok := luaNumber(L.Get(3)); ok {
			o.BusyTimeout = min(max(time.Duration(ms)*time.Millisecond, 0), maxBusyTimeout)
		}
		if m.sqls.count() >= maxSQLConns {
			return lsFail(L, fmt.Errorf("too many open connections (a world keeps at most %d)", maxSQLConns))
		}
		p, err := m.dbFile(src, readOnly)
		if err != nil {
			return lsFail(L, err)
		}
		sc, err := store.OpenConn(p, o)
		if err != nil {
			return lsFail(L, err)
		}
		m.sqls.add(sc)
		c := &lsConn{c: sc, autoCommit: true}
		sqls := &m.sqls
		runtime.AddCleanup(c, func(sc *store.Conn) { sqls.close(sc) }, sc)
		L.Push(newUD(c, connMT))
		return 1
	})
	method(envMT, "close", func(L *glua.LState) int {
		e := checkudata(L, "close", lsEnvType, envMT).(*lsEnv)
		if e.closed {
			L.Push(glua.LFalse)
			return 1
		}
		e.closed = true
		L.Push(glua.LTrue)
		return 1
	})
	method(envMT, "__gc", func(L *glua.LState) int {
		checkudata(L, "__gc", lsEnvType, envMT).(*lsEnv).closed = true
		return 0
	})

	mod := L.NewTable()
	mod.RawSetString("sqlite3", L.NewFunction(func(L *glua.LState) int {
		L.Push(newUD(&lsEnv{}, envMT))
		return 1
	}))
	mod.RawSetString("_COPYRIGHT", glua.LString("Copyright (C) 2003-2020 Kepler Project"))
	mod.RawSetString("_DESCRIPTION", glua.LString("LuaSQL is a simple interface from Lua to a DBMS"))
	mod.RawSetString("_VERSION", glua.LString("LuaSQL 2.6.0 (for Lua 5.1)"))
	mod.RawSetString("_CLIENTVERSION", glua.LString(store.Version))
	if p, ok := m.env.RawGetString("package").(*glua.LTable); ok {
		if loaded, ok := p.RawGetString("loaded").(*glua.LTable); ok {
			loaded.RawSetString("luasql.sqlite3", mod)
		}
	}
	// Mudlet: luasql = require "luasql.sqlite3"
	m.env.RawSetString("luasql", mod)
}

// luaNumber is lua_isnumber's test with its value: a number, or a string that reads as one.
func luaNumber(v glua.LValue) (float64, bool) {
	switch x := v.(type) {
	case glua.LNumber:
		return float64(x), true
	case glua.LString:
		t := strings.TrimSpace(string(x))
		if n, err := strconv.ParseFloat(t, 64); err == nil {
			return n, true
		}
		if h, ok := strings.CutPrefix(strings.ToLower(t), "0x"); ok {
			if n, err := strconv.ParseUint(h, 16, 64); err == nil {
				return float64(n), true
			}
		}
	}
	return 0, false
}

// dbFile maps the path a script gives env:connect to the host file SQLite opens: ":memory:"
// anywhere in it is a private in-memory database (as LuaSQL's strstr test); otherwise the path goes
// through the Mudlet file area like io.open's (a package's databases to its namespace), and a
// connection that may write needs a writable folder.
func (m *Layer) dbFile(src string, readOnly bool) (string, error) {
	if strings.Contains(src, ":memory:") {
		return store.Memory, nil
	}
	var f vfs.FS
	var rel string
	var err error
	if readOnly {
		f, rel, err = m.resolve(src)
	} else {
		f, rel, err = m.resolveW(src)
	}
	if err != nil {
		return "", errors.New(errText(src, err))
	}
	if !readOnly && f == m.lib {
		return "", errors.New(errText(src, vfs.ErrReadOnly))
	}
	if !readOnly {
		// the namespace folder of a package's databases is made on first use
		if dir := path.Dir(rel); strings.HasPrefix(rel, pkgDBDir+"/") {
			_ = f.Mkdir(pkgDBDir)
			_ = f.Mkdir(dir)
		}
	}
	p, err := f.Real(rel)
	if err != nil {
		return "", errors.New(errText(src, err))
	}
	return p, nil
}

// pkgDatabase maps a package script's /profile/Database_<name>.db (and SQLite's journal beside
// it), the file Mudlet's db: keeps a database in, to the package's own namespace in the world's
// Mudlet area: <home>/.databases/<package>/. The user's own scripts keep Mudlet's place.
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
