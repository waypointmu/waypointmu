// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// xml.parse and html.parse: native readers that give the neutral DOM cairn's layout loader reads
// (cairn.xml.parse). An element is {name, attrs, attrOrder, children, text, line, col}; a text
// node is {text}. They are pure: no permission, no state, nothing is fetched or run.

const (
	maxXMLBytes    = 2 * 1024 * 1024 // as cairn's scanner
	maxXMLDepth    = 64              // as cairn's scanner
	maxHTMLBytes   = 512 * 1024
	maxHTMLDepth   = 128
	maxMarkupNodes = 50_000 // the tree is built outside the script's memory limit
)

type domNode struct {
	m        map[string]any
	children []any
	text     strings.Builder
	// the text node being added to, and its text so far
	last map[string]any
	run  strings.Builder
}

func newDOMNode(name string, line, col int) *domNode {
	return &domNode{m: map[string]any{"name": name, "attrs": map[string]any{}, "attrOrder": []any{},
		"line": float64(line), "col": float64(col)}, children: []any{}}
}

func (n *domNode) attr(name, value string) bool {
	attrs := n.m["attrs"].(map[string]any)
	if _, ok := attrs[name]; ok {
		return false
	}
	attrs[name] = value
	n.m["attrOrder"] = append(n.m["attrOrder"].([]any), name)
	return true
}

// addText adds s, joined to a text node just before it.
func (n *domNode) addText(s string) {
	n.text.WriteString(s)
	if k := len(n.children); k > 0 {
		if last, ok := n.children[k-1].(map[string]any); ok && last["name"] == nil {
			n.run.WriteString(s) // joined once: by endText
			return
		}
	}
	n.endText()
	n.last = map[string]any{}
	n.run.Reset()
	n.run.WriteString(s)
	n.children = append(n.children, n.last)
}

func (n *domNode) endText() {
	if n.last != nil {
		n.last["text"] = n.run.String()
	}
}

func (n *domNode) done() map[string]any {
	n.endText()
	n.m["children"], n.m["text"] = n.children, n.text.String()
	return n.m
}

func xmlName(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

// parseXML reads one XML document: one root, no DTD, the five predefined entities and numeric ones.
func parseXML(src string) (map[string]any, error) {
	if len(src) > maxXMLBytes {
		return nil, fmt.Errorf("the XML is longer than %d bytes", maxXMLBytes)
	}
	d := xml.NewDecoder(strings.NewReader(src))
	// line and column (both from 1, in bytes) of a byte offset; offsets only move forward
	seen, line, lineStart := 0, 1, 0
	at := func(off int) (int, int) {
		for ; seen < off && seen < len(src); seen++ {
			if src[seen] == '\n' {
				line, lineStart = line+1, seen+1
			}
		}
		return line, off - lineStart + 1
	}
	fail := func(off int, msg string) error {
		l, c := at(off)
		return fmt.Errorf("line %d, column %d: %s", l, c, msg)
	}
	var stack []*domNode
	var root map[string]any
	nodes := 0
	for {
		off := int(d.InputOffset())
		tok, err := d.RawToken() // raw keeps prefixes as written; matching tags are checked here
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var se *xml.SyntaxError
			if errors.As(err, &se) {
				return nil, fail(int(d.InputOffset()), se.Msg)
			}
			return nil, fail(off, err.Error())
		}
		if nodes++; nodes > maxMarkupNodes {
			return nil, fail(off, "the document has too many nodes")
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) == 0 && root != nil {
				return nil, fail(off, "more than one root element")
			}
			if len(stack) >= maxXMLDepth {
				return nil, fail(off, fmt.Sprintf("elements are nested deeper than %d", maxXMLDepth))
			}
			l, c := at(off)
			n := newDOMNode(xmlName(t.Name), l, c)
			for _, a := range t.Attr {
				name := xmlName(a.Name)
				if name == "__proto__" {
					return nil, fail(off, "the attribute name __proto__ is reserved")
				}
				if !n.attr(name, a.Value) {
					return nil, fail(off, "the attribute "+name+" is repeated")
				}
			}
			stack = append(stack, n)
		case xml.EndElement:
			name := xmlName(t.Name)
			if len(stack) == 0 {
				return nil, fail(off, "an end tag has no start tag")
			}
			n := stack[len(stack)-1]
			if open := n.m["name"].(string); open != name {
				return nil, fail(off, fmt.Sprintf("the end tag </%s> does not match <%s>", name, open))
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				root = n.done()
			} else {
				p := stack[len(stack)-1]
				p.children = append(p.children, n.done())
			}
		case xml.CharData:
			if len(stack) == 0 {
				if strings.Trim(string(t), " \t\r\n") != "" {
					return nil, fail(off, "text outside the root element")
				}
				continue
			}
			stack[len(stack)-1].addText(string(t))
		case xml.Directive:
			return nil, fail(off, "a DTD or other <! declaration is not allowed")
		}
	}
	if len(stack) > 0 {
		return nil, fail(len(src), fmt.Sprintf("the element <%s> is not closed", stack[len(stack)-1].m["name"]))
	}
	if root == nil {
		return nil, fail(len(src), "there is no root element")
	}
	return root, nil
}

// parseHTML reads an HTML fragment as a browser would (unclosed tags, named entities, lower-case
// names). The result is always an element named "fragment" holding what was read; line and col
// are 0, since the HTML parser keeps no positions.
func parseHTML(src string) (map[string]any, error) {
	if len(src) > maxHTMLBytes {
		return nil, fmt.Errorf("the HTML is longer than %d bytes", maxHTMLBytes)
	}
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	found, err := html.ParseFragment(strings.NewReader(src), body)
	if err != nil {
		return nil, fmt.Errorf("%w", err)
	}
	nodes := 0
	var add func(p *domNode, h *html.Node, depth int) error
	add = func(p *domNode, h *html.Node, depth int) error {
		if nodes++; nodes > maxMarkupNodes {
			return errors.New("the document has too many nodes")
		}
		switch h.Type {
		case html.TextNode:
			p.addText(h.Data)
		case html.ElementNode:
			if depth > maxHTMLDepth {
				return fmt.Errorf("elements are nested deeper than %d", maxHTMLDepth)
			}
			n := newDOMNode(h.Data, 0, 0)
			for _, a := range h.Attr {
				name := a.Key
				if a.Namespace != "" {
					name = a.Namespace + ":" + name
				}
				if name != "__proto__" {
					n.attr(name, a.Val)
				}
			}
			for c := h.FirstChild; c != nil; c = c.NextSibling {
				if err := add(n, c, depth+1); err != nil {
					return err
				}
			}
			p.children = append(p.children, n.done())
		}
		return nil
	}
	root := newDOMNode("fragment", 0, 0)
	for _, h := range found {
		if err := add(root, h, 1); err != nil {
			return nil, err
		}
	}
	return root.done(), nil
}

func init() {
	entry := func(path, doc, detail string, parse func(string) (map[string]any, error), js, lua string) *Entry {
		return &Entry{
			Path: path, Kind: Sync, Global: true, Raise: true,
			Params:    []Param{{Name: "text", Type: "string", Doc: "The markup to read."}},
			Result:    "object",
			ResultDoc: "The root element: {name, attrs, attrOrder, children, text, line, col}; a text node is {text}.",
			PermDoc:   "none",
			Doc:       doc, Detail: detail,
			Examples: []Example{{JS: js, Lua: lua}},
			Handler: func(_ Ctx, a Args) (any, error) {
				s, ok := "", false
				if len(a) > 0 {
					s, ok = a[0].(string)
				}
				if !ok {
					return nil, &ArgError{Arg: 0, Msg: "text must be a string"}
				}
				return parse(s)
			},
		}
	}
	Register(
		entry("xml.parse", "Reads an XML document into a tree.",
			"Strict: one root, no DTD, only the predefined and numeric entities. At most 2 MiB, 64 deep, 50000 nodes; a mistake throws with its line and column.",
			parseXML, `const root = xml.parse('<a x="1">hi</a>')`, `local root = xml.parse('<a x="1">hi</a>')`),
		entry("html.parse", "Reads an HTML fragment into a tree, as a browser reads it.",
			"Forgiving: unclosed tags and named entities are read. Nothing is run or fetched: script and style are only text. The root is named \"fragment\". At most 512 KiB, 128 deep, 50000 nodes; line and col are 0.",
			parseHTML, `const root = html.parse('<p>hi<br>there')`, `local root = html.parse('<p>hi<br>there')`),
	)
}
