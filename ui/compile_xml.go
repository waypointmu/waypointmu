// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// The XML spelling of a template source (docs/design/41-component-system.md section 6): elements
// are widgets or components, attributes are props, on-<event> an action's command.

const (
	maxXMLSource = 512 * 1024
	maxXMLNest   = 64
)

type xmlElement struct {
	name     string
	attrs    []xml.Attr
	text     strings.Builder
	children []*xmlElement
}

func xmlRead(src string) (*xmlElement, error) {
	if len(src) > maxXMLSource {
		return nil, fmt.Errorf("ui: the XML is longer than %d bytes", maxXMLSource)
	}
	d := xml.NewDecoder(strings.NewReader(src))
	var stack []*xmlElement
	var root *xmlElement
	nodes := 0
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("ui: XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if nodes++; nodes > maxTreeNodes || len(stack) >= maxXMLNest {
				return nil, fmt.Errorf("ui: the XML has too many elements")
			}
			el := &xmlElement{name: t.Name.Local, attrs: t.Attr}
			switch {
			case len(stack) > 0:
				p := stack[len(stack)-1]
				p.children = append(p.children, el)
			case root != nil:
				return nil, fmt.Errorf("ui: XML: more than one root element")
			default:
				root = el
			}
			stack = append(stack, el)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		case xml.Directive:
			return nil, fmt.Errorf("ui: XML: a DTD is not read")
		}
	}
	if root == nil {
		return nil, fmt.Errorf("ui: the XML is empty")
	}
	return root, nil
}

func (e *xmlElement) attr(name string) string {
	for _, a := range e.attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// textProp is the prop an element's own text fills.
var textProp = map[string]string{"label": "text", "button": "text", "toggle": "text", "link": "text", "notice": "text",
	"text": "value", "heading": "value", "code": "value", "badge": "value"}

func (e *xmlElement) node() (map[string]Value, error) {
	props, on := map[string]Value{}, map[string]Value{}
	n := map[string]Value{"widget": e.name}
	for _, a := range e.attrs {
		k := a.Name.Local
		if a.Name.Space == "xmlns" || k == "xmlns" {
			continue
		}
		if k == "id" {
			n["id"] = a.Value
			continue
		}
		ev, isEvent := strings.CutPrefix(k, "on-")
		if !isEvent && len(k) > 2 && strings.HasPrefix(k, "on") {
			ev, isEvent = k[2:], true
		}
		if isEvent {
			on[strings.TrimPrefix(ev, "_")] = a.Value
			continue
		}
		props[k] = a.Value
	}
	var kids []Value
	for _, c := range e.children {
		k, err := c.node()
		if err != nil {
			return nil, err
		}
		kids = append(kids, k)
	}
	if text := strings.TrimSpace(e.text.String()); text != "" {
		p := textProp[e.name]
		if p == "" || len(kids) > 0 {
			return nil, fmt.Errorf("ui: XML: <%s> takes no text", e.name)
		}
		props[p] = text
	}
	n["props"], n["on"], n["children"] = props, on, kids
	return n, nil
}

// one is several nodes as one.
func oneNode(kids []Value) Value {
	if len(kids) == 1 {
		return kids[0]
	}
	return map[string]Value{"widget": "fragment", "children": kids}
}

func xmlSource(src string) (map[string]Value, error) {
	root, err := xmlRead(src)
	if err != nil {
		return nil, err
	}
	top := []*xmlElement{root}
	if root.name == "ui" {
		top = root.children
	}
	comps := map[string]Value{}
	var view []Value
	for _, el := range top {
		if el.name != "component" {
			n, err := el.node()
			if err != nil {
				return nil, err
			}
			view = append(view, n)
			continue
		}
		name := el.attr("name")
		if name == "" || comps[name] != nil {
			return nil, fmt.Errorf("ui: XML: a component needs a name of its own")
		}
		props := map[string]Value{}
		for _, p := range strings.Split(el.attr("props"), ",") {
			k, def, has := strings.Cut(strings.TrimSpace(p), "=")
			switch {
			case k == "":
			case has:
				props[k] = def
			default:
				props[k] = nil
			}
		}
		var body []Value
		for _, c := range el.children {
			n, err := c.node()
			if err != nil {
				return nil, err
			}
			body = append(body, n)
		}
		if len(body) == 0 {
			return nil, fmt.Errorf("ui: XML: component %s is empty", name)
		}
		comps[name] = map[string]Value{"props": props, "view": oneNode(body)}
	}
	if len(view) == 0 {
		return nil, fmt.Errorf("ui: XML: there is nothing to show")
	}
	v := oneNode(view).(map[string]Value)
	if v["widget"] == "fragment" {
		v = map[string]Value{"widget": "col", "children": view}
	}
	return map[string]Value{"components": comps, "view": v}, nil
}
