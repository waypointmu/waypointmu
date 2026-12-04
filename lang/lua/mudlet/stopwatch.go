// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/core"
)

// Mudlet's stopwatches: thin hooks over core.StopWatches on the runtime clock, with
// TLuaInterpreter's and Host's arguments, answers and messages. Differs: setStopWatchPersistence
// is kept for the session only (Mudlet saves persistent stopwatches with the profile).

func swNotFound(id int) string { return fmt.Sprintf("stopwatch with ID %d not found", id) }

// swArg1 checks the first argument is a stopwatch id or name (lua_isnumber || lua_isstring).
func swArg1(L *glua.LState, fn, what string) {
	if !isLuaString(L.Get(1)) {
		L.RaiseError("%s: bad argument #1 type (%s expected, got %s!)", fn, what, luaTypename(L, 1))
	}
}

// swID is getWatchId: a number is the id, a string the lowest-numbered stopwatch of that name
// ("" the first unnamed one). ok false: the nil and message are pushed (2 results).
func (m *Layer) swID(L *glua.LState) (int, bool) {
	if n, ok := L.Get(1).(glua.LNumber); ok {
		return int(n), true
	}
	name := glua.LVAsString(L.Get(1))
	id := m.watches.Find(name)
	if id == 0 {
		if name == "" {
			mxWarn(L, "no unnamed stopwatches found")
		} else {
			mxWarn(L, fmt.Sprintf("stopwatch with name '%s' not found", name))
		}
		return 0, false
	}
	return id, true
}

// swByName finds a stopwatch by name for start, stop and reset, with Host's messages.
func (m *Layer) swByName(name string) (int, *core.StopWatch, string) {
	id := m.watches.Find(name)
	if id == 0 {
		if name == "" {
			return 0, nil, "no unnamed stopwatches found"
		}
		return 0, nil, fmt.Sprintf("stopwatch with name '%s' not found", name)
	}
	return id, m.watches.Get(id), ""
}

// elapsedTable is generateElapsedTimeTable.
func elapsedTable(L *glua.LState, ms int64, decimal bool) *glua.LTable {
	t := L.NewTable()
	neg := ms < 0
	r := ms
	if neg {
		r = -r
	}
	t.RawSetString("negative", glua.LBool(neg))
	t.RawSetString("days", glua.LNumber(r/86400000))
	t.RawSetString("hours", glua.LNumber(r/3600000%24))
	t.RawSetString("minutes", glua.LNumber(r/60000%60))
	t.RawSetString("seconds", glua.LNumber(r/1000%60))
	t.RawSetString("milliSeconds", glua.LNumber(r%1000))
	if decimal {
		t.RawSetString("decimalSeconds", glua.LNumber(float64(ms)/1000))
	}
	return t
}

func (m *Layer) installStopWatches() {
	sw := func() *core.StopWatches { return m.watches }
	m.fn("createStopWatch", func(L *glua.LState) int {
		const fn = "createStopWatch"
		name, auto := "", true
		if L.GetTop() > 0 {
			switch v := L.Get(1).(type) {
			case glua.LBool:
				auto = bool(v)
			case glua.LString:
				name, auto = string(v), false
			case *glua.LNilType:
			default:
				L.RaiseError("%s: bad argument #1 type (name as string or autostart as boolean are optional, got %s!)", fn, luaTypename(L, 1))
			}
			if L.GetTop() > 1 {
				auto = mxBool(L, fn, 2, "autostart", true)
			}
		}
		id, taken := sw().Create(name)
		if id == 0 {
			return mxWarn(L, fmt.Sprintf("stopwatch with id %d called '%s' already exists", taken, name))
		}
		if auto {
			sw().Start(sw().Get(id))
		}
		L.Push(glua.LNumber(id))
		return 1
	})
	m.fn("deleteStopWatch", func(L *glua.LState) int {
		swArg1(L, "deleteStopWatch", "stopwatchID as number or stopwatch name as string")
		id, ok := m.swID(L)
		if !ok {
			return 2
		}
		if !sw().Delete(id) {
			return mxWarn(L, swNotFound(id))
		}
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("adjustStopWatch", func(L *glua.LState) int {
		const fn = "adjustStopWatch"
		swArg1(L, fn, "stopwatchID as number or name as string")
		id, ok := m.swID(L)
		if !ok {
			return 2
		}
		adj := mxNum(L, fn, 2, "modification in seconds")
		ms := math.Round(adj * 1000)
		lim := float64(core.MaxStopWatchMillis)
		if !(ms >= -lim && ms <= lim) {
			return mxWarn(L, fmt.Sprintf("modification in seconds must be a finite number from -%d to %d, got %s",
				core.MaxStopWatchMillis/1000, core.MaxStopWatchMillis/1000, strconv.FormatFloat(adj, 'g', 17, 64)))
		}
		w := sw().Get(id)
		if w == nil {
			return mxWarn(L, swNotFound(id))
		}
		sw().Adjust(w, int64(ms))
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("getStopWatchTime", func(L *glua.LState) int {
		swArg1(L, "getStopWatchTime", "stopwatchID as number or name as string")
		id, ok := m.swID(L)
		if !ok {
			return 2
		}
		w := sw().Get(id)
		if w == nil {
			return mxWarn(L, swNotFound(id))
		}
		L.Push(glua.LNumber(float64(sw().Elapsed(w)) / 1000))
		return 1
	})
	m.fn("getStopWatchBrokenDownTime", func(L *glua.LState) int {
		swArg1(L, "getStopWatchBrokenDownTime", "stopwatchID as number or name as string")
		id, ok := m.swID(L)
		if !ok {
			return 2
		}
		w := sw().Get(id)
		if w == nil {
			return mxWarn(L, fmt.Sprintf("stopwatch with id %d not found", id))
		}
		L.Push(elapsedTable(L, sw().Elapsed(w), false))
		return 1
	})
	m.fn("getStopWatches", func(L *glua.LState) int {
		out := L.NewTable()
		for _, id := range sw().IDs() {
			w := sw().Get(id)
			t := L.NewTable()
			t.RawSetString("name", glua.LString(w.Name))
			t.RawSetString("isRunning", glua.LBool(w.Running()))
			t.RawSetString("isPersistent", glua.LBool(w.Persistent))
			t.RawSetString("elapsedTime", elapsedTable(L, sw().Elapsed(w), true))
			out.RawSetInt(id, t)
		}
		L.Push(out)
		return 1
	})
	// startStopWatch(id) resets and restarts, as it always has; startStopWatch(id, false) and
	// startStopWatch(name) carry on from the time held.
	m.fn("startStopWatch", func(L *glua.LState) int {
		const fn = "startStopWatch"
		swArg1(L, fn, "stopwatchID as number or name as string")
		if n, ok := L.Get(1).(glua.LNumber); ok {
			id := int(n)
			reset := true
			if L.GetTop() > 1 {
				reset = mxBool(L, fn, 2, "automatic reset and restart with a numeric stopwatchID", true)
			}
			w := sw().Get(id)
			if w == nil {
				return mxWarn(L, fmt.Sprintf("stopwatch with id %d not found", id))
			}
			if reset {
				sw().Stop(w)
				sw().Reset(w)
				sw().Start(w)
			} else if !sw().Start(w) {
				return mxWarn(L, fmt.Sprintf("stopwatch with id %d was already running", id))
			}
			L.Push(glua.LTrue)
			return 1
		}
		name := glua.LVAsString(L.Get(1))
		id, w, msg := m.swByName(name)
		if w == nil {
			return mxWarn(L, msg)
		}
		if !sw().Start(w) {
			return mxWarn(L, fmt.Sprintf("stopwatch with name '%s' (id:%d) was already running", name, id))
		}
		L.Push(glua.LTrue)
		return 1
	})
	// stopStopWatch answers the time it stopped at.
	m.fn("stopStopWatch", func(L *glua.LState) int {
		swArg1(L, "stopStopWatch", "stopwatchID as number or name as string")
		var w *core.StopWatch
		if n, ok := L.Get(1).(glua.LNumber); ok {
			id := int(n)
			if w = sw().Get(id); w == nil {
				return mxWarn(L, fmt.Sprintf("stopwatch with id %d not found", id))
			}
			if !sw().Stop(w) {
				return mxWarn(L, fmt.Sprintf("stopwatch with id %d was already stopped", id))
			}
		} else {
			name := glua.LVAsString(L.Get(1))
			id, ww, msg := m.swByName(name)
			if ww == nil {
				return mxWarn(L, msg)
			}
			if w = ww; !sw().Stop(w) {
				return mxWarn(L, fmt.Sprintf("stopwatch with name '%s' (id:%d) was already stopped", name, id))
			}
		}
		L.Push(glua.LNumber(float64(sw().Elapsed(w)) / 1000))
		return 1
	})
	m.fn("resetStopWatch", func(L *glua.LState) int {
		swArg1(L, "resetStopWatch", "stopwatchID as number or name as string")
		if n, ok := L.Get(1).(glua.LNumber); ok {
			id := int(n)
			w := sw().Get(id)
			if w == nil {
				return mxWarn(L, fmt.Sprintf("stopwatch with id %d not found", id))
			}
			if !sw().Reset(w) {
				return mxWarn(L, fmt.Sprintf("stopwatch with id %d was already reset", id))
			}
			L.Push(glua.LTrue)
			return 1
		}
		name := glua.LVAsString(L.Get(1))
		id, w, msg := m.swByName(name)
		if w == nil {
			return mxWarn(L, msg)
		}
		if !sw().Reset(w) {
			if name == "" {
				return mxWarn(L, fmt.Sprintf("the first unnamed stopwatch (id:%d) was already reset", id))
			}
			return mxWarn(L, fmt.Sprintf("stopwatch with name '%s' (id:%d) was already reset", name, id))
		}
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("setStopWatchName", func(L *glua.LState) int {
		const fn = "setStopWatchName"
		swArg1(L, fn, "stopwatchID as number or current name as string")
		newName := mxStr(L, fn, 2, "stopwatch new name")
		inUse := func(by int) string {
			return fmt.Sprintf("the name '%s' is already in use for another stopwatch (id:%d)", newName, by)
		}
		if n, ok := L.Get(1).(glua.LNumber); ok {
			id := int(n)
			if newName != "" {
				if other := sw().Find(newName); other != 0 {
					if other != id {
						return mxWarn(L, inUse(other))
					}
					L.Push(glua.LTrue)
					return 1
				}
			}
			w := sw().Get(id)
			if w == nil {
				return mxWarn(L, fmt.Sprintf("stopwatch with id %d not found", id))
			}
			w.Name = newName
			L.Push(glua.LTrue)
			return 1
		}
		cur := glua.LVAsString(L.Get(1))
		id, w, msg := m.swByName(cur)
		if w == nil {
			return mxWarn(L, msg)
		}
		if newName != "" {
			for _, other := range sw().IDs() {
				if other != id && sw().Get(other).Name == newName {
					return mxWarn(L, inUse(other))
				}
			}
		}
		w.Name = newName
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("setStopWatchPersistence", func(L *glua.LState) int {
		const fn = "setStopWatchPersistence"
		swArg1(L, fn, "stopwatchID as number or name as string")
		id, ok := m.swID(L)
		if !ok {
			return 2
		}
		on := mxBool(L, fn, 2, "persistence", false)
		w := sw().Get(id)
		if w == nil {
			return mxWarn(L, swNotFound(id))
		}
		w.Persistent = on
		L.Push(glua.LTrue)
		return 1
	})
}

var _ = strings.TrimSpace
