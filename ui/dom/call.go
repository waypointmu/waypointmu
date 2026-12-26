// SPDX-License-Identifier: GPL-3.0-or-later

package dom

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/waypointmu/waypointmu/ui"
)

// Result is what one Call gives back: a value, a node, or a list of nodes; and the ids dropped
// by it (Freed).
type Result struct {
	V any    `json:"v,omitempty"`
	N *int   `json:"n,omitempty"`
	L *[]int `json:"l,omitempty"`
	F []int  `json:"f,omitempty"`
}

func nodeResult(n *node) Result {
	if n == nil {
		return Result{}
	}
	return Result{N: &n.id}
}

func listResult(list []*node) Result {
	ids := make([]int, len(list))
	for i, n := range list {
		ids[i] = n.id
	}
	return Result{L: &ids}
}

func value(v any) (Result, error) { return Result{V: v}, nil }

func str(args []any, i int) string {
	if i >= len(args) {
		return ""
	}
	switch v := args[i].(type) {
	case string:
		return v
	case nil:
		return ""
	case map[string]any:
		return "[object]"
	default:
		return ui.Format(v)
	}
}

func truth(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	}
	return true
}

// ref reads a node argument, {"$n": id}.
func ref(v any) (int, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return 0, false
	}
	switch id := m["$n"].(type) {
	case float64:
		return int(id), true
	case int:
		return id, true
	}
	return 0, false
}

func (d *Doc) arg(args []any, i int) (*node, error) {
	if i < len(args) {
		if id, ok := ref(args[i]); ok {
			return d.node(id)
		}
	}
	return nil, fmt.Errorf("argument %d is not a node of this document", i+1)
}

// nodesOf are the nodes args name; a string is a text node of its own.
func (d *Doc) nodesOf(args []any) ([]*node, error) {
	out := make([]*node, len(args))
	for i, a := range args {
		if _, ok := ref(a); ok {
			continue
		}
		n, err := d.alloc(textTag, str(args, i))
		if err != nil {
			return nil, err
		}
		d.park(n)
		d.pins = append(d.pins, n)
		out[i] = n
	}
	for i := range args {
		if out[i] == nil {
			n, err := d.arg(args, i)
			if err != nil {
				return nil, err
			}
			out[i] = n
		}
	}
	return out, nil
}

// park holds a node that has no parent among those that may be dropped.
func (d *Doc) park(n *node) {
	d.clock++
	n.at = d.clock
	d.loose[n.id] = n
}

func (d *Doc) element(tag string) (*node, error) {
	tag = strings.ToLower(tag)
	if !validName(tag) || tag[0] < 'a' || tag[0] > 'z' {
		return nil, fmt.Errorf("%q is not an element name", tag)
	}
	n, err := d.alloc(tag, "")
	if err == nil {
		d.park(n)
	}
	return n, err
}

func (d *Doc) clone(n *node, deep bool, level int) (*node, error) {
	if level > MaxDepth {
		return nil, fmt.Errorf("elements are nested deeper than %d", MaxDepth)
	}
	c, err := d.alloc(n.tag, n.text)
	if err != nil {
		return nil, err
	}
	if level == 0 {
		d.park(c)
		d.pins = append(d.pins, c)
	}
	for _, a := range n.attrs {
		if err := d.setAttr(c, a.name, a.val); err != nil {
			return nil, err
		}
	}
	if deep {
		for _, k := range slices.Clone(n.kids) {
			x, err := d.clone(k, true, level+1)
			if err != nil {
				return nil, err
			}
			x.parent = c
			c.kids = append(c.kids, x)
		}
	}
	return c, nil
}

func (d *Doc) query(scope *node, sel string, all, self bool) (Result, error) {
	list, err := parseSelectors(sel)
	if err != nil {
		return Result{}, err
	}
	var out []*node
	work := 0
	visit := func(n *node) bool {
		work++
		if matchAny(list, n) {
			out = append(out, n)
			return all
		}
		return true
	}
	if !self || visit(scope) {
		elements(scope, visit)
	}
	if all {
		return listResult(out), nil
	}
	if len(out) == 0 {
		return Result{}, nil
	}
	return nodeResult(out[0]), nil
}

func dataName(key string) string {
	var b strings.Builder
	b.WriteString("data-")
	for _, r := range key {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('-')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func dataKey(attr string) string {
	parts := strings.Split(strings.TrimPrefix(attr, "data-"), "-")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

// cssName is a property as CSS spells it: style.backgroundColor is background-color.
func cssName(k string) string {
	if strings.HasPrefix(k, "--") || strings.Contains(k, "-") {
		if strings.HasPrefix(k, "--") {
			return k
		}
		return strings.ToLower(k)
	}
	if k == "cssFloat" {
		return "float"
	}
	var b strings.Builder
	for _, r := range k {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('-')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	return b.String()
}

type inlineDecl struct{ name, val string }

// inline is the style attribute's declarations, as written (shorthands not expanded).
func inline(n *node) []inlineDecl {
	var out []inlineDecl
	for _, one := range splitList(n.get("style"), ';') {
		k, v, ok := strings.Cut(one, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !strings.HasPrefix(k, "--") {
			k = strings.ToLower(k)
		}
		if k != "" && v != "" {
			out = append(out, inlineDecl{k, v})
		}
	}
	return out
}

func (d *Doc) setStyle(n *node, name, val string) error {
	list := inline(n)
	i := slices.IndexFunc(list, func(x inlineDecl) bool { return x.name == name })
	val = strings.TrimSpace(val)
	switch {
	case val == "" && i < 0:
		return nil
	case val == "":
		list = slices.Delete(list, i, i+1)
	case len(splitList(val, ';')) > 1 || len(val) > maxValue:
		return nil // not a value: a browser ignores it
	case i < 0:
		list = append(list, inlineDecl{name, val})
	default:
		list[i].val = val
	}
	var parts []string
	for _, x := range list {
		parts = append(parts, x.name+": "+x.val)
	}
	return d.setAttr(n, "style", strings.Join(parts, "; "))
}

// attribute names are lower case, but for SVG's
func attrName(n *node, s string) string {
	for p := n; p != nil; p = p.parent {
		if p.tag == "svg" {
			return s
		}
	}
	return strings.ToLower(s)
}

var reflected = map[string]string{"id": "id", "title": "title", "name": "name", "type": "type", "src": "src", "href": "href",
	"alt": "alt", "placeholder": "placeholder", "className": "class", "htmlFor": "for", "role": "role"}

var booleans = map[string]bool{"checked": true, "disabled": true, "hidden": true, "selected": true}

func (d *Doc) get(n *node, name string) (Result, error) {
	elementsOf := func() []*node {
		var out []*node
		for _, k := range n.kids {
			if k.tag != textTag {
				out = append(out, k)
			}
		}
		return out
	}
	sibling := func(step int, element bool) Result {
		if n.parent == nil {
			return Result{}
		}
		for i := slices.Index(n.parent.kids, n) + step; i >= 0 && i < len(n.parent.kids); i += step {
			if !element || n.parent.kids[i].tag != textTag {
				return nodeResult(n.parent.kids[i])
			}
		}
		return Result{}
	}
	at := func(list []*node, last bool) Result {
		switch {
		case len(list) == 0:
			return Result{}
		case last:
			return nodeResult(list[len(list)-1])
		}
		return nodeResult(list[0])
	}
	if a, ok := reflected[name]; ok {
		return value(n.get(a))
	}
	if booleans[name] {
		_, ok := n.attr(name)
		return value(ok)
	}
	switch name {
	case "nodeType":
		switch n.tag {
		case textTag:
			return value(3)
		case fragTag:
			return value(11)
		}
		return value(1)
	case "nodeName", "tagName":
		if n.tag == textTag || n.tag == fragTag {
			if name == "tagName" {
				return Result{}, nil
			}
			return value(n.tag + map[string]string{textTag: "", fragTag: "-fragment"}[n.tag])
		}
		return value(strings.ToUpper(n.tag))
	case "localName":
		return value(n.tag)
	case "data", "nodeValue":
		if n.tag != textTag {
			return Result{}, nil
		}
		return value(n.text)
	case "textContent", "innerText":
		return value(textOf(n))
	case "innerHTML", "outerHTML":
		var b strings.Builder
		if name == "outerHTML" {
			if err := write(&b, n); err != nil {
				return Result{}, err
			}
		} else {
			for _, k := range n.kids {
				if err := write(&b, k); err != nil {
					return Result{}, err
				}
			}
		}
		return value(b.String())
	case "value":
		return value(valueOf(n))
	case "parentNode", "parentElement":
		return nodeResult(n.parent), nil
	case "childNodes":
		return listResult(n.kids), nil
	case "children":
		return listResult(elementsOf()), nil
	case "childElementCount":
		return value(len(elementsOf()))
	case "firstChild":
		return at(n.kids, false), nil
	case "lastChild":
		return at(n.kids, true), nil
	case "firstElementChild":
		return at(elementsOf(), false), nil
	case "lastElementChild":
		return at(elementsOf(), true), nil
	case "nextSibling":
		return sibling(1, false), nil
	case "previousSibling":
		return sibling(-1, false), nil
	case "nextElementSibling":
		return sibling(1, true), nil
	case "previousElementSibling":
		return sibling(-1, true), nil
	case "isConnected":
		return value(isAncestor(d.body, n))
	case "scrollTop":
		if n.follow {
			return value(ScrollEnd)
		}
		return value(0)
	case "scrollHeight":
		return value(ScrollEnd)
	}
	return Result{}, fmt.Errorf("%s is not a property of a node here", name)
}

// ScrollEnd stands for the end of a box: nothing is measured, and a box scrolled there follows
// its newest content.
const ScrollEnd = 1_000_000_000

func (d *Doc) set(n *node, name string, v any) error {
	s := func() string { return str([]any{v}, 0) }
	if a, ok := reflected[name]; ok {
		return d.setAttr(n, a, s())
	}
	if booleans[name] {
		if !truth(v) {
			d.removeAttr(n, name)
			return nil
		}
		if _, ok := n.attr(name); ok {
			return nil
		}
		return d.setAttr(n, name, "")
	}
	switch name {
	case "textContent", "innerText":
		return d.setText(n, s())
	case "data", "nodeValue":
		if n.tag != textTag {
			return nil
		}
		return d.setText(n, s())
	case "innerHTML":
		if n.tag == textTag {
			return errors.New("a text node takes no markup")
		}
		var before strings.Builder
		for _, k := range n.kids {
			if err := write(&before, k); err != nil {
				break
			}
		}
		if before.String() == s() { // an unchanged redraw keeps its nodes
			return nil
		}
		kids, err := d.parse(n, s())
		if err != nil {
			return err
		}
		d.clear(n)
		for _, k := range kids {
			k.parent = n
			n.kids = append(n.kids, k)
		}
		d.changed()
		return nil
	case "value":
		return d.setValue(n, s())
	case "scrollTop":
		f, _ := v.(float64)
		if follow := f > 0; follow != n.follow {
			n.follow = follow
			d.changed()
		}
		return nil
	}
	return fmt.Errorf("%s cannot be set", name)
}

// Call does one operation on the node id (0: the document).
func (d *Doc) Call(id int, op string, args []any) (res Result, err error) {
	d.pins = d.pins[:0]
	var n *node
	if id != documentID {
		if n, err = d.node(id); err != nil {
			return Result{}, err
		}
		d.pins = append(d.pins, n)
	}
	for _, a := range args {
		if i, ok := ref(a); ok {
			if x := d.nodes[i]; x != nil {
				d.pins = append(d.pins, x)
			}
		}
	}
	res, err = d.call(n, op, args)
	d.pins = d.pins[:0]
	res.F = d.Freed()
	return res, err
}

func (d *Doc) call(n *node, op string, args []any) (Result, error) {
	// the document's own calls, and those an element shares with it
	switch op {
	case "createElement":
		e, err := d.element(str(args, 0))
		return nodeResult(e), err
	case "createTextNode":
		t, err := d.alloc(textTag, str(args, 0))
		if err == nil {
			d.park(t)
		}
		return nodeResult(t), err
	case "createDocumentFragment":
		f, err := d.alloc(fragTag, "")
		if err == nil {
			d.park(f)
		}
		return nodeResult(f), err
	case "getElementById":
		want := str(args, 0)
		var found *node
		if want != "" {
			elements(d.body, func(x *node) bool {
				if x.get("id") == want {
					found = x
				}
				return found == nil
			})
		}
		return nodeResult(found), nil
	case "compile":
		root, err := d.Compile(str(args, 0))
		return Result{V: root}, err
	case "changes":
		ps, err := d.Changes()
		return Result{V: ps}, err
	case "unsupported":
		return value(d.Unsupported())
	case "listen":
		set := &d.listen
		if n != nil {
			set = &n.listen
		}
		if *set == nil {
			*set = map[string]bool{}
		}
		kind, on := str(args, 0), len(args) > 1 && truth(args[1])
		if len(kind) > maxName || len(*set) >= 64 && !(*set)[kind] {
			return Result{}, errors.New("too many kinds of events")
		}
		if (*set)[kind] != on {
			if on {
				(*set)[kind] = true
			} else {
				delete(*set, kind)
			}
			d.changed()
		}
		return Result{}, nil
	}
	if n == nil {
		switch op {
		case "get":
			switch str(args, 0) {
			case "body", "documentElement":
				return nodeResult(d.body), nil
			case "head":
				return nodeResult(d.body), nil
			case "nodeType":
				return value(9)
			}
			return Result{}, fmt.Errorf("%s is not a property of the document here", str(args, 0))
		case "querySelector", "querySelectorAll", "getElementsByClassName", "getElementsByTagName":
			n = d.body
			return d.find(n, op, str(args, 0), true)
		case "contains":
			x, err := d.arg(args, 0)
			return Result{V: err == nil && isAncestor(d.body, x)}, nil
		}
		return Result{}, fmt.Errorf("the document has no %s", op)
	}
	switch op {
	case "get":
		return d.get(n, str(args, 0))
	case "set":
		var v any
		if len(args) > 1 {
			v = args[1]
		}
		return Result{}, d.set(n, str(args, 0), v)
	case "getAttribute":
		if v, ok := n.attr(attrName(n, str(args, 0))); ok {
			return value(v)
		}
		return Result{}, nil
	case "hasAttribute":
		_, ok := n.attr(attrName(n, str(args, 0)))
		return value(ok)
	case "setAttribute":
		return Result{}, d.setAttr(n, attrName(n, str(args, 0)), str(args, 1))
	case "removeAttribute":
		d.removeAttr(n, attrName(n, str(args, 0)))
		return Result{}, nil
	case "toggleAttribute":
		name := attrName(n, str(args, 0))
		_, have := n.attr(name)
		want := !have
		if len(args) > 1 && args[1] != nil {
			want = truth(args[1])
		}
		if !want {
			d.removeAttr(n, name)
		} else if !have {
			if err := d.setAttr(n, name, ""); err != nil {
				return Result{}, err
			}
		}
		return value(want)
	case "getAttributeNames":
		out := []string{}
		for _, a := range n.attrs {
			out = append(out, a.name)
		}
		return value(out)
	case "querySelector", "querySelectorAll", "getElementsByClassName", "getElementsByTagName":
		return d.find(n, op, str(args, 0), false)
	case "matches", "closest":
		list, err := parseSelectors(str(args, 0))
		if err != nil {
			return Result{}, err
		}
		if op == "matches" {
			return value(matchAny(list, n))
		}
		for ; n != nil; n = n.parent {
			if matchAny(list, n) {
				return nodeResult(n), nil
			}
		}
		return Result{}, nil
	case "contains":
		x, err := d.arg(args, 0)
		return Result{V: err == nil && isAncestor(n, x)}, nil
	case "appendChild":
		c, err := d.arg(args, 0)
		if err != nil {
			return Result{}, err
		}
		return nodeResult(c), d.insert(n, c, nil)
	case "insertBefore":
		c, err := d.arg(args, 0)
		if err != nil {
			return Result{}, err
		}
		var before *node
		if len(args) > 1 && args[1] != nil {
			if before, err = d.arg(args, 1); err != nil {
				return Result{}, err
			}
		}
		return nodeResult(c), d.insert(n, c, before)
	case "removeChild":
		c, err := d.arg(args, 0)
		if err != nil {
			return Result{}, err
		}
		if c.parent != n {
			return Result{}, errors.New("the node to remove is not a child")
		}
		d.detach(c)
		return nodeResult(c), nil
	case "replaceChild":
		c, err := d.arg(args, 0)
		if err != nil {
			return Result{}, err
		}
		old, err := d.arg(args, 1)
		if err != nil {
			return Result{}, err
		}
		if old.parent != n {
			return Result{}, errors.New("the node to replace is not a child")
		}
		if c != old {
			if err := d.insert(n, c, old); err != nil {
				return Result{}, err
			}
			d.detach(old)
		}
		return nodeResult(old), nil
	case "remove":
		d.detach(n)
		return Result{}, nil
	case "append", "prepend", "replaceChildren", "before", "after", "replaceWith":
		list, err := d.nodesOf(args)
		if err != nil {
			return Result{}, err
		}
		into, at := n, (*node)(nil)
		switch op {
		case "prepend":
			if len(n.kids) > 0 {
				at = n.kids[0]
			}
		case "replaceChildren":
			d.clear(n)
		case "before", "after", "replaceWith":
			if into = n.parent; into == nil {
				return Result{}, nil
			}
			i := slices.Index(into.kids, n)
			if op != "before" {
				i++
			}
			for ; i < len(into.kids) && slices.Contains(list, into.kids[i]); i++ {
			}
			if i < len(into.kids) {
				at = into.kids[i]
			}
			if op == "replaceWith" && !slices.Contains(list, n) {
				d.detach(n)
			}
		}
		for _, c := range list {
			if c == at {
				continue
			}
			if err := d.insert(into, c, at); err != nil {
				return Result{}, err
			}
		}
		return Result{}, nil
	case "insertAdjacentHTML", "insertAdjacentElement", "insertAdjacentText":
		where := strings.ToLower(str(args, 0))
		into, at := n, (*node)(nil)
		switch where {
		case "beforeend":
		case "afterbegin":
			if len(n.kids) > 0 {
				at = n.kids[0]
			}
		case "beforebegin", "afterend":
			if into = n.parent; into == nil {
				return Result{}, errors.New("the node has no parent")
			}
			at = n
			if where == "afterend" {
				at = nil
				if i := slices.Index(into.kids, n); i+1 < len(into.kids) {
					at = into.kids[i+1]
				}
			}
		default:
			return Result{}, fmt.Errorf("%q is not a position", where)
		}
		var list []*node
		var err error
		switch op {
		case "insertAdjacentHTML":
			list, err = d.parse(into, str(args, 1))
		case "insertAdjacentText":
			list, err = d.nodesOf([]any{str(args, 1)})
		default:
			var c *node
			c, err = d.arg(args, 1)
			list = []*node{c}
		}
		if err != nil {
			return Result{}, err
		}
		for _, c := range list {
			if err := d.insert(into, c, at); err != nil {
				return Result{}, err
			}
		}
		return Result{}, nil
	case "cloneNode":
		c, err := d.clone(n, len(args) > 0 && truth(args[0]), 0)
		return nodeResult(c), err
	case "classes":
		return value(append([]string{}, classes(n)...))
	case "classAdd", "classRemove", "classToggle", "classReplace":
		list := classes(n)
		list = dedup(list)
		had := len(list)
		var out Result
		switch op {
		case "classAdd":
			for i := range args {
				if c := str(args, i); c != "" && !strings.ContainsAny(c, " \t\n") && !slices.Contains(list, c) {
					list = append(list, c)
				}
			}
			if len(list) == had {
				return out, nil
			}
		case "classRemove":
			for i := range args {
				list = slices.DeleteFunc(list, func(c string) bool { return c == str(args, i) })
			}
			if len(list) == had {
				return out, nil
			}
		case "classToggle":
			c := str(args, 0)
			has := slices.Contains(list, c)
			want := !has
			if len(args) > 1 && args[1] != nil {
				want = truth(args[1])
			}
			out.V = want
			if want == has || c == "" {
				return out, nil
			}
			if want {
				list = append(list, c)
			} else {
				list = slices.DeleteFunc(list, func(x string) bool { return x == c })
			}
		case "classReplace":
			i := slices.Index(list, str(args, 0))
			out.V = i >= 0
			if i < 0 {
				return out, nil
			}
			list[i] = str(args, 1)
			list = dedup(list)
		}
		return out, d.setAttr(n, "class", strings.Join(list, " "))
	case "classContains":
		return value(slices.Contains(classes(n), str(args, 0)))
	case "styleGet":
		name := cssName(str(args, 0))
		for _, x := range inline(n) {
			if x.name == name {
				return value(x.val)
			}
		}
		return value("")
	case "styleSet":
		return Result{}, d.setStyle(n, cssName(str(args, 0)), str(args, 1))
	case "computed":
		c := &compiler{d: d, styles: map[*node]style{}}
		st := c.style(n)
		if name := str(args, 0); name != "" {
			if name == "display" {
				return value(c.displayOf(n))
			}
			return value(st[cssName(name)])
		}
		return value(map[string]string(st))
	case "dataGet":
		if v, ok := n.attr(dataName(str(args, 0))); ok {
			return value(v)
		}
		return Result{}, nil
	case "dataSet":
		return Result{}, d.setAttr(n, dataName(str(args, 0)), str(args, 1))
	case "dataDelete":
		d.removeAttr(n, dataName(str(args, 0)))
		return Result{}, nil
	case "dataset":
		out := map[string]any{}
		for _, a := range n.attrs {
			if strings.HasPrefix(a.name, "data-") {
				out[dataKey(a.name)] = a.val
			}
		}
		return value(out)
	case "scrollIntoView":
		for p := n.parent; p != nil; p = p.parent {
			st := (&compiler{d: d, styles: map[*node]style{}}).style(p)
			over := st["overflow-y"] + st["overflow"]
			if p.follow || strings.Contains(over, "auto") || strings.Contains(over, "scroll") {
				if !p.follow {
					p.follow = true
					d.changed()
				}
				break
			}
		}
		return Result{}, nil
	case "path":
		var out []*node
		for p := n; p != nil; p = p.parent {
			out = append(out, p)
		}
		return listResult(out), nil
	case "input":
		var v any
		if len(args) > 0 {
			v = args[0]
		}
		return Result{}, d.Input(n.id, v)
	case "form":
		// the form a submit button belongs to, and whether n is one
		submit := n.tag == "button" && (n.get("type") == "" || strings.EqualFold(n.get("type"), "submit")) ||
			n.tag == "input" && strings.EqualFold(n.get("type"), "submit")
		if len(args) > 0 && str(args, 0) == "submit" && !submit {
			return Result{}, nil
		}
		for p := n.parent; p != nil; p = p.parent {
			if p.tag == "form" {
				return nodeResult(p), nil
			}
		}
		return Result{}, nil
	}
	return Result{}, fmt.Errorf("a node has no %s", op)
}

func dedup(list []string) []string {
	var out []string
	for _, c := range list {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func (d *Doc) find(scope *node, op, what string, self bool) (Result, error) {
	switch op {
	case "getElementsByClassName":
		want := strings.Fields(what)
		var out []*node
		elements(scope, func(n *node) bool {
			have := classes(n)
			ok := len(want) > 0
			for _, c := range want {
				ok = ok && slices.Contains(have, c)
			}
			if ok {
				out = append(out, n)
			}
			return true
		})
		return listResult(out), nil
	case "getElementsByTagName":
		want := strings.ToLower(what)
		var out []*node
		if self && (want == "*" || want == scope.tag) {
			out = append(out, scope)
		}
		elements(scope, func(n *node) bool {
			if want == "*" || n.tag == want {
				out = append(out, n)
			}
			return true
		})
		return listResult(out), nil
	}
	return d.query(scope, what, op == "querySelectorAll", self)
}
