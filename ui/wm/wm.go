// SPDX-License-Identifier: GPL-3.0-or-later

// Package wm is the window manager behind the object-oriented UI API
// (docs/design/13-ui-api.md). One WM per world holds the screens, the windows with their
// surfaces, z-order and focus, the always-present console, the theme and the heads that render
// the world. Window contents are ui trees; everything performance-sensitive (placement,
// bindings, theme resolution) is here in Go so every language and every head shares it. The JS
// classes of cairn (the JavaScript library) are thin handles over it.
//
// A WM is loop-owned (docs/design/02-concurrency.md): call it only on the engine loop.
package wm

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/ui"
)

// Surface is how a window is presented. A head that cannot show one falls back along
// window -> float -> dock -> tile.
type Surface string

// Surfaces.
const (
	Tile       Surface = "tile"
	Dock       Surface = "dock"
	Float      Surface = "float"
	Tab        Surface = "tab"
	Overlay    Surface = "overlay"
	Fullscreen Surface = "fullscreen"
	OSWindow   Surface = "window" // a separate OS window: client extensions only
)

// ConsoleID is the console window: the game text, always present, never removable.
const ConsoleID = "console"

// Errors.
var (
	ErrNotYours   = errors.New("wm: that element belongs to another package")
	ErrNoWindow   = errors.New("wm: no such window")
	ErrNoScreen   = errors.New("wm: no such screen")
	ErrConsole    = errors.New("wm: the console cannot be closed, minimised or covered by a package")
	ErrLimit      = errors.New("wm: package limit reached")
	ErrGameOSWin  = errors.New("wm: only client extensions may open OS windows (surface \"window\")")
	ErrNoFocus    = errors.New("wm: taking the focus needs the ui:focus permission (game packages never have it)")
	ErrUserHidden = errors.New("wm: the user hid this panel; requestShow() asks them to show it")
)

// Kind is who an owner is: the engine (or the player), a game package or a client extension.
type Kind int

// Owner kinds.
const (
	Engine Kind = iota
	Game
	Extension
)

// KindOf reports an owner's kind from its prefix: "pkg:" game, "ext:" extension, else engine.
func KindOf(o ui.Owner) Kind {
	switch {
	case strings.HasPrefix(string(o), "ext:"):
		return Extension
	case strings.HasPrefix(string(o), "pkg:"):
		return Game
	}
	return Engine
}

// Size is a width and height as lengths ("28c", "30%", "100%-2c", "20px").
type Size struct {
	W string `json:"w,omitempty"`
	H string `json:"h,omitempty"`
}

// Point is a float position.
type Point struct {
	X string `json:"x,omitempty"`
	Y string `json:"y,omitempty"`
}

// WindowSpec describes a window (13, WindowOptions).
type WindowSpec struct {
	ID        string  `json:"id,omitempty"`
	Title     string  `json:"title,omitempty"`
	Surface   Surface `json:"surface,omitempty"`
	Dock      string  `json:"dock,omitempty"` // left | right | top | bottom
	TabGroup  string  `json:"tabGroup,omitempty"`
	Size      Size    `json:"size,omitzero"`
	Min       Size    `json:"min,omitzero"`
	Max       Size    `json:"max,omitzero"`
	At        *Point  `json:"at,omitempty"`
	Resizable *bool   `json:"resizable,omitempty"`
	Movable   *bool   `json:"movable,omitempty"` // nil: yes (an adjustable's lock clears it)
	// Dockable says whether it may be docked. false: it only floats, as a device does; moving is
	// Movable's business.
	Dockable *bool `json:"dockable,omitempty"`
	// Icon is a small picture shown beside the title (a data:image URL).
	Icon string `json:"icon,omitempty"`
	// Chrome is what a front end draws around the window: "" title and edges, "border" edges
	// only, "title" the title only, "none" nothing (an adjustable's lock styles, 16 4.1).
	Chrome      string                `json:"chrome,omitempty"`
	Closable    *bool                 `json:"closable,omitempty"`
	Minimisable *bool                 `json:"minimisable,omitempty"`
	Snap        *bool                 `json:"snap,omitempty"`
	Role        string                `json:"role,omitempty"`
	Label       string                `json:"label,omitempty"`
	Variants    map[string]WindowSpec `json:"variants,omitempty"`
	// Window management (19-window-management.md §7.4).
	Focus       FocusKind `json:"focus,omitempty"`       // input | keys | none; "" = keys
	Cycle       *bool     `json:"cycle,omitempty"`       // stop in ^X n / ^X p; nil = the owner kind's default
	HideOnClose bool      `json:"hideOnClose,omitempty"` // closable: "hide"
	Attention   string    `json:"attention,omitempty"`   // "activity": new content flags it while unfocused
	Hints       []string  `json:"hints,omitempty"`       // key hints for the hint bar while focused
	// Regions are extra named areas of the window's content a package may attach items to
	// (wpmu.ui.target "window:<key>#<region>"); content, top, bottom, left and right always exist.
	Regions []string `json:"regions,omitempty"`
}

// Window is one window.
type Window struct {
	Spec      WindowSpec
	Owner     ui.Owner
	Tree      string // its ui tree
	Screen    string
	Z         int
	Minimised bool
	Maximised bool
	Hidden    bool // hidden by its owner (win.hide()); the user's hiding is in each head's profile
	seq       int  // creation order: docks claim edges in it
}

// A package's window with role "viewscreen" is not a panel: it is the surface the package draws
// into the viewscreen widget of its own GMCP+ screen. No head places, lists or numbers it; a front
// end that draws viewscreens draws its tree inside the widget.
const (
	RoleViewscreen = "viewscreen"
	ReasonHosted   = "hosted"
)

// A package's window never covers the text: one that asks to float or overlay is docked, so the
// textport shrinks beside it. Only what is gone as soon as it is used (a menu, a popup) lies over
// it; the player can still float any window themselves.
const (
	RoleMenu  = "menu"
	RolePopup = "popup"
)

func (w *WM) coversText(owner ui.Owner, s Surface, role string) bool {
	return w.o.KeepTextClear && !w.justActed() && KindOf(owner) == Game && (s == Float || s == Overlay) && role != RoleMenu && role != RolePopup
}

// gestureTime is how long after the player clicks or types a window still counts as theirs to open.
const gestureTime = 5 * time.Second

// PlayerActed notes a click or a typed line of the player's.
func (w *WM) PlayerActed() { w.acted = time.Now() }

func (w *WM) justActed() bool {
	return w.o.PlayerGestures && time.Since(w.acted) < gestureTime
}

// sideOf is the edge nearest to where a float asked to be.
func sideOf(at *Point) string {
	if at != nil {
		if x, err := strconv.Atoi(strings.TrimSuffix(at.X, "px")); err == nil && x < 320 {
			return "left"
		}
	}
	return "right"
}

// Hosted reports whether the window is shown inside a widget and nowhere else.
func (w *Window) Hosted() bool { return KindOf(w.Owner) == Game && w.Spec.Role == RoleViewscreen }

// Screen is a named arrangement (a space): optional frame chrome and a tiling root.
type Screen struct {
	Name    string
	Owner   ui.Owner
	Frame   string   // the frame's ui tree, "" for none
	TileDir string   // "row" | "column"
	Tile    []string // window ids in the tiling root
}

// HeadInfo is one display rendering the world.
type HeadInfo struct {
	ID       string                    `json:"id"`
	Front    string                    `json:"front"` // gui | tui | reader | headless
	W        float64                   `json:"w"`     // size in cells
	H        float64                   `json:"h"`
	Current  string                    `json:"screen"`
	Focus    string                    `json:"focus,omitempty"`
	Supports func(feature string) bool `json:"-"` // display.Supports, for variants
	// CellW and CellH are the head's cell size in px (a terminal's reported cell size, the
	// GUI's font metrics); 0 means the nominal 8 x 16. The window model solves px with them.
	CellW float64 `json:"cellW,omitempty"`
	CellH float64 `json:"cellH,omitempty"`
}

// Event is something scripts may follow: a screen switch, focus, theme change, head change or
// a window change.
type Event struct {
	Kind   string `json:"kind"` // screen | focus | theme | head | window | commands
	Head   string `json:"head,omitempty"`
	Screen string `json:"screen,omitempty"`
	Window string `json:"window,omitempty"`
	Theme  string `json:"theme,omitempty"`
	State  string `json:"state,omitempty"`
	Sound  string `json:"sound,omitempty"` // a theme sound to play (the alert sound on red alert)
	Detail string `json:"detail,omitempty"`
	ByUser bool   `json:"byUser,omitempty"` // panel events: the user did it
	Level  string `json:"level,omitempty"`  // panel attention
	Key    string `json:"key,omitempty"`    // panel events: the panel's key
}

// Limits are per package (13, "Games vs extensions").
type Limits struct {
	Windows  int
	Nodes    int
	Bindings int
}

// DefaultLimits are the design's defaults.
var DefaultLimits = Limits{Windows: 32, Nodes: 5000, Bindings: 200}

// Options configures a WM.
type Options struct {
	Trees   *ui.Trees
	Session string
	Limits  Limits
	// CanAll reports whether an owner holds the ui:all grant (find and change other packages'
	// elements). Nil means nobody but the engine.
	CanAll func(ui.Owner) bool
	// Events receives WM events, on the loop.
	Events func(Event)
	// KeepTextClear docks a package's window that asks to float or overlay (the client sets it).
	KeepTextClear bool
	// PlayerGestures: the client reports what the player does (PlayerActed), so a package opens a
	// bare popup only just after it, and what the player opened may float over the text.
	PlayerGestures bool
	// Policy is the world's placement policy for a game owner (ui_place; 19 §5.3). Nil: allow.
	Policy func(owner string) Policy
	// Budget bounds game proposals; zero fields take DefaultBudget's.
	Budget Budget
	// NoSmallHeads turns off the small-head collapses (19 §4.4).
	NoSmallHeads bool
	// CanFocus reports whether an owner holds ui:focus (19 §5.3). Nil: the engine and extensions
	// with it in their manifest are the host's business; games never.
	CanFocus func(ui.Owner) bool
	// FocusPolicy, when set, decides a focus request from an extension or from the user's own
	// scripts (owner UserScripts) by the ui:focus permission (19 §3.1, §5.3): PolicyAllow focuses
	// now, PolicyDeny refuses with ErrNoFocus, PolicyAsk flags the panel for attention and focuses
	// it if the host later calls granted(true) (on the loop). Games never reach it. It takes
	// precedence over CanFocus for those owners.
	FocusPolicy func(owner ui.Owner, granted func(bool)) Policy
	// Layouts keeps owners' saved element layouts (savelayout.go); nil keeps them in memory.
	Layouts LayoutStore
}

// UserScripts is the owner the user's own scripts take the focus as: an engine-kind owner, so it
// may touch any window, but one a host can still refuse through FocusPolicy (ui:focus is implicit
// for the user's scripts, and revocable).
const UserScripts ui.Owner = "user"

// ErrCoversText refuses a package that asks to float its window over the text.
var ErrCoversText = errors.New("wm: a package window cannot float over the text")

// WM is one world's window manager.
type WM struct {
	acted      time.Time // the player's last click or typed line
	o          Options
	windows    map[string]*Window
	screens    map[string]*Screen
	order      []string // screen creation order
	current    string   // the screen shown to heads that have not chosen their own
	heads      map[string]*HeadInfo
	z, seq     int
	themes     map[string]*Theme
	theme      string
	player     string       // the player's theme choice; wins over a package's
	client     *ClientTheme // the client theme the world is shown in (clienttheme.go)
	state      string
	data       map[ui.Owner]map[string]ui.Value
	bindings   map[ui.Owner]int
	cmds       *CommandSet         // addon commands (commands.go), made on first use
	profiles   map[string]*Profile // per head: the user's layout (19 §6)
	attn       *Attention
	els        *Elements     // the window model's elements (elements.go), made on first use
	memLayouts memLayouts    // owners' saved layouts when Options.Layouts is nil
	listeners  []*wmListener // Listen
}

// New returns a WM with the console window and a "main" screen.
func New(o Options) (*WM, error) {
	if o.Trees == nil {
		return nil, errors.New("wm: Options.Trees is required")
	}
	if o.Limits == (Limits{}) {
		o.Limits = DefaultLimits
	}
	w := &WM{o: o, windows: map[string]*Window{}, screens: map[string]*Screen{}, heads: map[string]*HeadInfo{},
		themes: map[string]*Theme{}, data: map[ui.Owner]map[string]ui.Value{}, bindings: map[ui.Owner]int{}, state: "normal",
		profiles: map[string]*Profile{}, attn: NewAttention(nil)}
	for _, t := range []*Theme{LCARS(), Plain()} {
		w.themes[t.Name] = t
	}
	w.theme = "plain"
	w.screens["main"] = &Screen{Name: "main", Owner: "engine", TileDir: "column"}
	w.order = append(w.order, "main")
	w.current = "main"
	no := false
	console := &ui.Node{ID: "console", Widget: "console", Props: map[string]ui.Value{"cmdline": true}}
	tree, err := o.Trees.Mount("engine", o.Session, ui.Surface{Kind: string(Tile), Title: "Console"}, console)
	if err != nil {
		return nil, err
	}
	w.windows[ConsoleID] = &Window{Spec: WindowSpec{ID: ConsoleID, Title: "Console", Surface: Tile, Closable: &no, Minimisable: &no},
		Owner: "engine", Tree: tree, Screen: "", seq: 0}
	if err := w.publishTheme(); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *WM) emit(e Event) {
	if w.o.Events != nil {
		w.o.Events(e)
	}
	for _, l := range slices.Clone(w.listeners) {
		l.fn(e)
	}
	if w.els != nil {
		w.els.wmEvent(e) // window elements follow what happens to their windows
	}
}

// Console returns the console window.
func (w *WM) Console() *Window { return w.windows[ConsoleID] }

// mayTouch reports whether owner may change a window or screen owned by other.
func (w *WM) mayTouch(owner, other ui.Owner) bool {
	return owner == other || KindOf(owner) == Engine || (w.o.CanAll != nil && w.o.CanAll(owner))
}

// --- screens ---

// Screen creates or returns a screen.
func (w *WM) Screen(owner ui.Owner, name string) (*Screen, error) {
	if name == "" {
		return nil, errors.New("wm: a screen needs a name")
	}
	if s, ok := w.screens[name]; ok {
		return s, nil
	}
	s := &Screen{Name: name, Owner: owner, TileDir: "column"}
	w.screens[name] = s
	w.order = append(w.order, name)
	return s, nil
}

// Screens lists the screens in creation order.
func (w *WM) Screens() []*Screen {
	out := make([]*Screen, 0, len(w.order))
	for _, n := range w.order {
		out = append(out, w.screens[n])
	}
	return out
}

// SetFrame sets a screen's frame (LCARS chrome, a plain border); nil removes it.
func (w *WM) SetFrame(owner ui.Owner, screen string, root *ui.Node) (string, error) {
	s, ok := w.screens[screen]
	if !ok {
		return "", ErrNoScreen
	}
	if !w.mayTouch(owner, s.Owner) && s.Owner != "engine" {
		return "", ErrNotYours
	}
	if s.Frame != "" {
		_ = w.o.Trees.Unmount(s.Frame)
		s.Frame = ""
	}
	if root == nil {
		return "", nil
	}
	if err := w.ConvertTree(owner, root); err != nil {
		return "", err
	}
	if err := w.checkNodes(owner, countNodes(root)); err != nil {
		return "", err
	}
	tree, err := w.o.Trees.Mount(owner, w.o.Session, ui.Surface{Kind: "frame", Title: screen}, root)
	if err != nil {
		return "", err
	}
	s.Frame = tree
	return tree, nil
}

// Tile sets a screen's tiling root.
func (w *WM) Tile(owner ui.Owner, screen, dir string, ids []string) error {
	s, ok := w.screens[screen]
	if !ok {
		return ErrNoScreen
	}
	if dir != "row" && dir != "column" {
		return fmt.Errorf("wm: tile direction %q: row or column", dir)
	}
	for _, id := range ids {
		win, ok := w.windows[id]
		if !ok {
			return fmt.Errorf("%w: %s", ErrNoWindow, id)
		}
		if id != ConsoleID && !w.mayTouch(owner, win.Owner) {
			return ErrNotYours
		}
	}
	for _, id := range ids {
		if win := w.windows[id]; id != ConsoleID {
			win.Screen = screen
			win.Spec.Surface = Tile
		}
	}
	s.TileDir, s.Tile = dir, slices.Clone(ids)
	return nil
}

// Show switches the visible screen for one head, or for every head when head is "".
func (w *WM) Show(head, screen string) error {
	if _, ok := w.screens[screen]; !ok {
		return ErrNoScreen
	}
	if head == "" {
		w.current = screen
		for _, h := range w.heads {
			h.Current = screen
		}
	} else {
		h, ok := w.heads[head]
		if !ok {
			return fmt.Errorf("wm: no head %q", head)
		}
		h.Current = screen
	}
	w.emit(Event{Kind: "screen", Head: head, Screen: screen})
	return nil
}

// Current is the screen shown to heads that have not chosen their own.
func (w *WM) Current() string { return w.current }

// --- windows ---

// OpenWindow mounts root as a new window on the current screen.
func (w *WM) OpenWindow(owner ui.Owner, spec WindowSpec, root *ui.Node) (*Window, error) {
	if spec.Surface == "" {
		// naming an edge asks to be docked there
		if spec.Surface = Tile; spec.Dock != "" {
			spec.Surface = Dock
		}
	}
	if w.coversText(owner, spec.Surface, spec.Role) {
		spec.Surface = Dock
		if spec.Dock == "" {
			spec.Dock = sideOf(spec.At)
		}
	}
	switch spec.Surface {
	case Tile, Dock, Float, Tab, Overlay, Fullscreen:
	case OSWindow:
		if KindOf(owner) == Game {
			return nil, ErrGameOSWin
		}
	default:
		return nil, fmt.Errorf("wm: unknown surface %q", spec.Surface)
	}
	if spec.Surface == Dock {
		switch spec.Dock {
		case "":
			spec.Dock = "right"
		case "left", "right", "top", "bottom":
		default:
			return nil, fmt.Errorf("wm: dock edge %q", spec.Dock)
		}
	}
	if spec.ID == "" {
		w.seq++
		spec.ID = fmt.Sprintf("win%d", w.seq)
	}
	if spec.ID == ConsoleID {
		return nil, errors.New("wm: \"console\" is reserved")
	}
	if IsTextName(spec.ID) { // textport, main: names of the text area (address.go)
		return nil, ErrReservedName
	}
	if old, ok := w.windows[spec.ID]; ok {
		if old.Owner != owner {
			return nil, fmt.Errorf("wm: window id %q is taken", spec.ID)
		}
		_ = w.close(old)
	}
	if KindOf(owner) != Engine && w.count(owner) >= w.o.Limits.Windows {
		return nil, fmt.Errorf("%w: %d windows", ErrLimit, w.o.Limits.Windows)
	}
	if root == nil {
		root = &ui.Node{ID: "root", Widget: "stack"}
	}
	if err := w.ConvertTree(owner, root); err != nil {
		return nil, err
	}
	if err := w.checkNodes(owner, countNodes(root)); err != nil {
		return nil, err
	}
	if err := w.checkBinds(owner, countBinds(root)); err != nil {
		return nil, err
	}
	tree, err := w.o.Trees.Mount(owner, w.o.Session, ui.Surface{Kind: string(spec.Surface), Dock: spec.Dock, Title: spec.Title}, root)
	if err != nil {
		return nil, err
	}
	w.bindings[owner] += countBinds(root)
	w.z++
	w.seq++
	win := &Window{Spec: spec, Owner: owner, Tree: tree, Screen: w.current, Z: w.z, seq: w.seq}
	w.windows[spec.ID] = win
	w.emit(Event{Kind: "window", Window: spec.ID, Detail: "open"})
	w.emit(Event{Kind: "panel", Window: spec.ID, Key: w.PanelKey(win), Detail: "open"})
	return win, nil
}

func (w *WM) count(owner ui.Owner) int {
	n := 0
	for _, win := range w.windows {
		if win.Owner == owner {
			n++
		}
	}
	return n
}

// Window returns a window owner may see: its own, the console, or any with the ui:all grant.
func (w *WM) Window(owner ui.Owner, id string) (*Window, error) {
	win, ok := w.windows[id]
	if !ok {
		return nil, ErrNoWindow
	}
	if id != ConsoleID && !w.mayTouch(owner, win.Owner) {
		return nil, ErrNotYours
	}
	return win, nil
}

// Windows lists the windows owner may see, in z order.
func (w *WM) Windows(owner ui.Owner) []*Window {
	var out []*Window
	for id, win := range w.windows {
		if id == ConsoleID || w.mayTouch(owner, win.Owner) {
			out = append(out, win)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Z < out[j].Z })
	return out
}

// Op applies a window operation: close, minimise, restore, maximise, raise, dock (arg edge),
// float (arg Point or nil), tab (arg other window id), surface (arg Surface), title (arg string).
func (w *WM) Op(owner ui.Owner, id, op string, arg any) error {
	win, err := w.Window(owner, id)
	if err != nil {
		return err
	}
	console := id == ConsoleID
	if console && KindOf(owner) != Engine {
		switch op {
		case "close", "minimise":
			return ErrConsole
		case "surface":
			if s, _ := arg.(Surface); s == Float || s == Overlay || s == Fullscreen || s == OSWindow {
				return ErrConsole
			}
		}
	}
	switch op {
	case "hide":
		win.Hidden = true
		w.emit(Event{Kind: "panel", Window: id, Key: w.PanelKey(win), Detail: "hide"})
	case "show":
		if w.HiddenByUser(win) {
			return ErrUserHidden
		}
		win.Hidden, win.Minimised = false, false
		w.emit(Event{Kind: "panel", Window: id, Key: w.PanelKey(win), Detail: "show"})
	case "close":
		if win.Spec.Closable != nil && !*win.Spec.Closable {
			return fmt.Errorf("wm: window %s is not closable", id)
		}
		return w.close(win)
	case "minimise":
		if win.Spec.Minimisable != nil && !*win.Spec.Minimisable {
			return fmt.Errorf("wm: window %s is not minimisable", id)
		}
		win.Minimised = true
	case "restore":
		win.Minimised, win.Maximised = false, false
	case "maximise":
		win.Minimised, win.Maximised = false, true
		w.raise(win)
	case "raise":
		w.raise(win)
	case "dock":
		edge, _ := arg.(string)
		switch edge {
		case "left", "right", "top", "bottom":
		default:
			return fmt.Errorf("wm: dock edge %q", edge)
		}
		win.Spec.Surface, win.Spec.Dock = Dock, edge
	case "float":
		if w.coversText(owner, Float, win.Spec.Role) {
			return ErrCoversText
		}
		win.Spec.Surface = Float
		if p, ok := arg.(*Point); ok && p != nil {
			win.Spec.At = p
		}
		w.raise(win)
	case "tab":
		other, _ := arg.(string)
		o, err := w.Window(owner, other)
		if err != nil {
			return err
		}
		if o.Spec.TabGroup == "" {
			o.Spec.TabGroup = "tabs:" + o.Spec.ID
		}
		win.Spec.TabGroup = o.Spec.TabGroup
		win.Spec.Surface, win.Spec.Dock, win.Spec.Size = o.Spec.Surface, o.Spec.Dock, o.Spec.Size
		win.Screen = o.Screen
		w.raise(win)
	case "surface":
		s, _ := arg.(Surface)
		if s == OSWindow && KindOf(owner) == Game {
			return ErrGameOSWin
		}
		if w.coversText(owner, s, win.Spec.Role) {
			return ErrCoversText
		}
		win.Spec.Surface = s
	case "title":
		t, _ := arg.(string)
		win.Spec.Title = t
	case "spec":
		sp, ok := arg.(WindowSpec)
		if !ok {
			return errors.New("wm: spec op needs a WindowSpec")
		}
		sp.ID = win.Spec.ID
		if sp.Surface == OSWindow && KindOf(owner) == Game {
			return ErrGameOSWin
		}
		if w.coversText(owner, sp.Surface, sp.Role) {
			return ErrCoversText
		}
		if console && KindOf(owner) != Engine {
			sp.Surface, sp.Closable, sp.Minimisable = win.Spec.Surface, win.Spec.Closable, win.Spec.Minimisable
		}
		win.Spec = sp
	default:
		return fmt.Errorf("wm: unknown window operation %q", op)
	}
	w.emit(Event{Kind: "window", Window: id, Detail: op})
	return nil
}

func (w *WM) raise(win *Window) {
	w.z++
	win.Z = w.z
}

func (w *WM) close(win *Window) error {
	delete(w.windows, win.Spec.ID)
	for _, s := range w.screens {
		s.Tile = slices.DeleteFunc(s.Tile, func(id string) bool { return id == win.Spec.ID })
	}
	for _, h := range w.heads {
		if h.Focus == win.Spec.ID {
			h.Focus = ""
		}
	}
	if tr, ok := w.o.Trees.Tree(win.Tree); ok {
		w.bindings[win.Owner] -= countBinds(tr.Root)
	}
	w.emit(Event{Kind: "window", Window: win.Spec.ID, Detail: "close"})
	w.emit(Event{Kind: "panel", Window: win.Spec.ID, Key: w.PanelKey(win), Detail: "close"})
	w.attn.Clear(w.PanelKey(win))
	return w.o.Trees.Unmount(win.Tree)
}

// Focus focuses a window for one head ("" = every head) and raises it. A game may never take
// the focus, and an extension or script only with ui:focus (19 §3.1); the engine always may.
func (w *WM) Focus(owner ui.Owner, head, id string) error {
	win, err := w.Window(owner, id)
	if err != nil {
		return err
	}
	if w.o.FocusPolicy != nil && (KindOf(owner) == Extension || owner == UserScripts) {
		answered := false
		switch w.o.FocusPolicy(owner, func(ok bool) {
			answered = true
			if cur, open := w.windows[id]; ok && open && cur == win {
				w.focusWindow(win, head)
			}
		}) {
		case PolicyAllow:
			w.focusWindow(win, head)
			return nil
		case PolicyAsk:
			// waiting for the user's answer: the panel asks for attention meanwhile (19 §3.4)
			if key := w.PanelKey(win); !answered && w.attn.Raise(key, string(win.Owner), AttnRequest, "wants the focus") {
				w.emit(Event{Kind: "panel", Window: id, Key: key, Detail: "attention", Level: AttnRequest})
			}
			return nil
		}
		return ErrNoFocus
	}
	if !w.mayFocus(owner) {
		return ErrNoFocus
	}
	w.focusWindow(win, head)
	return nil
}

func (w *WM) focusWindow(win *Window, head string) {
	id := win.Spec.ID
	w.attn.Clear(w.PanelKey(win))
	w.raise(win)
	for hid, h := range w.heads {
		if head == "" || hid == head {
			h.Focus = id
		}
	}
	w.emit(Event{Kind: "focus", Head: head, Window: id})
}

// --- trees: patches and bindings with the package limits ---

// Patch applies patches to one of owner's trees, within the node and binding limits.
func (w *WM) Patch(owner ui.Owner, tree string, ps []ui.Patch) error {
	o, _, _, ok := w.o.Trees.TreeInfo(tree)
	if !ok {
		return ui.ErrNoTree
	}
	if !w.mayTouch(owner, o) {
		return ErrNotYours
	}
	add, binds := 0, 0
	for i, p := range ps {
		if p.Sub != nil {
			if err := w.ConvertTree(o, p.Sub); err != nil {
				return err
			}
		}
		if p.Op == ui.OpBind {
			if s, _ := p.Value.(string); s != "" {
				path, err := w.SourcePath(o, s)
				if err != nil {
					return err
				}
				ps[i].Value = path
			}
		}
		if p.Sub != nil {
			add += countNodes(p.Sub)
			binds += countBinds(p.Sub)
		}
		if p.Op == ui.OpBind {
			if s, _ := p.Value.(string); s != "" {
				binds++
			}
		}
	}
	if err := w.checkNodes(o, add); err != nil {
		return err
	}
	if err := w.checkBinds(o, binds); err != nil {
		return err
	}
	if err := w.o.Trees.Apply(tree, ps); err != nil {
		return err
	}
	w.bindings[o] += binds
	return nil
}

// Bind binds a node's prop to a source ("gmcp:Char.Vitals.hp", "data:ops.target", "var:x",
// "gmcp:Char.Vitals.hp") or to a computed expression ("=hp / maxhp * 100"), whose
// names may be given sources in scope.
func (w *WM) Bind(owner ui.Owner, tree string, node ui.NodeID, prop, source string, scope map[string]string) error {
	path, err := w.SourcePath(owner, source)
	if err != nil {
		return err
	}
	var ps []ui.Patch
	if len(scope) > 0 {
		sc := map[string]ui.Value{}
		for k, s := range scope {
			p, err := w.SourcePath(owner, s)
			if err != nil {
				return err
			}
			sc[k] = p
		}
		ps = append(ps, ui.Patch{Op: ui.OpSetProp, Node: node, Prop: "scope", Value: sc})
	}
	ps = append(ps, ui.Patch{Op: ui.OpBind, Node: node, Prop: prop, Value: path})
	return w.Patch(owner, tree, ps)
}

func (w *WM) checkNodes(owner ui.Owner, add int) error {
	if KindOf(owner) == Engine || add == 0 {
		return nil
	}
	n := 0
	for _, win := range w.windows {
		if win.Owner == owner {
			n += w.o.Trees.NodeCount(win.Tree)
		}
	}
	for _, s := range w.screens {
		if s.Frame != "" && s.Owner == owner {
			n += w.o.Trees.NodeCount(s.Frame)
		}
	}
	if n+add > w.o.Limits.Nodes {
		return fmt.Errorf("%w: %d nodes", ErrLimit, w.o.Limits.Nodes)
	}
	return nil
}

func (w *WM) checkBinds(owner ui.Owner, add int) error {
	if KindOf(owner) == Engine || add == 0 {
		return nil
	}
	if w.bindings[owner]+add > w.o.Limits.Bindings {
		return fmt.Errorf("%w: %d bindings", ErrLimit, w.o.Limits.Bindings)
	}
	return nil
}

func countNodes(n *ui.Node) int {
	if n == nil {
		return 0
	}
	c := 1
	for _, k := range n.Children {
		c += countNodes(k)
	}
	if n.Each != nil {
		for _, k := range n.Each.Body {
			c += countNodes(k)
		}
	}
	return c
}

func countBinds(n *ui.Node) int {
	if n == nil {
		return 0
	}
	c := len(n.Bind)
	for _, k := range n.Children {
		c += countBinds(k)
	}
	if n.Each != nil {
		c++
		for _, k := range n.Each.Body {
			c += countBinds(k)
		}
	}
	return c
}

// --- heads ---

// AttachHead adds or updates a display. A new head starts on the current screen.
func (w *WM) AttachHead(h HeadInfo) {
	if old, ok := w.heads[h.ID]; ok {
		if h.Current == "" {
			h.Current = old.Current
		}
		if h.Focus == "" {
			h.Focus = old.Focus
		}
	}
	if h.Current == "" {
		h.Current = w.current
	}
	hc := h
	w.heads[h.ID] = &hc
	w.emit(Event{Kind: "head", Head: h.ID, Detail: "attach"})
}

// DetachHead removes a display.
func (w *WM) DetachHead(id string) {
	if _, ok := w.heads[id]; ok {
		delete(w.heads, id)
		w.emit(Event{Kind: "head", Head: id, Detail: "detach"})
	}
}

// Heads lists the displays in id order.
func (w *WM) Heads() []HeadInfo {
	ids := make([]string, 0, len(w.heads))
	for id := range w.heads {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]HeadInfo, 0, len(ids))
	for _, id := range ids {
		out = append(out, *w.heads[id])
	}
	return out
}

// --- package data ---

// DataRoot is the ui data root that holds a package's data ("data:" sources).
func DataRoot(owner ui.Owner) string {
	var b strings.Builder
	b.WriteString("data~")
	for _, r := range string(owner) {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

// DataSet sets path (dotted) in owner's package data; bindings to it update natively.
func (w *WM) DataSet(owner ui.Owner, path string, v ui.Value) error {
	if path == "" {
		return errors.New("wm: data path is empty")
	}
	root := w.data[owner]
	if root == nil {
		root = map[string]ui.Value{}
		w.data[owner] = root
	}
	keys := strings.Split(path, ".")
	m := root
	for _, k := range keys[:len(keys)-1] {
		next, ok := m[k].(map[string]ui.Value)
		if !ok {
			next = map[string]ui.Value{}
			m[k] = next
		}
		m = next
	}
	m[keys[len(keys)-1]] = v
	return w.o.Trees.SetData(owner, w.o.Session, DataRoot(owner), root)
}

// DataGet reads path from owner's package data.
func (w *WM) DataGet(owner ui.Owner, path string) (ui.Value, bool) {
	p, err := ui.ParsePath("@" + DataRoot(owner) + "." + path)
	if err != nil {
		return nil, false
	}
	v, ok := w.o.Trees.Data(w.o.Session, DataRoot(owner))
	if !ok {
		return nil, false
	}
	return p.Eval(v)
}

// SourcePath turns a source string into a ui binding: "gmcp:A.B" -> "@gmcp.A.B",
// "data:x.y" -> "@data~<owner>.x.y", "var:x" -> "@var.x",
// "=expr" stays a computed binding. A plain "@root.path" is accepted as is.
func (w *WM) SourcePath(owner ui.Owner, source string) (string, error) {
	switch {
	case strings.HasPrefix(source, "="), strings.HasPrefix(source, "@"):
		return source, nil
	case strings.HasPrefix(source, "gmcp:"):
		return "@gmcp." + strings.TrimPrefix(source, "gmcp:"), nil
	case strings.HasPrefix(source, "data:"):
		return "@" + DataRoot(owner) + "." + strings.TrimPrefix(source, "data:"), nil
	case strings.HasPrefix(source, "var:"):
		return "@var." + strings.TrimPrefix(source, "var:"), nil
	}
	return "", fmt.Errorf("wm: source %q: use gmcp:, data:, var: or a computed expression", source)
}

// Listen adds a listener for the window manager's events, after Options.Events: a script
// binding follows them without the client's help.
func (w *WM) Listen(fn func(Event)) (cancel func()) {
	l := &wmListener{fn}
	w.listeners = append(w.listeners, l)
	return func() { w.listeners = slices.DeleteFunc(w.listeners, func(x *wmListener) bool { return x == l }) }
}

type wmListener struct{ fn func(Event) }

// Trees is the tree store the windows are mounted in.
func (w *WM) Trees() *ui.Trees { return w.o.Trees }

// CloseOwner closes every window and frame an owner holds (its package unloaded) and drops its
// package data, the themes it registered and the screens it made that nothing else is on.
func (w *WM) CloseOwner(owner ui.Owner) {
	if w.els != nil {
		w.els.DeleteOwner(owner) // its elements (and the windows they were shown in) first
	}
	for _, win := range w.Windows(owner) {
		if win.Owner == owner {
			_ = w.close(win)
		}
	}
	for _, s := range w.screens {
		if s.Owner == owner && s.Frame != "" {
			_ = w.o.Trees.Unmount(s.Frame)
			s.Frame = ""
		}
	}
	delete(w.data, owner)
	delete(w.bindings, owner)
	if KindOf(owner) != Engine {
		w.dropOwned(owner)
	}
	if w.cmds != nil {
		w.cmds.RemoveOwner(owner)
	}
}

// dropOwned removes the screens and themes an owner made.
func (w *WM) dropOwned(owner ui.Owner) {
	for _, name := range slices.Clone(w.order) {
		s := w.screens[name]
		if s.Owner != owner {
			continue
		}
		used := false
		for _, win := range w.windows {
			used = used || win.Screen == name
		}
		if used {
			continue
		}
		delete(w.screens, name)
		w.order = slices.DeleteFunc(w.order, func(n string) bool { return n == name })
		for _, h := range w.heads {
			if h.Current == name {
				h.Current = "main"
			}
		}
		if w.current == name {
			w.current = "main"
			w.emit(Event{Kind: "screen", Screen: "main"})
		}
	}
	w.dropThemes(owner)
}

// ConvertTree rewrites a tree's sources for owner before it is mounted or inserted: bindings
// ("gmcp:x" -> "@gmcp.x", "data:x" -> the package's data root), the names of a node's "scope"
// prop, and verb args in actions.
func (w *WM) ConvertTree(owner ui.Owner, n *ui.Node) error {
	if n == nil {
		return nil
	}
	for prop, src := range n.Bind {
		p, err := w.SourcePath(owner, src)
		if err != nil {
			return err
		}
		n.Bind[prop] = p
	}
	if sc, ok := n.Props["scope"].(map[string]ui.Value); ok {
		for k, v := range sc {
			if s, ok := v.(string); ok {
				p, err := w.SourcePath(owner, s)
				if err != nil {
					return err
				}
				sc[k] = p
			}
		}
	}
	for ev, a := range n.On {
		for k, v := range a.Args {
			if s, ok := v.(string); ok && isSource(s) {
				p, err := w.SourcePath(owner, s)
				if err != nil {
					return err
				}
				a.Args[k] = p
			}
		}
		n.On[ev] = a
	}
	kids := n.Children
	if n.Each != nil {
		kids = append(append([]*ui.Node{}, kids...), n.Each.Body...)
	}
	for _, c := range kids {
		if err := w.ConvertTree(owner, c); err != nil {
			return err
		}
	}
	return nil
}

func isSource(s string) bool {
	for _, p := range []string{"gmcp:", "data:", "var:"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
