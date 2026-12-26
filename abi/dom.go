// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"

	"github.com/waypointmu/waypointmu/ui/dom"
)

// The global "dom": a small element tree a script builds and changes with the browser's names,
// compiled to the component tree (ui/dom). The documents live in Go, in the script's own state;
// each engine wraps them in its own objects (lang/js/api_dom.go, lang/lua/dom.lua) over the one
// operation dom._call.

// MaxDocuments is how many documents a script may hold at once.
const MaxDocuments = 8

type domSet struct {
	docs map[int]*dom.Doc
	next int
}

func domDocs(c Ctx) *domSet {
	s, _ := c.State()["dom"].(*domSet)
	if s == nil {
		s = &domSet{docs: map[int]*dom.Doc{}}
		c.State()["dom"] = s
	}
	return s
}

func domOptions(v any) (dom.Options, error) {
	var o dom.Options
	switch m := v.(type) {
	case nil:
	case []any:
		if len(m) > 0 {
			return o, errors.New("options must be an object")
		}
	case map[string]any:
		o.CSS, _ = m["css"].(string)
		if vars, ok := m["vars"].(map[string]any); ok {
			o.Vars = map[string]string{}
			for k, x := range vars {
				s, ok := x.(string)
				if !ok {
					return o, fmt.Errorf("vars.%s must be a string", k)
				}
				o.Vars[k] = s
			}
		}
	default:
		return o, errors.New("options must be an object")
	}
	return o, nil
}

func init() {
	Register(
		&Entry{Path: "dom.create", Kind: Sync, Global: true, Raise: true, Tier: Adapter, Family: FamData, Contract: "dom",
			Why: "the document and its nodes are objects with properties: each engine wraps the one Go tree (ui/dom)",
			Params: []Param{{Name: "markup", Type: "string", Doc: "HTML, with its <style> elements."},
				{Name: "options", Type: "object", Optional: true, Doc: "{css: one more style sheet, vars: {\"--name\": value} custom properties for the page}."}},
			Result: "object", ResultDoc: "The document.", ResultTS: "wpmu.DomDocument",
			PermDoc: "none",
			Doc:     "Builds an element tree with the browser's names and compiles it into the client's components.",
			Detail: "The document has getElementById, querySelector(All), createElement, createTextNode, createDocumentFragment, body, addEventListener, compile(), changes(), unsupported() and close(); nodes have the usual properties and methods (textContent, innerHTML, attributes, classList, style, dataset, appendChild, insertBefore, remove, closest, matches ...). " +
				"compile() gives the tree to mount (wpmu.ui._raw.mount, or a window); changes() gives the patches since the last compile (wpmu.ui._raw.patch). Scripts in the markup are never run and nothing is fetched. A script holds at most 8 documents; a document at most 20000 nodes and 2 MiB of text.",
			Examples: []Example{{
				JS:  `const doc = dom.create('<style>.hp{color:red}</style><div class="hp" id="hp">100</div>'); const tree = doc.compile(); doc.getElementById("hp").textContent = "90"; const ops = doc.changes();`,
				Lua: `local doc = dom.create('<style>.hp{color:red}</style><div class="hp" id="hp">100</div>') local tree = doc:compile() doc:getElementById("hp").textContent = "90" local ops = doc:changes()`,
			}},
			Notes: map[string]string{"lua": "Methods are called with a colon (doc:getElementById, el.classList:add); properties are read and set with a dot. Lists (children, querySelectorAll) are arrays counted from 1."},
			Handler: func(c Ctx, a Args) (any, error) {
				if !a.IsStr(0) {
					return nil, &ArgError{Arg: 0, Msg: "markup must be a string"}
				}
				o, err := domOptions(a.at(1))
				if err != nil {
					return nil, &ArgError{Arg: 1, Msg: err.Error()}
				}
				set := domDocs(c)
				if len(set.docs) >= MaxDocuments {
					return nil, fmt.Errorf("a script may hold %d documents: close() one", MaxDocuments)
				}
				d, err := dom.New(set.next+1, a.Str(0), o)
				if err != nil {
					return nil, err
				}
				set.next++
				set.docs[set.next] = d
				return float64(set.next), nil
			}},
		&Entry{Path: "dom._call", Kind: Sync, Global: true, Raise: true, Tier: Adapter, Family: FamData, Contract: "dom",
			Why:    "the one operation the engines' document objects are made of",
			NoLua:  "internal: Lua's document objects call the same Go themselves",
			Params: []Param{{Name: "doc", Type: "number", Doc: "The document."}, {Name: "node", Type: "number", Doc: "The node, 0 for the document."}, {Name: "op", Type: "string", Doc: "The operation."}, {Name: "args", Type: "array", Doc: "Its arguments."}},
			Result: "object", PermDoc: "none", Doc: "Internal: one operation on a document of dom.create.",
			Handler: DomCall},
		&Entry{Path: "dom.unsupported", Kind: Sync, Global: true, Raise: true,
			Result: "object", ResultDoc: "{properties: the CSS properties read, limitations: what is never done}.", PermDoc: "none",
			Doc:      "What of HTML and CSS a dom document does not do. doc.unsupported() lists what one page used of it.",
			Examples: []Example{{JS: `console.log(dom.unsupported().limitations)`, Lua: `local limits = dom.unsupported().limitations`}},
			Handler: func(Ctx, Args) (any, error) {
				return map[string]any{"properties": toAny(dom.SupportedProperties()), "limitations": toAny(dom.Limitations())}, nil
			}},
	)
}

func toAny(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}

// DomCall is dom._call: (doc, node, op, args).
func DomCall(c Ctx, a Args) (any, error) {
	set := domDocs(c)
	id, op := int(a.Num(0)), a.Str(2)
	d := set.docs[id]
	if op == "close" {
		delete(set.docs, id)
		return dom.Result{}, nil
	}
	if d == nil {
		return nil, errors.New("the document is closed")
	}
	args, _ := a.at(3).([]any)
	return d.Call(int(a.Num(1)), op, args)
}

// domTS types the objects dom.create gives (abi/tsdecls.go puts them in namespace wpmu).
const domTS = `
/** An event of a dom document. change and input have the new value in target.value or target.checked. */
interface DomEvent { type: string; target: DomNode; currentTarget: DomNode | DomDocument; detail?: unknown; key?: string; defaultPrevented: boolean; preventDefault(): void; stopPropagation(): void; stopImmediatePropagation(): void }
type DomListener = (event: DomEvent) => void | boolean;
interface DomClassList { add(...names: string[]): void; remove(...names: string[]): void; toggle(name: string, on?: boolean): boolean; contains(name: string): boolean; replace(from: string, to: string): boolean; item(i: number): string | null; readonly length: number; readonly value: string }
type DomStyle = { setProperty(name: string, value: string): void; getPropertyValue(name: string): string; removeProperty(name: string): string; cssText: string } & { [property: string]: any };
interface DomQueries { querySelector(selector: string): DomNode | null; querySelectorAll(selector: string): DomNode[]; getElementsByClassName(names: string): DomNode[]; getElementsByTagName(tag: string): DomNode[]; contains(node: DomNode): boolean; addEventListener(type: string, fn: DomListener, options?: { once?: boolean }): void; removeEventListener(type: string, fn: DomListener): void }
interface DomNode extends DomQueries {
  readonly nodeType: number; readonly nodeName: string; readonly tagName: string | null; readonly ownerDocument: DomDocument;
  id: string; className: string; title: string; name: string; type: string; src: string; href: string; alt: string; placeholder: string; htmlFor: string; role: string;
  textContent: string; innerText: string; innerHTML: string; readonly outerHTML: string; value: string; checked: boolean; disabled: boolean; hidden: boolean; selected: boolean;
  readonly parentNode: DomNode | null; readonly parentElement: DomNode | null; readonly childNodes: DomNode[]; readonly children: DomNode[]; readonly childElementCount: number;
  readonly firstChild: DomNode | null; readonly lastChild: DomNode | null; readonly firstElementChild: DomNode | null; readonly lastElementChild: DomNode | null;
  readonly nextSibling: DomNode | null; readonly previousSibling: DomNode | null; readonly nextElementSibling: DomNode | null; readonly previousElementSibling: DomNode | null; readonly isConnected: boolean;
  /** Nothing is measured: scrollHeight is a large number, and scrolling a box there makes it follow its newest content. */
  scrollTop: number; readonly scrollHeight: number; scrollIntoView(): void;
  getAttribute(name: string): string | null; setAttribute(name: string, value: string): void; hasAttribute(name: string): boolean; removeAttribute(name: string): void; toggleAttribute(name: string, on?: boolean): boolean; getAttributeNames(): string[];
  readonly classList: DomClassList; style: DomStyle; readonly dataset: Record<string, string>;
  matches(selector: string): boolean; closest(selector: string): DomNode | null;
  appendChild(child: DomNode): DomNode; insertBefore(child: DomNode, before: DomNode | null): DomNode; removeChild(child: DomNode): DomNode; replaceChild(child: DomNode, old: DomNode): DomNode; remove(): void;
  append(...nodes: (DomNode | string)[]): void; prepend(...nodes: (DomNode | string)[]): void; replaceChildren(...nodes: (DomNode | string)[]): void; before(...nodes: (DomNode | string)[]): void; after(...nodes: (DomNode | string)[]): void; replaceWith(...nodes: (DomNode | string)[]): void;
  insertAdjacentHTML(where: string, html: string): void; insertAdjacentElement(where: string, node: DomNode): void; insertAdjacentText(where: string, text: string): void; cloneNode(deep?: boolean): DomNode;
  click(): void; dispatchEvent(event: { type: string; detail?: unknown }): boolean; focus(): void; blur(): void;
  onclick: DomListener | null; onchange: DomListener | null; oninput: DomListener | null; onsubmit: DomListener | null;
}
interface DomDocument extends DomQueries {
  readonly body: DomNode; readonly head: DomNode; readonly documentElement: DomNode;
  getElementById(id: string): DomNode | null; createElement(tag: string): DomNode; createTextNode(text: string): DomNode; createDocumentFragment(): DomNode;
  getComputedStyle(node: DomNode): DomStyle;
  /** The component tree of the page: mount it with wpmu.ui._raw.mount or in a window. */
  compile(): unknown;
  /** The patches since the last compile() or changes(), for wpmu.ui._raw.patch. */
  changes(): unknown[];
  /** What this page used that is not done. */
  unsupported(): string[];
  close(): void;
}`
