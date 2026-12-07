// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// WorkspaceSpec describes a workspace (docs/design/03-go-client-api.md "Workspaces";
// rendering rules in 04 section 3b). Panes hold ordinary widget-standard nodes.
type WorkspaceSpec struct {
	ID        string
	Title     string
	Session   string
	Menus     []Menu
	Panes     PaneLayout
	StatusBar []StatusSegment
	KeyMap    map[string]string // key -> command, e.g. "Ctrl+S" -> "save"
}

// Menu is one top-level menu; "&" in Label marks the mnemonic.
type Menu struct {
	Label string
	Items []MenuItem
}

// MenuItem is one menu entry.
type MenuItem struct {
	Label   string
	Cmd     string
	Key     string
	Enabled *bool
	Sep     bool
}

// PaneLayout is a pane (leaf: ID and Node) or a split (Dir, Sizes, Children).
type PaneLayout struct {
	ID       string
	Node     *Node
	Dir      string   // "row" | "col"
	Sizes    []string // "26c", "1fr", "30%"
	Children []PaneLayout
}

// StatusSegment is one part of the status bar.
type StatusSegment struct {
	ID, Text string
	Align    string
	Tone     string
}

// DialogSpec is a modal dialog: Body is a form of input, select, toggle and list widgets.
type DialogSpec struct {
	Title   string
	Body    *Node
	Buttons []string // first is default, last is cancel
}

// Workspace is one open workspace. It is loop-owned.
type Workspace struct {
	t       *Trees
	tree    string
	owner   Owner
	session string
	spec    WorkspaceSpec
	enabled map[string]bool // explicit Enable calls; otherwise the spec's flag decides
	focus   string
	dialogs map[NodeID]func(button string, values map[string]Value)
	dlgN    int
	closed  bool
}

// Node ids the workspace uses for its own parts.
const (
	wsRoot      NodeID = "ws"
	wsMenubar   NodeID = "ws.menubar"
	wsPanes     NodeID = "ws.panes"
	wsStatusbar NodeID = "ws.statusbar"
)

func paneID(id string) NodeID { return NodeID("pane:" + id) }

// OpenWorkspace mounts a workspace surface. It fails with ErrUnsupported when no head is
// attached to the session (headless).
func (t *Trees) OpenWorkspace(owner Owner, session string, spec WorkspaceSpec) (*Workspace, error) {
	if spec.ID == "" {
		return nil, errors.New("ui: workspace needs an id")
	}
	if t.opt.HasHead != nil && !t.opt.HasHead(session) {
		return nil, ErrUnsupported
	}
	w := &Workspace{t: t, owner: owner, session: session, spec: spec, enabled: map[string]bool{}, dialogs: map[NodeID]func(string, map[string]Value){}}
	panes, err := buildPanes(spec.Panes, true)
	if err != nil {
		return nil, err
	}
	keymap := map[string]Value{}
	for k, c := range spec.KeyMap {
		keymap[k] = c
	}
	root := &Node{ID: wsRoot, Widget: "workspace", Props: map[string]Value{"title": spec.Title, "id": spec.ID, "keymap": keymap},
		Layout: Layout{Dir: "col"},
		Children: []*Node{
			{ID: wsMenubar, Widget: "menubar", Props: map[string]Value{"menus": w.menusValue()}, Layout: Layout{H: "1c"}},
			panes,
			{ID: wsStatusbar, Widget: "statusbar", Props: map[string]Value{"segments": statusValue(spec.StatusBar)}, Layout: Layout{H: "1c"}},
		}}
	tree, err := t.Mount(owner, session, Surface{Kind: "workspace", Title: spec.Title}, root)
	if err != nil {
		return nil, err
	}
	w.tree = tree
	t.ws[tree] = w
	return w, nil
}

// Tree is the workspace's tree id.
func (w *Workspace) Tree() string { return w.tree }

func buildPanes(p PaneLayout, top bool) (*Node, error) {
	id := wsPanes
	if !top {
		id = NodeID("split:" + p.ID)
	}
	if len(p.Children) == 0 {
		if p.ID == "" {
			return nil, errors.New("ui: a workspace pane needs an id")
		}
		n := &Node{ID: paneID(p.ID), Widget: "box", Props: map[string]Value{"title": p.ID}}
		if p.Node != nil {
			n.Children = []*Node{p.Node}
		}
		if top {
			return &Node{ID: id, Widget: "col", Children: []*Node{n}}, nil
		}
		return n, nil
	}
	dir := p.Dir
	if dir == "" {
		dir = "row"
	}
	if !top && p.ID == "" {
		return nil, errors.New("ui: a workspace split needs an id")
	}
	n := &Node{ID: id, Widget: dir, Layout: Layout{Dir: dir}}
	for i, c := range p.Children {
		cn, err := buildPanes(c, false)
		if err != nil {
			return nil, err
		}
		if i < len(p.Sizes) {
			if dir == "row" {
				cn.Layout.W = p.Sizes[i]
			} else {
				cn.Layout.H = p.Sizes[i]
			}
		}
		n.Children = append(n.Children, cn)
	}
	return n, nil
}

func (w *Workspace) menusValue() []Value {
	out := []Value{}
	for _, m := range w.spec.Menus {
		items := []Value{}
		for _, it := range m.Items {
			en := w.isEnabled(it.Cmd)
			items = append(items, map[string]Value{"label": it.Label, "cmd": it.Cmd, "key": it.Key, "enabled": en, "sep": it.Sep})
		}
		out = append(out, map[string]Value{"label": m.Label, "items": items})
	}
	return out
}

func statusValue(segs []StatusSegment) []Value {
	out := []Value{}
	for _, s := range segs {
		out = append(out, map[string]Value{"id": s.ID, "text": s.Text, "align": s.Align, "tone": s.Tone})
	}
	return out
}

func (w *Workspace) apply(ps ...Patch) error {
	if w.closed {
		return errors.New("ui: workspace is closed")
	}
	return w.t.Apply(w.tree, ps)
}

// SetPane replaces a pane's content.
func (w *Workspace) SetPane(id string, n *Node) error {
	ts := w.t.trees[w.tree]
	p, _ := find(ts.Root, paneID(id))
	if p == nil {
		return fmt.Errorf("ui: workspace has no pane %q", id)
	}
	if len(p.Children) > 0 {
		return w.apply(Patch{Op: OpReplace, Node: p.Children[0].ID, Sub: n})
	}
	return w.apply(Patch{Op: OpInsert, Node: p.ID, Index: -1, Sub: n})
}

// Patch applies patches to nodes inside one pane only.
func (w *Workspace) Patch(id string, ps []Patch) error {
	ts := w.t.trees[w.tree]
	p, _ := find(ts.Root, paneID(id))
	if p == nil {
		return fmt.Errorf("ui: workspace has no pane %q", id)
	}
	for _, x := range ps {
		if n, _ := find(p, x.Node); n == nil || n == p {
			return fmt.Errorf("ui: node %q is not inside pane %q", x.Node, id)
		}
	}
	return w.apply(ps...)
}

// SetMenus replaces the menus.
func (w *Workspace) SetMenus(m []Menu) error {
	w.spec.Menus = m
	return w.apply(Patch{Op: OpSetProp, Node: wsMenubar, Prop: "menus", Value: w.menusValue()})
}

// isEnabled: an explicit Enable call wins; otherwise a menu item's own flag; otherwise yes.
func (w *Workspace) isEnabled(cmd string) bool {
	if on, ok := w.enabled[cmd]; ok {
		return on
	}
	for _, m := range w.spec.Menus {
		for _, it := range m.Items {
			if it.Cmd == cmd && it.Enabled != nil && !*it.Enabled {
				return false
			}
		}
	}
	return true
}

// Enable enables or disables every menu item with command cmd.
func (w *Workspace) Enable(cmd string, on bool) error {
	w.enabled[cmd] = on
	return w.apply(Patch{Op: OpSetProp, Node: wsMenubar, Prop: "menus", Value: w.menusValue()})
}

// SetStatus sets the text of a status segment.
func (w *Workspace) SetStatus(id, text string) error {
	found := false
	for i := range w.spec.StatusBar {
		if w.spec.StatusBar[i].ID == id {
			w.spec.StatusBar[i].Text, found = text, true
		}
	}
	if !found {
		w.spec.StatusBar = append(w.spec.StatusBar, StatusSegment{ID: id, Text: text})
	}
	return w.apply(Patch{Op: OpSetProp, Node: wsStatusbar, Prop: "segments", Value: statusValue(w.spec.StatusBar)})
}

// SetTitle sets the workspace title.
func (w *Workspace) SetTitle(text string) error {
	w.spec.Title = text
	return w.apply(Patch{Op: OpSetProp, Node: wsRoot, Prop: "title", Value: text})
}

// Focus moves focus to a pane.
func (w *Workspace) Focus(pane string) error {
	if n, _ := find(w.t.trees[w.tree].Root, paneID(pane)); n == nil {
		return fmt.Errorf("ui: workspace has no pane %q", pane)
	}
	w.focus = pane
	return w.apply(Patch{Op: OpSetProp, Node: wsRoot, Prop: "focus", Value: pane})
}

// Dialog opens a modal dialog; done gets the button pressed and the form's values.
func (w *Workspace) Dialog(spec DialogSpec, done func(button string, values map[string]Value)) error {
	w.dlgN++
	id := NodeID("dlg:" + strconv.Itoa(w.dlgN))
	btns := []Value{}
	for _, b := range spec.Buttons {
		btns = append(btns, b)
	}
	d := &Node{ID: id, Widget: "dialog", Props: map[string]Value{"title": spec.Title, "buttons": btns}}
	if spec.Body != nil {
		d.Children = []*Node{spec.Body}
	}
	if err := w.apply(Patch{Op: OpInsert, Node: wsRoot, Index: -1, Sub: d}); err != nil {
		return err
	}
	w.dialogs[id] = done
	return nil
}

// Prompt asks for one line of text.
func (w *Workspace) Prompt(label, def string, done func(value string, ok bool)) error {
	w.dlgN++
	body := &Node{ID: NodeID("dlg-input:" + strconv.Itoa(w.dlgN)), Widget: "input", Props: map[string]Value{"label": label, "value": def}}
	return w.Dialog(DialogSpec{Title: label, Body: body, Buttons: []string{"OK", "Cancel"}}, func(b string, v map[string]Value) {
		s, _ := v["value"].(string)
		done(s, b == "OK")
	})
}

// Confirm asks yes or no.
func (w *Workspace) Confirm(text string, done func(ok bool)) error {
	w.dlgN++
	body := &Node{ID: NodeID("dlg-text:" + strconv.Itoa(w.dlgN)), Widget: "text", Props: map[string]Value{"value": text}}
	return w.Dialog(DialogSpec{Title: text, Body: body, Buttons: []string{"OK", "Cancel"}}, func(b string, _ map[string]Value) { done(b == "OK") })
}

// Pick asks for one item from a list.
func (w *Workspace) Pick(title string, items []string, done func(index int, ok bool)) error {
	w.dlgN++
	rows := []Value{}
	for _, it := range items {
		rows = append(rows, it)
	}
	body := &Node{ID: NodeID("dlg-list:" + strconv.Itoa(w.dlgN)), Widget: "list", Props: map[string]Value{"rows": rows, "selectable": true}}
	return w.Dialog(DialogSpec{Title: title, Body: body, Buttons: []string{"OK", "Cancel"}}, func(b string, v map[string]Value) {
		i, ok := v["index"].(float64)
		done(int(i), b == "OK" && ok)
	})
}

// Close unmounts the workspace and tells the owner.
func (w *Workspace) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	err := w.t.Unmount(w.tree)
	w.event("workspace.closed", nil)
	return err
}

func (w *Workspace) event(name string, v Value) {
	e := Event{Tree: w.tree, Node: wsRoot, Name: name, Value: v, Session: w.session}
	if fn := w.t.wsHandlers[w.session+"\x00"+string(w.owner)]; fn != nil {
		fn(e)
		return
	}
	if w.t.opt.Events != nil {
		w.t.opt.Events.Callback(w.owner, e)
	}
}

// handle takes the workspace's own tool events. It reports whether the event was consumed.
func (w *Workspace) handle(n *Node, ev string, v Value) bool {
	switch {
	case n.ID == wsMenubar && ev == "command":
		cmd, _ := v.(string)
		if cmd == "" || !w.isEnabled(cmd) {
			return true
		}
		w.event("workspace.command", cmd)
		return true
	case n.ID == wsRoot && ev == "key":
		key, _ := v.(string)
		if cmd, ok := w.spec.KeyMap[key]; ok && w.isEnabled(cmd) {
			w.event("workspace.command", cmd)
		} else {
			w.event("workspace.key", key)
		}
		return true
	case n.ID == wsRoot && ev == "resize":
		w.event("workspace.resize", v)
		return true
	case strings.HasPrefix(string(n.ID), "dlg:") && ev == "done":
		done := w.dialogs[n.ID]
		delete(w.dialogs, n.ID)
		m, _ := v.(map[string]Value)
		button, _ := m["button"].(string)
		values, _ := m["values"].(map[string]Value)
		_ = w.apply(Patch{Op: OpRemove, Node: n.ID})
		if done != nil {
			done(button, values)
		}
		return true
	}
	if ev == "change" && w.inPane(n.ID) {
		w.event("workspace.change", map[string]Value{"node": string(n.ID), "value": v})
		return false // the node's own action still runs
	}
	return false
}

func (w *Workspace) inPane(id NodeID) bool {
	p, _ := find(w.t.trees[w.tree].Root, wsPanes)
	n, _ := find(p, id)
	return n != nil
}
