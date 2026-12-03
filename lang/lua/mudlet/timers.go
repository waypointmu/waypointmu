// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strconv"
	"time"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	glua "github.com/yuin/gopher-lua"
)

// mtimer is a temp timer (tempTimer) on the engine loop's timers (lua.Host.Schedule).
type mtimer struct {
	id      int
	name    string
	code    *glua.LFunction
	every   time.Duration
	repeat  bool
	enabled bool
	due     float64 // runtime clock seconds when it fires next
	cancel  func()
	world   string
	owner   string
}

// minRepeat keeps a repeating zero-second timer from spinning the loop.
const minRepeat = 10 * time.Millisecond

func (m *Layer) installTimers() {
	m.fn("tempTimer", func(L *glua.LState) int {
		n, ok := L.Get(1).(glua.LNumber)
		if !ok {
			L.RaiseError("tempTimer: bad argument #1 type (time in seconds as number expected, got %s!)", L.Get(1).Type().String())
		}
		secs := float64(n)
		if secs < 0 || secs != secs || secs > 1e7 {
			L.ArgError(1, "time in seconds between 0 and 1e7 expected")
		}
		code := m.codeArg(L, 2, "tempTimer")
		repeat := L.OptBool(3, false)
		m.nextTimer++
		t := &mtimer{id: m.nextTimer, name: strconv.Itoa(m.nextTimer), code: code, repeat: repeat, enabled: true,
			every: time.Duration(secs * float64(time.Second)), world: m.world(), owner: m.owner()}
		if repeat && t.every < minRepeat {
			t.every = minRepeat
		}
		m.timers[t.id] = t
		m.arm(t)
		L.Push(glua.LNumber(t.id))
		return 1
	})
	m.fn("killTimer", func(L *glua.LState) int {
		id := idArg(L, 1)
		for k, t := range m.timers {
			if t.name == id {
				if t.cancel != nil {
					t.cancel()
				}
				delete(m.timers, k)
				L.Push(glua.LTrue)
				return 1
			}
		}
		L.Push(glua.LFalse)
		return 1
	})
	onoff := func(name string, on bool) {
		m.fn(name, func(L *glua.LState) int {
			id := idArg(L, 1)
			found := false
			for _, t := range m.timers {
				if t.name == id {
					found = true
					if t.enabled != on {
						t.enabled = on
						if on {
							m.arm(t)
						} else if t.cancel != nil {
							t.cancel()
							t.cancel = nil
						}
					}
				}
			}
			if m.setPermEnabled("timer", id, on) {
				found = true
			}
			L.Push(glua.LBool(found))
			return 1
		})
	}
	onoff("enableTimer", true)
	onoff("disableTimer", false)
	m.fn("remainingTime", func(L *glua.LState) int {
		id := idArg(L, 1)
		for _, t := range m.timers {
			if t.name == id {
				if !t.enabled {
					L.Push(glua.LNumber(-1))
					return 1
				}
				left := max(t.due-m.r.Now(), 0)
				L.Push(glua.LNumber(float64(int64(left*1000)) / 1000))
				return 1
			}
		}
		L.Push(glua.LNil)
		L.Push(glua.LString("timer '" + id + "' not found"))
		return 2
	})
}

func (m *Layer) arm(t *mtimer) {
	gen := m.gen
	t.due = m.r.Now() + t.every.Seconds()
	t.cancel = m.r.Host().Schedule(t.every, func() { m.fireTimer(t, gen) })
}

func (m *Layer) fireTimer(t *mtimer, gen int) {
	if m.gen != gen || !t.enabled || m.timers[t.id] != t {
		return
	}
	t.cancel = nil
	if t.repeat {
		m.arm(t)
	} else {
		delete(m.timers, t.id)
	}
	_, _ = m.r.Call(lua.CallHandler, nz(t.owner, "mudlet timer "+t.name), t.world, t.code)
	m.emit()
}

// stopwatch is Mudlet's createStopWatch family on the runtime clock.
type stopwatch struct {
	name    string
	running bool
	start   float64
	elapsed float64
	persist bool
}

func (s *stopwatch) time(now float64) float64 {
	if s.running {
		return s.elapsed + now - s.start
	}
	return s.elapsed
}
