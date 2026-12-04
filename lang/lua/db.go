// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !(js && wasm)

package lua

import (
	"errors"
	"fmt"
	"math"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/store"
)

// DBHost is the optional part of the Host behind wpmu.db: SQLite databases a script keeps
// (store.Conn), each a file of its owner's own in the world's data folder, by name. The runtime
// checks the name (ValidDBName) before calling OpenDB; the host chooses the folder, one per world
// and owner, and opens the file with store.OpenConn (the store's safety rules: no ATTACH of a
// file, no extension loading). The Mudlet layer's luasql.sqlite3 is the same capability under
// LuaSQL's names. A host without it gives scripts a wpmu.db that answers nil and "databases are
// not available in this client".
type DBHost interface {
	OpenDB(world, owner, name string) (*store.Conn, error)
}

const noDB = "databases are not available in this client"

// ValidDBName reports whether name may name a script's database: 1 to 64 letters, digits, '_',
// '-' and '.', not starting with '.'; or store.Memory for a private in-memory one.
func ValidDBName(name string) error {
	if name == store.Memory {
		return nil
	}
	if name == "" || len(name) > 64 || name[0] == '.' {
		return fmt.Errorf("database name %q: 1 to 64 characters, not starting with '.'", name)
	}
	for _, c := range name {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.'
		if !ok {
			return fmt.Errorf("database name %q: letters, digits, '_', '-' and '.' only", name)
		}
	}
	return nil
}

const dbType = "wpmu.db"

type luaDB struct {
	c      *store.Conn
	closed bool
}

// dbTable is wpmu.db:
//
//	open(name)               a database object, or nil and why not
//	db:query(sql, ...)       the rows, each a table keyed by column name, and the column names;
//	                         or nil and SQLite's message
//	db:exec(sql, ...)        the rows the statement changed (and the last rowid inserted);
//	                         or nil and SQLite's message
//	db:rows(sql, ...)        an iterator over the rows, for results too large to hold at once
//	db:script(sql)           runs every statement in sql (BEGIN; ...; COMMIT): true, or nil and why
//	db:close()               true (a database is also closed with its runtime)
//
// Arguments bind to ? placeholders: nil, booleans (1 or 0), numbers (whole numbers as INTEGER)
// and strings. Only the first statement of query, exec and rows runs. Calls are synchronous (phase
// 1, as the Mudlet layer's); how long a statement waits for a lock another connection holds is the
// host's store.ConnOptions.BusyTimeout.
func (r *Runtime) dbTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	mt := L.NewTypeMetatable(dbType)
	methods := L.NewTable()
	mt.RawSetString("__index", methods)
	fail := func(L *glua.LState, err error) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	check := func(L *glua.LState) *luaDB {
		ud, ok := L.Get(1).(*glua.LUserData)
		var d *luaDB
		if ok {
			d, ok = ud.Value.(*luaDB)
		}
		if !ok {
			L.ArgError(1, "database expected")
		}
		if d.closed {
			L.ArgError(1, "the database is closed")
		}
		return d
	}
	args := func(L *glua.LState, from int) []any {
		var out []any
		for i := from; i <= L.GetTop(); i++ {
			switch v := L.Get(i).(type) {
			case *glua.LNilType:
				out = append(out, nil)
			case glua.LBool:
				out = append(out, map[bool]int64{false: 0, true: 1}[bool(v)])
			case glua.LNumber:
				f := float64(v)
				if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
					out = append(out, int64(f))
				} else {
					out = append(out, f)
				}
			case glua.LString:
				out = append(out, string(v))
			default:
				L.ArgError(i, "nil, boolean, number or string expected, got "+v.Type().String())
			}
		}
		return out
	}
	row := func(L *glua.LState, cols []string, vals []any) *glua.LTable {
		t := L.CreateTable(0, len(cols))
		for i, c := range cols {
			t.RawSetString(c, dbValue(vals[i]))
		}
		return t
	}
	m := func(name string, f glua.LGFunction) { methods.RawSetString(name, L.NewFunction(f)) }

	m("query", func(L *glua.LState) int {
		d := check(L)
		k, err := d.c.Run(L.CheckString(2), args(L, 3)...)
		if err != nil {
			return fail(L, err)
		}
		out, cols := L.NewTable(), L.NewTable()
		if k == nil {
			L.Push(out)
			L.Push(cols)
			return 2
		}
		defer k.Close()
		for i, c := range k.Columns() {
			cols.RawSetInt(i+1, glua.LString(c))
		}
		for {
			ok, err := k.Next()
			if err != nil {
				return fail(L, err)
			}
			if !ok {
				break
			}
			out.Append(row(L, k.Columns(), k.Row()))
		}
		L.Push(out)
		L.Push(cols)
		return 2
	})
	m("exec", func(L *glua.LState) int {
		d := check(L)
		k, err := d.c.Run(L.CheckString(2), args(L, 3)...)
		if err != nil {
			return fail(L, err)
		}
		if k != nil {
			// a statement that returns rows (INSERT ... RETURNING, a PRAGMA): run it to its end
			for {
				ok, err := k.Next()
				if err != nil {
					return fail(L, err)
				}
				if !ok {
					break
				}
			}
		}
		n, err := d.c.Changes()
		if err != nil {
			return fail(L, err)
		}
		id, _ := d.c.LastInsertID()
		L.Push(glua.LNumber(n))
		L.Push(glua.LNumber(id))
		return 2
	})
	m("rows", func(L *glua.LState) int {
		d := check(L)
		k, err := d.c.Run(L.CheckString(2), args(L, 3)...)
		if err != nil {
			L.RaiseError("%s", err.Error())
		}
		L.Push(L.NewFunction(func(L *glua.LState) int {
			if k == nil {
				return 0
			}
			ok, err := k.Next()
			if err != nil {
				L.RaiseError("%s", err.Error())
			}
			if !ok {
				return 0
			}
			L.Push(row(L, k.Columns(), k.Row()))
			return 1
		}))
		return 1
	})
	m("script", func(L *glua.LState) int {
		d := check(L)
		if err := d.c.Exec(L.CheckString(2)); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	})
	m("close", func(L *glua.LState) int {
		d := check(L)
		d.closed = true
		r.dbs.close(d.c)
		L.Push(glua.LTrue)
		return 1
	})

	t := L.CreateTable(0, 1)
	t.RawSetString("open", L.NewFunction(func(L *glua.LState) int {
		name := L.CheckString(1)
		h, ok := r.host.(DBHost)
		if !ok {
			return fail(L, errors.New(noDB))
		}
		if r.cur.world == "" {
			L.RaiseError("no current world")
		}
		if err := ValidDBName(name); err != nil {
			return fail(L, err)
		}
		if r.dbs.count() >= maxDBs {
			return fail(L, fmt.Errorf("too many open databases (at most %d)", maxDBs))
		}
		c, err := h.OpenDB(r.cur.world, so.name, name)
		if err != nil {
			return fail(L, err)
		}
		r.dbs.add(c)
		ud := L.NewUserData()
		ud.Value = &luaDB{c: c}
		L.SetMetatable(ud, mt)
		L.Push(ud)
		return 1
	}))
	return t
}

// maxDBs bounds the databases a runtime keeps open.
const maxDBs = 64

// dbValue is a column value in Lua: numbers, strings (BLOBs too) or nil.
func dbValue(v any) glua.LValue {
	switch x := v.(type) {
	case int64:
		return glua.LNumber(x)
	case float64:
		return glua.LNumber(x)
	case string:
		return glua.LString(x)
	case []byte:
		return glua.LString(x)
	}
	return glua.LNil
}

// openDBs are the databases a runtime's scripts opened; Close closes those still open.
type openDBs struct{ open map[*store.Conn]struct{} }

func (o *openDBs) add(c *store.Conn) {
	if o.open == nil {
		o.open = map[*store.Conn]struct{}{}
	}
	o.open[c] = struct{}{}
}

func (o *openDBs) close(c *store.Conn) {
	delete(o.open, c)
	_ = c.Close()
}

func (o *openDBs) count() int { return len(o.open) }

func (o *openDBs) closeAll() {
	for c := range o.open {
		_ = c.Close()
	}
	o.open = nil
}
