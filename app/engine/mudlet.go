// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// mudlet.go: Mudlet compatibility for a world's Lua (waypointmu lang/lua/mudlet), as wpmu runs it
// (wpmu internal/client/mudletmode.go, mudletui.go, mudletkeys.go). It is off by default: a world
// whose lua_mode is "mudlet" (the world's own setting, else the TinyFugue variable %lua_mode) runs
// Mudlet's own Lua library (mudlet-lua, loaded from disk) on waypointmu's wrappers. Other worlds,
// TF and native Lua are unchanged.
//
// The layer draws through the world's window manager: a float window "mudlet" whose root is a
// "layer" over the output pane, a window "mudlet:<name>" per user window and
// "mudlet:toolbar:<name>#<id>" per toolbar (waypointmu front/gui README, "Mudlet's windows"). The
// window reports its output pane's real pixel size (SetMudletMetrics), so getMainWindowSize and
// calcFontSize answer in the window's pixels. Widget events owned by "mudlet:<world>" go to the
// layer, Mudlet links ("mudlet:<n>" in a span) to ActivateLink, keys to Key.
//
// The world's Mudlet files (getMudletHomeDir, io, table.save) live in <data>/mudlet/<world>, the
// same folder wpmu uses (they share the data folder).

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"mime"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/lang/lua/mudlet"
	"github.com/waypointmu/waypointmu/lang/tf/boot"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
	"github.com/waypointmu/waypointmu/vfs"
)

// mudletState is the Mudlet side of the engine. Loop-owned.
type mudletState struct {
	homes map[string]*vfs.Dir // world -> its Mudlet home, open while its layer runs
	// offered: worlds offered Mudlet's Lua library this session (offerMudletLua)
	offered map[string]bool
	// the window's output pane in px and its character cell (SetMudletMetrics); 0 = not reported
	winW, winH   int
	charW, charH float64
	fontPx       float64
	worldModes   map[string]WorldModes // TF world name -> the saved world's choices
	uiPlace      string                // the global ui_place (Preferences > Security)
	packageNames string
	gameSigned   string // the global gameSignedInstall ("off"; else on)
	consentNext  int
	// attachedNote shows a package notice in an attached world's window (SetAttachedNote).
	attachedNote func(world, text string)
	// pkgOrigin is the tab the last /package or /mudletrepo was typed in: a notice of no world
	// (its results arrive later, from the manager's workers) shows there (pkgOutput)
	pkgOrigin origin
	// pkgWorlds are the client's worlds by name for the package manager (SetPackageWorlds).
	pkgWorlds func() []string
	consents  map[int]*pkgConsent // consent questions the window has not answered yet
	keysSent  map[string]string   // world -> the key bindings last sent to the window (mudletkeys)
}

// WorldModes are a saved world's Mudlet package choices (config.World mudletPush). A world's
// lua_mode is its Lua dialect (Preferences > Scripting: langs.go luaMode).
type WorldModes struct {
	MudletPush string `json:"mudletPush,omitempty"` // never | ask | automatic ("" = %mudlet_push, else never)
	// PackageNames (global only) is when a panel's title names its package (config
	// PanelPackageName).
	PackageNames string `json:"packageNames,omitempty"`
	// GameSignedInstall: "off" asks before installing what the game signed; "" follows the global choice, else on.
	GameSignedInstall string `json:"gameSignedInstall,omitempty"`
	// Commands is who may add addon commands, by scope (user, installed, world): allow, ask or
	// deny ("" or missing = %commands_<scope>, else the default). Preferences > Scripting.
	Commands map[string]string `json:"commands,omitempty"`
	// UIPlace is what a game's new panel does (allow, ask, deny; "" = the global setting, else
	// allow); UIPlaceAllow lists owners always placed (waypointmu docs/design/19 §5.3).
	UIPlace      string   `json:"uiPlace,omitempty"`
	UIPlaceAllow []string `json:"uiPlaceAllow,omitempty"`
}

// SetWorldModes sets the global choice (%mudlet_push; "" leaves the variable as it is) and every
// saved world's own, keyed by TF world name.
func (e *Engine) SetWorldModes(global WorldModes, byName map[string]WorldModes) {
	_ = e.Do(func() {
		if global.MudletPush != "" {
			e.in.SetVar("mudlet_push", global.MudletPush)
			if e.choices.Armed() {
				e.choices.Set("", "mudlet_push", global.MudletPush) // the window's settings: the player's
			}
		}
		for _, sc := range commandScopes {
			if v := global.Commands[sc.String()]; v != "" {
				e.in.SetVar(sc.Setting(), v)
			}
		}
		e.mud.worldModes = byName
		e.mud.gameSigned, e.mud.packageNames = global.GameSignedInstall, global.PackageNames
		e.mud.uiPlace = global.UIPlace
		e.postLayouts() // a changed ui_place places pending or denied panels again
	})
}

// worldLuaMode is a world's lua_mode: its Lua dialect (Preferences > Scripting, luaMode), else
// the TF variable %lua_mode (for quick connects and scripts), else native.
func (e *Engine) worldLuaMode(world string) string {
	own := strings.ToLower(strings.TrimSpace(e.worldLangs(world).LuaMode))
	if own == "mudlet" || own == "native" {
		return own
	}
	if v := strings.TrimSpace(e.in.Var("lua_mode")); v != "" {
		return strings.ToLower(v)
	}
	// not chosen: a world with a Mudlet package runs Mudlet mode, which the package needs
	if world != "" && !isWindowID(world) && e.pkgManager().WantsMudlet(world) {
		return "mudlet"
	}
	return "native"
}

// mudletLuaDir finds the mudlet-lua library: $WPMU_MUDLET_LUA, then the libraries the client
// finds (libs.go: $WPMU_SCRIPTLIBS/mudlet-lua or its files/ subfolder, then <data>/libs).
func (e *Engine) mudletLuaDir() (string, bool) {
	if d := pkg.Override(e.data, "WPMU_MUDLET_LUA"); d != "" && mudlet.CheckDir(d) == nil {
		return d, true
	}
	if d, ok := findLib(e.data, mudletLuaID); ok && mudlet.CheckDir(d) == nil {
		return d, true
	}
	return "", false
}

// mudletHome is a world's Mudlet folder (what its scripts see as /profile), as wpmu names it.
func (e *Engine) mudletHome(world string) string {
	return filepath.Join(e.data, "mudlet", mpkg.SafeWorld(world))
}

// luaSetupMode applies a world's lua_mode to its new Lua state (wpmu's luaSetupMode).
func (e *Engine) luaSetupMode(world string, rt *lua.Runtime) {
	switch mode := e.worldLuaMode(world); mode {
	case "native":
		return
	case "mudlet":
	default:
		e.worldNote(world, "% lua_mode for "+world+" is \""+mode+"\": it must be native or mudlet, so "+world+" runs native Lua.")
		return
	}
	dir, ok := e.mudletLuaDir()
	if !ok {
		e.worldNote(world, "% Mudlet's Lua library (mudlet-lua) is not installed, so Mudlet mode is off for "+world+
			" and its Lua runs as native Lua for now.")
		e.offerMudletLua(world)
		return
	}
	home, err := vfs.NewDir(e.mudletHome(world), vfs.Options{Create: true})
	if err != nil {
		e.worldNote(world, "% Mudlet mode for "+world+": "+err.Error())
		return
	}
	if old := e.mud.homes[world]; old != nil {
		_ = old.Close()
	}
	if e.mud.homes == nil {
		e.mud.homes = map[string]*vfs.Dir{}
	}
	e.mud.homes[world] = home
	opts := mudlet.Options{
		World:       world,
		Dir:         dir,
		Home:        home,
		WindowSize:  e.mudletWindowSize,
		FontMetrics: e.mudletFontMetrics,
		UI:          func() *wm.WM { return e.wmFor(world) },
		Packages:    e.pkgManager(),
		Items:       e.itemTree(world), // shared with wpmu.items in Lua and JS (scriptdata.go)
		LayoutFile:  filepath.Join(e.mudletHome(world), "window-layout.json"),
		Limits:      func() mudlet.UILimits { return mudlet.UILimitsFrom(e.limits(world)) },
		Breach:      func(what string) { e.pkgOutput(world, "% Mudlet limit: "+what) },
		// addon commands: who may add them (addoncmds.go)
		CommandPermission: e.commandPermission(world),
		// lua_debug_reflection=ask: the per-package grant lua:reflect (25 3.5, phase A)
		ReflectPermission: e.reflectPermission(world),
	}
	if e.o.Clipboard != nil {
		opts.Clipboard = e.o.Clipboard
	}
	layer := mudlet.New(opts)
	if err := rt.Use(layer); err != nil {
		e.worldNote(world, "% Mudlet mode for "+world+" did not start ("+err.Error()+"); its Lua runs as native Lua.")
		return
	}
	_ = rt.Use(e.sttFor(layer)) // Mudlet 5's stt table over the window's recognizer (speech.go)
	if s := e.sessions[world]; s != nil {
		e.publish(s)
	}
}

// offerMudletLua offers Mudlet's Lua library (on demand, waypointmu 25 4.5) for a world that
// needs it, once per world and session: through the package manager when the world's Mudlet
// packages chose it (EnsureLua), else for lua_mode=mudlet itself. Yes installs it and the world's
// Lua starts again in Mudlet mode (mudletLuaArrived).
func (e *Engine) offerMudletLua(world string) {
	if world == "" || isWindowID(world) {
		return
	}
	if e.mud.offered == nil {
		e.mud.offered = map[string]bool{}
	}
	if e.mud.offered[world] {
		return
	}
	e.mud.offered[world] = true
	restart := func(ok bool) {
		if ok {
			e.mudletLuaArrived()
		}
	}
	// the answer comes later: never restart inside the luaSetupMode that asked
	if e.pkgManager().LuaLibrary(world) == mpkg.LuaMudlet {
		e.loop.Post(srcEngine, func() { e.pkgManager().EnsureLua(world, restart) })
		return
	}
	e.loop.Post(srcEngine, func() {
		e.offerLib(mudletLuaID, world+" runs Mudlet mode (lua_mode=mudlet), which needs Mudlet's own Lua library.", func(r string) {
			restart(r == boot.OfferInstalled || r == boot.OfferOK)
		})
	})
}

// mudletLuaArrived starts the Lua of every world that wants Mudlet mode but runs native (Mudlet's
// Lua library was just installed) again, in Mudlet mode.
func (e *Engine) mudletLuaArrived() {
	if _, ok := e.mudletLuaDir(); !ok || e.sc == nil || e.sc.lua == nil {
		return
	}
	worlds := []string{}
	for _, s := range e.order {
		worlds = append(worlds, s.id())
	}
	for k := range e.att.worlds { // attached worlds' scripts run here too (attached.go)
		worlds = append(worlds, k)
	}
	for _, w := range worlds {
		if _, running := e.sc.lua.Lookup(w); !running || e.isMudlet(w) || e.worldLuaMode(w) != "mudlet" || e.luaDisabled(w) {
			continue
		}
		e.luaStop(w)
		e.luaRuntime(w)
		e.pkgOutput(w, "% "+w+" runs Mudlet mode now: its Lua state was started again with Mudlet's Lua library.")
	}
}

// worldNote shows a client notice about a world in its tab: an attached world's on its relayed
// tab (attached.go), a direct world's in its session, else the console.
func (e *Engine) worldNote(world, text string) {
	if aw := e.attached(world); aw != nil && world != "" {
		e.attShowText(aw, text)
		return
	}
	e.echoTo(e.sessions[world], "", text)
}

// mudletClosed forgets a world's layer after its Lua state closed.
func (e *Engine) mudletClosed(world string) {
	if h := e.mud.homes[world]; h != nil {
		_ = h.Close()
		delete(e.mud.homes, world)
	}
	if e.pkgs != nil {
		e.pkgs.Detach(world)
	}
	if s := e.sessions[world]; s != nil {
		e.publish(s)
	}
}

// mudletLayer is the Mudlet layer of a world's running Lua state, or nil.
func (e *Engine) mudletLayer(world string) *mudlet.Layer {
	if !e.luaActive(world) {
		return nil
	}
	rt, ok := e.sc.lua.Lookup(world)
	if !ok {
		return nil
	}
	for _, x := range rt.Extensions() {
		if l, ok := x.(*mudlet.Layer); ok && l.Err() == nil {
			return l
		}
	}
	return nil
}

// isMudlet reports whether a world runs Mudlet mode now (SessionInfo.Mudlet).
func (e *Engine) isMudlet(world string) bool { return e.mudletLayer(world) != nil }

// ---- the window's size and font ----

func (e *Engine) mudletWindowSize() (int, int) {
	if e.mud.winW > 0 && e.mud.winH > 0 {
		return e.mud.winW, e.mud.winH
	}
	return max(e.caps.Cols, 1) * int(ui.Nominal.CellW), max(e.caps.Rows, 1) * int(ui.Nominal.CellH)
}

// mudletFontMetrics is a character's size in px of a font of size (points; the window's font
// scaled, since every Mudlet console is drawn in the window's monospace font).
func (e *Engine) mudletFontMetrics(size int, _ string) (int, int) {
	cw, ch, base := e.mud.charW, e.mud.charH, e.mud.fontPx
	if cw <= 0 || ch <= 0 || base <= 0 {
		cw, ch, base = ui.Nominal.CellW, ui.Nominal.CellH, 13
	}
	if size <= 0 {
		size = int(math.Round(base))
	}
	k := float64(size) / base
	return max(int(math.Round(cw*k)), 1), max(int(math.Round(ch*k)), 1)
}

// SetMudletMetrics records the output pane's size in px and its character cell (width, line
// height, font size in px). Every Mudlet layer hears of a change (sysWindowResizeEvent).
func (e *Engine) SetMudletMetrics(w, h int, charW, charH, fontPx float64) {
	_ = e.Do(func() {
		if w <= 0 || h <= 0 {
			return
		}
		changed := w != e.mud.winW || h != e.mud.winH
		e.mud.winW, e.mud.winH = w, h
		if charW > 0 && charH > 0 && fontPx > 0 {
			cell := charW != e.mud.charW || charH != e.mud.charH
			e.mud.charW, e.mud.charH, e.mud.fontPx = charW, charH, fontPx
			if cell {
				e.resizeWMs() // the heads' cell size (HeadInfo.CellW, CellH)
			}
		}
		if changed {
			e.mudletResized()
		}
	})
}

// mudletResized tells every Mudlet layer the window changed size.
func (e *Engine) mudletResized() {
	if e.sc == nil || e.sc.lua == nil {
		return
	}
	for _, w := range e.sc.lua.Names() {
		if l := e.mudletLayer(w); l != nil {
			l.Resized()
		}
	}
}

// ---- events, links and keys from the window ----

// mudletUIEvent hands a widget event of a Mudlet layer (owner "mudlet:<world>") to that layer.
func (e *Engine) mudletUIEvent(o ui.Owner, ev ui.Event) bool {
	world, ok := strings.CutPrefix(string(o), "mudlet:")
	if !ok {
		return false
	}
	if l := e.mudletLayer(world); l != nil {
		l.UIEvent(ev)
	}
	return true
}

// MudletLink runs a Mudlet link (echoLink, insertLink, a popup's first entry) of a world.
func (e *Engine) MudletLink(world, href string, entry int) error {
	var err error
	_ = e.Do(func() {
		l := e.mudletLayer(world)
		if l == nil {
			err = errors.New(world + " does not run Mudlet mode")
			return
		}
		if !l.ActivateLink(href, entry) {
			err = errors.New("that link has expired")
		}
	})
	return err
}

// MudletKey offers a key (Qt key code and modifiers) to a world's Mudlet key bindings; true when
// one took it (the window then does not type it).
func (e *Engine) MudletKey(world string, code, mods int) bool {
	took := false
	_ = e.Do(func() {
		if l := e.mudletLayer(world); l != nil {
			took = l.Key(code, mods)
		}
	})
	return took
}

// MudletKeyBindings lists the keys (Qt code and modifiers) a world's Mudlet key bindings take. The
// window's key handler cannot wait for the engine, so it keeps this list (and the "mudletkeys"
// event that updates it) to offer any key a binding takes to MudletKey before its own handling.
func (e *Engine) MudletKeyBindings(world string) [][2]int {
	var out [][2]int
	_ = e.Do(func() {
		if l := e.mudletLayer(world); l != nil {
			out = l.KeyBindings()
		}
	})
	if out == nil {
		out = [][2]int{}
	}
	return out
}

// MudletKeysEvent is the "mudletkeys" event: a world's Mudlet key bindings changed.
type MudletKeysEvent struct {
	Session string   `json:"session"`
	Keys    [][2]int `json:"keys"`
}

// mudletKeysChanged sends the window a world's key bindings when they changed (after every unit
// of work on the loop and every Lua timer: a script may add or remove a tempKey at any time).
func (e *Engine) mudletKeysChanged() {
	for world := range e.sessions {
		var keys [][2]int
		if l := e.mudletLayer(world); l != nil {
			keys = l.KeyBindings()
		}
		sig := ""
		if len(keys) > 0 {
			sig = fmt.Sprint(keys)
		}
		if e.mud.keysSent[world] == sig {
			continue
		}
		if e.mud.keysSent == nil {
			e.mud.keysSent = map[string]string{}
		}
		e.mud.keysSent[world] = sig
		if keys == nil {
			keys = [][2]int{}
		}
		e.emitEvent(world, "mudletkeys:"+world, "mudletkeys", MudletKeysEvent{Session: world, Keys: keys})
	}
}

// ---- files the window shows (label images) ----

// maxMudletFile is the largest picture the window is given (a data URL).
const maxMudletFile = 8 << 20

// MudletFile returns a picture of a world's Mudlet home (a label's image, a stylesheet's
// url()) as a data URL. Only image files inside the home folder are served: a path that leaves it
// (.., a link out of it) or names anything else is refused.
func (e *Engine) MudletFile(world, p string) (string, error) {
	if world == "" {
		return "", errors.New("no world")
	}
	home := e.mudletHome(world)
	p = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p), "file://"))
	p = filepath.ToSlash(p)
	var rel string
	switch {
	case strings.HasPrefix(p, "/profile/"):
		rel = strings.TrimPrefix(p, "/profile/")
	case filepath.IsAbs(filepath.FromSlash(p)):
		r, err := filepath.Rel(home, filepath.FromSlash(p))
		if err != nil {
			return "", fs.ErrPermission
		}
		rel = filepath.ToSlash(r)
	default:
		rel = p
	}
	rel = path.Clean("/" + rel)[1:]
	if rel == "" || rel == "." || strings.HasPrefix(rel, "../") {
		return "", fs.ErrPermission
	}
	typ := mime.TypeByExtension(strings.ToLower(path.Ext(rel)))
	if !strings.HasPrefix(typ, "image/") {
		return "", errors.New("not a picture: " + rel)
	}
	full := filepath.Join(home, filepath.FromSlash(rel))
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		return "", err
	}
	if r, err := filepath.Rel(realHome, real); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		// a linked package's folder lies outside the home: allow it when a package of the world runs from there
		if !e.inLinkedPackage(world, real) {
			return "", fs.ErrPermission
		}
	}
	st, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if st.IsDir() || st.Size() > maxMudletFile {
		return "", errors.New("not a picture the window can show: " + rel)
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return "", err
	}
	if i := strings.IndexByte(typ, ';'); i >= 0 {
		typ = typ[:i]
	}
	return "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// inLinkedPackage reports whether p lies in the folder of a package linked into world.
func (e *Engine) inLinkedPackage(world, p string) bool {
	ok := false
	_ = e.Do(func() {
		for _, r := range e.pkgManager().List(world) {
			if !r.Linked || r.Path == "" {
				continue
			}
			dir := r.Path
			if st, err := os.Stat(dir); err == nil && !st.IsDir() {
				dir = filepath.Dir(dir)
			}
			real, err := filepath.EvalSymlinks(dir)
			if err != nil {
				continue
			}
			if rel, err := filepath.Rel(real, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				ok = true
				return
			}
		}
	})
	return ok
}

// ---- styled lines ----

// guiSpans converts a Lua line to the window's spans. A Mudlet link ("mudlet:<n>") is a link of
// kind "mudlet": a click goes back through MudletLink.
func guiSpans(in []proto.Span) []gui.Span {
	out := make([]gui.Span, 0, len(in))
	for _, s := range in {
		g := gui.Span{S: s.S, Fg: protoColor(s.Fg), Bg: protoColor(s.Bg), B: s.B, Dim: s.Dim, I: s.I, U: s.U, St: s.St, Blink: s.Blink, Rev: s.Rev}
		if strings.HasPrefix(s.Link, "mudlet:") {
			g.Link, g.LinkKind = s.Link, "mudlet"
		}
		out = append(out, g)
	}
	if len(out) == 0 {
		out = []gui.Span{{S: ""}}
	}
	return out
}

func protoColor(c *proto.Color) any {
	if c == nil {
		return nil
	}
	if c.IsTrueColor() {
		return c.Hex()
	}
	return int(c.Index())
}

// protoSpans converts the window's spans to a Lua line (MXP links are not carried).
func protoSpans(in []gui.Span) []proto.Span {
	out := make([]proto.Span, 0, len(in))
	for _, s := range in {
		p := proto.Span{S: s.S, Fg: colorProto(s.Fg), Bg: colorProto(s.Bg), B: s.B, Dim: s.Dim, I: s.I, U: s.U, St: s.St, Blink: s.Blink, Rev: s.Rev}
		if s.LinkKind == "mudlet" {
			p.Link = s.Link
		}
		out = append(out, p)
	}
	return out
}

func colorProto(v any) *proto.Color {
	switch c := v.(type) {
	case int:
		if c >= 0 && c < 256 {
			p := proto.Palette(uint8(c))
			return &p
		}
	case float64:
		if c >= 0 && c < 256 {
			p := proto.Palette(uint8(c))
			return &p
		}
	case string:
		var p proto.Color
		if err := p.UnmarshalJSON([]byte(`"` + c + `"`)); err == nil {
			return &p
		}
	}
	return nil
}
