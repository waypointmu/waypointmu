// SPDX-License-Identifier: GPL-3.0-or-later

// Package dom is the small element tree behind the script global "dom" (abi/dom.go): a script
// builds and changes a tree with the browser's names, and Compile turns it, with the CSS of its
// <style> elements and style attributes, into the client's component tree. Nothing of the markup
// is run or fetched, and nothing is laid out or measured.
//
// A Doc is not safe for concurrent use: it belongs to one script, on the engine loop.
package dom

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/waypointmu/waypointmu/ui"
)

// The limits of one document. The tree is built outside the script's memory limit.
const (
	MaxMarkup  = 512 * 1024      // one markup text, as html.parse
	MaxDepth   = 128             // as html.parse
	MaxNodes   = 20_000          // elements and texts, detached ones included
	MaxBytes   = 2 * 1024 * 1024 // text and attribute bytes held
	maxName    = 128
	maxNotes   = 100
	textTag    = "#text"
	fragTag    = "#fragment"
	bodyTag    = "body"
	documentID = 0
)

type attr struct{ name, val string }

type node struct {
	id     int
	tag    string
	text   string
	attrs  []attr
	kids   []*node
	parent *node
	listen map[string]bool
	follow bool   // scrolled to its end: compiles to a scroll that follows
	at     uint64 // when it was last detached
}

// Doc is one document.
type Doc struct {
	nodes map[int]*node
	next  int
	body  *node
	bytes int
	clock uint64
	// detached subtree roots, which are dropped oldest first when the document is full
	loose map[int]*node
	freed []int   // ids dropped since the script was last told
	pins  []*node // what the call in hand holds: never dropped under it
	// version changes with every mutation
	version  uint64
	listen   map[string]bool // the document's own listeners
	callback string          // the script's event dispatcher, for Compile
	docKey   int
	vars     map[string]string
	extraCSS string
	sheet    *stylesheet
	sheetAt  uint64
	notes    map[string]bool
	last     *ui.Node
	lastAt   uint64
}

// Options are dom.create's.
type Options struct {
	CSS  string            // one more style sheet, before the markup's own
	Vars map[string]string // custom properties the page is given ({"--accent": "#fff"})
}

// New reads markup into a document. key names the document in the events of its compiled tree.
func New(key int, markup string, o Options) (*Doc, error) {
	d := &Doc{nodes: map[int]*node{}, loose: map[int]*node{}, notes: map[string]bool{}, docKey: key,
		listen: map[string]bool{}, vars: map[string]string{}, extraCSS: o.CSS}
	if len(o.CSS) > MaxMarkup {
		return nil, fmt.Errorf("the style sheet is longer than %d bytes", MaxMarkup)
	}
	for k, v := range o.Vars {
		if len(d.vars) >= 500 || len(k)+len(v) > 4096 {
			return nil, errors.New("too many or too long variables")
		}
		d.vars["--"+strings.TrimPrefix(k, "--")] = v
	}
	body, err := d.alloc(bodyTag, "")
	if err != nil {
		return nil, err
	}
	d.body = body
	kids, err := d.parse(body, markup)
	if err != nil {
		return nil, err
	}
	for _, k := range kids {
		k.parent = body
		body.kids = append(body.kids, k)
	}
	return d, nil
}

// Note records something the document uses that is not supported.
func (d *Doc) note(format string, a ...any) {
	if len(d.notes) >= maxNotes {
		return
	}
	s := fmt.Sprintf(format, a...)
	if len(s) > 120 {
		s = strings.ToValidUTF8(s[:120], "")
	}
	d.notes[s] = true
}

// Unsupported lists what this document used that has no effect, sorted.
func (d *Doc) Unsupported() []string {
	out := make([]string, 0, len(d.notes))
	for s := range d.notes {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func (n *node) size() int {
	s := len(n.text)
	for _, a := range n.attrs {
		s += len(a.name) + len(a.val)
	}
	return s
}

func (d *Doc) room(bytes int) error {
	if d.bytes+bytes > MaxBytes {
		d.drop(0, bytes)
	}
	if d.bytes+bytes > MaxBytes {
		return fmt.Errorf("the document holds more than %d bytes", MaxBytes)
	}
	return nil
}

func (d *Doc) alloc(tag, text string) (*node, error) {
	if len(d.nodes) >= MaxNodes {
		d.drop(MaxNodes/4, 0)
		if len(d.nodes) >= MaxNodes {
			return nil, fmt.Errorf("the document has more than %d nodes", MaxNodes)
		}
	}
	if err := d.room(len(text)); err != nil {
		return nil, err
	}
	d.next++
	n := &node{id: d.next, tag: tag, text: text}
	d.nodes[n.id] = n
	d.bytes += len(text)
	return n, nil
}

// drop forgets detached subtrees, oldest first, until that many nodes and bytes are free. A
// browser keeps a removed node while the script holds it; here one may be dropped when the
// document is full, and using it after that is an error.
func (d *Doc) drop(nodes, bytes int) {
	roots := make([]*node, 0, len(d.loose))
	for _, n := range d.loose {
		roots = append(roots, n)
	}
	slices.SortFunc(roots, func(a, b *node) int { return int(a.at) - int(b.at) })
	startN, startB := len(d.nodes), d.bytes
	var free func(n *node)
	free = func(n *node) {
		delete(d.nodes, n.id)
		delete(d.loose, n.id)
		d.bytes -= n.size()
		d.freed = append(d.freed, n.id)
		for _, k := range n.kids {
			free(k)
		}
	}
	for _, r := range roots {
		if startN-len(d.nodes) >= nodes && startB-d.bytes >= bytes {
			return
		}
		if !slices.ContainsFunc(d.pins, func(p *node) bool { return isAncestor(r, p) }) {
			free(r)
		}
	}
}

// Freed returns the ids dropped since the last call.
func (d *Doc) Freed() []int {
	f := d.freed
	d.freed = nil
	return f
}

func (d *Doc) node(id int) (*node, error) {
	if n := d.nodes[id]; n != nil {
		return n, nil
	}
	return nil, errors.New("the node is not in this document (a removed node is dropped when the document is full)")
}

func (d *Doc) changed() { d.version++ }

func (d *Doc) detach(n *node) {
	p := n.parent
	if p == nil {
		return
	}
	if i := slices.Index(p.kids, n); i >= 0 {
		p.kids = slices.Delete(p.kids, i, i+1)
	}
	n.parent = nil
	d.clock++
	n.at = d.clock
	d.loose[n.id] = n
	d.changed()
}

func height(n *node) int {
	h := 0
	for _, k := range n.kids {
		h = max(h, height(k))
	}
	return h + 1
}

func depth(n *node) int {
	i := 0
	for ; n != nil; n = n.parent {
		i++
	}
	return i
}

func isAncestor(a, n *node) bool {
	for ; n != nil; n = n.parent {
		if n == a {
			return true
		}
	}
	return false
}

// insert puts c under p before "before" (nil: at the end); a fragment gives its children.
func (d *Doc) insert(p, c, before *node) error {
	if p.tag == textTag {
		return errors.New("a text node takes no children")
	}
	if c == d.body || isAncestor(c, p) {
		return errors.New("a node cannot be put inside itself")
	}
	if before != nil && before.parent != p {
		return errors.New("the node to insert before is not a child")
	}
	if c.tag == fragTag {
		for _, k := range slices.Clone(c.kids) {
			if err := d.insert(p, k, before); err != nil {
				return err
			}
		}
		return nil
	}
	if depth(p)+height(c) > MaxDepth {
		return fmt.Errorf("elements are nested deeper than %d", MaxDepth)
	}
	if c == before {
		return nil
	}
	d.detach(c)
	i := len(p.kids)
	if before != nil {
		i = slices.Index(p.kids, before)
	}
	p.kids = slices.Insert(p.kids, i, c)
	c.parent = p
	delete(d.loose, c.id)
	d.changed()
	return nil
}

func (d *Doc) clear(n *node) {
	for len(n.kids) > 0 {
		d.detach(n.kids[len(n.kids)-1])
	}
}

func (n *node) attr(name string) (string, bool) {
	for _, a := range n.attrs {
		if a.name == name {
			return a.val, true
		}
	}
	return "", false
}

func (n *node) get(name string) string {
	v, _ := n.attr(name)
	return v
}

func validName(s string) bool {
	if s == "" || len(s) > maxName || s == "__proto__" {
		return false
	}
	return !strings.ContainsAny(s, " \t\n\r\f/>=\"'<\x00")
}

func (d *Doc) setAttr(n *node, name, val string) error {
	if n.tag == textTag {
		return errors.New("a text node has no attributes")
	}
	if !validName(name) {
		return fmt.Errorf("%q is not an attribute name", name)
	}
	for i := range n.attrs {
		if n.attrs[i].name == name {
			if n.attrs[i].val == val {
				return nil
			}
			if err := d.room(len(val) - len(n.attrs[i].val)); err != nil {
				return err
			}
			d.bytes += len(val) - len(n.attrs[i].val)
			n.attrs[i].val = val
			d.changed()
			return nil
		}
	}
	if len(n.attrs) >= 200 {
		return errors.New("an element takes at most 200 attributes")
	}
	if err := d.room(len(name) + len(val)); err != nil {
		return err
	}
	d.bytes += len(name) + len(val)
	n.attrs = append(n.attrs, attr{name, val})
	d.changed()
	return nil
}

func (d *Doc) removeAttr(n *node, name string) {
	for i, a := range n.attrs {
		if a.name == name {
			d.bytes -= len(a.name) + len(a.val)
			n.attrs = slices.Delete(n.attrs, i, i+1)
			d.changed()
			return
		}
	}
}

func textContent(n *node, b *strings.Builder) {
	if n.tag == textTag {
		b.WriteString(n.text)
		return
	}
	for _, k := range n.kids {
		textContent(k, b)
	}
}

func textOf(n *node) string {
	var b strings.Builder
	textContent(n, &b)
	return b.String()
}

func (d *Doc) setText(n *node, s string) error {
	if n.tag == textTag {
		if n.text == s {
			return nil
		}
		if err := d.room(len(s) - len(n.text)); err != nil {
			return err
		}
		d.bytes += len(s) - len(n.text)
		n.text = s
		d.changed()
		return nil
	}
	if len(n.kids) == 1 && n.kids[0].tag == textTag { // the common redraw keeps the node
		return d.setText(n.kids[0], s)
	}
	d.clear(n)
	if s == "" {
		return nil
	}
	t, err := d.alloc(textTag, s)
	if err != nil {
		return err
	}
	return d.insert(n, t, nil)
}

// elements visits the element descendants of n in document order until fn returns false.
func elements(n *node, fn func(*node) bool) bool {
	for _, k := range n.kids {
		if k.tag == textTag {
			continue
		}
		if !fn(k) || !elements(k, fn) {
			return false
		}
	}
	return true
}

func classes(n *node) []string { return strings.Fields(n.get("class")) }
