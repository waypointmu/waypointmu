// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// gplus.go: GMCP+ packages in the window (gmcp-plus SPEC.3; waypointmu gplus). The engine's
// presentation layer says what to draw; the window draws it (gplusview.go builds what it is
// given) and reports what the player does. The player's arrangement is the engine's choices file;
// no package can write it. Everything here runs on the loop unless it says otherwise.

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/diaglog"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/gplus/window"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// gplusWidgets are the optional widgets the window draws (packages/model-view/src/gplus).
var gplusWidgets = []string{"joystick", "radar", "lights", "viewscreen"}

type gplusState struct {
	gn   *gnext.Client
	c    *gplus.Client
	open map[string]*gplusSession
	// what the window asked for
	mode          string // the default view of a place the player has not chosen for
	reducedMotion bool
	compact       bool // the window has no room for a whole screen (SetGplusCompact)
}

type gplusSession struct {
	win      string            // the window's session: the world, or a relayed world's tab
	view     window.State      // what the window has, and what its screens wait for
	last     map[string]string // package id -> folder, as presented from the library
	pending  bool              // a draw is queued
	summary  string            // what scripts were last told GMCP+ presents (gplus.changed)
	offSound []func()
	// why the game's packages were not installed: the output's last reason
	reason string
}

func (e *Engine) gplusCaps() gplus.Caps {
	return gplus.Caps{Client: WireName, Surface: gplus.Desktop, Classes: []string{"graphical"}, Colour: "truecolor",
		Cols: e.caps.Cols, Features: append([]string{"animation", gplus.FlexFeature}, gplus.BaseFeatures...),
		Widgets: slices.Clone(gplusWidgets), ReducedMotion: e.plus.reducedMotion,
		Compact: e.plus.compact}
}

// gplusClient returns the presentation layer, creating it on first use.
func (e *Engine) gplusClient() *gplus.Client {
	g := &e.plus
	if g.c != nil {
		return g.c
	}
	caps := e.gplusCaps()
	g.open = map[string]*gplusSession{}
	o := gnextOptions()
	g.gn = gnext.New(e.gm, gplus.GNextOptions(caps, gnext.Options{
		Clock:     e.loop.Clock(),
		Integrity: o.Integrity,
		Sound:     o.Sound,
		MaxBody:   o.MaxBody,
		Show:      func(session, notice string) { e.gplusSay(session, "% "+window.Plain(notice)) },
		OnError: func(session string, err error) {
			if l := e.o.Diag; l.Keeps(diaglog.Warn) {
				l.Warnf("gmcp", session, "%v", err)
			}
		},
	}))
	pm := e.pkgManager()
	pm.OfferFetch = e.gplusOfferFetch
	g.c = gplus.NewClient(gplus.ClientOptions{
		Engine: gplus.Options{Caps: caps, DataDir: e.data, LayoutMode: g.mode, Look: "auto", Grid: 8,
			Viewed: e.o.Diag.View},
		GNext:    g.gn,
		GMCP:     e.gm,
		Packages: pm,
		Asker:    pkgAsker{e},
		Show: func(session, text string) {
			if ss := g.open[session]; ss != nil &&
				(strings.Contains(text, " "+mpkg.OfferRefused+": ") || strings.Contains(text, " "+mpkg.OfferFailed+": ")) {
				ss.reason = strings.TrimPrefix(text, "% ")
			}
			e.gplusSay(session, text)
		},
		PlayerSend: e.gplusPlayerSend,
		SendLine:   func(session, text string) { e.Send(session, text) },
		Relayed:    func(session string) bool { return e.attached(session) != nil },
		Sound:      func(session string, ref gplus.SoundRef) { e.gplusCue(session, ref) },
		Changed:    func(session string) { e.gplusChanged(session) },
	})
	e.loop.Every(250*time.Millisecond, g.gn.Tick)
	return g.c
}

// gnextBinding is what the Lua states' gnext object reaches.
func (e *Engine) gnextBinding() *lua.GNextBinding {
	c := e.gplusClient()
	return &lua.GNextBinding{Client: e.plus.gn, Session: c.SessionOf}
}

// gplusOpen presents a world's connection. It runs when GMCP comes on, before it is enabled, so
// that the first Core.Supports.Set carries the GNext features.
func (e *Engine) gplusOpen(s *session) {
	if e.safeMode() {
		return
	}
	// the origin is the address the player connected to, never anything the game says
	e.gplusPresent(s.id(), s.world.Host, s.port(), func(text string) { e.echoTo(s, "", text) })
}

// gplusPresent starts presenting a world's GNext session; host and port are the game's origin.
func (e *Engine) gplusPresent(id, host string, port int, say func(string)) {
	c := e.gplusClient()
	e.gplusClose(id)
	if _, err := c.Attach(id, id, host, port); err != nil {
		say("% GMCP+: " + err.Error())
		return
	}
	if err := e.plus.gn.Attach(id); err != nil {
		c.Detach(id)
		say("% GMCP+: " + err.Error())
		return
	}
	ss := &gplusSession{win: e.attWin(id), last: map[string]string{}}
	e.gplusListen(id, ss)
	e.plus.open[id] = ss
}

func (e *Engine) gplusListen(id string, ss *gplusSession) {
	ss.offSound = []func(){
		e.plus.gn.OnMessage(id, "GNext.Sound.Play", func(raw json.RawMessage) { e.gplusSoundPlay(id, raw) }),
		e.plus.gn.OnMessage(id, "GNext.Sound.Stop", func(raw json.RawMessage) { e.gplusSoundStop(id, raw) }),
		e.plus.gn.OnGMCP(id, "*", func(name string, _ json.RawMessage) { e.gplusHeard(id, name) }),
	}
}

func (ss *gplusSession) forget() {
	for _, f := range ss.offSound {
		f()
	}
	ss.offSound = nil
}

// gplusRename follows a world renamed while it is open: its screens and the choices file.
func (e *Engine) gplusRename(old, name string) error {
	if e.safeMode() || e.data == "" {
		return nil
	}
	c := e.gplusClient()
	ss := e.plus.open[old]
	if ss != nil {
		ss.forget() // they remember the old id
	}
	err := c.Rename(old, name)
	if ss != nil {
		delete(e.plus.open, old)
		e.plus.open[name] = ss
		ss.win, ss.pending = e.attWin(name), false
		ss.view.Forget()
		e.gplusListen(name, ss)
		e.emitEvent(old, "gplus:"+old, "gplus.model", GplusView{Session: old})
		e.gplusChanged(name)
	}
	return err
}

// gplusClose ends a world's presentation (the connection ended, or GMCP went off).
func (e *Engine) gplusClose(id string) {
	ss := e.plus.open[id]
	if ss == nil {
		return
	}
	ss.forget()
	e.plus.c.Detach(id)
	// Suspend, not Detach: a running package's script is started once, so its data listeners
	// have to last until the world's next connection
	e.plus.gn.Suspend(id)
	delete(e.plus.open, id)
	e.emitEvent(ss.win, "gplus:"+ss.win, "gplus.model", GplusView{Session: ss.win})
	e.emitOnce(ss.win, "gplus.sound", window.Sound{Session: ss.win, Op: "stopall"})
}

// gplusChanged queues one draw: changes that come together are drawn together.
func (e *Engine) gplusChanged(id string) {
	ss := e.plus.open[id]
	if ss == nil || ss.pending {
		return
	}
	ss.pending = true
	e.loop.After(30*time.Millisecond, func() {
		if e.plus.open[id] != ss {
			return
		}
		ss.pending = false
		if w := e.attWin(id); w != ss.win { // a relayed world connected again: a new tab
			e.emitEvent(ss.win, "gplus:"+ss.win, "gplus.model", GplusView{Session: ss.win})
			ss.win = w
			ss.view.Forget()
		}
		if v, ok := e.gplusView(id, false); ok {
			e.emitEvent(ss.win, "gplus:"+ss.win, "gplus.model", v)
		}
		e.gplusTell(id, ss)
		e.afterTask()
	})
}

// gplusSummary is js.Options.GPlus: what GMCP+ presents in a world now.
func (e *Engine) gplusSummary(world string) any {
	if e.plus.c == nil {
		return gplus.Summary{Views: []gplus.ViewRef{}}
	}
	return e.plus.c.Summary(e.attKey(world))
}

// gplusTell raises gplus.changed for scripts when what GMCP+ presents in the world changed: in the
// world's session, and in the client's for the extensions that may see worlds.
func (e *Engine) gplusTell(id string, ss *gplusSession) {
	if e.sc == nil || e.sc.bus == nil || e.plus.c == nil {
		return
	}
	sum := e.plus.c.Summary(id)
	b, _ := json.Marshal(sum)
	now := string(b)
	if now == ss.summary || ss.summary == "" && !sum.Active && sum.Layout == nil && len(sum.Views) == 0 {
		return
	}
	ss.summary = now
	ev := map[string]any{"world": id, "active": sum.Active, "layout": sum.Layout, "views": sum.Views}
	e.sc.bus.Raise(id, "gplus.changed", ev)
	if e.luaActive(id) {
		e.luaEvent(id, "gplus.changed", ev)
	}
	e.sc.bus.Raise("", "gplus.changed", ev)
}

// gplusWorld is the presentation of a world, named as the window or the engine names it.
func (e *Engine) gplusWorld(id string) (*gplus.World, *gplusSession, error) {
	id = e.attKey(id)
	ss := e.plus.open[id]
	if ss == nil {
		return nil, nil, errors.New("this world has no GMCP+ screens now")
	}
	w, ok := e.plus.c.World(id)
	if !ok {
		return nil, nil, errors.New("this world has no GMCP+ screens now")
	}
	return w, ss, nil
}

// gplusLibraryChanged follows installs, removals and switches made while a world is connected.
func (e *Engine) gplusLibraryChanged() {
	if len(e.plus.open) == 0 {
		return
	}
	e.post(func() {
		for id := range e.plus.open {
			e.gplusFollowLibrary(id)
		}
	})
}

func (e *Engine) gplusFollowLibrary(id string) {
	w, ss, err := e.gplusWorld(id)
	if err != nil {
		return
	}
	now := map[string]gmcpkg.Loaded{}
	for _, l := range e.pkgManager().Presented(id) {
		now[l.Manifest.ID] = l
	}
	have := w.Packages()
	if _, welcomed := e.plus.gn.Welcome(id); !welcomed {
		// no game drives this connection: what shows here a package presented itself, and goes with it
		gone := false
		for _, pid := range have {
			if _, ok := now[pid]; !ok {
				w.RemovePackage(pid)
				gone = true
			}
		}
		if gone && len(w.Packages()) == 0 {
			w.SetPlaces(nil)
		}
		return
	}
	for pid, l := range now {
		if dir, ok := ss.last[pid]; ok && dir == l.Dir && slices.Contains(have, pid) {
			continue
		}
		known := slices.Contains(have, pid)
		_, listed := ss.last[pid]
		ss.last[pid] = l.Dir
		if known && !listed {
			continue // delivered by the game in this connection: already presented
		}
		if err := w.AddPackage(gplus.PackageSpec{ID: pid, Version: l.Manifest.Version, Dir: l.Dir,
			Profile: l.Manifest.Profiles[gmcpplus.Profile].File, Skin: l.Manifest.Kind == "skin"}); err != nil {
			e.gplusSay(id, "% "+window.Plain(err.Error()))
		}
	}
	for pid := range ss.last {
		if _, ok := now[pid]; !ok {
			delete(ss.last, pid)
			w.RemovePackage(pid)
		}
	}
}

// gplusNotInstalled follows what the game is told of its packages: the first of a connection that
// is refused or fails is shown in the window, with why.
func (e *Engine) gplusNotInstalled(id string, data []byte) {
	var m struct{ State string }
	ss := e.plus.open[id]
	if ss == nil || ss.view.Refused != nil || json.Unmarshal(data, &m) != nil || m.State == "" || m.State == mpkg.OfferRunning {
		return
	}
	ss.view.Refused = window.Refusal(ss.reason, e.pkgManager().Developer())
	e.gplusChanged(id)
}

// ---- sound ----

func (e *Engine) gplusPlay(id string, m window.Sound) {
	ss := e.plus.open[id]
	if ss == nil || !ss.view.MaySound(e.o.Now()) {
		return
	}
	m.Session = ss.win
	e.emitOnce(ss.win, "gplus.sound", m)
}

// gplusCue is a layout's own sound (an <on sound="...">).
func (e *Engine) gplusCue(id string, ref gplus.SoundRef) {
	if w, _, err := e.gplusWorld(id); err == nil {
		if m, ok := window.Cue(w, id, ref); ok {
			e.gplusPlay(id, m)
		}
	}
}

func (e *Engine) gplusSoundPlay(id string, raw json.RawMessage) {
	if w, _, err := e.gplusWorld(id); err == nil {
		if m, ok := window.Play(w, id, raw); ok {
			e.gplusPlay(id, m)
		}
	}
}

func (e *Engine) gplusSoundStop(id string, raw json.RawMessage) {
	win := e.attWin(id)
	if m, ok := window.Stop(win, raw); ok {
		e.emitOnce(win, "gplus.sound", m)
	}
}
