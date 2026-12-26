// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"fmt"
	"math"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/abi"
)

// eventValue is a value raised as event data (events.raise, pkg.raise). A table is a list or a map as json.encode
// decides it: a list when its keys are exactly 1..n, or when json.array marked it (nils in it are kept); a map
// otherwise, and when json.object marked it. An unmarked empty table is abi.EmptyTable. A function is left out.
func eventValue(v glua.LValue) (any, error) {
	w := eventWriter{left: maxConvValues, open: map[*glua.LTable]bool{}}
	return w.value(v, 0)
}

type eventWriter struct {
	left int
	open map[*glua.LTable]bool
}

func (w *eventWriter) value(v glua.LValue, depth int) (any, error) {
	switch x := v.(type) {
	case *glua.LNilType, *glua.LFunction:
		return nil, nil
	case glua.LBool:
		return bool(x), nil
	case glua.LNumber:
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("NaN and Inf cannot be raised")
		}
		return f, nil
	case glua.LString:
		return string(x), nil
	case *glua.LUserData:
		if isJSONNull(x) {
			return nil, nil
		}
	case *glua.LTable:
		return w.table(x, depth)
	}
	return nil, fmt.Errorf("a %s cannot be raised", v.Type())
}

func (w *eventWriter) table(t *glua.LTable, depth int) (any, error) {
	if depth > abi.MaxEventDepth {
		return nil, fmt.Errorf("the data is nested more than %d deep", abi.MaxEventDepth)
	}
	if w.open[t] {
		return nil, errors.New("a table that contains itself cannot be raised")
	}
	w.open[t] = true
	defer delete(w.open, t)

	type member struct{ k, v glua.LValue }
	var members []member
	ints, top := 0, 0
	for k, v := t.Next(glua.LNil); k != glua.LNil; k, v = t.Next(k) {
		members = append(members, member{k, v})
		if n, ok := k.(glua.LNumber); ok && float64(n) >= 1 && float64(n) == math.Trunc(float64(n)) && float64(n) <= maxConvValues {
			ints, top = ints+1, max(top, int(n))
		}
		if len(members) > w.left {
			break
		}
	}
	if err := spend(&w.left, len(members)); err != nil {
		return nil, err
	}

	tag := glua.LValue(glua.LNil)
	emptyMap := false
	if mt, ok := t.Metatable.(*glua.LTable); ok {
		tag = mt.RawGetString(jsonArrayField)
		emptyMap = mt.RawGetString(emptyMapField) == glua.LTrue
	}
	if len(members) == 0 && tag == glua.LNil && !emptyMap {
		return abi.EmptyTable{}, nil
	}
	array := tag == glua.LTrue
	if tag == glua.LNil {
		array = len(members) > 0 && ints == len(members) && top == len(members)
	}
	if array {
		if ints != len(members) {
			return nil, errors.New("an array may only have positive whole numbers as keys")
		}
		if err := spend(&w.left, top-len(members)); err != nil { // the holes are values too
			return nil, err
		}
		out := make([]any, top)
		for i := range out {
			x, err := w.value(t.RawGetInt(i+1), depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = x
		}
		return out, nil
	}

	out := make(map[string]any, len(members))
	var numbers map[string]float64
	for _, m := range members {
		var key string
		switch k := m.k.(type) {
		case glua.LString:
			key = string(k)
		case glua.LNumber:
			key = abi.JSONNumber(float64(k))
			if numbers == nil {
				numbers = map[string]float64{}
			}
			numbers[key] = float64(k)
		default:
			return nil, fmt.Errorf("a %s key cannot be raised", m.k.Type())
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("the key %q is there as text and as a number", key)
		}
		if _, fn := m.v.(*glua.LFunction); fn {
			continue
		}
		x, err := w.value(m.v, depth+1)
		if err != nil {
			return nil, err
		}
		out[key] = x
	}
	if numbers != nil {
		return abi.NumberKeyed{M: out, Numbers: numbers}, nil
	}
	return out, nil
}

// emptyMapField marks a delivered empty map: raised again while still empty it is a map. It is not a json.object
// tag, which would keep a list put into it from being one.
const emptyMapField = "__emptymap"

func (so *scriptEnv) emptyMapTag(L *glua.LState) *glua.LTable {
	if so.emptyMap == nil {
		so.emptyMap = L.NewTable()
		so.emptyMap.RawSetString(emptyMapField, glua.LTrue)
	}
	return so.emptyMap
}
