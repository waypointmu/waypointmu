// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// Host is what an Engine needs of the client around it. Client (client.go) is the one on the
// GNext protocol.
type Host interface {
	// Subscribe and Unsubscribe ask the game for data packages (GNext.Subscribe).
	Subscribe(session string, pkgs []string)
	Unsubscribe(session string, pkgs []string)
	// Command sends GNext.Cmd for a layout's action. The player must see what is sent when the
	// verb is mutating (section 3.1.5).
	Command(session, pkg, verb string, args map[string]any)
	Sound(session string, s SoundRef)
	// Call calls a function the package's entry exports; ErrNoFunction when it has none.
	Call(session, pkg, fn string, args ...any) (any, error)
	// Report sends GNext.Support.Report.
	Report(session, pkg string, items []Report)
	// Changed says the Model of a session is out of date. It is not repeated until Model is
	// called. It runs on the loop and must not call back into the World.
	Changed(session string)
}

// LineSender is a Host that can send a command line as the player would type it, for a layout's
// send action (SPEC.3 3.2.6). A Host without it sends nothing for one.
type LineSender interface {
	SendLine(session, pkg, text string)
}

// Options configure an Engine.
type Options struct {
	Caps Caps
	Host Host
	// DataDir is the client's data folder, where <world>.gndata.json is kept. "" keeps the
	// player's choices in memory.
	DataDir string
	// LayoutMode is the layout_mode setting: the presentation of a place the player has not
	// chosen for ("immersive", the default, or "widgets").
	LayoutMode string
	// Look is the look setting: "" or "auto" follows the place's theme; a name always wins.
	Look string
	// Grid is what positions and sizes snap to (0: 8 pixels on a desktop, 1 cell).
	Grid float64
	// Viewed, when set, is told what a session's model shows each time it is built ("widgets",
	// "immersive <package> <view>"), for the diagnostics log.
	Viewed func(session, shows string)
}

// Engine serves one front end.
type Engine struct {
	o       Options
	caps    Caps
	host    Host
	worlds  map[string]*World
	choices map[string]*Choices // by choicesKey: world name, or game address
	local   map[string]*local   // by session: what outlives its World
}

// local is what a running script has on a session id, which lives longer than one connection's
// World: the script is started once, so its listeners must reach the next World of the id, and
// what it publishes while there is none must not be lost.
type local struct {
	listeners map[string][]listener // package \x00 name
	next      int
	held      []publish // published while there was no World
	watchers  []*watcher
}

func (e *Engine) localFor(session string) *local {
	l := e.local[session]
	if l == nil {
		l = &local{listeners: map[string][]listener{}}
		e.local[session] = l
	}
	return l
}

// OnLocal calls fn after a local data package of pkg changes on a session, in this World or a
// later one of the same id. There need not be a World yet.
func (e *Engine) OnLocal(session, pkg, name string, fn func(doc any)) (cancel func()) {
	l := e.localFor(session)
	k := pkg + "\x00" + name
	l.next++
	id := l.next
	l.listeners[k] = append(l.listeners[k], listener{id, fn})
	return func() {
		l.listeners[k] = slices.DeleteFunc(l.listeners[k], func(x listener) bool { return x.id == id })
	}
}

// Publish is World.Publish for a session that may have no World now (a script that starts before
// the game's GMCP does, or whose timer runs after the connection ended): the document is then
// kept for the next World.
func (e *Engine) Publish(session, pkg, name string, doc any) error {
	if w := e.worlds[session]; w != nil {
		return w.Publish(pkg, name, doc)
	}
	copied, err := publishable(name, doc)
	if err != nil {
		return err
	}
	l := e.localFor(session)
	l.held = slices.DeleteFunc(l.held, func(p publish) bool { return p.pkg == pkg && p.name == name })
	if len(l.held) >= maxPublished {
		return fmt.Errorf("%w: too many published packages", ErrNotPublishable)
	}
	l.held = append(l.held, publish{pkg, name, copied})
	return nil
}

// New returns an Engine.
func New(o Options) *Engine {
	if o.Caps.Surface == "" {
		o.Caps.Surface = Desktop
		if slices.Contains(o.Caps.Classes, "cell") && !slices.Contains(o.Caps.Classes, "graphical") {
			o.Caps.Surface = Terminal
		}
	}
	if o.LayoutMode != Widgets {
		o.LayoutMode = Immersive
	}
	if o.Grid <= 0 {
		o.Grid = 8
		if o.Caps.Surface == Terminal {
			o.Grid = 1
		}
	}
	return &Engine{o: o, caps: o.Caps, host: o.Host, worlds: map[string]*World{}, choices: map[string]*Choices{}, local: map[string]*local{}}
}

// Caps returns what the engine chooses layouts for.
func (e *Engine) Caps() Caps { return e.caps }

// SetCaps changes it (a resize, a colour setting): every world is drawn again.
func (e *Engine) SetCaps(c Caps) {
	if c.Surface == "" {
		c.Surface = e.caps.Surface
	}
	e.caps = c
	for _, w := range e.worlds {
		w.changed()
	}
}

// SetLook changes the look setting.
func (e *Engine) SetLook(look string) {
	e.o.Look = look
	for _, w := range e.worlds {
		w.changed()
	}
}

// SetLayoutMode changes the layout_mode setting: Widgets, or anything else for Immersive.
// Places the player has chosen a view for keep it.
func (e *Engine) SetLayoutMode(mode string) {
	if mode != Widgets {
		mode = Immersive
	}
	e.o.LayoutMode = mode
	for _, w := range e.worlds {
		w.changed()
	}
}

// Rename follows a world renamed by the player, connected or not: its World takes the new name
// (and the session id, where the world's name was the session id), and its choices file moves.
// A file already there under the new name is kept aside; the error says where.
func (e *Engine) Rename(old, name string) error {
	if old == name || old == "" || name == "" {
		return nil
	}
	if w := e.worlds[old]; w != nil {
		delete(e.worlds, old)
		w.session = name
		e.worlds[name] = w
	}
	if l := e.local[old]; l != nil {
		delete(e.local, old)
		e.local[name] = l
		if w := e.worlds[name]; w != nil {
			w.local = l
		}
	}
	var quick *World
	for _, w := range e.worlds {
		if w.name == old {
			if temporary(old, w.origin) {
				quick = w
			}
			w.name = name
			w.touch()
		}
	}
	if quick != nil {
		return e.keep(quick, name) // the game's file stays for the next quick connection
	}
	from, to := ChoicesPath(e.o.DataDir, old), ChoicesPath(e.o.DataDir, name)
	c := e.choices[old]
	delete(e.choices, old)
	delete(e.choices, name)
	if c != nil {
		e.choices[name] = c
		if c.path != "" {
			c.path = to
		}
	}
	if from == "" || from == to {
		return nil
	}
	if _, err := os.Lstat(from); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	var aside error
	// on a file system that ignores case the new name may be the same file
	if st, err := os.Lstat(to); err == nil {
		if src, err := os.Lstat(from); err != nil || !os.SameFile(src, st) {
			var kept bool
			if aside, kept = setAside(to); !kept {
				return aside
			}
		}
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	return aside
}

// setAside renames a file out of the way of another one. said tells the player where it went;
// ok is false when it could not be moved.
func setAside(path string) (said error, ok bool) {
	for i := 1; i <= 100; i++ {
		p := fmt.Sprintf("%s.old-%d", path, i)
		if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := os.Rename(path, p); err != nil {
			return err, false
		}
		return fmt.Errorf("%s existed already; it is kept as %s", path, p), true
	}
	return fmt.Errorf("%s exists and could not be moved aside", path), false
}

// KeepAs makes a connected session's choices those of the saved world name, for a quick
// connection the player saved without renaming it. Later choices are the saved world's. A file
// already there is kept aside when there is something to put in its place; the error says where.
func (e *Engine) KeepAs(session, name string) error {
	w := e.worlds[session]
	if w == nil || name == "" {
		return nil
	}
	return e.keep(w, name)
}

func (e *Engine) keep(w *World, name string) error {
	key := choicesKey(name, w.origin)
	to := ChoicesPath(e.o.DataDir, key)
	if w.choices.path == to {
		e.choices[key] = w.choices
		return nil
	}
	b, err := json.Marshal(w.choices.doc)
	if err != nil {
		return err
	}
	doc, ok := parseChoices(b)
	if !ok {
		return errors.New("the choices could not be copied")
	}
	c := &Choices{path: to, doc: doc}
	var said error
	if _, err := os.Lstat(to); to != "" && err == nil {
		if !w.choices.chose() {
			if c, said = OpenChoices(to, w.origin); said != nil {
				return said
			}
		} else if said, ok = setAside(to); !ok {
			return said
		}
	}
	w.choices, e.choices[key] = c, c
	w.touch()
	if c.chose() || object(c.doc, keysMember) != nil {
		if err := c.Save(); err != nil {
			return err
		}
	}
	return said
}

// Open makes the World of a connection. world is the client's name for it, origin the host:port
// actually connected to. The choices file is the world's, or the game's when world is a quick
// connection's throwaway name; a file not yet there starts from the newest one of the same game.
func (e *Engine) Open(session, world, origin string) *World {
	if w := e.worlds[session]; w != nil && w.name == world {
		return w
	}
	key := choicesKey(world, origin)
	c := e.choices[key]
	var err error
	if c == nil {
		path := ChoicesPath(e.o.DataDir, key)
		_, missing := os.Lstat(path)
		c, err = OpenChoices(path, origin)
		if path != "" && errors.Is(missing, fs.ErrNotExist) {
			if doc := newestChoices(e.o.DataDir, origin); doc != nil {
				c.doc = doc
			}
		}
		e.choices[key] = c
	}
	c.SetGame(origin)
	w := &World{e: e, session: session, name: world, origin: origin, choices: c, data: map[string]any{}, ui: map[string]map[string]any{},
		published: map[string]map[string]any{}, shows: map[string]shown{}, subs: map[string]bool{},
		reported: map[string]bool{}, dismissed: map[string]bool{}, local: e.localFor(session),
		values: map[string]any{}, refused: map[string]string{}, confirmed: map[string]bool{}, blocked: map[string]string{}}
	w.loadErr = err
	for _, p := range w.local.held {
		if w.published[p.pkg] == nil {
			w.published[p.pkg] = map[string]any{}
		}
		w.published[p.pkg][p.name] = p.doc
	}
	w.local.held = nil
	e.worlds[session] = w
	return w
}

// World returns the World of a session.
func (e *Engine) World(session string) (*World, bool) {
	w, ok := e.worlds[session]
	return w, ok
}

// Close forgets a connection.
func (e *Engine) Close(session string) {
	if w := e.worlds[session]; w != nil {
		w.offline = true
		w.deselect()
	}
	delete(e.worlds, session)
}

func validData(name string) bool {
	if name == UIPackage || name == NavPackage || name == PlacePackage || name == "" || len(name) > 64 {
		return false
	}
	for part := range strings.SplitSeq(name, ".") {
		if part == "" || part[0] < 'A' || part[0] > 'Z' {
			return false
		}
		if strings.ContainsFunc(part[1:], func(r rune) bool { return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
			return false
		}
	}
	return true
}

func clonePlaces(p []gnext.Place) []gnext.Place {
	if p == nil {
		return []gnext.Place{}
	}
	return slices.Clone(p)
}
