// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
)

// Errors.
var (
	ErrNoTree      = errors.New("ui: no such tree")
	ErrNotOwner    = errors.New("ui: data root belongs to another owner")
	ErrUnsupported = errors.New("ui: unsupported: no head is attached to draw it")
)

// Event is an event from a head (click, change, key, focus...) after routing, or a
// workspace event (workspace.command, workspace.key, workspace.closed).
type Event struct {
	Tree     string
	Node     NodeID
	Name     string
	Value    Value
	Session  string
	Callback string // the action's callback id; empty for workspace events
	Args     map[string]Value
}

// EventSink receives events for script callbacks. The engine implements it by handing the
// event to the owner's language binding. It is called on the loop.
type EventSink interface {
	Callback(owner Owner, e Event)
}

// CommandRunner runs an action's command as if the player typed it (CMCP's rule).
type CommandRunner interface {
	RunCommand(session string, owner Owner, command string, args map[string]Value)
}

// Options configures Trees.
type Options struct {
	Events   EventSink
	Commands CommandRunner
	// HasHead reports whether a head is attached that can draw a session's workspaces.
	// Nil means yes.
	HasHead func(session string) bool
}

type dataRoot struct {
	owner Owner
	v     Value
}

// Trees holds every widget tree. It is loop-owned (docs/design/02-concurrency.md): call it
// only on the loop; followers get immutable Snapshots and Updates.
type Trees struct {
	opt   Options
	trees map[string]*TreeSnapshot
	ws    map[string]*Workspace
	data  map[string]map[string]*dataRoot // session -> root -> data
	next  int
	subs  map[int]func(Update)
	subN  int
}

// NewTrees returns an empty model.
func NewTrees(opt Options) *Trees {
	return &Trees{opt: opt, trees: map[string]*TreeSnapshot{}, ws: map[string]*Workspace{},
		data: map[string]map[string]*dataRoot{}, subs: map[int]func(Update){}}
}

// Subscribe registers fn for every update, in order, on the loop. It returns a cancel func.
func (t *Trees) Subscribe(fn func(Update)) (cancel func()) {
	t.subN++
	id := t.subN
	t.subs[id] = fn
	return func() { delete(t.subs, id) }
}

func (t *Trees) publish(u Update) {
	ids := make([]int, 0, len(t.subs))
	for id := range t.subs {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		t.subs[id](u)
	}
}

// Mount adds a tree for owner in session on surface s. Every node needs a unique id.
func (t *Trees) Mount(owner Owner, session string, s Surface, root *Node) (string, error) {
	if root == nil {
		return "", errors.New("ui: mount of a nil tree")
	}
	r, err := normNode(root)
	if err != nil {
		return "", err
	}
	if err := validateTree(r); err != nil {
		return "", err
	}
	t.next++
	id := "t" + strconv.Itoa(t.next)
	ts := &TreeSnapshot{ID: id, Owner: owner, Session: session, Surface: s, Root: r}
	t.rebind(ts, "") // bound props start with the current data
	t.trees[id] = ts
	ts.Seq = 1
	sc := s
	t.publish(Update{Tree: id, Seq: 1, Patches: []Patch{{Op: OpMount, Tree: id, Sub: ts.Root.Clone(), Surface: &sc, Owner: owner, Session: session}}})
	return id, nil
}

// Unmount removes a tree.
func (t *Trees) Unmount(tree string) error {
	ts, ok := t.trees[tree]
	if !ok {
		return ErrNoTree
	}
	delete(t.trees, tree)
	delete(t.ws, tree)
	ts.Seq++
	t.publish(Update{Tree: tree, Seq: ts.Seq, Patches: []Patch{{Op: OpUnmount, Tree: tree}}})
	return nil
}

// Apply applies patches to a tree atomically: all of them, or none if any fails or the
// result breaks the catalogue. Bound props affected by the patches are re-evaluated and
// their new values follow in the same update.
func (t *Trees) Apply(tree string, ps []Patch) error {
	ts, ok := t.trees[tree]
	if !ok {
		return ErrNoTree
	}
	root := ts.Root.Clone()
	out := make([]Patch, 0, len(ps))
	for _, p := range ps {
		if p.Op == OpMount || p.Op == OpUnmount {
			return fmt.Errorf("ui: %s is not a patch op; use Mount or Unmount", p.Op)
		}
		p.Tree = tree
		v, err := normValue(p.Value)
		if err != nil {
			return err
		}
		p.Value = v
		if p.Sub != nil {
			if p.Sub, err = normNode(p.Sub); err != nil {
				return err
			}
		}
		if p.Op == OpBind {
			if s, _ := p.Value.(string); s != "" {
				if _, err := ParsePath(s); err != nil {
					return err
				}
			}
		}
		if root, err = applyPatch(root, p); err != nil {
			return err
		}
		out = append(out, p)
	}
	if err := validateTree(root); err != nil {
		return err
	}
	work := *ts
	work.Root = root
	out = append(out, t.rebind(&work, "")...)
	ts.Root = root
	ts.Seq++
	t.publish(Update{Tree: tree, Seq: ts.Seq, Patches: clonePatches(out)})
	return nil
}

// Bind binds a node's prop to a data path; the prop follows the data from now on.
func (t *Trees) Bind(tree string, node NodeID, prop, path string) error {
	return t.Apply(tree, []Patch{{Op: OpBind, Node: node, Prop: prop, Value: path}})
}

// SetData publishes a data root ("gmcp", "cmcp", ...) for a session. The first owner to set a
// root owns it; others get ErrNotOwner. Every bound prop under that root is re-evaluated,
// with no script call, and changed values go out as set_prop patches.
func (t *Trees) SetData(owner Owner, session, root string, v Value) error {
	nv, err := normValue(v)
	if err != nil {
		return err
	}
	roots := t.data[session]
	if roots == nil {
		roots = map[string]*dataRoot{}
		t.data[session] = roots
	}
	if d, ok := roots[root]; ok && d.owner != owner {
		return ErrNotOwner
	}
	roots[root] = &dataRoot{owner: owner, v: nv}
	for _, id := range t.sortedIDs() {
		ts := t.trees[id]
		if ts.Session != session {
			continue
		}
		if ps := t.rebind(ts, root); len(ps) > 0 {
			ts.Seq++
			t.publish(Update{Tree: id, Seq: ts.Seq, Patches: clonePatches(ps)})
		}
	}
	return nil
}

// Data returns a copy of a session's data root.
func (t *Trees) Data(session, root string) (Value, bool) {
	d, ok := t.data[session][root]
	if !ok {
		return nil, false
	}
	return cloneValue(d.v), true
}

// rebind evaluates the bound props of ts (only those under root, or all when root is ""),
// writes changed values into ts.Root and returns the set_prop patches for them.
func (t *Trees) rebind(ts *TreeSnapshot, root string) []Patch {
	var out []Patch
	walk(ts.Root, nil, func(n, _ *Node) bool {
		props := make([]string, 0, len(n.Bind))
		for prop := range n.Bind {
			props = append(props, prop)
		}
		sort.Strings(props)
		for _, prop := range props {
			path, err := ParsePath(n.Bind[prop])
			if err != nil || (root != "" && path.Root != root) {
				continue
			}
			var v Value
			if d, ok := t.data[ts.Session][path.Root]; ok {
				v, _ = path.Eval(d.v)
			}
			old, had := n.Props[prop]
			if (v == nil && !had) || (had && reflect.DeepEqual(old, v)) {
				continue
			}
			if v == nil {
				delete(n.Props, prop)
			} else {
				if n.Props == nil {
					n.Props = map[string]Value{}
				}
				n.Props[prop] = cloneValue(v)
			}
			out = append(out, Patch{Op: OpSetProp, Tree: ts.ID, Node: n.ID, Prop: prop, Value: cloneValue(v)})
		}
		return true
	})
	return out
}

// Snapshot returns an immutable copy of a session's trees ("" = every session).
func (t *Trees) Snapshot(session string) Snapshot {
	var s Snapshot
	for _, id := range t.sortedIDs() {
		ts := t.trees[id]
		if session != "" && ts.Session != session {
			continue
		}
		c := *ts
		c.Root = ts.Root.Clone()
		s.Trees = append(s.Trees, c)
	}
	return s
}

func (t *Trees) sortedIDs() []string {
	ids := make([]string, 0, len(t.trees))
	for id := range t.trees {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, _ := strconv.Atoi(ids[i][1:])
		b, _ := strconv.Atoi(ids[j][1:])
		return a < b
	})
	return ids
}

// Emit routes an event from a head to the node's action. Only events the widget declares
// are accepted, so a head cannot invent one. A command action runs as typed input; a
// callback goes to the tree owner's EventSink. Workspaces handle their own tool events.
func (t *Trees) Emit(tree string, node NodeID, ev string, v Value) error {
	ts, ok := t.trees[tree]
	if !ok {
		return ErrNoTree
	}
	n, _ := find(ts.Root, node)
	if n == nil {
		return fmt.Errorf("ui: tree %s: no node %q", tree, node)
	}
	w, _ := Lookup(n.Widget)
	if !w.AcceptsEvent(ev) {
		return fmt.Errorf("ui: widget %q has no event %q", n.Widget, ev)
	}
	nv, err := normValue(v)
	if err != nil {
		return err
	}
	if ws := t.ws[tree]; ws != nil && ws.handle(n, ev, nv) {
		return nil
	}
	a, ok := n.On[ev]
	if !ok {
		return nil
	}
	if a.Command != "" && t.opt.Commands != nil {
		t.opt.Commands.RunCommand(ts.Session, ts.Owner, a.Command, a.Args)
	}
	if a.Callback != "" && t.opt.Events != nil {
		t.opt.Events.Callback(ts.Owner, Event{Tree: tree, Node: node, Name: ev, Value: nv, Session: ts.Session, Callback: a.Callback, Args: a.Args})
	}
	return nil
}

func validateTree(root *Node) error {
	if err := checkIDs(root); err != nil {
		return err
	}
	var err error
	walk(root, nil, func(n, _ *Node) bool {
		err = validateNode(n)
		return err == nil
	})
	return err
}

// normNode returns a deep copy of n with every value in its JSON shape.
func normNode(n *Node) (*Node, error) {
	c := n.Clone()
	var err error
	walk(c, nil, func(x, _ *Node) bool {
		for k, v := range x.Props {
			if x.Props[k], err = normValue(v); err != nil {
				return false
			}
		}
		for k, a := range x.On {
			if a.Args != nil {
				var nv Value
				if nv, err = normValue(a.Args); err != nil {
					return false
				}
				a.Args = nv.(map[string]Value)
				x.On[k] = a
			}
		}
		return true
	})
	return c, err
}

func clonePatches(ps []Patch) []Patch {
	out := make([]Patch, len(ps))
	for i, p := range ps {
		p.Value = cloneValue(p.Value)
		p.Sub = p.Sub.Clone()
		if p.Layout != nil {
			l := cloneLayout(*p.Layout)
			p.Layout = &l
		}
		out[i] = p
	}
	return out
}
