// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"errors"
	"fmt"
	"sort"
)

// PatchOp is one kind of tree change. The names are the JSON wire form and are stable:
// heads and renderers follow a tree as a snapshot plus ordered patches (docs/design/05-forwarding.md).
type PatchOp string

const (
	OpMount     PatchOp = "mount"      // a new tree: Sub is the root, with Surface, Owner, Session
	OpUnmount   PatchOp = "unmount"    // the tree is gone
	OpReplace   PatchOp = "replace"    // Node is replaced by Sub
	OpSetProp   PatchOp = "set_prop"   // Node's Prop becomes Value (nil removes it)
	OpMergeProp PatchOp = "merge_prop" // Node's list Prop changes by entry id: Value is {set, remove}
	OpSetLayout PatchOp = "set_layout" // Node's layout becomes Layout
	OpInsert    PatchOp = "insert"     // Sub becomes a child of Node at Index (-1 or past the end appends)
	OpRemove    PatchOp = "remove"     // Node and its subtree are removed
	OpBind      PatchOp = "bind"       // Node's Prop is bound to the data path in Value ("" or nil unbinds)
)

// Patch is one change to one tree.
type Patch struct {
	Op      PatchOp  `json:"op"`
	Tree    string   `json:"tree"`
	Node    NodeID   `json:"node,omitempty"`
	Prop    string   `json:"prop,omitempty"`
	Value   Value    `json:"value,omitempty"`
	Sub     *Node    `json:"sub,omitempty"`
	Index   int      `json:"index,omitempty"`
	Layout  *Layout  `json:"layout,omitempty"`
	Surface *Surface `json:"surface,omitempty"`
	Owner   Owner    `json:"owner,omitempty"`
	Session string   `json:"session,omitempty"`
}

// Update is one ordered batch of patches for one tree. Seq increases by one per update
// of that tree, so a follower can tell when it missed one and must ask for a snapshot.
type Update struct {
	Tree    string  `json:"tree"`
	Seq     uint64  `json:"seq"`
	Patches []Patch `json:"patches"`
}

// TreeSnapshot is one tree as of Seq.
type TreeSnapshot struct {
	ID      string  `json:"id"`
	Owner   Owner   `json:"owner"`
	Session string  `json:"session"`
	Surface Surface `json:"surface"`
	Seq     uint64  `json:"seq"`
	Root    *Node   `json:"root"`
}

// Snapshot is an immutable copy of trees for renderers and heads. Nothing in it is shared
// with the loop-owned model, so it may be read on any goroutine.
type Snapshot struct {
	Trees []TreeSnapshot `json:"trees"`
}

// ErrSeq is returned when an update does not follow the snapshot's sequence for its tree.
var ErrSeq = errors.New("ui: update out of sequence; take a new snapshot")

// Tree returns the snapshot of one tree.
func (s Snapshot) Tree(id string) (TreeSnapshot, bool) {
	for _, t := range s.Trees {
		if t.ID == id {
			return t, true
		}
	}
	return TreeSnapshot{}, false
}

// Clone returns a deep copy.
func (s Snapshot) Clone() Snapshot {
	out := Snapshot{Trees: make([]TreeSnapshot, len(s.Trees))}
	for i, t := range s.Trees {
		t.Root = t.Root.Clone()
		out.Trees[i] = t
	}
	return out
}

// Apply returns the snapshot with u applied: what a follower (a head, a renderer) does
// with each update it receives. Applying every update in order to a snapshot gives the
// model's next snapshot.
func (s Snapshot) Apply(u Update) (Snapshot, error) {
	out := s.Clone()
	idx := -1
	for i, t := range out.Trees {
		if t.ID == u.Tree {
			idx = i
		}
	}
	var cur *TreeSnapshot
	if idx >= 0 {
		cur = &out.Trees[idx]
		if u.Seq != cur.Seq+1 {
			return s, ErrSeq
		}
	} else if u.Seq != 1 {
		return s, ErrSeq
	}
	for _, p := range u.Patches {
		switch p.Op {
		case OpMount:
			if cur != nil {
				return s, fmt.Errorf("ui: tree %s already mounted", u.Tree)
			}
			if p.Surface == nil {
				return s, fmt.Errorf("ui: mount of %s has no surface", u.Tree)
			}
			out.Trees = append(out.Trees, TreeSnapshot{ID: u.Tree, Owner: p.Owner, Session: p.Session, Surface: *p.Surface, Root: p.Sub.Clone()})
			idx = len(out.Trees) - 1
			cur = &out.Trees[idx]
		case OpUnmount:
			if cur == nil {
				return s, fmt.Errorf("ui: tree %s not mounted", u.Tree)
			}
			out.Trees = append(out.Trees[:idx], out.Trees[idx+1:]...)
			cur, idx = nil, -1
		default:
			if cur == nil {
				return s, fmt.Errorf("ui: tree %s not mounted", u.Tree)
			}
			root, err := applyPatch(cur.Root, p)
			if err != nil {
				return s, err
			}
			cur.Root = root
		}
	}
	if cur != nil {
		cur.Seq = u.Seq
	}
	sort.Slice(out.Trees, func(i, j int) bool { return out.Trees[i].ID < out.Trees[j].ID })
	return out, nil
}

// find returns the node with id and its parent (nil for the root).
func find(root *Node, id NodeID) (n, parent *Node) {
	walk(root, nil, func(x, par *Node) bool {
		if x.ID == id {
			n, parent = x, par
			return false
		}
		return true
	})
	return n, parent
}

// applyPatch applies one in-tree patch to root (mutating it) and returns the new root.
func applyPatch(root *Node, p Patch) (*Node, error) {
	n, parent := find(root, p.Node)
	if n == nil {
		return root, fmt.Errorf("ui: tree %s: no node %q", p.Tree, p.Node)
	}
	switch p.Op {
	case OpSetProp:
		if p.Value == nil {
			delete(n.Props, p.Prop)
			return root, nil
		}
		if n.Props == nil {
			n.Props = map[string]Value{}
		}
		n.Props[p.Prop] = cloneValue(p.Value)
	case OpMergeProp:
		v, err := mergeKeyed(n.Props[p.Prop], p.Value)
		if err != nil {
			return root, err
		}
		if n.Props == nil {
			n.Props = map[string]Value{}
		}
		n.Props[p.Prop] = v
	case OpSetLayout:
		if p.Layout == nil {
			return root, fmt.Errorf("ui: set_layout on %s without a layout", p.Node)
		}
		n.Layout = cloneLayout(*p.Layout)
	case OpBind:
		path, _ := p.Value.(string)
		if path == "" {
			delete(n.Bind, p.Prop)
			return root, nil
		}
		if n.Bind == nil {
			n.Bind = map[string]string{}
		}
		n.Bind[p.Prop] = path
	case OpInsert:
		if p.Sub == nil {
			return root, fmt.Errorf("ui: insert under %s without a node", p.Node)
		}
		sub := p.Sub.Clone()
		if p.Index < 0 || p.Index >= len(n.Children) {
			n.Children = append(n.Children, sub)
		} else {
			n.Children = append(n.Children[:p.Index], append([]*Node{sub}, n.Children[p.Index:]...)...)
		}
	case OpRemove:
		if parent == nil {
			return root, fmt.Errorf("ui: remove of the root %s; unmount the tree instead", p.Node)
		}
		for i, c := range parent.Children {
			if c == n {
				parent.Children = append(parent.Children[:i], parent.Children[i+1:]...)
				break
			}
		}
	case OpReplace:
		if p.Sub == nil {
			return root, fmt.Errorf("ui: replace of %s without a node", p.Node)
		}
		sub := p.Sub.Clone()
		if parent == nil {
			return sub, nil
		}
		for i, c := range parent.Children {
			if c == n {
				parent.Children[i] = sub
			}
		}
	default:
		return root, fmt.Errorf("ui: unknown patch op %q", p.Op)
	}
	return root, nil
}

// checkIDs reports a duplicate or empty node id.
func checkIDs(root *Node) error {
	seen := map[NodeID]bool{}
	var err error
	walk(root, nil, func(n, _ *Node) bool {
		if n.ID == "" {
			err = fmt.Errorf("ui: node without an id (widget %q)", n.Widget)
			return false
		}
		if seen[n.ID] {
			err = fmt.Errorf("ui: duplicate node id %q", n.ID)
			return false
		}
		seen[n.ID] = true
		return true
	})
	return err
}
