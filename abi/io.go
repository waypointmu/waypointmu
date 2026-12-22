// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"
	"math"
	"strings"

	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/vfs"
)

// A package's own storage (docs/design/09-cmcp-0.3.md 4.3 and part 5): wpmu.store (async, JSON
// values, a key/value store and an SQL database) and wpmu.fs (async, the package's folder or a
// shared one), private to the package in its world and kept across reconnects and restarts. The
// engines give the handlers the three parts as closures over their owner; the work runs off the
// loop (Ctx.Run) and the result comes back on it.

// lsPrefix keeps localStorage's keys (JS) apart from wpmu.store's in the package's key/value store.
const lsPrefix = "\x00ls:"

func kvOf(c Ctx) (store.KV, error) {
	f := c.Hosts().KV
	if f == nil {
		return nil, errors.New("storage is not available")
	}
	kv, err := f()
	if err == nil && kv == nil {
		err = errors.New("key/value store is not available")
	}
	return kv, err
}

func dbOf(c Ctx) (store.DB, error) {
	f := c.Hosts().DB
	if f == nil {
		return nil, errors.New("storage is not available")
	}
	db, err := f()
	if err == nil && db == nil {
		err = errors.New("SQL database is not available in this client (the browser build has none): keep data with wpmu.store.kv (key/value) instead")
	}
	return db, err
}

func fsOf(c Ctx, path string, write bool) (vfs.FS, string, error) {
	f := c.Hosts().Files
	if f == nil {
		return nil, "", errors.New("files are not available")
	}
	return f(path, write)
}

func runAny[T any](c Ctx, work func() (T, error), done func(any, error)) {
	c.Run(func() (any, error) { return work() }, done)
}

func kvGet(c Ctx, a Args, done func(any, error)) {
	kv, err := kvOf(c)
	if err != nil {
		done(nil, err)
		return
	}
	key := a.Str(0)
	c.Run(func() (any, error) {
		b, ok, err := kv.Get(key)
		if err != nil || !ok {
			return nil, err
		}
		var v any
		if json.Unmarshal(b, &v) != nil {
			return string(b), nil
		}
		return v, nil
	}, done)
}

func kvSet(c Ctx, a Args, done func(any, error)) {
	kv, err := kvOf(c)
	if err != nil {
		done(nil, err)
		return
	}
	key, val := a.Str(0), []byte(a.JSON(1))
	if val == nil {
		val = []byte("null")
	}
	c.Run(func() (any, error) { return nil, kv.Set(key, val) }, done)
}

func kvDelete(c Ctx, a Args, done func(any, error)) {
	kv, err := kvOf(c)
	if err != nil {
		done(nil, err)
		return
	}
	key := a.Str(0)
	c.Run(func() (any, error) { return nil, kv.Delete(key) }, done)
}

func kvKeys(visible func(string) bool) func(Ctx, Args, func(any, error)) {
	return func(c Ctx, a Args, done func(any, error)) {
		kv, err := kvOf(c)
		if err != nil {
			done(nil, err)
			return
		}
		prefix := a.Str(0)
		c.Run(func() (any, error) {
			ks, err := kv.Keys(prefix)
			out := make([]string, 0, len(ks))
			for _, k := range ks {
				if visible == nil || visible(k) {
					out = append(out, k)
				}
			}
			return out, err
		}, done)
	}
}

// sqlArgs are the bound parameters: a whole number binds as an INTEGER, a boolean as 0 or 1, an
// object or array as its JSON text.
func sqlArgs(a Args) []any {
	var out []any
	for i := 1; i < len(a); i++ {
		v := a[i]
		switch x := v.(type) {
		case float64:
			if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
				v = int64(x)
			}
		case bool:
			v = map[bool]int64{false: 0, true: 1}[x]
		case map[string]any, []any:
			b, _ := json.Marshal(x)
			v = string(b)
		}
		out = append(out, v)
	}
	return out
}

func resultCounts(res store.Result) (n, id int64) {
	defer func() {
		if recover() != nil {
			n, id = 0, 0
		}
	}()
	if res == nil {
		return 0, 0
	}
	n, _ = res.RowsAffected()
	id, _ = res.LastInsertId()
	return n, id
}

func init() {
	Register(
		&Entry{Path: "store.kv.get", Kind: Async, Params: []Param{{Name: "key", Type: "string"}}, Result: "any",
			PermDoc:      "none (storage must exist)",
			Doc:          "Reads a key in the package's key/value store.",
			AsyncHandler: kvGet},
		&Entry{Path: "store.kv.set", Kind: Async, Params: []Param{{Name: "key", Type: "string"}, {Name: "value", Type: "json"}}, Result: "",
			PermDoc:      "none (storage must exist)",
			Doc:          "Writes a key in the package's key/value store.",
			AsyncHandler: kvSet},
		&Entry{Path: "store.kv.delete", Kind: Async, Params: []Param{{Name: "key", Type: "string"}}, Result: "",
			PermDoc:      "none (storage must exist)",
			Doc:          "Deletes a key in the package's key/value store.",
			AsyncHandler: kvDelete},
		&Entry{Path: "store.get", Kind: Async, Params: []Param{{Name: "key", Type: "string"}}, Result: "any",
			PermDoc:      "none (storage must exist)",
			Doc:          "Alias of store.kv.get.",
			AsyncHandler: kvGet},
		&Entry{Path: "store.set", Kind: Async, Params: []Param{{Name: "key", Type: "string"}, {Name: "value", Type: "json"}}, Result: "",
			PermDoc:      "none (storage must exist)",
			Doc:          "Alias of store.kv.set.",
			AsyncHandler: kvSet},
		&Entry{Path: "store.delete", Kind: Async, Params: []Param{{Name: "key", Type: "string"}}, Result: "",
			PermDoc:      "none (storage must exist)",
			Doc:          "Alias of store.kv.delete.",
			AsyncHandler: kvDelete},
		&Entry{Path: "store.kv.keys", Kind: Async, Params: []Param{{Name: "prefix", Type: "string", Optional: true}}, Result: "array",
			PermDoc:      "none (storage must exist)",
			Doc:          "Lists keys, optionally by prefix.",
			AsyncHandler: kvKeys(nil)},
		&Entry{Path: "store.keys", Kind: Async, Params: []Param{{Name: "prefix", Type: "string", Optional: true}}, Result: "array",
			PermDoc:      "none (storage must exist)",
			Doc:          "Alias of store.kv.keys.",
			AsyncHandler: kvKeys(func(k string) bool { return !strings.HasPrefix(k, lsPrefix) })},
		&Entry{Path: "store.db.query", Kind: Async, Params: []Param{{Name: "sql", Type: "string"}, {Name: "...args", Type: "any", Optional: true}}, Result: "array",
			PermDoc: "none (storage must exist)",
			Doc:     "Runs an SQL query and returns rows.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				db, err := dbOf(c)
				if err != nil {
					done(nil, err)
					return
				}
				query, args := a.Str(0), sqlArgs(a)
				c.Run(func() (any, error) {
					cols, rows, err := store.QueryAll(db, query, args...)
					if err != nil {
						return nil, err
					}
					out := make([]map[string]any, len(rows))
					for i, row := range rows {
						o := make(map[string]any, len(cols))
						for j, col := range cols {
							if b, ok := row[j].([]byte); ok {
								o[col] = string(b)
							} else {
								o[col] = row[j]
							}
						}
						out[i] = o
					}
					return out, nil
				}, done)
			}},
		&Entry{Path: "store.db.exec", Kind: Async, Params: []Param{{Name: "sql", Type: "string"}, {Name: "...args", Type: "any", Optional: true}}, Result: "object",
			PermDoc: "none (storage must exist)",
			Doc:     "Runs an SQL statement on the package's database.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				db, err := dbOf(c)
				if err != nil {
					done(nil, err)
					return
				}
				query, args := a.Str(0), sqlArgs(a)
				c.Run(func() (any, error) {
					res, err := db.Exec(query, args...)
					if err != nil {
						return nil, err
					}
					n, id := resultCounts(res)
					return map[string]any{"changes": n, "lastId": id}, nil
				}, done)
			}},
		&Entry{Path: "fs.read", Kind: Async, Params: []Param{{Name: "path", Type: "string"}}, Result: "string",
			PermDoc: "none (own folder)",
			Doc:     "Reads a text file from the package's own files folder.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				fsys, rel, err := fsOf(c, a.Str(0), false)
				if err != nil {
					done(nil, err)
					return
				}
				c.Run(func() (any, error) {
					b, err := fsys.ReadFile(rel)
					return string(b), err
				}, done)
			}},
		&Entry{Path: "fs.write", Kind: Async, Params: []Param{{Name: "path", Type: "string"}, {Name: "text", Type: "string"}}, Result: "",
			PermDoc: "none (own folder)",
			Doc:     "Writes a text file in the package's own files folder.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				fsys, rel, err := fsOf(c, a.Str(0), true)
				if err != nil {
					done(nil, err)
					return
				}
				text := a.Str(1)
				c.Run(func() (any, error) { return nil, fsys.WriteFile(rel, []byte(text)) }, done)
			}},
		&Entry{Path: "fs.list", Kind: Async, Params: []Param{{Name: "path", Type: "string"}}, Result: "array",
			PermDoc: "none (own folder)",
			Doc:     "Lists files in the package's own files folder.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				fsys, rel, err := fsOf(c, a.Str(0), false)
				if err != nil {
					done(nil, err)
					return
				}
				c.Run(func() (any, error) {
					es, err := fsys.ReadDir(rel)
					names := make([]string, 0, len(es))
					for _, e := range es {
						n := e.Name()
						if e.IsDir() {
							n += "/"
						}
						names = append(names, n)
					}
					return names, err
				}, done)
			}},
		&Entry{Path: "fs.remove", Kind: Async, Params: []Param{{Name: "path", Type: "string"}}, Result: "",
			PermDoc: "none (own folder)",
			Doc:     "Deletes a file in the package's own files folder.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				fsys, rel, err := fsOf(c, a.Str(0), true)
				if err != nil {
					done(nil, err)
					return
				}
				c.Run(func() (any, error) { return nil, fsys.Remove(rel) }, done)
			}},
	)
}
