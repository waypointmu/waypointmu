// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	glua "github.com/waypointmu/gopher-lua"

	"github.com/waypointmu/waypointmu/devtools"
)

// Inspect evaluates code typed in the Developer Tools Console in the persistent console
// environment /lua uses, as live input for world, under the console's budget. The code is tried
// first as an expression ("return <code>") and then as statements; every returned value comes back
// as an object tree. Errors carry the stack. Runs on the engine loop.
func (r *Runtime) Inspect(world, code string) devtools.Result {
	return r.inspectEnv(world, code, nil, "=console")
}

// inspectEnv is Inspect with the code's environment env (nil: the console's) and chunk name.
func (r *Runtime) inspectEnv(world, code string, env *glua.LTable, chunk string) devtools.Result {
	res := devtools.Result{}
	if r.closed {
		res.Error = &devtools.ScriptError{Message: ErrClosed.Error()}
		return res
	}
	if r.console == nil {
		r.console = r.newEnv("console", "")
	}
	fn, err := Load(r.L, strings.NewReader("return "+code), chunk)
	if err != nil {
		fn, err = Load(r.L, strings.NewReader(code), chunk)
	}
	if err != nil {
		res.Error = &devtools.ScriptError{Message: err.Error()}
		return res
	}
	fn.Env = r.console.env
	if env := r.scriptEnv(); env != nil {
		fn.Env = env
	}
	if env != nil {
		fn.Env = env
	}
	var stack string
	// the wrapper packs every result into one table, since call returns at most one value, and
	// keeps the traceback of an error raised inside
	wrap := r.L.NewFunction(func(L *glua.LState) int {
		top := L.GetTop()
		L.Push(fn)
		if perr := L.PCall(0, glua.MultRet, nil); perr != nil {
			var ae *glua.ApiError
			if errors.As(perr, &ae) {
				stack = ae.StackTrace
			}
			L.RaiseError("%s", luaErrText(perr))
			return 0
		}
		n := L.GetTop() - top
		packed := L.NewTable()
		for i := 1; i <= n; i++ {
			packed.RawSetInt(i, L.Get(top+i))
		}
		packed.RawSetString("n", glua.LNumber(n))
		L.SetTop(top)
		L.Push(packed)
		return 1
	})
	cs := &coState{owner: "console", world: world, live: true, lim: r.opts.Limits.Alias, quiet: true}
	ret, err := r.start(cs, wrap, 1)
	cs.quiet = false // what fails after a wait is reported as any script's error
	if err != nil {
		res.Error = &devtools.ScriptError{Message: luaErrText(err), Stack: devtools.ParseLuaStack(stack)}
		return res
	}
	if t, ok := ret.(*glua.LTable); ok {
		n := int(glua.LVAsNumber(t.RawGetString("n")))
		for i := 1; i <= n; i++ {
			res.Values = append(res.Values, LuaValue(t.RawGetInt(i)))
		}
	}
	return res
}

// luaErrText is the message of a Lua error without gopher-lua's appended traceback.
func luaErrText(err error) string {
	var ae *glua.ApiError
	if errors.As(err, &ae) && ae.Object != nil {
		return strings.TrimLeft(strings.TrimSpace(ae.Object.String()), "=")
	}
	s := err.Error()
	if i := strings.Index(s, "\nstack traceback:"); i >= 0 {
		s = s[:i]
	}
	return s
}

// LuaValue is v as a Developer Tools object tree.
func LuaValue(v glua.LValue) devtools.Value {
	return luaValue(v, 0, map[*glua.LTable]bool{})
}

func luaValue(v glua.LValue, depth int, seen map[*glua.LTable]bool) devtools.Value {
	switch t := v.(type) {
	case *glua.LNilType:
		return devtools.Value{Type: "nil", Text: "nil"}
	case glua.LBool:
		return devtools.Value{Type: "boolean", Text: strconv.FormatBool(bool(t))}
	case glua.LNumber:
		return devtools.Value{Type: "number", Text: t.String()}
	case glua.LString:
		return devtools.Value{Type: "string", Text: devtools.Quote(string(t))}
	case *glua.LFunction:
		return devtools.Value{Type: "function", Text: luaFuncText(t)}
	case *glua.LUserData:
		return devtools.Value{Type: "userdata", Text: fmt.Sprintf("userdata: %T", t.Value)}
	case *glua.LState:
		return devtools.Value{Type: "thread", Text: "thread"}
	case *glua.LChannel:
		return devtools.Value{Type: "channel", Text: "channel"}
	case *glua.LTable:
		return luaTable(t, depth, seen)
	}
	return devtools.Value{Type: v.Type().String(), Text: v.String()}
}

func luaFuncText(f *glua.LFunction) string {
	if f.IsG || f.Proto == nil {
		return "function [builtin]"
	}
	return fmt.Sprintf("function %s:%d", strings.TrimLeft(f.Proto.SourceName, "@="), f.Proto.LineDefined)
}

type luaKV struct {
	k    glua.LValue
	v    glua.LValue
	num  float64
	isN  bool
	text string
}

func luaTable(t *glua.LTable, depth int, seen map[*glua.LTable]bool) devtools.Value {
	if seen[t] {
		return devtools.Value{Type: "table", Text: "[circular]"}
	}
	var kvs []luaKV
	t.ForEach(func(k, v glua.LValue) {
		kv := luaKV{k: k, v: v}
		if n, ok := k.(glua.LNumber); ok {
			kv.num, kv.isN = float64(n), true
		}
		kv.text = k.String()
		kvs = append(kvs, kv)
	})
	n := t.Len()
	val := devtools.Value{Type: "table"}
	switch {
	case len(kvs) == 0:
		val.Text = "{}"
	case n == len(kvs):
		val.Text = fmt.Sprintf("table [%d]", n)
	default:
		val.Text = fmt.Sprintf("table {%d}", len(kvs))
	}
	if mt, ok := t.Metatable.(*glua.LTable); ok && mt != nil {
		val.Text += " (metatable)"
	}
	if depth >= devtools.MaxDepth {
		val.More = len(kvs)
		return val
	}
	// numeric keys in order first, then the rest by name
	sort.SliceStable(kvs, func(i, j int) bool {
		a, b := kvs[i], kvs[j]
		if a.isN != b.isN {
			return a.isN
		}
		if a.isN {
			return a.num < b.num
		}
		return a.text < b.text
	})
	seen[t] = true
	defer delete(seen, t)
	for i, kv := range kvs {
		if i >= devtools.MaxChildren {
			val.More = len(kvs) - i
			break
		}
		key := kv.text
		if _, ok := kv.k.(glua.LString); !ok && !kv.isN {
			key = "[" + kv.text + "]"
		}
		val.Children = append(val.Children, devtools.Field{Key: key, Value: luaValue(kv.v, depth+1, seen)})
	}
	return val
}

// ResetConsole forgets the console's environment: the globals and locals the console's code made
// are gone, the next evaluation starts clean.
func (r *Runtime) ResetConsole() { r.console = nil }
