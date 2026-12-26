// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// json.go is the Lua side of json.encode and json.decode (abi/json.go). It works on the Lua values
// themselves, not the plain-value conversion, which loses key order and reads {} as an object.
//
// What a table is written as: the metatable field __jsonarray says (true: array, false: object; it
// is also what cairn's json module sets). Without it, keys 1..n make an array, anything else an
// object, and an empty table an object.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/abi"
)

// jsonNull is the value inside json.null.
type jsonNull struct{}

const jsonArrayField = "__jsonarray"

func isJSONNull(v glua.LValue) bool {
	u, ok := v.(*glua.LUserData)
	if !ok {
		return false
	}
	_, ok = u.Value.(jsonNull)
	return ok
}

// nullValue is json.null: one value for the whole runtime, so it compares equal across scripts.
func (r *Runtime) nullValue() glua.LValue {
	if r.jsonNull == nil {
		u, mt := r.L.NewUserData(), r.L.NewTable()
		u.Value = jsonNull{}
		mt.RawSetString("__tostring", r.L.NewFunction(func(L *glua.LState) int { L.Push(glua.LString("null")); return 1 }))
		mt.RawSetString("__metatable", glua.LString("json.null"))
		u.Metatable = mt
		r.jsonNull = u
	}
	return r.jsonNull
}

// jsonTag is the script's metatable for arrays (or objects).
func (so *scriptEnv) jsonTag(L *glua.LState, array bool) *glua.LTable {
	i := 0
	if array {
		i = 1
	}
	if so.jsonTags[i] == nil {
		so.jsonTags[i] = L.NewTable()
		so.jsonTags[i].RawSetString(jsonArrayField, glua.LBool(array))
	}
	return so.jsonTags[i]
}

// jsonHelpers adds what only Lua needs to the script's json table: null, array(t) and object(t).
func (r *Runtime) jsonHelpers(so *scriptEnv) {
	t, ok := so.env.RawGetString("json").(*glua.LTable)
	if !ok {
		return
	}
	L := r.L
	t.RawSetString("null", r.nullValue())
	for _, array := range []bool{true, false} {
		name := "object"
		if array {
			name = "array"
		}
		t.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
			v := L.OptTable(1, nil)
			if v == nil {
				v = L.NewTable()
			}
			v.Metatable = so.jsonTag(L, array)
			L.Push(v)
			return 1
		}))
	}
}

type jsonWriter struct {
	b      bytes.Buffer
	values int
	sorted bool
	open   map[*glua.LTable]bool
}

func (w *jsonWriter) write(v glua.LValue, depth int) error {
	if w.values++; w.values > abi.MaxJSONValues {
		return fmt.Errorf("over %d values", abi.MaxJSONValues)
	}
	if w.b.Len() > abi.MaxJSONBytes {
		return fmt.Errorf("the text is over %d bytes", abi.MaxJSONBytes)
	}
	switch x := v.(type) {
	case *glua.LNilType:
		w.b.WriteString("null")
	case glua.LBool:
		w.b.WriteString(strconv.FormatBool(bool(x)))
	case glua.LNumber:
		w.b.WriteString(abi.JSONNumber(float64(x)))
	case glua.LString:
		if len(x) > abi.MaxJSONBytes {
			return fmt.Errorf("the text is over %d bytes", abi.MaxJSONBytes)
		}
		abi.WriteJSONString(&w.b, string(x))
	case *glua.LTable:
		return w.table(x, depth+1)
	default:
		if !isJSONNull(v) {
			return fmt.Errorf("a %s cannot be written as JSON", v.Type())
		}
		w.b.WriteString("null")
	}
	return nil
}

type jsonMember struct {
	key   string
	index int64 // the key as an array index, or -1
	v     glua.LValue
}

// arrayIndex reads a canonical array index, which JavaScript lists before the other keys.
func arrayIndex(k string) int64 {
	n, err := strconv.ParseUint(k, 10, 32)
	if err != nil || n == math.MaxUint32 || strconv.FormatUint(n, 10) != k {
		return -1
	}
	return int64(n)
}

func (w *jsonWriter) table(t *glua.LTable, depth int) error {
	if depth > abi.MaxJSONDepth {
		return fmt.Errorf("nested over %d deep", abi.MaxJSONDepth)
	}
	if w.open[t] {
		return errors.New("a table that contains itself cannot be written as JSON")
	}
	w.open[t] = true
	defer delete(w.open, t)

	// Next, not ForEach: it gives the array part and then the other keys in the order first set.
	var members []jsonMember
	maxKey, intKeys := 0, 0
	for k, v := t.Next(glua.LNil); k != glua.LNil; k, v = t.Next(k) {
		if len(members) >= abi.MaxJSONValues {
			return fmt.Errorf("over %d values", abi.MaxJSONValues)
		}
		m := jsonMember{index: -1, v: v}
		switch x := k.(type) {
		case glua.LString:
			m.key, m.index = string(x), arrayIndex(string(x))
		case glua.LNumber:
			m.key = abi.JSONNumber(float64(x))
			m.index = arrayIndex(m.key)
			if n := float64(x); n >= 1 && n == math.Trunc(n) && n <= float64(abi.MaxJSONValues) {
				maxKey, intKeys = max(maxKey, int(n)), intKeys+1
			}
		default:
			return fmt.Errorf("a %s key cannot be written as JSON", k.Type())
		}
		members = append(members, m)
	}

	tag := glua.LValue(glua.LNil)
	if mt, ok := t.Metatable.(*glua.LTable); ok {
		tag = mt.RawGetString(jsonArrayField)
	}
	array := tag == glua.LTrue
	if tag == glua.LNil {
		array = len(members) > 0 && intKeys == len(members) && maxKey == len(members)
	}
	if array {
		if intKeys != len(members) {
			return fmt.Errorf("an array may only have keys 1 to %d", abi.MaxJSONValues)
		}
		w.b.WriteByte('[')
		for i := 1; i <= maxKey; i++ { // a hole is null, as in JavaScript
			if i > 1 {
				w.b.WriteByte(',')
			}
			if err := w.write(t.RawGetInt(i), depth); err != nil {
				return err
			}
		}
		w.b.WriteByte(']')
		return nil
	}

	slices.SortStableFunc(members, func(a, b jsonMember) int {
		switch {
		case w.sorted:
			return strings.Compare(a.key, b.key)
		case a.index >= 0 && b.index >= 0:
			return int(a.index - b.index)
		case a.index >= 0:
			return -1
		case b.index >= 0:
			return 1
		}
		return 0
	})
	seen := make(map[string]bool, len(members))
	w.b.WriteByte('{')
	for i, m := range members {
		if seen[m.key] {
			return fmt.Errorf("the key %q is there as text and as a number", m.key)
		}
		seen[m.key] = true
		if i > 0 {
			w.b.WriteByte(',')
		}
		abi.WriteJSONString(&w.b, m.key)
		w.b.WriteByte(':')
		if err := w.write(m.v, depth); err != nil {
			return err
		}
	}
	w.b.WriteByte('}')
	return nil
}

type jsonReader struct {
	r        *Runtime
	so       *scriptEnv
	d        *json.Decoder
	keepNull bool
}

// value builds the next value of a text abi.CheckJSON has passed.
func (j *jsonReader) value() (glua.LValue, error) {
	tok, err := j.d.Token()
	if err != nil {
		return nil, err
	}
	L := j.r.L
	switch x := tok.(type) {
	case nil:
		return j.r.nullValue(), nil
	case bool:
		return glua.LBool(x), nil
	case json.Number:
		f, _ := strconv.ParseFloat(string(x), 64) // out of range: the infinity, as JSON.parse gives
		return glua.LNumber(f), nil
	case string:
		return glua.LString(x), nil
	case json.Delim:
		t := L.NewTable()
		t.Metatable = j.so.jsonTag(L, x == '[')
		for i := 1; j.d.More(); i++ {
			key := ""
			if x == '{' {
				k, err := j.d.Token()
				if err != nil {
					return nil, err
				}
				key, _ = k.(string)
			}
			v, err := j.value()
			if err != nil {
				return nil, err
			}
			switch {
			case x == '[':
				t.RawSetInt(i, v)
			case j.keepNull || !isJSONNull(v):
				t.RawSetString(key, v)
			default:
				t.RawSetString(key, glua.LNil) // a repeated name: the last one wins
			}
		}
		_, err := j.d.Token() // the closing bracket
		return t, err
	}
	return nil, errors.New("not JSON")
}

func init() {
	luaAdapters["json.encode"] = func(_ *Runtime, _ *scriptEnv, _ *abi.Entry) glua.LGFunction {
		return func(L *glua.LState) int {
			v, opts := L.Get(1), L.OptTable(2, nil)
			w := &jsonWriter{open: map[*glua.LTable]bool{}}
			indent := 0.0
			if opts != nil {
				w.sorted = glua.LVAsBool(opts.RawGetString("sortKeys"))
				indent = float64(glua.LVAsNumber(opts.RawGetString("indent")))
			}
			if err := w.write(v, 0); err != nil {
				L.RaiseError("json.encode: %v", err)
			}
			if w.b.Len() > abi.MaxJSONBytes {
				L.RaiseError("json.encode: the text is over %d bytes", abi.MaxJSONBytes)
			}
			out, err := abi.IndentJSON(w.b.Bytes(), indent)
			if err != nil {
				L.RaiseError("json.encode: %v", err)
			}
			L.Push(glua.LString(out))
			return 1
		}
	}
	luaAdapters["json.decode"] = func(r *Runtime, so *scriptEnv, _ *abi.Entry) glua.LGFunction {
		return func(L *glua.LState) int {
			if L.Get(1).Type() != glua.LTString {
				L.RaiseError("json.decode: text must be a string")
			}
			text := L.CheckString(1)
			if err := abi.CheckJSON(text); err != nil {
				L.RaiseError("json.decode: %v", err)
			}
			opts := L.OptTable(2, nil)
			j := &jsonReader{r: r, so: so, d: json.NewDecoder(strings.NewReader(text))}
			j.d.UseNumber()
			j.keepNull = opts != nil && glua.LVAsBool(opts.RawGetString("keepNull"))
			v, err := j.value()
			if err != nil {
				L.RaiseError("json.decode: %v", err)
			}
			if !j.keepNull && isJSONNull(v) {
				v = glua.LNil
			}
			L.Push(v)
			return 1
		}
	}
}
