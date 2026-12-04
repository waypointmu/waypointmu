// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
)

func (m *Layer) installEvents() {
	// The C-level registerAnonymousEventHandler: Mudlet's Other.lua calls it once,
	// registerAnonymousEventHandler("*", "dispatchEventToFunctions"), then replaces it with its own
	// Lua version that keeps the handler lists.
	m.fn("registerAnonymousEventHandler", func(L *glua.LState) int {
		ev := L.CheckString(1)
		f := L.Get(2)
		switch f.(type) {
		case glua.LString, *glua.LFunction:
		default:
			L.ArgError(2, "function or function name expected")
		}
		m.addHandler(ev, f, m.owner(), nil)
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("raiseEvent", func(L *glua.LState) int {
		// every argument is vetted first, as Mudlet does
		for i := 1; i <= L.GetTop(); i++ {
			switch v := L.Get(i).(type) {
			case glua.LString, glua.LNumber, glua.LBool, *glua.LNilType, *glua.LTable, *glua.LFunction:
			default:
				L.RaiseError("raiseEvent: bad argument #%d type (string, number, boolean, table, function, or nil expected, got a %s!)", i, v.Type().String())
			}
		}
		args := make([]glua.LValue, 0, L.GetTop())
		args = append(args, glua.LString(L.CheckString(1)))
		for i := 2; i <= L.GetTop(); i++ {
			args = append(args, L.Get(i))
		}
		m.raiseEvent(m.world(), args)
		return 0
	})
	m.fn("sendGMCP", func(L *glua.LState) int {
		if t := L.Get(1).Type(); t != glua.LTString && t != glua.LTNumber {
			L.RaiseError("sendGMCP: bad argument #1 type (message as string expected, got %s!)", t.String())
		}
		msg := L.ToString(1)
		if L.GetTop() > 1 {
			if t := L.Get(2).Type(); t != glua.LTString && t != glua.LTNumber {
				L.RaiseError("sendGMCP: bad argument #2 type (what as string is optional, got %s!)", t.String())
			}
			if what := L.ToString(2); what != "" {
				msg += " " + what
			}
		}
		pkg, data, _ := strings.Cut(msg, " ")
		gs, ok := m.r.Host().(GMCPSender)
		if !ok {
			L.Push(glua.LNil)
			L.Push(glua.LString("sendGMCP: this client cannot send GMCP here"))
			return 2
		}
		if err := gs.SendGMCP(m.world(), pkg, data); err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString("sendGMCP: " + err.Error()))
			return 2
		}
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("setMergeTables", func(L *glua.LState) int {
		for i := 1; i <= L.GetTop(); i++ {
			m.mergeKeys[L.CheckString(i)] = true
		}
		return 0
	})
}

// raiseEvent is Host::raiseEvent: handlers registered for the event, then those for "*". A
// handler is a function or the name of a global function (dotted names reach into tables). Each
// runs as its own call; an error in one is reported and the others still run.
func (m *Layer) raiseEvent(world string, args []glua.LValue) {
	name := args[0].String()
	m.noteEvent(args)
	run := func(list []handler) {
		for _, h := range list {
			if h.script != nil && (h.script.removed || !h.script.active()) {
				continue
			}
			fn := m.resolveHandler(h.fn)
			if fn == nil {
				continue
			}
			_, _ = m.r.Call(lua.CallHandler, nz(h.owner, "mudlet event "+name), world, fn, args...)
		}
	}
	run(append([]handler(nil), m.handlers[name]...))
	run(append([]handler(nil), m.handlers["*"]...))
	m.emit()
}

func (m *Layer) resolveHandler(h glua.LValue) *glua.LFunction {
	switch v := h.(type) {
	case *glua.LFunction:
		return v
	case glua.LString:
		var cur glua.LValue = m.env
		for _, part := range strings.Split(string(v), ".") {
			t, ok := cur.(*glua.LTable)
			if !ok {
				return nil
			}
			cur = m.L.GetField(t, part)
		}
		fn, _ := cur.(*glua.LFunction)
		return fn
	}
	return nil
}

// setGMCP is TLuaInterpreter::setGMCPTable / parseJSON: the message's value replaces
// gmcp.<A>.<B> (decoded by json_to_value, i.e. yajl.to_value), or is merged into it for the merge
// keys (Char.Status and setMergeTables), then gmcp.A, gmcp.A.B, ... are raised, each with the full
// key as second argument.
func (m *Layer) setGMCP(world, pkg string, data []byte) {
	L := m.L
	gm, ok := m.env.RawGetString("gmcp").(*glua.LTable)
	if !ok {
		gm = L.NewTable()
		m.env.RawSetString("gmcp", gm)
	}
	tokens := strings.Split(pkg, ".")
	cur := gm
	for _, t := range tokens[:len(tokens)-1] {
		next, ok := L.GetField(cur, t).(*glua.LTable)
		if !ok {
			next = L.NewTable()
			cur.RawSetString(t, next)
		}
		cur = next
	}
	leaf := tokens[len(tokens)-1]
	merge := false
	if _, isT := L.GetField(cur, leaf).(*glua.LTable); isT && m.mergeKeys[pkg] {
		merge = true
	}
	if len(data) > 0 {
		v, err := m.jsonDecode(L, data)
		if err != nil {
			m.r.Logf(lua.LogError, "mudlet", "JSON decoder error: %v (GMCP %s)", err, pkg)
		} else if merge {
			cur.RawSetString("__needMerge", v)
			if fn, ok := m.env.RawGetString("__gmcp_merge_gmcp_sub_tables").(*glua.LFunction); ok {
				_, _ = m.r.Call(lua.CallHandler, "GMCP merge", world, fn, cur, glua.LString(leaf))
			}
		} else {
			cur.RawSetString(leaf, v)
		}
	}
	key := "gmcp." + pkg
	token := "gmcp"
	for _, t := range tokens {
		token += "." + t
		m.raise(world, token, glua.LString(key))
	}
}
