// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package window is what a graphical front end is given for a world's GMCP+ screens: the model
// with each drawing composed, the sounds, and the player's arrangement calls. The desktop client
// and the web client both draw from it, so they show the same thing.
package window

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/ui/mudart"
)

// View is one world's screens (frontend contract: View).
type View struct {
	Session string       `json:"session"`
	Model   *gplus.Model `json:"model,omitempty"` // nil: nothing is presented
	// Frames names each drawing's composed picture by its target; Art holds those the window does
	// not have yet.
	Frames   map[string]string `json:"frames,omitempty"`
	Art      map[string]*Frame `json:"art,omitempty"`
	Packages []string          `json:"packages,omitempty"`
	// Refused says why this connection's game screens were not installed.
	Refused *Refused `json:"refused,omitempty"`
}

// Refused is why a game's screens were not installed: "http" (plain http needs developer
// mode), "declined", "off" (the player switched the package off) or "other"; Text is the reason as
// the output gave it.
type Refused struct {
	Why  string `json:"why"`
	Text string `json:"text"`
}

// Frame is a composed drawing, its pictures and fonts as data URLs.
type Frame struct {
	ViewBox []float64            `json:"viewBox"`
	Layers  []mudart.Layer       `json:"layers"`
	Hits    []mudart.Hit         `json:"hits"`
	Boxes   map[string][]float64 `json:"boxes"`
	Fonts   []Font               `json:"fonts,omitempty"`
}

// Font is a font of a drawing.
type Font struct {
	Family string `json:"family"`
	Src    string `json:"src"`
}

var errNoFont = errors.New("gplus: not a font")

const (
	maxViewArt = 16 << 20 // of one view's pictures
	maxFont    = 1 << 20
)

func dataURL(typ string, b []byte) string {
	return "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(b)
}

// compose makes a drawing's picture from the package's compiled file.
func compose(w *gplus.World, d *gplus.Drawing, reducedMotion bool) (*Frame, error) {
	src, err := w.File(d.Package, d.Art)
	if err != nil {
		return nil, err
	}
	doc, err := mudart.ReadCached(src)
	if err != nil {
		return nil, err
	}
	state := d.State
	state.Draws, state.Animates, state.Cells = "full", !reducedMotion, false
	state.Place = true // a part that only moves keeps its markup: the window moves it
	f, err := doc.Frame(state)
	if err != nil {
		return nil, err
	}
	out := &Frame{ViewBox: f.ViewBox, Layers: f.Layers, Hits: f.Hits, Boxes: f.Boxes}
	for i := range out.Layers {
		l := &out.Layers[i]
		if l.PNG == "" {
			continue
		}
		b, err := w.File(d.Package, l.PNG)
		l.PNG = ""
		if typ := pictureType(b); err == nil && len(b) <= maxSoundFile && typ != "" {
			l.PNG = dataURL(typ, b)
		}
	}
	for _, font := range doc.Fonts() {
		if f, ok := fontFile(w, d.Package, font.File, font.Family); ok {
			out.Fonts = append(out.Fonts, f)
		}
	}
	return out, nil
}

// pictureType is the type of a raster layer's file, by its first bytes: PNG or WebP; "" for anything else.
func pictureType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG")):
		return "image/png"
	case len(b) > 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// fontFile is a packaged typeface as a data URL; ok is false for what is not a font or too large.
func fontFile(w *gplus.World, pkg, file, family string) (Font, bool) {
	typ := strings.TrimPrefix(strings.ToLower(path.Ext(file)), ".")
	if !slices.Contains([]string{"woff2", "woff", "otf", "ttf"}, typ) {
		return Font{}, false
	}
	b, err := w.File(pkg, file)
	if err != nil || len(b) > maxFont {
		return Font{}, false
	}
	return Font{Family: family, Src: dataURL("font/"+typ, b)}, true
}

// screenFonts are the typefaces the screens' widgets use, each once.
func screenFonts(m *gplus.Model, fn func(f gplus.Font)) {
	seen := map[string]bool{}
	var screen func(s *gplus.Screen)
	var node func(n *gplus.Node)
	node = func(n *gplus.Node) {
		screen(n.Slot)
		for _, c := range n.Children {
			node(c)
		}
	}
	screen = func(s *gplus.Screen) {
		if s == nil {
			return
		}
		for _, f := range s.Fonts {
			if k := f.Package + "/" + f.File; !seen[k] {
				seen[k] = true
				fn(f)
			}
		}
		for _, n := range s.Nodes {
			node(n)
		}
	}
	for _, s := range m.Screens {
		screen(s)
	}
}

// drawings are every drawing of a model, in order.
func drawings(m *gplus.Model, fn func(d *gplus.Drawing)) {
	var node func(n *gplus.Node)
	var screen func(s *gplus.Screen)
	node = func(n *gplus.Node) {
		if n == nil {
			return
		}
		if n.Drawing != nil {
			fn(n.Drawing)
		}
		screen(n.Slot)
		for _, c := range n.Children {
			node(c)
		}
	}
	screen = func(s *gplus.Screen) {
		if s == nil {
			return
		}
		if s.Art != nil {
			fn(s.Art)
		}
		for _, n := range s.Nodes {
			node(n)
		}
	}
	for _, s := range m.Screens {
		screen(s)
	}
	for _, p := range m.Widgets {
		node(p.Content)
	}
}

// Sound is a sound for the window's audio engine (frontend audio/engine.ts SoundMsg).
type Sound struct {
	Session  string  `json:"session"`
	Op       string  `json:"op"` // play | stop | stopall
	Key      string  `json:"key,omitempty"`
	Event    string  `json:"event,omitempty"`
	Volume   float64 `json:"volume"`
	Pan      float64 `json:"pan,omitempty"`
	Priority int     `json:"priority"`
	Loop     bool    `json:"loop,omitempty"`
	FadeMs   int     `json:"fadeMs,omitempty"`
	Res      *Instr  `json:"res,omitempty"`
}

type Instr struct {
	Kind   string `json:"kind"`
	URL    string `json:"url,omitempty"`
	OnStop *Instr `json:"onStop,omitempty"`
}

const (
	maxSoundFile  = 2 << 20
	soundsPerTick = 20 // a second (SPEC.2 2.6.3)
)

type soundEntry struct {
	Name     string `xml:"name,attr"`
	File     string `xml:"file,attr"`
	Volume   string `xml:"volume,attr"`
	Priority string `xml:"priority,attr"`
	OnStop   string `xml:"on_stop,attr"`
}

func soundMap(w *gplus.World, pkg string) []soundEntry {
	b, err := w.File(pkg, "sounds/map.xml")
	if err != nil || len(b) > 1<<20 {
		return nil
	}
	var m struct {
		Events []soundEntry `xml:"event"`
	}
	if xml.Unmarshal(b, &m) != nil {
		return nil
	}
	return m.Events
}

func soundURL(w *gplus.World, pkg, file string) string {
	if !fs.ValidPath(file) || !strings.HasPrefix(file, "sounds/") {
		return ""
	}
	typ := ""
	switch strings.ToLower(path.Ext(file)) {
	case ".ogg":
		typ = "audio/ogg"
	case ".wav":
		typ = "audio/wav"
	default:
		return ""
	}
	b, err := w.File(pkg, file)
	if err != nil || len(b) > maxSoundFile {
		return ""
	}
	return dataURL(typ, b)
}

func volumeOf(s string, or float64) float64 {
	if f, err := strconv.ParseFloat(s, 64); err == nil && f >= 0 && f <= 1 {
		return f
	}
	return or
}

// gplusFind resolves an event name through the presented packages' sound maps.
func gplusFind(w *gplus.World, name string) (string, soundEntry, bool) {
	for _, p := range w.Packages() {
		for _, s := range soundMap(w, p) {
			if s.Name == name {
				return p, s, true
			}
		}
	}
	return "", soundEntry{}, false
}

// Op is one arrangement call (frontend contract: Op).
type Op struct {
	Op     string  `json:"op"`
	ID     string  `json:"id,omitempty"`
	Zone   string  `json:"zone,omitempty"`
	X      float64 `json:"x,omitempty"`
	Y      float64 `json:"y,omitempty"`
	W      float64 `json:"w,omitempty"`
	H      float64 `json:"h,omitempty"`
	Index  *int    `json:"index,omitempty"`
	Value  string  `json:"value,omitempty"` // style, view, package
	Region string  `json:"region,omitempty"`
	View   string  `json:"view,omitempty"`
	On     bool    `json:"on,omitempty"`

	Collapsed *bool    `json:"collapsed,omitempty"`
	TitleBar  *bool    `json:"titlebar,omitempty"`
	Locked    *bool    `json:"locked,omitempty"`
	Window    *bool    `json:"window,omitempty"`
	TextSize  *float64 `json:"textSize,omitempty"`
	Opacity   *float64 `json:"opacity,omitempty"`
	Tab       *string  `json:"tab,omitempty"`
}

func Apply(w *gplus.World, o Op) error {
	switch o.Op {
	case "choose":
		return w.Choose(o.ID)
	case "remove":
		return w.Remove(o.ID)
	case "move":
		index := -1
		if o.Index != nil {
			index = *o.Index
		}
		return w.Move(o.ID, o.Zone, o.X, o.Y, index)
	case "resize":
		return w.Resize(o.ID, o.W, o.H)
	case "style":
		return w.SetStyle(o.ID, o.Value)
	case "options":
		return w.SetOptions(o.ID, gplus.WidgetOptions{Collapsed: o.Collapsed, TitleBar: o.TitleBar, Locked: o.Locked,
			Window: o.Window, TextSize: o.TextSize, Opacity: o.Opacity, Tab: o.Tab})
	case "pin":
		return w.Pin(o.ID, o.On)
	case "view":
		return w.SetView(o.Value)
	case "reset":
		return w.Reset()
	case "resetAll":
		return w.ResetAll()
	case "never":
		return w.NeverOffer(o.ID, o.On)
	case "dismiss":
		w.Dismiss(o.ID)
		return nil
	case "editKind":
		w.EditKind(o.On)
		return nil
	case "show":
		return w.ShowView(o.Value, o.Region, o.View)
	case "shrink":
		w.RaiseTextport(false) // the client's own control for text a screen raised
		return nil
	}
	return fmt.Errorf("unknown layout operation %q", o.Op)
}

// Plain keeps a game's or package's text from carrying controls into the output.
func Plain(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7f && r < 0xa0 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return ' '
		}
		return r
	}, s)
	if len(s) > 500 {
		s = strings.ToValidUTF8(s[:500], "") + "..."
	}
	return s
}

// State is what one world's window already has, and what its screens wait for.
type State struct {
	Refused  *Refused // why this connection's screens were not installed
	sent     map[string]bool
	made     map[madeKey]made // the pictures of the last view, not to be composed again
	triggers map[string]bool
	soundAt  time.Time
	sounds   int
}

// Forget sends every picture again with the next view (a window that loads or lost one).
func (s *State) Forget() { s.sent, s.made = map[string]bool{}, nil }

// madeKey is what a picture is made from.
type madeKey struct {
	files   any // gplus.World.Loaded
	name    string
	state   string
	reduced bool
}

type made struct {
	frame *Frame
	hash  string
	size  int
}

// Build draws a world's screens for session.
func (s *State) Build(w *gplus.World, session string, reducedMotion bool) View {
	m := w.Model()
	s.noteTriggers(m)
	v := View{Session: session, Model: m, Packages: w.Packages(), Refused: s.Refused}
	held := map[string]bool{}
	size := 0
	last := s.made
	s.made = map[madeKey]made{}
	// picture sends the window the frame fn makes under a name, once for as long as it holds it
	picture := func(name string, key madeKey, fn func() (*Frame, error)) error {
		p, ok := s.made[key]
		if !ok {
			p, ok = last[key]
		}
		if !ok {
			f, err := fn()
			if err != nil {
				return err
			}
			b, err := json.Marshal(f)
			if err != nil {
				return nil
			}
			sum := sha256.Sum256(b)
			p = made{frame: f, hash: hex.EncodeToString(sum[:12]), size: len(b)}
		}
		s.made[key] = p
		if size+p.size > maxViewArt {
			return nil
		}
		f, h := p.frame, p.hash
		if v.Frames == nil {
			v.Frames, v.Art = map[string]string{}, map[string]*Frame{}
		}
		v.Frames[name] = h
		if !s.sent[h] && !held[h] {
			v.Art[h] = f
			size += p.size
		}
		held[h] = true
		return nil
	}
	drawings(m, func(d *gplus.Drawing) {
		state, err := json.Marshal(d.State)
		key := madeKey{files: w.Loaded(d.Package), name: d.Art, state: string(state), reduced: reducedMotion}
		if err != nil {
			key.state = d.Target // never the same: composed each time
			delete(last, key)
		}
		if err := picture(d.Target, key, func() (*Frame, error) { return compose(w, d, reducedMotion) }); err != nil {
			w.LeftOut(d.Package, "ART_DROPPED", d.Art)
		}
	})
	// a screen's own typeface travels as a frame with nothing but the font, so that a window
	// is sent it once
	screenFonts(m, func(f gplus.Font) {
		name := "font:" + f.Package + "/" + f.File
		_ = picture(name, madeKey{files: w.Loaded(f.Package), name: name, state: f.Family}, func() (*Frame, error) {
			font, ok := fontFile(w, f.Package, f.File, f.Family)
			if !ok {
				return nil, errNoFont
			}
			return &Frame{ViewBox: []float64{}, Layers: []mudart.Layer{}, Hits: []mudart.Hit{}, Boxes: map[string][]float64{},
				Fonts: []Font{font}}, nil
		})
	})
	// the window keeps only the pictures the last view named
	s.sent = held
	return v
}

func (s *State) noteTriggers(m *gplus.Model) {
	var walk func(sc *gplus.Screen)
	var node func(n *gplus.Node)
	node = func(n *gplus.Node) {
		walk(n.Slot)
		for _, c := range n.Children {
			node(c)
		}
	}
	walk = func(sc *gplus.Screen) {
		if sc == nil {
			return
		}
		on := []string{}
		for _, t := range sc.Transitions {
			on = append(on, strings.Split(t.On, "|")...)
		}
		for _, f := range sc.Effects {
			on = append(on, strings.Split(f.On, "|")...)
		}
		for _, o := range on {
			name, ok := strings.CutPrefix(strings.TrimSpace(o), "gmcp:")
			if ok && name != "" && len(s.triggers) < 64 {
				if s.triggers == nil {
					s.triggers = map[string]bool{}
				}
				s.triggers[name] = true
			}
		}
		for _, n := range sc.Nodes {
			node(n)
		}
	}
	for _, sc := range m.Screens {
		walk(sc)
	}
}

// Heard reports that a screen waits for the message name.
func (s *State) Heard(name string) bool {
	for pattern := range s.triggers {
		if gmcp.Matches(pattern, name) {
			return true
		}
	}
	return false
}

// MaySound counts a sound against the rate a game may ask for (SPEC.2 2.6.3).
func (s *State) MaySound(now time.Time) bool {
	if now.Sub(s.soundAt) >= time.Second {
		s.soundAt, s.sounds = now, 0
	}
	s.sounds++
	return s.sounds <= soundsPerTick
}

// Refusal says why a game's screens were not installed, from the reason the output gave.
func Refusal(reason string, developer bool) *Refused {
	r := &Refused{Why: "other", Text: Plain(reason)}
	switch {
	case strings.Contains(reason, "not an https address") && !developer:
		r.Why = "http"
	case strings.Contains(reason, "declined"):
		r.Why = "declined"
	case strings.Contains(reason, "switched it off"):
		r.Why = "off"
	}
	return r
}

// Cue is a layout's own sound (an <on sound="...">).
func Cue(w *gplus.World, session string, ref gplus.SoundRef) (Sound, bool) {
	if ref.File == "" {
		return Sound{}, false
	}
	url := soundURL(w, ref.Package, ref.File)
	if url == "" {
		return Sound{}, false
	}
	p, _ := strconv.Atoi(ref.Priority)
	return Sound{Session: session, Op: "play", Event: ref.Cue, Volume: volumeOf(ref.Volume, 1), Priority: p,
		Res: &Instr{Kind: "url", URL: url}}, true
}

// Play answers GNext.Sound.Play from the presented packages' sound maps.
func Play(w *gplus.World, session string, raw json.RawMessage) (Sound, bool) {
	var m struct {
		Event    string   `json:"event"`
		Sound    string   `json:"sound"`
		Key      string   `json:"key"`
		Volume   *float64 `json:"volume"`
		Pan      float64  `json:"pan"`
		Priority *int     `json:"priority"`
		Loop     bool     `json:"loop"`
		FadeMs   int      `json:"fade_ms"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return Sound{}, false
	}
	name := m.Event
	if name == "" {
		name = m.Sound
	}
	pkg, entry, ok := gplusFind(w, name)
	if !ok {
		return Sound{}, false
	}
	url := soundURL(w, pkg, entry.File)
	if url == "" {
		return Sound{}, false
	}
	prio, _ := strconv.Atoi(entry.Priority)
	if m.Priority != nil {
		prio = *m.Priority
	}
	vol := volumeOf(entry.Volume, 1)
	if m.Volume != nil {
		vol *= max(0, min(*m.Volume, 1))
	}
	res := &Instr{Kind: "url", URL: url}
	if entry.OnStop != "" {
		if p, s, ok := gplusFind(w, entry.OnStop); ok {
			if u := soundURL(w, p, s.File); u != "" {
				res.OnStop = &Instr{Kind: "url", URL: u}
			}
		}
	}
	return Sound{Session: session, Op: "play", Key: m.Key, Event: name, Volume: vol,
		Pan: max(-1, min(m.Pan, 1)), Priority: max(0, min(prio, 10)), Loop: m.Loop, FadeMs: max(0, min(m.FadeMs, 10000)), Res: res}, true
}

// Stop answers GNext.Sound.Stop.
func Stop(session string, raw json.RawMessage) (Sound, bool) {
	var m struct {
		Key    string `json:"key"`
		Event  string `json:"event"`
		All    bool   `json:"all"`
		FadeMs int    `json:"fade_ms"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return Sound{}, false
	}
	out := Sound{Session: session, Op: "stop", Key: m.Key, Event: m.Event, FadeMs: max(0, min(m.FadeMs, 10000))}
	if m.All {
		out.Op = "stopall"
	}
	return out, true
}
