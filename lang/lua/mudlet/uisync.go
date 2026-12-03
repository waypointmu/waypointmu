// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/qss"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
	glua "github.com/yuin/gopher-lua"
)

// How Mudlet's windows reach the window manager (docs/design/14 "UI"):
//
//   - The main window's elements (parent "") go into one float window, id "mudlet", that covers
//     the screen without a border: its root is a "layer" whose children sit at their px
//     positions (layout dir "abs"). Its inset prop carries setBorderTop/Right/Bottom/Left.
//   - Each user window is a window of its own, id "mudlet:<name>", docked where openUserWindow
//     asked (right by default) or floating after moveWindow; its root is a layer whose first
//     child is the user window's console, filling it, then its elements.
//   - A scroll box is a "scroll" container holding its elements; buffers are never shown.
//   - Labels are "label" nodes (runs from the HTML, style from the stylesheet and
//     setBackgroundColor, image, callbacks as events), miniconsoles "console" nodes (their last
//     lines as runs), command lines "cmdline", text edits "editor".
//
// After a call that changed anything the trees are rebuilt and compared with what was sent: a
// changed element is replaced, a changed set or order of elements replaces the root.

// maxShownLines is how many of a console's last lines go into its node.
const maxShownLines = 200

type uiSync struct {
	wm    *wm.WM
	trees map[string]string            // WM window id -> ui tree
	last  map[string]map[string]string // WM window id -> node id -> JSON sent
	order map[string][]string          // WM window id -> child ids sent
}

func (m *Layer) uiOwner() ui.Owner {
	if m.opts.UIOwner != "" {
		return m.opts.UIOwner
	}
	return ui.Owner("mudlet:" + m.opts.World)
}

// closeUI closes the windows the layer opened (Close, Reload).
func (m *Layer) closeUI() {
	if m.us.wm != nil {
		for id := range m.us.trees {
			_ = m.us.wm.Op(m.uiOwner(), id, "close", nil)
		}
	}
	m.us = uiSync{}
}

// mainWinID and userWinID name the window-manager windows.
const mainWinID = "mudlet"

func userWinID(name string) string { return "mudlet:" + name }

// SyncUI brings the window manager up to date with Mudlet's windows now (it also runs by itself
// after every call that changed them). Call it on the loop.
func (m *Layer) SyncUI() {
	m.ws.dirty = false
	if m.opts.UI == nil || !m.ok() {
		return
	}
	w := m.opts.UI()
	if w == nil {
		return
	}
	if m.us.wm != w {
		m.us = uiSync{wm: w, trees: map[string]string{}, last: map[string]map[string]string{}, order: map[string][]string{}}
		m.mergeLayoutFile(w) // layout.go
	}
	want := map[string]bool{}
	// the main layer, when anything is on it or borders are set
	root := m.layerNode("", true)
	if len(root.Children) > 0 || m.ws.borders != [4]int{} {
		want[mainWinID] = true
		m.syncWindow(mainWinID, wm.WindowSpec{ID: mainWinID, Surface: wm.Float, At: &wm.Point{X: "0", Y: "0"},
			Size: wm.Size{W: "100%", H: "100%"}, Snap: ptr(false), Role: "layer"}, root)
	}
	var users []*mwin
	for _, uw := range m.ws.wins {
		if uw.kind == kUser && !uw.hidden {
			users = append(users, uw)
		}
	}
	sort.Slice(users, func(i, j int) bool { return users[i].name < users[j].name })
	for _, uw := range users {
		id := userWinID(uw.name)
		want[id] = true
		spec := wm.WindowSpec{ID: id, Title: uw.title, Surface: wm.Dock, Dock: uw.dock, Size: wm.Size{W: px(uw.w), H: px(uw.h)}}
		switch uw.dock {
		case "left", "right":
			spec.Size.H = ""
		case "top", "bottom":
			spec.Size.W = ""
		default:
			spec.Surface, spec.Dock, spec.At = wm.Float, "", &wm.Point{X: px(uw.x), Y: px(uw.y)}
		}
		r := m.layerNode(uw.name, false)
		con := m.nodeOf(uw)
		con.Layout = ui.Layout{X: "0", Y: "0", W: "100%", H: "100%"}
		r.Children = append([]*ui.Node{con}, r.Children...)
		m.syncWindow(id, spec, r)
	}
	m.syncToolbars(want)
	for id := range m.us.trees {
		if !want[id] {
			_ = w.Op(m.uiOwner(), id, "close", nil)
			delete(m.us.trees, id)
			delete(m.us.last, id)
			delete(m.us.order, id)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func px(v int) string { return strconv.Itoa(v) + "px" }

// syncWindow opens the window or patches its tree to root.
func (m *Layer) syncWindow(id string, spec wm.WindowSpec, root *ui.Node) {
	w, owner := m.us.wm, m.uiOwner()
	enc := map[string]string{}
	var order []string
	for _, c := range root.Children {
		b, _ := json.Marshal(c)
		enc[string(c.ID)] = string(b)
		order = append(order, string(c.ID))
	}
	rootProps, _ := json.Marshal(root.Props)
	enc["\x00root"] = string(rootProps)
	tree, open := m.us.trees[id]
	if open {
		if win, err := w.Window(owner, id); err != nil || win.Tree != tree {
			open = false
		} else if win.Spec.Surface != spec.Surface || win.Spec.Dock != spec.Dock || win.Spec.Title != spec.Title ||
			win.Spec.Size != spec.Size || (spec.At != nil && (win.Spec.At == nil || *win.Spec.At != *spec.At)) {
			_ = w.Op(owner, id, "spec", spec)
		}
	}
	if !open {
		win, err := w.OpenWindow(owner, spec, root)
		if err != nil {
			m.r.Logf(lua.LogError, "mudlet", "showing Mudlet's windows: %v", err)
			return
		}
		m.us.trees[id], m.us.last[id], m.us.order[id] = win.Tree, enc, order
		return
	}
	last := m.us.last[id]
	var ps []ui.Patch
	if !slices.Equal(order, m.us.order[id]) {
		ps = append(ps, ui.Patch{Op: ui.OpReplace, Node: root.ID, Sub: root})
	} else {
		if enc["\x00root"] != last["\x00root"] {
			for k, v := range root.Props {
				ps = append(ps, ui.Patch{Op: ui.OpSetProp, Node: root.ID, Prop: k, Value: v})
			}
		}
		for _, c := range root.Children {
			if enc[string(c.ID)] != last[string(c.ID)] {
				ps = append(ps, ui.Patch{Op: ui.OpReplace, Node: c.ID, Sub: c})
			}
		}
	}
	if len(ps) == 0 {
		return
	}
	if err := w.Patch(owner, tree, ps); err != nil {
		m.r.Logf(lua.LogError, "mudlet", "updating Mudlet's windows: %v", err)
		return
	}
	m.us.last[id], m.us.order[id] = enc, order
}

// layerNode is the layer of one parent ("" the main window) with its elements in stacking order.
func (m *Layer) layerNode(parent string, main bool) *ui.Node {
	n := &ui.Node{ID: "layer", Widget: "layer", Layout: ui.Layout{Dir: "abs"}, Props: map[string]ui.Value{}}
	if main {
		b := m.ws.borders
		if b != [4]int{} {
			n.Props["inset"] = map[string]ui.Value{"top": float64(b[0]), "right": float64(b[1]), "bottom": float64(b[2]), "left": float64(b[3])}
			if m.ws.borderCol.A > 0 {
				n.Props["bg"] = m.ws.borderCol.Hex()
			}
		}
	}
	n.Children = m.childNodes(parent)
	return n
}

func (m *Layer) childNodes(parent string) []*ui.Node {
	var kids []*mwin
	for _, w := range m.ws.wins {
		if w.parent == parent && w.kind != kBuffer && w.kind != kUser {
			kids = append(kids, w)
		}
	}
	sort.Slice(kids, func(i, j int) bool {
		if kids[i].z != kids[j].z {
			return kids[i].z < kids[j].z
		}
		return kids[i].name < kids[j].name
	})
	out := make([]*ui.Node, 0, len(kids))
	for _, w := range kids {
		out = append(out, m.nodeOf(w))
	}
	return out
}

// nodeID is a window's node id.
func nodeID(name string) ui.NodeID { return ui.NodeID("w:" + name) }

// nodeOf is one window as a widget node.
func (m *Layer) nodeOf(w *mwin) *ui.Node {
	n := &ui.Node{ID: nodeID(w.name), Props: map[string]ui.Value{},
		Layout: ui.Layout{X: px(w.x), Y: px(w.y), W: px(max(w.w, 0)), H: px(max(w.h, 0)), Hidden: w.hidden}}
	cb := func(ev string) ui.Action { return ui.Action{Callback: w.kind + ":" + w.name + ":" + ev} }
	switch w.kind {
	case kLabel:
		n.Widget = "label"
		st := qss.Style{}
		if w.bg != nil && w.fillBg {
			bg := *w.bg
			st.Bg = &bg
			st.CSS = map[string]string{"background-color": bg.CSS()}
		}
		st = st.Merge(w.parsed.Normal)
		if v := st.Value(); v != nil {
			n.Props["style"] = v
		}
		if w.parsed.Hover != nil {
			if v := st.Merge(*w.parsed.Hover).Value(); v != nil {
				n.Props["hover"] = v
			}
		}
		text := w.rich.Text()
		if text != "" {
			n.Props["text"] = text
			lines := make([]ui.Value, 0, len(w.rich.Lines))
			for _, l := range w.rich.Lines {
				lines = append(lines, qss.RunsValue(l))
			}
			n.Props["runs"] = lines
			n.Props["html"] = w.html
		}
		align, valign := w.rich.Align, st.VAlign
		if align == "" {
			align = st.Align
		}
		if align != "" {
			n.Props["align"] = align
		}
		if valign == "" {
			valign = "middle" // QLabel centres text vertically
		}
		n.Props["valign"] = valign
		if img := w.image; img != "" {
			n.Props["image"] = img
		} else if st.Image != "" {
			n.Props["image"] = st.Image
		}
		if w.tip != "" {
			n.Props["tip"] = w.tip
		}
		if w.accName != "" {
			n.Props["label"] = w.accName
		}
		if w.accRole != "" {
			n.Props["role"] = w.accRole
		} else if w.cbs["click"] != nil && !w.clickthrough {
			n.Props["role"] = "button"
		}
		if w.live == "polite" || w.live == "assertive" {
			n.Props["live"] = w.live
		}
		if w.svgRot != 0 {
			n.Props["imgRotate"] = w.svgRot
		}
		if w.svgShear != [2]float64{} {
			n.Props["imgShear"] = []ui.Value{w.svgShear[0], w.svgShear[1]}
		}
		if w.svgTint != nil {
			n.Props["imgTint"] = w.svgTint.Hex()
		}
		if w.cursor != "" {
			n.Props["cursor"] = w.cursor
		}
		if !w.clickthrough && len(w.cbs) > 0 {
			n.On = map[string]ui.Action{}
			for ev := range w.cbs {
				name := ev
				switch ev {
				case "enter":
					name = "hover"
				}
				n.On[name] = cb(ev)
			}
			if w.cbs["click"] != nil {
				n.Props["click"] = true
			}
		}
	case kMini, kUser:
		n.Widget = "console"
		c := w.con
		from := max(c.base, c.last()-maxShownLines+1)
		to := c.last()
		if c.scroll >= 0 {
			to = min(max(c.scroll, c.base), c.last())
			from = max(c.base, to-maxShownLines+1)
		}
		lines := make([]ui.Value, 0, to-from+1)
		for y := from; y <= to; y++ {
			l := c.line(y)
			if l == nil || l.gagged {
				continue
			}
			if y == c.last() && len(l.cells) == 0 {
				continue // the empty line after a final newline
			}
			lines = append(lines, runsOfCells(l.cells))
		}
		n.Props["lines"] = lines
		n.Props["wrap"] = true
		n.Props["follow"] = c.scroll < 0
		bg := m.consoleBg(w)
		n.Props["bg"] = bg.Hex()
		if w.fontSize > 0 {
			n.Props["size"] = float64(w.fontSize)
		}
		if w.font != "" {
			n.Props["font"] = w.font
		}
		n.Props["scrollbar"] = w.scrollbar
		n.Props["max"] = float64(c.max)
	case kCmdLine:
		n.Widget = "cmdline"
		n.Props["target"] = w.name
		if w.text != "" {
			n.Props["value"] = w.text
		}
		st := qss.Parse(w.cmdSheet).Normal
		if w.cmdBg != nil {
			c := *w.cmdBg
			st.Bg = &c
		}
		if w.cmdFg != nil {
			c := *w.cmdFg
			st.Fg = &c
		}
		if v := st.Value(); v != nil {
			n.Props["style"] = v
		}
		n.Props["enabled"] = w.enabled
		n.On = map[string]ui.Action{"submit": cb("submit")}
	case kTextEdit:
		n.Widget = "editor"
		n.Props["value"] = w.text
		n.Props["readonly"] = w.readOnly
		if w.placeholder != "" {
			n.Props["placeholder"] = w.placeholder
		}
		if v := w.parsed.Normal.Value(); v != nil {
			n.Props["style"] = v
		}
		n.On = map[string]ui.Action{"change": cb("change")}
	case kScroll:
		n.Widget = "scroll"
		n.Layout.Dir = "abs"
		n.Children = m.childNodes(w.name)
	}
	return n
}

// consoleBg is a console's background (setBackgroundColor, Mudlet's black by default).
func (m *Layer) consoleBg(w *mwin) qss.Color {
	if w.bg != nil {
		return *w.bg
	}
	return qss.Color{R: defaultBg[0], G: defaultBg[1], B: defaultBg[2], A: 255}
}

// runsOfCells is a console line as runs (qss.RunsValue's shape), colours resolved to RGB.
func runsOfCells(cells []cell) []ui.Value {
	var runs []qss.Run
	for _, ch := range cells {
		f := ch.f
		fg, bg := rgbOf(f.fg, defaultFg), rgbOf(f.bg, defaultBg)
		if f.reverse {
			fg, bg = bg, fg
		}
		r := qss.Run{Text: string(ch.r), Bold: f.bold, Italic: f.italic, Under: f.underline || f.link != "", Strike: f.strike, Link: f.link}
		if f.fg != nil || f.reverse {
			c := qss.Color{R: fg[0], G: fg[1], B: fg[2], A: 255}
			r.Fg = &c
		}
		if f.bg != nil || f.reverse {
			c := qss.Color{R: bg[0], G: bg[1], B: bg[2], A: 255}
			r.Bg = &c
		}
		if n := len(runs); n > 0 && sameRun(runs[n-1], r) {
			runs[n-1].Text += r.Text
			continue
		}
		runs = append(runs, r)
	}
	return qss.RunsValue(runs)
}

func sameRun(a, b qss.Run) bool {
	eq := func(x, y *qss.Color) bool { return (x == nil && y == nil) || (x != nil && y != nil && *x == *y) }
	return eq(a.Fg, b.Fg) && eq(a.Bg, b.Bg) && a.Bold == b.Bold && a.Italic == b.Italic && a.Under == b.Under &&
		a.Strike == b.Strike && a.Link == b.Link
}

// setLabelText is echo(label, text): the label shows the text as Qt rich text.
func (m *Layer) setLabelText(w *mwin, html string) {
	w.html = html
	w.rich = qss.ParseHTML(html)
	m.markDirty()
}

// UIEvent delivers a widget event from the window manager to the Mudlet window it belongs to
// (the host routes events of the layer's UIOwner here). Label events call the label's callback
// with Mudlet's mouse-event table; a command line's submit runs its action (setCmdLineAction) or
// sends the text as typed input; a text edit's change updates its text. It reports whether the
// event was the layer's. Call it on the loop.
func (m *Layer) UIEvent(e ui.Event) bool {
	if !m.ok() {
		return false
	}
	kind, rest, ok := strings.Cut(e.Callback, ":")
	if !ok {
		return false
	}
	i := strings.LastIndexByte(rest, ':')
	if i < 0 {
		return false
	}
	name, ev := rest[:i], rest[i+1:]
	if kind == "command" {
		world := e.Session
		if world == "" {
			world = m.opts.World
		}
		return m.commandEvent(name, world)
	}
	if kind == "button" {
		world := e.Session
		if world == "" {
			world = m.opts.World
		}
		return m.buttonEvent(name, world)
	}
	w := m.win(name)
	if w == nil || w.kind != kind {
		return false
	}
	world := e.Session
	if world == "" {
		world = m.opts.World
	}
	switch kind {
	case kLabel:
		f := w.cbs[ev]
		if f == nil {
			return true
		}
		_, _ = m.r.Call(lua.CallHandler, nz(w.owner, "mudlet label "+name), world, f, m.mouseEvent(e, ev))
	case kCmdLine:
		text, _ := e.Value.(string)
		if w.action != nil {
			_, _ = m.r.Call(lua.CallHandler, nz(w.owner, "mudlet command line "+name), world, w.action, glua.LString(text))
		} else {
			_ = m.r.Host().Send(world, text)
		}
	case kTextEdit:
		if s, ok := e.Value.(string); ok {
			w.text = s
		}
	}
	m.emit()
	return true
}

// mouseEvent is the table Mudlet passes to label callbacks: x, y, globalX, globalY, button,
// buttons (wheel: angleDeltaX, angleDeltaY).
func (m *Layer) mouseEvent(e ui.Event, ev string) *glua.LTable {
	L := m.L
	t := L.NewTable()
	val, _ := e.Value.(map[string]ui.Value)
	num := func(k string) glua.LNumber {
		if f, ok := val[k].(float64); ok {
			return glua.LNumber(f)
		}
		return 0
	}
	t.RawSetString("x", num("x"))
	t.RawSetString("y", num("y"))
	t.RawSetString("globalX", num("globalX"))
	t.RawSetString("globalY", num("globalY"))
	btn := "LeftButton"
	if b, ok := val["button"].(string); ok && b != "" {
		btn = b
	}
	if ev != "enter" && ev != "leave" && ev != "move" {
		t.RawSetString("button", glua.LString(btn))
		bs := L.NewTable()
		if ev != "release" {
			bs.Append(glua.LString(btn))
		}
		t.RawSetString("buttons", bs)
	}
	if ev == "wheel" {
		t.RawSetString("angleDeltaX", num("angleDeltaX"))
		t.RawSetString("angleDeltaY", num("angleDeltaY"))
	}
	return t
}
