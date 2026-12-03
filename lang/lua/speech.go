// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/speech"
)

// SpeechHost is the optional part of the Host behind wpmu.speech (docs/design/18, B5). A host
// without it gives scripts a wpmu.speech that reports "not available".
type SpeechHost interface {
	// Speech is the engine's recognizer (nil: none).
	Speech() *speech.Manager
	// SpeechPrincipal says who a script owner (a plugin, package or script name) of world is, for
	// the speech:listen permission: the player's own scripts are perm.User.
	SpeechPrincipal(world, owner string) perm.Principal
}

// speechEvents are the event names wpmu.on accepts for speech; the client fires them with
// FireEventFor and a table payload ({text=, state=, route=, user=, words=...}).
var speechEvents = []string{"speech.partial", "speech.result", "speech.words", "speech.state", "speech.error", "speech.handover", "speech.capabilities"}

func init() {
	for _, e := range speechEvents {
		knownEvents[e] = true
	}
}

func (r *Runtime) speechHost() (SpeechHost, *speech.Manager) {
	sh, ok := r.host.(SpeechHost)
	if !ok {
		return nil, nil
	}
	return sh, sh.Speech()
}

// speechTable is wpmu.speech.
func (r *Runtime) speechTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 12)
	fn := func(name string, f glua.LGFunction) { t.RawSetString(name, L.NewFunction(f)) }
	world := func() string { return r.cur.world }
	fail := func(L *glua.LState, err error) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	notAvail := func(L *glua.LState) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(speech.WhyNotInBuild))
		return 2
	}

	fn("available", func(L *glua.LState) int {
		_, m := r.speechHost()
		if m == nil {
			L.Push(glua.LFalse)
			L.Push(glua.LString(speech.WhyNotInBuild))
			return 2
		}
		a := m.Availability()
		L.Push(glua.LBool(a.Backend != ""))
		L.Push(glua.LString(a.Why))
		return 2
	})
	fn("info", func(L *glua.LState) int {
		_, m := r.speechHost()
		in := speech.Info{State: speech.Uninitialized, Why: speech.WhyNotInBuild}
		if m != nil {
			in = m.Info(world())
		}
		L.Push(speechInfoTable(L, in))
		return 1
	})
	fn("listening", func(L *glua.LState) int {
		_, m := r.speechHost()
		L.Push(glua.LBool(m != nil && m.Listening(world())))
		return 1
	})
	start := func(L *glua.LState, toggle bool) int {
		sh, m := r.speechHost()
		if m == nil {
			return notAvail(L)
		}
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		route, mode := speech.RouteScripts, speech.Continuous
		var done *glua.LFunction
		if opt, ok := L.Get(1).(*glua.LTable); ok {
			if v, ok := opt.RawGetString("route").(glua.LString); ok {
				route = speech.Route(v)
			}
			if v, ok := opt.RawGetString("mode").(glua.LString); ok {
				mode = speech.Mode(v)
			}
			done, _ = opt.RawGetString("done").(*glua.LFunction)
		}
		switch route {
		case speech.RouteScripts, speech.RouteInput, speech.RouteSend:
		default:
			L.ArgError(1, "route: scripts, input or send")
		}
		switch mode {
		case speech.Continuous, speech.PushToTalk:
		default:
			L.ArgError(1, "mode: continuous or ptt")
		}
		w, owner := world(), so.name
		p := sh.SpeechPrincipal(w, owner)
		report := func(ok bool, err error) {
			if done == nil {
				return
			}
			// later, as its own call: the answer may come back inside this very call
			r.host.Schedule(time.Millisecond, func() {
				args := []glua.LValue{glua.LBool(ok)}
				if err != nil {
					args = append(args, glua.LString(err.Error()))
				}
				_, _ = r.Call(CallHandler, owner, w, done, args...)
			})
		}
		if toggle {
			m.Toggle(p, w, route, mode, false, func(on bool, err error) { report(on, err) })
		} else {
			m.Start(p, w, route, mode, false, func(err error) { report(err == nil, err) })
		}
		L.Push(glua.LTrue)
		return 1
	}
	fn("start", func(L *glua.LState) int { return start(L, false) })
	fn("toggle", func(L *glua.LState) int { return start(L, true) })
	simple := func(name string, f func(m *speech.Manager, w string) error) {
		fn(name, func(L *glua.LState) int {
			_, m := r.speechHost()
			if m == nil {
				return notAvail(L)
			}
			if err := f(m, world()); err != nil {
				return fail(L, err)
			}
			L.Push(glua.LTrue)
			return 1
		})
	}
	simple("stop", func(m *speech.Manager, w string) error { return m.Stop(w) })
	simple("cancel", func(m *speech.Manager, w string) error { return m.Cancel(w) })
	fn("vocabulary", func(L *glua.LState) int {
		_, m := r.speechHost()
		if m == nil {
			return notAvail(L)
		}
		var words []string
		L.CheckTable(1).ForEach(func(_, v glua.LValue) { words = append(words, v.String()) })
		ok, err := m.SetVocabulary(words)
		if err != nil {
			return fail(L, err)
		}
		L.Push(glua.LBool(ok))
		return 1
	})
	fn("sensitivity", func(L *glua.LState) int {
		_, m := r.speechHost()
		if m == nil {
			return notAvail(L)
		}
		if err := m.SetSensitivity(speech.Sensitivity(L.CheckString(1))); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	})
	fn("silence", func(L *glua.LState) int {
		_, m := r.speechHost()
		if m == nil {
			return notAvail(L)
		}
		if err := m.SetSilenceTimeout(time.Duration(L.CheckInt(1)) * time.Millisecond); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	})
	return t
}

// speechInfoTable is info() as a Lua table (Mudlet's getInfo keys).
func speechInfoTable(L *glua.LState, in speech.Info) *glua.LTable {
	t := L.CreateTable(0, 16)
	t.RawSetString("backend", glua.LString(in.Backend))
	t.RawSetString("available", glua.LBool(in.Available))
	t.RawSetString("initialized", glua.LBool(in.Initialized))
	t.RawSetString("listening", glua.LBool(in.Listening))
	t.RawSetString("state", glua.LString(in.State))
	t.RawSetString("modelPath", glua.LString(in.ModelPath))
	t.RawSetString("silenceTimeout", glua.LNumber(in.SilenceTimeout))
	t.RawSetString("audioLevel", glua.LNumber(in.AudioLevel))
	t.RawSetString("sensitivity", glua.LString(in.Sensitivity))
	c := L.CreateTable(0, 5)
	c.RawSetString("biasing", glua.LBool(in.Capabilities.Biasing))
	c.RawSetString("grammar", glua.LBool(in.Capabilities.Grammar))
	c.RawSetString("words", glua.LBool(in.Capabilities.Words))
	c.RawSetString("sensitivityTuning", glua.LBool(in.Capabilities.SensitivityTuning))
	c.RawSetString("onDevice", glua.LBool(in.Capabilities.OnDevice))
	t.RawSetString("capabilities", c)
	if in.Version != "" {
		t.RawSetString("version", glua.LString(in.Version))
	}
	if in.Language != "" {
		t.RawSetString("language", glua.LString(in.Language))
	}
	t.RawSetString("searchPaths", L.CreateTable(0, 0))
	if in.Why != "" {
		t.RawSetString("why", glua.LString(in.Why))
	}
	return t
}

// SpeechInfoTable builds Mudlet's getInfo table from in (lang/lua/mudlet's stt.getInfo).
func SpeechInfoTable(L *glua.LState, in speech.Info) *glua.LTable { return speechInfoTable(L, in) }
