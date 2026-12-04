// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"encoding/json"
	"runtime"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/speech"
)

// STT is Mudlet 5.x's stt table (speech to text, 19 functions) and its sysSTT* events, as thin
// wrappers over the engine's speech.Manager (docs/design/18-input-emoji-speech.md, B6). Mudlet's
// own contract is its docs/stt-api.md; we follow its semantics, not its code.
//
// It is a lua.Extension added after the Layer (Runtime.Use(layer), then Runtime.Use(&STT{...})), so
// it installs the table into the Mudlet environment after each Install and sees the speech events
// the client fires with FireEventFor(world, "speech.<kind>", payload):
//
//	payload: map[string]any{"text":..., "state":..., "user": bool, "words": []speech.Word, "caps": speech.Capabilities}
//
// A capture the player started (the mic button: payload "user" true) is the client's: the Mudlet
// scripts see its state changes but not its text, so a package and the input bar never both act
// on one phrase.
type STT struct {
	Layer *Layer
	// Speech is the engine's recognizer (nil: every call answers "not available").
	Speech func() *speech.Manager
	// Principal says who a script owner of world is, for speech:listen (nil: the player's own).
	Principal func(world, owner string) perm.Principal
}

func (s *STT) manager() *speech.Manager {
	if s.Speech == nil {
		return nil
	}
	return s.Speech()
}

// Install implements lua.Extension.
func (s *STT) Install(r *lua.Runtime) error {
	m := s.Layer
	if m == nil || !m.ok() {
		return nil
	}
	L := m.L
	t := L.CreateTable(0, 19)
	fn := func(name string, f glua.LGFunction) { t.RawSetString(name, L.NewFunction(f)) }
	nilErr := func(L *glua.LState, msg string) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(msg))
		return 2
	}
	world := func() string { return m.world() }
	sp := s.manager

	// ---- core recognition
	fn("available", func(L *glua.LState) int {
		mg := sp()
		L.Push(glua.LBool(mg != nil && mg.Available()))
		return 1
	})
	fn("initialized", func(L *glua.LState) int {
		mg := sp()
		L.Push(glua.LBool(mg != nil && mg.Initialized()))
		return 1
	})
	fn("listening", func(L *glua.LState) int {
		mg := sp()
		L.Push(glua.LBool(mg != nil && mg.Listening(world()) && !s.userCapture(mg)))
		return 1
	})
	fn("init", func(L *glua.LState) int {
		mg := sp()
		if mg == nil {
			s.raiseError(world(), speech.WhyNotInBuild)
			return nilErr(L, speech.WhyNotInBuild)
		}
		if err := mg.Init(world(), L.OptString(1, "")); err != nil {
			return nilErr(L, err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	})
	start := func(L *glua.LState, toggle bool) int {
		mg := sp()
		w := world()
		if mg == nil {
			s.raiseError(w, speech.WhyNotInBuild)
			return nilErr(L, speech.WhyNotInBuild)
		}
		p := perm.Principal{Kind: perm.User}
		if s.Principal != nil {
			p = s.Principal(w, r.CurrentOwner())
		}
		var (
			answered bool
			on       bool
			failed   error
		)
		if toggle {
			mg.Toggle(p, w, speech.RouteScripts, speech.Continuous, false, func(l bool, err error) {
				answered, on, failed = true, l, err
			})
		} else {
			mg.Start(p, w, speech.RouteScripts, speech.Continuous, false, func(err error) {
				answered, on, failed = true, err == nil, err
			})
		}
		switch {
		case !answered: // waiting for the permission or consent answer: "starting"
			L.Push(glua.LTrue)
		case failed != nil:
			return nilErr(L, failed.Error())
		default:
			L.Push(glua.LBool(on || !toggle))
		}
		return 1
	}
	fn("start", func(L *glua.LState) int { return start(L, false) })
	fn("toggle", func(L *glua.LState) int { return start(L, true) })
	call := func(name string, f func(mg *speech.Manager, w string) error) {
		fn(name, func(L *glua.LState) int {
			mg := sp()
			if mg == nil {
				return nilErr(L, speech.WhyNotInBuild)
			}
			if err := f(mg, world()); err != nil {
				return nilErr(L, err.Error())
			}
			L.Push(glua.LTrue)
			return 1
		})
	}
	call("stop", func(mg *speech.Manager, w string) error { return mg.Stop(w) })
	call("cancel", func(mg *speech.Manager, w string) error { return mg.Cancel(w) })
	call("close", func(mg *speech.Manager, w string) error { return mg.Close(w) })
	fn("setSilenceTimeout", func(L *glua.LState) int {
		mg := sp()
		if mg == nil {
			return nilErr(L, speech.WhyNotInBuild)
		}
		ms := L.CheckInt(1)
		if ms < 0 {
			return nilErr(L, "the silence timeout cannot be negative")
		}
		if err := mg.SetSilenceTimeout(time.Duration(ms) * time.Millisecond); err != nil {
			return nilErr(L, err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	})
	fn("setSensitivity", func(L *glua.LState) int {
		mg := sp()
		if mg == nil {
			return nilErr(L, speech.WhyNotInBuild)
		}
		if err := mg.SetSensitivity(speech.Sensitivity(L.CheckString(1))); err != nil {
			return nilErr(L, err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	})
	fn("setVocabulary", func(L *glua.LState) int {
		mg := sp()
		if mg == nil {
			return nilErr(L, speech.WhyNotInBuild)
		}
		var words []string
		L.CheckTable(1).ForEach(func(_, v glua.LValue) { words = append(words, v.String()) })
		ok, err := mg.SetVocabulary(words)
		if err != nil {
			return nilErr(L, err.Error())
		}
		L.Push(glua.LBool(ok))
		return 1
	})
	fn("getInfo", func(L *glua.LState) int {
		in := speech.Info{State: speech.Uninitialized}
		if mg := sp(); mg != nil {
			in = mg.Info(world())
			in.Listening = in.Listening && !s.userCapture(mg)
		}
		in.Why = ""
		L.Push(lua.SpeechInfoTable(L, in))
		return 1
	})

	// ---- model and library management: the honest stubs Mudlet's contract allows
	fn("getModelPath", func(L *glua.LState) int { L.Push(glua.LString("")); return 1 })
	fn("getLibraryPath", func(L *glua.LState) int { L.Push(glua.LString("")); return 1 })
	fn("listModels", func(L *glua.LState) int { L.Push(L.CreateTable(0, 0)); return 1 })
	fn("getPlatformKey", func(L *glua.LState) int {
		if k := platformKey(); k != "" {
			L.Push(glua.LString(k))
		} else {
			L.Push(glua.LNil)
		}
		return 1
	})
	noLib := func(verb string) glua.LGFunction {
		return func(L *glua.LState) int {
			L.Push(glua.LFalse)
			L.Push(glua.LString("cannot " + verb + " the speech recognition library: WaypointMU loads none (it uses the system's recognizer)"))
			return 2
		}
	}
	fn("reloadLibrary", noLib("reload"))
	fn("unloadLibrary", noLib("unload"))

	m.env.RawSetString("stt", t)
	return nil
}

// userCapture reports whether the open capture is the player's own (the mic button).
func (s *STT) userCapture(mg *speech.Manager) bool { return mg.UserCapture() }

func platformKey() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	case "windows":
		if runtime.GOARCH == "386" {
			return "windows-x86"
		}
		return "windows-x64"
	case "linux":
		if runtime.GOARCH == "arm64" {
			return "linux-aarch64"
		}
		return "linux-x86_64"
	}
	return ""
}

func (s *STT) raiseError(world, msg string) {
	if s.Layer != nil && s.Layer.ok() {
		s.Layer.raise(world, "sysSTTError", glua.LString(msg))
	}
}

// Event implements lua.Extension: the client's speech events become Mudlet's sysSTT* events.
func (s *STT) Event(world, name string, payload any) {
	m := s.Layer
	if m == nil || !m.ok() {
		return
	}
	p, _ := payload.(map[string]any)
	str := func(k string) string { v, _ := p[k].(string); return v }
	user, _ := p["user"].(bool)
	switch name {
	case "speech.partial":
		if !user {
			m.raise(world, "sysSTTPartialResult", glua.LString(str("text")))
		}
	case "speech.result":
		if !user {
			m.raise(world, "sysSTTResult", glua.LString(str("text")))
		}
	case "speech.words":
		if !user {
			b, _ := json.Marshal(p["words"])
			m.raise(world, "sysSTTWords", glua.LString(b))
		}
	case "speech.state":
		m.raise(world, "sysSTTStateChanged", glua.LString(str("state")))
	case "speech.error":
		m.raise(world, "sysSTTError", glua.LString(str("text")))
	case "speech.handover":
		m.raise(world, "sysSTTHandover", glua.LString(str("text")))
	case "speech.capabilities":
		b, _ := json.Marshal(p["caps"])
		m.raise(world, "sysSTTCapabilitiesChanged", glua.LString(b))
	default:
		return
	}
	m.flushOutput()
}

// Line, Input and Close implement lua.Extension (STT takes no lines or input).
func (s *STT) Line(string, *lua.LineEdit) {}
func (s *STT) Input(string, string) bool  { return false }
func (s *STT) Close()                     {}
