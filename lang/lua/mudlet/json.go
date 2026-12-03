// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// yajl: lua-yajl's to_value and to_string (Mudlet's JSON module) on encoding/json. JSON null
// decodes to yajl.null, a unique value, and encodes back to null.

const nullType = "yajl.null"

func (m *Layer) installJSON() {
	L := m.L
	y := L.NewTable()
	null := L.NewUserData()
	nmt := L.NewTypeMetatable(nullType)
	nmt.RawSetString("__tostring", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LString("null"))
		return 1
	}))
	L.SetMetatable(null, nmt)
	y.RawSetString("null", null)
	m.null = null
	y.RawSetString("to_value", L.NewFunction(func(L *glua.LState) int {
		v, err := m.jsonDecode(L, []byte(L.CheckString(1)))
		if err != nil {
			L.RaiseError("yajl.to_value: %s", err.Error())
		}
		L.Push(v)
		return 1
	}))
	y.RawSetString("to_string", L.NewFunction(func(L *glua.LState) int {
		var b bytes.Buffer
		if err := m.jsonEncode(&b, L.Get(1), 0); err != nil {
			L.RaiseError("yajl.to_string: %s", err.Error())
		}
		L.Push(glua.LString(b.String()))
		return 1
	}))
	m.env.RawSetString("yajl", y)
	if p, ok := m.env.RawGetString("package").(*glua.LTable); ok {
		if loaded, ok := p.RawGetString("loaded").(*glua.LTable); ok {
			loaded.RawSetString("yajl", y)
		}
	}
}

func (m *Layer) jsonDecode(L *glua.LState, data []byte) (glua.LValue, error) {
	v, err := jsonDecodeAny(data)
	if err != nil {
		return glua.LNil, err
	}
	return anyToLua(L, v, m.null), nil
}

func jsonDecodeAny(data []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after JSON value")
	}
	return v, nil
}

func anyToLua(L *glua.LState, v any, null glua.LValue) glua.LValue {
	switch x := v.(type) {
	case nil:
		if null != nil {
			return null
		}
		return glua.LNil
	case bool:
		return glua.LBool(x)
	case json.Number:
		f, err := strconv.ParseFloat(string(x), 64)
		if err != nil {
			return glua.LString(string(x))
		}
		return glua.LNumber(f)
	case string:
		return glua.LString(x)
	case []any:
		t := L.CreateTable(len(x), 0)
		for i, e := range x {
			t.RawSetInt(i+1, anyToLua(L, e, null))
		}
		return t
	case map[string]any:
		t := L.CreateTable(0, len(x))
		for k, e := range x {
			t.RawSetString(k, anyToLua(L, e, null))
		}
		return t
	}
	return glua.LNil
}

func (m *Layer) jsonEncode(b *bytes.Buffer, v glua.LValue, depth int) error {
	if depth > 100 {
		return fmt.Errorf("nesting too deep (cycle?)")
	}
	switch x := v.(type) {
	case *glua.LNilType:
		b.WriteString("null")
	case glua.LBool:
		b.WriteString(strconv.FormatBool(bool(x)))
	case glua.LNumber:
		f := float64(x)
		switch {
		case math.IsNaN(f) || math.IsInf(f, 0):
			b.WriteString("null")
		case f == math.Trunc(f) && math.Abs(f) < 1e15:
			b.WriteString(strconv.FormatInt(int64(f), 10))
		default:
			b.WriteString(strconv.FormatFloat(f, 'g', 14, 64))
		}
	case glua.LString:
		writeJSONString(b, string(x))
	case *glua.LUserData:
		if x == m.null {
			b.WriteString("null")
			return nil
		}
		return fmt.Errorf("cannot encode a userdata")
	case *glua.LTable:
		n := x.Len()
		count := 0
		x.ForEach(func(glua.LValue, glua.LValue) { count++ })
		if n > 0 && n == count || count == 0 {
			b.WriteByte('[')
			for i := 1; i <= n; i++ {
				if i > 1 {
					b.WriteByte(',')
				}
				if err := m.jsonEncode(b, x.RawGetInt(i), depth+1); err != nil {
					return err
				}
			}
			b.WriteByte(']')
			return nil
		}
		type kv struct {
			k string
			v glua.LValue
		}
		var kvs []kv
		x.ForEach(func(k, v glua.LValue) { kvs = append(kvs, kv{k.String(), v}) })
		sort.Slice(kvs, func(i, j int) bool { return kvs[i].k < kvs[j].k })
		b.WriteByte('{')
		for i, e := range kvs {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSONString(b, e.k)
			b.WriteByte(':')
			if err := m.jsonEncode(b, e.v, depth+1); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		return fmt.Errorf("cannot encode a %s", v.Type())
	}
	return nil
}

func writeJSONString(b *bytes.Buffer, s string) {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	enc, _ := json.Marshal(s)
	// encoding/json escapes <, > and & for HTML; yajl does not.
	r := strings.NewReplacer(`<`, "<", `>`, ">", `&`, "&")
	b.WriteString(r.Replace(string(enc)))
}
