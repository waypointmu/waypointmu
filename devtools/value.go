// SPDX-License-Identifier: GPL-3.0-or-later

package devtools

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Limits on the value trees the Console builds eagerly.
const (
	MaxDepth    = 4   // levels below the root
	MaxChildren = 200 // children per level
	maxText     = 2000
)

// Value is a node of an object tree: a script value as the Console shows it.
type Value struct {
	Type     string  `json:"type"`               // nil, boolean, number, string, table, array, object, function, userdata, thread, promise, error, ...
	Text     string  `json:"text"`               // short form: 42, "hp", table: 12 keys, function console:3
	Children []Field `json:"children,omitempty"` // tables, objects and arrays
	More     int     `json:"more,omitempty"`     // children left out (depth or count limits)
}

// Field is one keyed child.
type Field struct {
	Key   string `json:"key"`
	Value Value  `json:"value"`
}

// StackFrame is one entry of a script error's stack.
type StackFrame struct {
	Func string `json:"func,omitempty"`
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
}

// String is the frame as one line: func (file:line).
func (f StackFrame) String() string {
	s := f.File
	if f.Line > 0 {
		s += ":" + strconv.Itoa(f.Line)
	}
	if f.Func != "" {
		if s == "" {
			return f.Func
		}
		s = f.Func + " (" + s + ")"
	}
	return s
}

// ScriptError is an error from evaluated code or a script, with its stack when known.
type ScriptError struct {
	Message string       `json:"message"`
	Stack   []StackFrame `json:"stack,omitempty"`
}

// Result is the answer to one Console evaluation.
type Result struct {
	Lang    string       `json:"lang"`
	Session string       `json:"session"`
	Code    string       `json:"code"`
	Values  []Value      `json:"values,omitempty"` // Lua can return several
	Error   *ScriptError `json:"error,omitempty"`
	Micros  int64        `json:"micros"` // time taken
}

// Evaluator runs code typed in the Console for one language. It must run the code on the client's
// engine loop, as the user's own principal, under the ordinary call budget.
type Evaluator func(session, code string) Result

// Quote is a string's short form.
func Quote(s string) string {
	if len(s) > maxText {
		s = s[:maxText] + "…"
	}
	return strconv.Quote(s)
}

// FromAny builds a tree from a Go value: JSON-decoded data, event arguments, numbers, strings.
func FromAny(v any) Value { return fromAny(v, 0) }

func fromAny(v any, depth int) Value {
	switch t := v.(type) {
	case nil:
		return Value{Type: "nil", Text: "nil"}
	case Value:
		return t
	case bool:
		return Value{Type: "boolean", Text: strconv.FormatBool(t)}
	case string:
		return Value{Type: "string", Text: Quote(t)}
	case []byte:
		return Value{Type: "string", Text: Quote(string(t))}
	case float64:
		return Value{Type: "number", Text: strconv.FormatFloat(t, 'g', -1, 64)}
	case float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return Value{Type: "number", Text: fmt.Sprint(t)}
	case error:
		return Value{Type: "error", Text: t.Error()}
	case fmt.Stringer:
		return Value{Type: "object", Text: t.String()}
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Map:
		keys := rv.MapKeys()
		val := Value{Type: "object", Text: fmt.Sprintf("{%d}", len(keys))}
		if depth >= MaxDepth {
			val.More = len(keys)
			return val
		}
		ks := make([]string, len(keys))
		byKey := map[string]reflect.Value{}
		for i, k := range keys {
			ks[i] = fmt.Sprint(k.Interface())
			byKey[ks[i]] = k
		}
		sort.Strings(ks)
		for i, k := range ks {
			if i >= MaxChildren {
				val.More = len(ks) - i
				break
			}
			val.Children = append(val.Children, Field{k, fromAny(rv.MapIndex(byKey[k]).Interface(), depth+1)})
		}
		return val
	case reflect.Slice, reflect.Array:
		n := rv.Len()
		val := Value{Type: "array", Text: fmt.Sprintf("[%d]", n)}
		if depth >= MaxDepth {
			val.More = n
			return val
		}
		for i := range n {
			if i >= MaxChildren {
				val.More = n - i
				break
			}
			val.Children = append(val.Children, Field{strconv.Itoa(i), fromAny(rv.Index(i).Interface(), depth+1)})
		}
		return val
	case reflect.Pointer:
		if rv.IsNil() {
			return Value{Type: "nil", Text: "nil"}
		}
		return fromAny(rv.Elem().Interface(), depth)
	case reflect.Struct:
		t := rv.Type()
		val := Value{Type: "object", Text: t.Name()}
		if depth >= MaxDepth {
			return val
		}
		for i := range t.NumField() {
			if t.Field(i).IsExported() {
				val.Children = append(val.Children, Field{t.Field(i).Name, fromAny(rv.Field(i).Interface(), depth+1)})
			}
		}
		return val
	}
	return Value{Type: rv.Kind().String(), Text: fmt.Sprint(v)}
}

// gopher-lua traceback lines: "\tconsole:1: in main chunk", "\t[G]: in function 'error'",
// "\tpkg/init.lua:12: in function 'f'" (also "<file:3>" for anonymous functions).
var luaStackLine = regexp.MustCompile(`^\s*(.+?):(\d+):\s*in (?:function\s+)?(.*)$`)

// ParseLuaStack turns gopher-lua's "stack traceback:" text into frames. Frames in Go ([G]) are left out.
func ParseLuaStack(tb string) []StackFrame {
	var out []StackFrame
	for _, ln := range strings.Split(tb, "\n") {
		m := luaStackLine.FindStringSubmatch(ln)
		if m == nil || strings.HasPrefix(strings.TrimSpace(m[1]), "[G]") {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		fn := strings.Trim(m[3], "'")
		if strings.HasPrefix(fn, "<") {
			fn = "(anonymous)"
		}
		out = append(out, StackFrame{Func: fn, File: strings.TrimLeft(strings.TrimSpace(m[1]), "=@"), Line: n})
	}
	return out
}

// QuickJS stack lines: "    at f (pkg/main.js:3)", "    at <eval> (<input>:1)", also ":3:5".
var jsStackLine = regexp.MustCompile(`^\s*at\s+(?:(\S+)\s+)?\(?([^():]+):(\d+)(?::\d+)?\)?\s*$`)

// ParseJSStack turns an Error.stack text into frames.
func ParseJSStack(st string) []StackFrame {
	var out []StackFrame
	for _, ln := range strings.Split(st, "\n") {
		m := jsStackLine.FindStringSubmatch(ln)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[3])
		out = append(out, StackFrame{Func: m[1], File: m[2], Line: n})
	}
	return out
}
