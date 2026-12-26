// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/ui/mud3d"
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

// CommandRunner runs an action's command as if the player typed it.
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
	// Warn hears what a package's tree could not do (a list cut short). Nil: nobody.
	Warn func(session string, owner Owner, msg string)
}

type dataRoot struct {
	owner Owner
	v     Value
}

// Trees holds every widget tree. It is loop-owned (docs/design/02-concurrency.md): call it
// only on the loop; followers get immutable Snapshots and Updates.
type Trees struct {
	opt        Options
	trees      map[string]*TreeSnapshot
	ws         map[string]*Workspace
	data       map[string]map[string]*dataRoot // session -> root -> data
	next       int
	subs       map[int]func(Update)
	subN       int
	exprs      map[string]*Expr              // parsed computed bindings, by source
	wsHandlers map[string]func(Event)        // HandleWorkspace
	handlers   map[string]func(Owner, Event) // callback id prefix -> the model that handles it
}

// NewTrees returns an empty model.
func NewTrees(opt Options) *Trees {
	return &Trees{opt: opt, trees: map[string]*TreeSnapshot{}, ws: map[string]*Workspace{},
		data: map[string]map[string]*dataRoot{}, subs: map[int]func(Update){}}
}

// Sink is the event sink scripts' callbacks go to (Options.Events; nil when none).
func (t *Trees) Sink() EventSink { return t.opt.Events }

// Handle sends the callbacks whose id starts with prefix to fn instead of the EventSink: a model
// that renders its own objects as trees (the window model's elements, "el:") hears its own events
// whatever language its subscribers are in. fn nil removes it. Called on the loop.
func (t *Trees) Handle(prefix string, fn func(owner Owner, e Event)) {
	if t.handlers == nil {
		t.handlers = map[string]func(Owner, Event){}
	}
	if fn == nil {
		delete(t.handlers, prefix)
		return
	}
	t.handlers[prefix] = fn
}

// HandleWorkspace gives the events of the workspaces an owner opened in a session to fn instead
// of the EventSink (a script binding that follows its own). A nil fn removes it.
func (t *Trees) HandleWorkspace(session string, owner Owner, fn func(e Event)) {
	k := session + "\x00" + string(owner)
	if fn == nil {
		delete(t.wsHandlers, k)
		return
	}
	if t.wsHandlers == nil {
		t.wsHandlers = map[string]func(Event){}
	}
	t.wsHandlers[k] = fn
}

// Subscribe registers fn for every update, in order, on the loop. It returns a cancel func.
func (t *Trees) Subscribe(fn func(Update)) (cancel func()) {
	t.subN++
	id := t.subN
	t.subs[id] = fn
	return func() { delete(t.subs, id) }
}

func (t *Trees) publish(u Update) {
	for i := range u.Patches {
		stripEach(u.Patches[i].Sub)
	}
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

// RenameSession moves everything of session (its trees, workspaces and data roots) to newName:
// the world was renamed while open. Followers see each of its trees unmounted and mounted again
// under the new name in one update (same tree id, same content), so a head that groups trees by session moves
// them without losing state the tree holds. Trees already under newName are left alone.
func (t *Trees) RenameSession(session, newName string) {
	if session == "" || newName == "" || session == newName {
		return
	}
	if roots, ok := t.data[session]; ok {
		delete(t.data, session)
		dst := t.data[newName]
		if dst == nil {
			dst = map[string]*dataRoot{}
			t.data[newName] = dst
		}
		for k, v := range roots {
			dst[k] = v
		}
	}
	for _, w := range t.ws {
		if w.session == session {
			w.session = newName
			w.spec.Session = newName
		}
	}
	for _, id := range t.sortedIDs() {
		ts := t.trees[id]
		if ts.Session != session {
			continue
		}
		ts.Session = newName
		ts.Seq++
		sc := ts.Surface
		t.publish(Update{Tree: id, Seq: ts.Seq, Patches: []Patch{{Op: OpUnmount, Tree: id},
			{Op: OpMount, Tree: id, Sub: ts.Root.Clone(), Surface: &sc, Owner: ts.Owner, Session: newName}}})
	}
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
				if err := checkBinding(s); err != nil {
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

// SetData publishes a data root ("gmcp", ...) for a session. The first owner to set a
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
// writes changed values into ts.Root and returns the set_prop patches for them. Path bindings
// are evaluated first, then computed ones ("=expr"), so a computed value sees this update's data.
func (t *Trees) rebind(ts *TreeSnapshot, root string) []Patch {
	out := t.expandEach(ts) // lists first: their children are made and bound before the rest
	set := func(n *Node, prop string, v Value) {
		v = fitProp(n.Widget, prop, v)
		old, had := n.Props[prop]
		if (v == nil && !had) || (had && reflect.DeepEqual(old, v)) {
			return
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
	walk(ts.Root, nil, func(n, _ *Node) bool {
		for _, prop := range sortedBinds(n) {
			src := n.Bind[prop]
			if strings.HasPrefix(src, "=") {
				continue
			}
			path, err := ParsePath(src)
			if err != nil || (root != "" && path.Root != root) {
				continue
			}
			set(n, prop, t.evalPath(ts.Session, path))
		}
		return true
	})
	var visit func(n *Node, anc []*Node)
	visit = func(n *Node, anc []*Node) {
		for _, prop := range sortedBinds(n) {
			src := n.Bind[prop]
			if !strings.HasPrefix(src, "=") {
				continue
			}
			e, err := t.expr(src[1:])
			if err != nil {
				continue
			}
			set(n, prop, e.Eval(t.scope(ts.Session, ts.Owner, n, anc)))
		}
		anc = append(anc, n)
		for _, c := range n.Children {
			visit(c, anc)
		}
	}
	visit(ts.Root, nil)
	// a mud3d node's picture follows its other props (and so its bindings, above)
	walk(ts.Root, nil, func(n, _ *Node) bool {
		if n.Widget == "mud3d" {
			var v, scene Value
			if mud3d.IsScene(n.Props) { // a 3D view: models by path, or a list of objects
				sv, name := mud3d.Shared.Scene(string(ts.Owner), n.Props)
				if sv != nil {
					scene, v = sv, name
				}
			} else if name := mud3d.Shared.Picture(string(ts.Owner), n.Props); name != "" {
				v = name
			}
			set(n, "scene", scene)
			set(n, "picture", v)
		}
		return true
	})
	return out
}

func sortedBinds(n *Node) []string {
	props := make([]string, 0, len(n.Bind))
	for prop := range n.Bind {
		props = append(props, prop)
	}
	sort.Strings(props)
	return props
}

func (t *Trees) evalPath(session string, path Path) Value {
	if d, ok := t.data[session][path.Root]; ok {
		v, _ := path.Eval(d.v)
		return v
	}
	return nil
}

const (
	maxCachedExprs = 4096
	maxCachedSrc   = 1024
)

// expr parses (and caches) a computed binding's expression.
func (t *Trees) expr(src string) (*Expr, error) {
	if e, ok := t.exprs[src]; ok {
		return e, nil
	}
	e, err := ParseExpr(src)
	if err != nil {
		return nil, err
	}
	// a list's entries write their values into their expressions: there is no end of new ones
	if t.exprs == nil || len(t.exprs) >= maxCachedExprs {
		t.exprs = map[string]*Expr{}
	}
	if len(src) <= maxCachedSrc {
		t.exprs[src] = e
	}
	return e, nil
}

// scope resolves a computed binding's names: the node's "scope" prop (name -> data path), its own
// props, its "vars" prop, then each ancestor's "vars", nearest first.
func (t *Trees) scope(session string, owner Owner, n *Node, anc []*Node) func(string) (Value, bool) {
	return func(name string) (Value, bool) {
		if sc, ok := n.Props["scope"].(map[string]Value); ok {
			if s, ok := sc[name].(string); ok {
				if p, err := ParsePath(s); err == nil {
					return t.evalPath(session, p), true
				}
				return s, true
			} else if v, ok := sc[name]; ok {
				return v, true
			}
		}
		if v, ok := n.Props[name]; ok {
			return v, true
		}
		if vars, ok := n.Props["vars"].(map[string]Value); ok {
			if v, ok := vars[name]; ok {
				return v, true
			}
		}
		for i := len(anc) - 1; i >= 0; i-- {
			if vars, ok := anc[i].Props["vars"].(map[string]Value); ok {
				if v, ok := vars[name]; ok {
					return v, true
				}
			}
		}
		return t.dataName(session, owner, name)
	}
}

// dataName is an expression's name that is no prop or var: "gmcp" and "var" are the session's
// roots of that name, "data" the tree owner's own (ui/wm DataRoot).
func (t *Trees) dataName(session string, owner Owner, name string) (Value, bool) {
	switch name {
	case "gmcp", "var":
		if d, ok := t.data[session][name]; ok {
			return d.v, true
		}
	case "data":
		for root, d := range t.data[session] {
			if d.owner == owner && strings.HasPrefix(root, "data~") {
				return d.v, true
			}
		}
	}
	return nil, false
}

// checkBinding validates a binding: a data path, or "=" and an expression.
func checkBinding(s string) error {
	if e, ok := strings.CutPrefix(s, "="); ok {
		_, err := ParseExpr(e)
		return err
	}
	_, err := ParsePath(s)
	return err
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
		stripEach(c.Root)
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
		cmd, args := t.expandVerb(ts.Session, a.Command, a.Args)
		if m, ok := nv.(map[string]Value); ok { // a row picked from a list fills the rest ({id})
			for k, v := range m {
				cmd = strings.ReplaceAll(cmd, "{"+k+"}", stripControl(Format(v))) // data never adds a line
			}
		}
		t.opt.Commands.RunCommand(ts.Session, ts.Owner, cmd, args)
	}
	if a.Callback != "" {
		for prefix, fn := range t.handlers {
			if strings.HasPrefix(a.Callback, prefix) {
				fn(ts.Owner, Event{Tree: tree, Node: node, Name: ev, Value: nv, Session: ts.Session, Callback: a.Callback, Args: a.Args})
				return nil
			}
		}
	}
	if a.Callback != "" && t.opt.Events != nil {
		t.opt.Events.Callback(ts.Owner, Event{Tree: tree, Node: node, Name: ev, Value: nv, Session: ts.Session, Callback: a.Callback, Args: a.Args})
	}
	return nil
}

// expandVerb fills a command's {name} placeholders from its args. An arg that is a data path
// ("@data~pkg-ops.target") is read from the session's data at the moment of the press.
func (t *Trees) expandVerb(session, cmd string, args map[string]Value) (string, map[string]Value) {
	if len(args) == 0 {
		return cmd, args
	}
	res := make(map[string]Value, len(args))
	for k, v := range args {
		if s, ok := v.(string); ok && strings.HasPrefix(s, "@") {
			if p, err := ParsePath(s); err == nil {
				v = t.evalPath(session, p)
			}
		}
		res[k] = v
		cmd = strings.ReplaceAll(cmd, "{"+k+"}", stripControl(Format(v))) // data never adds a line
	}
	return cmd, res
}

// TreeInfo reports a tree's owner, session and surface.
func (t *Trees) TreeInfo(tree string) (owner Owner, session string, s Surface, ok bool) {
	ts, ok := t.trees[tree]
	if !ok {
		return "", "", Surface{}, false
	}
	return ts.Owner, ts.Session, ts.Surface, true
}

// NodeCount reports how many nodes a tree has (0 for an unknown tree).
func (t *Trees) NodeCount(tree string) int {
	ts, ok := t.trees[tree]
	if !ok {
		return 0
	}
	n := 0
	walk(ts.Root, nil, func(*Node, *Node) bool { n++; return true })
	return n
}

// Tree returns a copy of one tree.
func (t *Trees) Tree(tree string) (TreeSnapshot, bool) {
	ts, ok := t.trees[tree]
	if !ok {
		return TreeSnapshot{}, false
	}
	c := *ts
	c.Root = ts.Root.Clone()
	return c, true
}

func validateTree(root *Node) error {
	if err := checkIDs(root); err != nil {
		return err
	}
	if countAll(root) > maxTreeNodes {
		return fmt.Errorf("ui: more than %d nodes", maxTreeNodes)
	}
	var err error
	walk(root, nil, func(n, _ *Node) bool {
		if err = validateNode(n); err != nil {
			return false
		}
		if err = validateEach(n); err != nil {
			return false
		}
		for _, prop := range sortedBinds(n) {
			if err = checkBinding(n.Bind[prop]); err != nil {
				err = fmt.Errorf("ui: node %s: binding %s: %w", n.ID, prop, err)
				return false
			}
		}
		return true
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

// Validate checks a tree as Mount does: ids, node count, widgets, props, events and bindings.
func Validate(root *Node) error {
	if root == nil {
		return errors.New("ui: a nil tree")
	}
	return validateTree(root)
}
