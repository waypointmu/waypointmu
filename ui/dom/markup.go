// SPDX-License-Identifier: GPL-3.0-or-later

package dom

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// parse reads markup as innerHTML of ctx would, giving detached nodes.
func (d *Doc) parse(ctx *node, markup string) ([]*node, error) {
	if len(markup) > MaxMarkup {
		return nil, fmt.Errorf("the markup is longer than %d bytes", MaxMarkup)
	}
	name := ctx.tag
	if name == fragTag || name == textTag || name == "html" {
		name = bodyTag
	}
	context := &html.Node{Type: html.ElementNode, Data: name, DataAtom: atom.Lookup([]byte(name))}
	found, err := html.ParseFragment(strings.NewReader(markup), context)
	if err != nil {
		return nil, err
	}
	var made []*node
	var add func(h *html.Node, level int) (*node, error)
	add = func(h *html.Node, level int) (*node, error) {
		if level > MaxDepth {
			return nil, fmt.Errorf("elements are nested deeper than %d", MaxDepth)
		}
		switch h.Type {
		case html.TextNode:
			n, err := d.alloc(textTag, h.Data)
			if err == nil {
				made = append(made, n)
			}
			return n, err
		case html.ElementNode:
			n, err := d.alloc(h.Data, "")
			if err != nil {
				return nil, err
			}
			made = append(made, n)
			for _, a := range h.Attr {
				key := a.Key
				if a.Namespace != "" {
					key = a.Namespace + ":" + key
				}
				if validName(key) {
					if err := d.setAttr(n, key, a.Val); err != nil {
						return nil, err
					}
				}
			}
			for c := h.FirstChild; c != nil; c = c.NextSibling {
				k, err := add(c, level+1)
				if err != nil {
					return nil, err
				}
				if k != nil {
					k.parent = n
					n.kids = append(n.kids, k)
				}
			}
			return n, nil
		}
		return nil, nil
	}
	var out []*node
	for _, h := range found {
		n, err := add(h, depth(ctx)+1)
		if err != nil {
			for _, m := range made { // nothing of a refused text is kept
				d.bytes -= m.size()
				delete(d.nodes, m.id)
			}
			return nil, err
		}
		if n != nil {
			out = append(out, n)
		}
	}
	d.changed()
	return out, nil
}

var voidTags = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true}

func write(b *strings.Builder, n *node) error {
	if b.Len() > MaxBytes {
		return errors.New("the markup is too long to write")
	}
	if n.tag == textTag {
		if p := n.parent; p != nil && (p.tag == "style" || p.tag == "script") {
			b.WriteString(n.text)
		} else {
			b.WriteString(html.EscapeString(n.text))
		}
		return nil
	}
	b.WriteString("<" + n.tag)
	for _, a := range n.attrs {
		b.WriteString(" " + a.name + `="` + html.EscapeString(a.val) + `"`)
	}
	b.WriteString(">")
	if voidTags[n.tag] {
		return nil
	}
	for _, k := range n.kids {
		if err := write(b, k); err != nil {
			return err
		}
	}
	b.WriteString("</" + n.tag + ">")
	return nil
}
