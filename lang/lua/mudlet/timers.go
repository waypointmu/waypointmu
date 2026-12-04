// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"math"
	"strconv"
	"strings"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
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
	killed  bool // killTimer: stopped, freed by the next cleanup (purgeKilledTimers)
}

// minRepeat keeps a repeating zero-second timer from spinning the loop.
const minRepeat = 10 * time.Millisecond

func (m *Layer) installTimers() {
	m.fn("tempTimer", func(L *glua.LState) int {
		secs := numArg(L, "tempTimer", 1, "time in seconds {maybe decimal}")
		if !timerDelayFits(secs) {
			L.RaiseError("tempTimer: bad argument #1 value (time in seconds must be at least 0 and less than 86400, got %s)", strconv.FormatFloat(secs, 'g', 14, 64))
		}
		n := L.GetTop()
		var code *glua.LFunction
		fn, isFn := L.Get(2).(*glua.LFunction)
		if !isFn {
			checkString(L, "tempTimer", 2, "script or function name")
		}
		repeat := false
		if n > 2 {
			repeat = boolArg(L, "tempTimer", 3, "repeating")
		}
		m.nextTimer++ // TimerUnit::registerTimer gives the id before the script compiles
		id := m.nextTimer
		if isFn {
			code = fn
		} else {
			var msg string
			code, msg = m.compileTimer(L.ToString(2), strconv.Itoa(id))
			if code == nil {
				L.Push(glua.LNumber(-1))
				L.Push(glua.LString(msg))
				return 2
			}
		}
		// qRound(time * 1000) milliseconds, as the QTime Mudlet keeps
		every := time.Duration(math.Floor(secs*1000+0.5)) * time.Millisecond
		t := &mtimer{id: id, name: strconv.Itoa(id), code: code, repeat: repeat, enabled: true,
			every: every, world: m.world(), owner: m.owner()}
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
		for _, t := range m.timers {
			if t.name == id && !t.killed {
				// TimerUnit::killTimer: stopped now, freed by the next cleanup (a timer firing);
				// until then it is still found, inactive, and a second kill answers false
				if t.cancel != nil {
					t.cancel()
					t.cancel = nil
				}
				t.killed, t.enabled = true, false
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
				if t.name == id && !t.killed {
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
					return warn(L, false, "timer is inactive or expired")
				}
				left := max(t.due-m.r.Now(), 0)
				L.Push(glua.LNumber(float64(int64(left*1000)) / 1000))
				return 1
			}
		}
		if left, found := m.permRemaining(L.Get(1)); found {
			if left < 0 {
				L.Push(glua.LNil)
				L.Push(glua.LString("timer is inactive or expired"))
				return 2
			}
			L.Push(glua.LNumber(left))
			return 1
		}
		if _, isNum := L.Get(1).(glua.LNumber); isNum {
			return warn(L, false, "number %s is not a valid timerID", id)
		}
		return warn(L, false, "timer named '%s' not found", id)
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
	defer m.purgeKilledTimers()
	t.cancel = nil
	if t.repeat {
		m.arm(t)
	} else {
		delete(m.timers, t.id)
	}
	_, _ = m.r.Call(lua.CallHandler, nz(t.owner, "mudlet timer "+t.name), t.world, t.code)
	m.emit()
}

// timerDelayFits is Mudlet's check: the delay, rounded to whole milliseconds, is at least 0 and
// under a day (QTime wraps at midnight).
func timerDelayFits(secs float64) bool {
	ms := math.Floor(secs*1000 + 0.5)
	return ms >= 0 && ms < 86400000
}

// purgeKilledTimers is TimerUnit::doCleanup for killed temp timers.
func (m *Layer) purgeKilledTimers() {
	for k, t := range m.timers {
		if t.killed {
			delete(m.timers, k)
		}
	}
}

// compileTimer is TTimer::compileScript for a code string: the body inside a function, the
// chunk named "Timer: <name>"; nil and Mudlet's message when it does not compile.
func (m *Layer) compileTimer(body, name string) (*glua.LFunction, string) {
	src := "return function() " + body + "\nend"
	chunk := "Timer: " + name
	fn, err := lua.Load(m.L, strings.NewReader(src), chunk)
	if err != nil {
		return nil, "unable to compile \"" + body + "\", reason: Lua syntax error:" + lua.SyntaxError51(src, chunk, err)
	}
	fn.Env = m.env
	if err := m.L.CallByParam(glua.P{Fn: fn, NRet: 1, Protect: true}); err != nil {
		return nil, "unable to compile \"" + body + "\", reason: Lua error:" + err.Error()
	}
	f, _ := m.L.Get(-1).(*glua.LFunction)
	m.L.Pop(1)
	return f, ""
}
