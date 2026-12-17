// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"github.com/waypointmu/waypointmu/lang/lua/mudlet"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/speech"
	"github.com/waypointmu/waypointmu/speech/native"
)

// speech.go is speech to text in the WaypointMU Client (waypointmu docs/design/18, B7): one
// recognizer for the window, started by the mic button, the talk key and /speech (the player's own
// capture: route input or send) or by scripts (wpmu.speech, Mudlet's stt; route scripts). The
// backend is compiled only with -tags wpmu_speech (speech/native); without it everything answers
// "not available in this build" and the window shows no microphone.

type speechState struct {
	m       *speech.Manager
	waiting []func(bool) // consent answers the window has not given yet
}

// SpeechStatus is what the window needs to show (or hide) the microphone.
type SpeechStatus struct {
	Available bool   `json:"available"`
	Compiled  bool   `json:"compiled"`
	Backend   string `json:"backend"`
	OnDevice  bool   `json:"onDevice"`
	Why       string `json:"why"`
	State     string `json:"state"`
	Owner     string `json:"owner"`
	Consent   bool   `json:"consent"`
}

// speechMgr is the recognizer, made on first use. On the loop.
func (e *Engine) speechMgr() *speech.Manager {
	if e.sp.m != nil {
		return e.sp.m
	}
	b, why := native.Backend()
	lang := ""
	if e.o.SpeechLanguage != nil {
		lang = e.o.SpeechLanguage()
	}
	e.sp.m = speech.New(speech.Options{
		Backend: b, Compiled: native.Compiled, Why: why,
		Post:     e.post,
		Emit:     e.speechEvent,
		Allow:    e.speechAllow,
		Consent:  e.speechConsent,
		Language: lang,
	})
	return e.sp.m
}

// speechCaps puts the recognizer into the display record (wpmu.supports("input.speech")).
func (e *Engine) speechCaps() {
	a := e.speechMgr().Availability()
	e.caps.Speech, e.caps.SpeechWhy = a.Key, a.Why
}

// speechAllow asks perm for speech:listen (a package's first use prompts; a game-delivered package
// is denied without asking).
func (e *Engine) speechAllow(p perm.Principal, _ string, done func(bool)) {
	pm := e.scr().pm
	if pm == nil {
		done(false)
		return
	}
	pm.Request(p, perm.SpeechListen, "listen to the microphone and turn speech into text", done)
}

// speechConsent is the player's own, once per installation: the window asks and calls back
// SpeechConsent.
func (e *Engine) speechConsent(session string, done func(bool)) {
	if e.o.SpeechConsent != nil && e.o.SpeechConsent() {
		done(true)
		return
	}
	e.sp.waiting = append(e.sp.waiting, done)
	if len(e.sp.waiting) == 1 {
		e.emitOnce("", "speech", map[string]any{"kind": "consent", "session": session})
	}
}

// AnswerSpeechConsent is the window's answer to the consent question. On the loop.
func (e *Engine) AnswerSpeechConsent(allow bool) {
	w := e.sp.waiting
	e.sp.waiting = nil
	for _, done := range w {
		done(allow)
	}
}

// speechEvent fans a recognizer event out: to the window, to the session's Lua (wpmu.speech
// events and, through mudlet.STT, Mudlet's sysSTT*), and a phrase routed "send" to the game.
func (e *Engine) speechEvent(ev speech.Event) {
	data := map[string]any{"kind": ev.Kind, "session": ev.Session, "user": ev.User}
	switch ev.Kind {
	case "partial", "result", "error", "handover":
		data["text"] = ev.Text
	case "state":
		data["state"] = string(ev.State)
	}
	if ev.Kind == "result" {
		data["route"] = string(ev.Route)
	}
	e.emitOnce("", "speech", data)
	if ev.Kind == "state" {
		e.publishAll()
	}
	payload := map[string]any{"world": ev.Session, "text": ev.Text, "state": string(ev.State), "route": string(ev.Route),
		"user": ev.User, "words": ev.Words, "caps": ev.Caps}
	if ev.Kind == "capabilities" { // about the engine: every world hears it
		for _, s := range e.order {
			e.luaEvent(s.id(), "speech.capabilities", payload)
		}
		return
	}
	if ev.Session != "" {
		e.luaEvent(ev.Session, "speech."+ev.Kind, payload)
	}
	if ev.Kind == "result" && ev.User && ev.Route == speech.RouteSend && ev.Session != "" {
		e.gh.SendLine(ev.Session, ev.Text) // as if typed: TF's aliases and macros see it
	}
}

// publishAll re-sends every session (the tab of the one holding the microphone shows a mark).
func (e *Engine) publishAll() {
	for _, s := range e.order {
		e.publish(s)
	}
}

// ---- the window's calls (on the loop through Do)

// SpeechInfo reports availability and state.
func (e *Engine) SpeechInfo() SpeechStatus {
	m := e.speechMgr()
	a := m.Availability()
	st := SpeechStatus{Available: a.Backend != "", Compiled: a.Compiled, Backend: a.Backend, OnDevice: a.OnDevice,
		Why: a.Why, State: string(m.State()), Owner: m.Owner()}
	if e.o.SpeechConsent != nil {
		st.Consent = e.o.SpeechConsent()
	}
	return st
}

// SpeechStart opens the microphone for the player's own capture on session.
func (e *Engine) SpeechStart(session, route, mode string, done func(error)) {
	r := speech.RouteInput
	if route == string(speech.RouteSend) {
		r = speech.RouteSend
	}
	md := speech.Continuous
	if mode == string(speech.PushToTalk) {
		md = speech.PushToTalk
	}
	m := e.speechMgr()
	if m.State() == speech.Error { // the mic button always gets a fresh start
		if err := m.Init(session, ""); err != nil {
			done(err)
			return
		}
	}
	m.Start(perm.Principal{Kind: perm.User, World: session}, session, r, md, true, done)
}

// SpeechStop finalises the capture; SpeechCancel discards it.
func (e *Engine) SpeechStop(session string) error   { return e.speechMgr().Stop(session) }
func (e *Engine) SpeechCancel(session string) error { return e.speechMgr().Cancel(session) }

// SetSpeechLanguage applies the language setting from the next capture on.
func (e *Engine) SetSpeechLanguage(lang string) {
	if e.sp.m != nil {
		e.sp.m.SetLanguage(lang)
	}
}

// speechClosed releases the microphone when a session ends.
func (e *Engine) speechClosed(session string) {
	if e.sp.m != nil {
		e.sp.m.SessionClosed(session)
	}
}

// listening reports whether session holds the microphone (its tab shows it).
func (e *Engine) listening(session string) bool {
	return e.sp.m != nil && e.sp.m.Listening(session)
}

// ---- scripts

// Speech implements lang/lua.SpeechHost.
func (h luaHost) Speech() *speech.Manager { return h.e.speechMgr() }

// SpeechPrincipal: the player's own scripts are the user; a package is a world package, marked
// pushed when the game delivered it.
func (h luaHost) SpeechPrincipal(world, owner string) perm.Principal {
	return h.e.speechPrincipal(world, owner)
}

func (e *Engine) speechPrincipal(world, owner string) perm.Principal {
	e.syncSpeechPackages()
	return e.principal(world, owner)
}

// syncSpeechPackages gives the permission manager speech_packages (allow, ask or deny: whether
// packages the player installed may speak; waypointmu 25 3.2, D7) from the TF variable
// %speech_packages (unset or unreadable: allow).
func (e *Engine) syncSpeechPackages() {
	pm := e.scr().pm
	if d, err := perm.ParseDecision(e.guardedVar("speech_packages")); err == nil {
		pm.SetSpeechPackages("", d)
	} else {
		pm.SetSpeechPackages("", perm.Allow)
	}
}

// sttFor is Mudlet's stt table for a world's layer (used right after the layer).
func (e *Engine) sttFor(layer *mudlet.Layer) *mudlet.STT {
	return &mudlet.STT{Layer: layer, Speech: e.speechMgr, Principal: e.speechPrincipal}
}
