// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// Resolving a layout to what is drawn now. A screen is never refused (section 3.2.5): for
// anything that cannot be done, the nearest thing is done, or that one thing is left out and
// reported once.

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/ui/mudart"
)

const (
	maxNodes    = 4000 // of one model
	maxRows     = 512  // copies of a repeat
	maxFallback = 8
)

// target is what an id of the last model does.
type target struct {
	pkg    *pack
	nav    *pack
	region string // where show acts
	reads  []string
	on     []gmcpplus.Action
	tokens map[string]string
	key    string
	local  string
	// a drawing
	hits  []gmcpplus.Hit
	def   *gmcpplus.Def
	owner *pack // whose files and functions the definition uses
	// the definition's rows, to give a click its row
	rows  map[string]map[string]*defRow // repeat ref -> key
	props map[string]any
	value any // the node's value, when the event carries none
}

type builder struct {
	w     *World
	count int
	ids   map[string]bool
	// textports are the ids of the textport nodes met, in order
	textports []*Node
	targets   map[string]*target
	changes   []change
	values    map[string]any
	static    bool // the install-time check: report, call nothing
	// how the screens move the textport
	expand, shrink *Motion
	finishes       map[string]finish // region \x00 ref of transitions with on-finish
}

type change struct {
	pkg, fn string
	node    string
	from    any
	to      any
}

func (w *World) builder() *builder {
	return &builder{w: w, ids: map[string]bool{}, targets: map[string]*target{}, values: map[string]any{}, finishes: map[string]finish{}}
}

// unique makes an id unique in the model, reporting a repeat the package wrote.
func (b *builder) unique(pkg, layout, prefix, local string) string {
	id := prefix + local
	if local == "" {
		id = prefix + "_" + strconv.Itoa(b.count)
	}
	if b.ids[id] {
		if local != "" {
			b.w.code(pkg, "DUPLICATE_ID", layout+":"+local)
		}
		for i := 2; b.ids[id]; i++ {
			id = fmt.Sprintf("%s%s_%d_%d", prefix, local, b.count, i)
		}
	}
	b.ids[id] = true
	return id
}

type layoutCtx struct {
	sc     scope
	layout string
	prefix string
	region string
	show   string // the region show acts on
	// what the layout's alternative requires of the component system (components.go)
	components, flex bool
	// slots fills a slot with the screen of another region; nil: no slots here
	slots func(region string) *Screen
	// tokens carried between linked packages, under and over the layout's own
	under, over []layer
}

// switched applies the first <when> or <variant> child that matches (section 3.2.12) and
// returns the node's properties and children as they then are.
func (b *builder) switched(n gmcpplus.Node) (map[string]gmcpplus.Value, []gmcpplus.Node) {
	isSwitch := func(k gmcpplus.Node) bool { return k.W == "when" || k.W == "variant" }
	if !slices.ContainsFunc(n.Children, isSwitch) {
		return n.Props, n.Children
	}
	props := n.Props
	var kids []gmcpplus.Node
	var taken *gmcpplus.Node
	for _, k := range n.Children {
		switch {
		case !isSwitch(k):
			kids = append(kids, k)
		case taken == nil && b.w.e.caps.matches(k):
			taken = &k
			kids = append(kids, k.Children...)
		}
	}
	if taken != nil {
		props = maps.Clone(n.Props)
		if props == nil {
			props = map[string]gmcpplus.Value{}
		}
		for name, v := range taken.Props {
			if !slices.Contains(switchAttrs, name) {
				props[name] = v
			}
		}
		if taken.W == "variant" && len(taken.Children) > 0 {
			kids = taken.Children
		}
	}
	return props, kids
}

func (b *builder) nodes(list []gmcpplus.Node, ctx *layoutCtx, depth int) []*Node {
	var out []*Node
	for _, n := range list {
		out = append(out, b.node(n, ctx, depth)...)
	}
	// order is the position among siblings
	slices.SortStableFunc(out, func(x, y *Node) int {
		a, _ := x.Props["order"].(float64)
		c, _ := y.Props["order"].(float64)
		switch {
		case a < c:
			return -1
		case a > c:
			return 1
		}
		return 0
	})
	return out
}

// pick finds what draws a node: its widget, a fallback, or nothing known. owner is the package
// a definition is from: this one, or a dependency it is linked to.
func (b *builder) pick(n gmcpplus.Node, props map[string]gmcpplus.Value, ctx *layoutCtx) (name string, def *gmcpplus.Def, owner *pack) {
	caps := b.w.e.caps
	// a front end without pixels draws a definition only when its art has characters; an Anchored
	// one is a terminal that paints vector art itself, so any drawing it can read will do
	draws := func(d *gmcpplus.Def, from *pack) bool {
		return caps.has("widgetdefs") && d.Art != "" &&
			(slices.Contains(caps.Classes, "graphical") || from.hasCells(d.Art) || caps.Anchored && from.hasDrawing(d.Art))
	}
	tries := []string{n.W}
	if d, from := b.w.def(ctx.sc.pkg, n.W); d != nil {
		if draws(d, from) {
			return n.W, d, from
		}
		tries = append(tries, strings.Fields(d.Fallback)...)
	}
	if f, ok := props["fallback"]; ok {
		s, _ := f.Str()
		tries = append(tries, strings.Fields(s)...)
	}
	for i, t := range tries {
		if i > maxFallback {
			break
		}
		if caps.draws(t) {
			return t, nil, nil
		}
		if d, from := b.w.def(ctx.sc.pkg, t); d != nil && i > 0 && draws(d, from) {
			return t, d, from
		}
	}
	return "", nil, nil
}

func (b *builder) node(n gmcpplus.Node, ctx *layoutCtx, depth int) []*Node {
	pkg := ctx.sc.pkg.id
	if b.count++; b.count > maxNodes || depth > gmcpplus.MaxDepth {
		b.w.report(pkg, "feature", "layout "+ctx.layout, "limit_exceeded")
		return nil
	}
	switch n.W {
	case "when", "variant": // at the top of a screen
		if !b.w.e.caps.matches(n) {
			return nil
		}
		return b.nodes(n.Children, ctx, depth+1)
	case "use": // only a widget set has these (widgetSet)
		return nil
	}
	sc := ctx.sc
	props, kids := b.switched(n)
	if v, ok := props["show-if"]; ok && sc.eval(v) != true && Text(sc.eval(v)) != "true" && !b.static {
		return nil
	}
	widget, def, owner := b.pick(n, props, ctx)
	if widget != n.W || def == nil && !b.w.e.caps.draws(n.W) {
		b.w.report(pkg, "widget", n.W, "unsupported_widget")
	}
	out := &Node{Local: n.ID, Anchor: n.Anchor, Widget: widget}
	if widget != n.W {
		out.Asked = n.W
	}
	if widget == "" {
		// its text rendering: a column of its children, a label with its label, or nothing
		if len(kids) > 0 {
			widget, out.Widget = "vbox", "vbox"
		} else if v, ok := props["label"]; ok {
			widget, out.Widget = "label", "label"
			props = map[string]gmcpplus.Value{"text": v}
		} else {
			return nil
		}
	}
	out.ID = b.unique(pkg, ctx.layout, ctx.prefix, n.ID)
	var bound []string
	for _, v := range props {
		bound = bindings(bound, v)
	}
	if def != nil {
		for _, r := range def.Repeats {
			bound = bindings(bound, r.Rows)
		}
	}
	slices.Sort(bound)
	out.Binds = describeBinds(props, def)
	out.Unavailable = b.w.whyAny(bound)
	if why, disabled := b.w.blockedBy(n.On, ""); why != "" {
		out.Unavailable, out.Disabled = why, disabled
	}
	if v, ok := props["key"]; ok {
		out.Key = Text(sc.eval(v))
	}
	if v, ok := props["accessible-name"]; ok {
		out.Name = Text(sc.eval(v))
	}
	tg := &target{pkg: sc.pkg, nav: sc.nav, region: ctx.show, reads: sc.reads, tokens: sc.tokens, key: out.Key, local: n.ID}

	if def != nil {
		out.Widget = "drawing"
		if out.Asked == "" {
			out.Asked = n.W
		}
		out.Props = map[string]any{}
		used := b.defProps(def, props, &sc)
		for k, v := range common(ctx.flex) {
			if val, ok := props[k]; ok && !slices.ContainsFunc(def.Props, func(p gmcpplus.DefProp) bool { return p.Name == k }) {
				if c, ok := coerce(sc.eval(val), v); ok {
					out.Props[k] = c
				}
			}
		}
		for name := range props {
			if _, known := common(ctx.flex)[name]; !known && !slices.Contains(metaAttrs, name) &&
				!slices.ContainsFunc(def.Props, func(p gmcpplus.DefProp) bool { return p.Name == name }) {
				b.w.code(pkg, "PROP_DROPPED", n.W+"."+name)
			}
		}
		tg.owner = owner
		inside := sc
		inside.code = owner
		out.Drawing = b.drawDef(def, used, out.ID, inside, tg)
		tg.on = n.On
		for _, a := range n.On {
			out.Events = appendOnce(out.Events, a.Event)
		}
		tg.value = used["value"]
		// children anchored to a layer of the drawing are placed over it (3.2.21), in pixels only
		for _, k := range kids {
			if k.Anchor == "" || !(b.w.e.caps.Anchored || slices.Contains(b.w.e.caps.Classes, "graphical")) {
				b.w.code(pkg, "CHILDREN_DROPPED", n.W)
				continue
			}
			out.Children = append(out.Children, b.node(k, ctx, depth+1)...)
		}
		b.targets[out.ID] = tg
		return []*Node{out}
	}

	spec := vocabulary[widget]
	out.Props = map[string]any{}
	declared := props
	// a package widget drawn by its fallback keeps its defaults
	if d, _ := b.w.def(sc.pkg, n.W); d != nil {
		for _, p := range d.Props {
			if p.Default != "" {
				if _, set := declared[p.Name]; !set {
					declared = maps.Clone(declared)
					if declared == nil {
						declared = map[string]gmcpplus.Value{}
					}
					declared[p.Name] = gmcpplus.Lit(p.Default)
				}
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		v := declared[name]
		if slices.Contains(metaAttrs, name) {
			continue
		}
		if name == "columns" && widget == "table" {
			if len(n.Columns) == 0 {
				for _, c := range strings.Fields(Text(sc.eval(v))) {
					out.Columns = append(out.Columns, gmcpplus.Column{Key: c, Title: c})
				}
			}
			continue
		}
		kind, ok := spec.props[name]
		if !ok {
			kind, ok = common(ctx.flex)[name]
		}
		if !ok && !spec.optional {
			code := "PROP_DROPPED"
			if v.Kind != gmcpplus.Literal {
				code = "BIND_DROPPED"
			}
			b.w.code(pkg, code, widget+"."+name)
			continue
		}
		val := sc.eval(v)
		if val == nil {
			continue // no data yet: not an error
		}
		c, good := coerce(val, kind)
		if !good {
			b.w.code(pkg, "VALUE_DROPPED", widget+"."+name)
			continue
		}
		out.Props[name] = c
	}
	if len(n.Columns) > 0 && widget == "table" {
		out.Columns = n.Columns
	}
	for _, r := range spec.required {
		_, set := declared[r]
		if set || r == "columns" && len(out.Columns) > 0 {
			continue
		}
		b.w.code(pkg, "REQUIRED_FILLED", widget+"."+r)
		switch {
		case r == "columns":
			out.Columns = []gmcpplus.Column{}
		case spec.props[r] == rowsProp:
			out.Props[r] = []any{}
		case spec.props[r] == numberProp:
			out.Props[r] = 0.0
		case spec.props[r] == boolProp:
			out.Props[r] = false
		default:
			out.Props[r] = ""
		}
	}
	for _, a := range n.On {
		if !spec.optional && !slices.Contains(spec.events, a.Event) {
			b.w.code(pkg, "EVENT_DROPPED", widget+"."+a.Event)
			continue
		}
		tg.on = append(tg.on, a)
		out.Events = appendOnce(out.Events, a.Event)
	}
	tg.value = out.Props["value"]
	switch {
	case widget == "viewscreen":
		out.Hosts = []string{sc.pkg.id}
		for _, d := range b.w.deps(sc.pkg) {
			out.Hosts = append(out.Hosts, d.id)
		}
	case widget == "textport":
		b.textports = append(b.textports, out)
	case widget == "slot":
		region := Text(out.Props["region"])
		if region == "" {
			region = RegionMain
		}
		if ctx.slots != nil {
			out.Slot = ctx.slots(region)
		}
	case spec.container:
		out.Children = b.nodes(kids, ctx, depth+1)
	case len(kids) > 0 && !spec.optional:
		b.w.code(pkg, "CHILDREN_DROPPED", widget)
	}
	if fn, ok := declared["on-change"]; ok && !b.static && (!sc.pkg.Skin || len(b.w.deps(sc.pkg)) > 0) {
		b.watch(sc.pkg.id, Text(fn.Lit), out)
	}
	b.targets[out.ID] = tg
	return []*Node{out}
}

// watch calls on-change when a bound node's value changed since the last model.
func (b *builder) watch(pkg, fn string, n *Node) {
	v, ok := n.Props["value"]
	for _, k := range []string{"text", "rows"} {
		if !ok {
			v, ok = n.Props[k]
		}
	}
	key := pkg + "\x00" + n.ID
	b.values[key] = v
	if old, had := b.w.values[key]; had && Text(old) != Text(v) {
		node := n.Local
		if node == "" {
			node = n.ID
		}
		b.changes = append(b.changes, change{pkg: pkg, fn: fn, node: node, from: old, to: v})
	}
}

func appendOnce(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

// coerce gives a value the type a property takes; XML attributes are strings.
func coerce(v any, k propKind) (any, bool) {
	switch k {
	case textProp:
		if _, ok := v.(map[string]any); ok {
			return nil, false
		}
		return Text(v), true
	case numberProp:
		switch x := v.(type) {
		case float64:
			return x, true
		case int:
			return float64(x), true
		case string:
			if f, ok := number(x); ok {
				return f, true
			}
		}
		return nil, false
	case boolProp:
		switch x := v.(type) {
		case bool:
			return x, true
		case string:
			if x == "true" || x == "false" {
				return x == "true", true
			}
		}
		return nil, false
	case rowsProp:
		switch v.(type) {
		case []any, map[string]any:
			return v, true
		case string:
			if v == "" {
				return []any{}, true
			}
		}
		return nil, false
	}
	return v, true
}

func (b *builder) defProps(d *gmcpplus.Def, props map[string]gmcpplus.Value, sc *scope) map[string]any {
	out := map[string]any{}
	for _, p := range d.Props {
		var v any
		if given, ok := props[p.Name]; ok {
			v = sc.eval(given)
		}
		if v == nil && p.Default != "" {
			v = p.Default
		}
		if v != nil {
			out[p.Name] = v
		}
	}
	return out
}

var partAttrs = []string{"fill", "stroke", "opacity", "text", "x", "y", "rotate", "scale", "visible", "width", "height"}

func (b *builder) attrs(sc scope, p gmcpplus.Part) map[string]any {
	out := map[string]any{}
	for name, v := range p.Attrs {
		if !slices.Contains(partAttrs, name) {
			b.w.code(sc.pkg.id, "PROP_DROPPED", "part."+name)
			continue
		}
		val := sc.eval(v)
		if val == nil {
			continue
		}
		switch name {
		case "opacity", "x", "y", "rotate", "scale", "width", "height":
			c, ok := coerce(val, numberProp)
			if !ok {
				b.w.code(sc.pkg.id, "VALUE_DROPPED", "part."+name)
				continue
			}
			out[name] = c
		case "visible":
			out[name] = val != false && val != "false" && val != 0.0 && val != ""
		default:
			out[name] = Text(val)
		}
	}
	return out
}

// rowsOf lists rows with their keys: an array of objects is keyed by name, else the index; an
// object by its keys, numbers numerically.
func rowsOf(v any) []defRow {
	var out []defRow
	switch x := v.(type) {
	case []any:
		seen := map[string]bool{}
		for i, r := range x[:min(len(x), maxRows)] {
			key := strconv.Itoa(i)
			if m, ok := r.(map[string]any); ok {
				if name, ok := m["name"].(string); ok && name != "" && !seen[name] {
					key = name
				}
			}
			seen[key] = true
			out = append(out, defRow{value: r, key: key, index: i})
		}
	case map[string]any:
		keys := slices.SortedFunc(maps.Keys(x), func(a, b string) int {
			n, aok := number(a)
			m, bok := number(b)
			switch {
			case aok && bok && n < m:
				return -1
			case aok && bok && n > m:
				return 1
			case aok != bok && aok:
				return -1
			case aok != bok:
				return 1
			}
			return strings.Compare(a, b)
		})
		for i, k := range keys[:min(len(keys), maxRows)] {
			out = append(out, defRow{value: x[k], key: k, index: i})
		}
	}
	return out
}

// drawDef turns a widget definition and its properties into what to apply to its drawing.
func (b *builder) drawDef(d *gmcpplus.Def, props map[string]any, id string, sc scope, tg *target) *Drawing {
	sc.props = props
	sc.noFn = b.static
	parts, rows, hits := map[string]any{}, map[string]any{}, map[string]any{}
	for _, p := range d.Parts {
		if p.Ref == "" {
			continue
		}
		s := sc
		s.ref = p.Ref
		parts[p.Ref] = merge(parts[p.Ref], b.attrs(s, p))
	}
	tg.def, tg.props = d, props
	tg.rows = map[string]map[string]*defRow{}
	for _, r := range d.Repeats {
		list := []any{}
		byKey := map[string]*defRow{}
		for _, row := range rowsOf(sc.eval(r.Rows)) {
			if b.count++; b.count > maxNodes {
				break
			}
			s := sc
			s.row = &row
			self := map[string]any{}
			if r.StepX != 0 {
				self["x"] = float64(row.index) * r.StepX
			}
			if r.StepY != 0 {
				self["y"] = float64(row.index) * r.StepY
			}
			inner := []any{}
			for _, p := range r.Parts {
				s.ref = p.Ref
				a := b.attrs(s, p)
				if p.Ref != "" {
					inner = append(inner, map[string]any{"ref": p.Ref, "attrs": a})
					continue
				}
				for k, v := range a {
					if step, ok := self[k].(float64); ok && (k == "x" || k == "y") {
						n, _ := v.(float64)
						v = step + n
					}
					self[k] = v
				}
			}
			byKey[row.key] = &row
			list = append(list, map[string]any{"key": row.key, "value": row.value, "self": self, "parts": inner,
				"clickable": len(r.On) > 0})
		}
		rows[r.Ref] = list
		tg.rows[r.Ref] = byKey
	}
	from := sc.pkg
	if sc.code != nil {
		from = sc.code
	}
	out := &Drawing{Package: from.id, Art: d.Art, Target: id}
	tg.hits = d.Hits
	out.Hits = b.hitInfo(sc, d.Hits, hits)
	out.State = mudart.State{Parts: parts, Rows: rows, Hits: hits}
	return out
}

func (b *builder) hitInfo(sc scope, list []gmcpplus.Hit, into map[string]any) []HitInfo {
	var out []HitInfo
	for _, h := range list {
		value := h.Value
		if value == "" {
			value = h.Ref
		}
		name := h.Name
		if strings.Contains(name, "{") { // a binding, such as {@prop:text} in a widget definition
			parse := gmcpplus.ParseValue
			if sc.props != nil {
				parse = gmcpplus.ParseDefValue
			}
			name = Text(sc.eval(parse(name)))
		}
		info := HitInfo{Ref: h.Ref, Value: value, Key: h.Key, Name: name, DownScale: h.DownScale}
		info.Unavailable, _ = b.w.blockedBy(h.On, "click")
		if h.HoverFill != nil {
			info.HoverFill = sc.eval(*h.HoverFill)
		}
		into[h.Ref] = map[string]any{"value": value, "name": name}
		out = append(out, info)
	}
	return out
}

func merge(old any, add map[string]any) map[string]any {
	m, _ := old.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	maps.Copy(m, add)
	return m
}

// tokens are the static tokens under the current palette.
func tokens(l *gmcpplus.Layout, sc *scope) (map[string]string, []string) {
	out := maps.Clone(l.Tokens)
	if out == nil {
		out = map[string]string{}
	}
	p := l.Palettes
	if p == nil {
		return out, nil
	}
	name := p.Default
	if p.By != nil {
		if v := Text(sc.read(p.By)); p.Sets[v] != nil {
			name = v
		}
	}
	maps.Copy(out, p.Sets[name])
	return out, p.Edge
}

// fontsFor finds the packaged files of a screen's font tokens: in its own package, those it is
// linked to, and the look package in use, whose tokens its screens may carry.
func (w *World) fontsFor(p *pack, tokens map[string]string) []Font {
	var out []Font
	for _, token := range []string{"font.body", "font.mono"} {
		name := tokens[token]
		if name == "" {
			continue
		}
		from := append([]*pack{p}, w.deps(p)...)
		if l := w.look(); l != nil && slices.Contains(w.deps(l), p) {
			from = append(from, l)
		}
		for _, q := range from {
			if file := q.font(name); file != "" {
				out = append(out, Font{Token: token, Family: name, Package: q.id, File: file})
				break
			}
		}
	}
	return out
}

// screen resolves one screen of a layout.
func (b *builder) screen(l *gmcpplus.Layout, s gmcpplus.Screen, ctx *layoutCtx) *Screen {
	sc := &ctx.sc
	own, marks := tokens(l, sc)
	tok, edge := stack(ctx.under, layer{own, marks}, ctx.over)
	sc.tokens = tok
	out := &Screen{Region: ctx.region, Package: sc.pkg.id, ID: s.ID, Title: s.Title, Tokens: tok, Edge: edge}
	out.Fonts = b.w.fontsFor(sc.pkg, tok)
	root := s.Root
	if ctx.components {
		root = b.expandComponents(root, sc)
	}
	// a screen with a slot shows views in the slot's region
	if r := slotRegion(root, 0); r != "" {
		ctx.show = r
	}
	out.Nodes = b.nodes(root, ctx, 0)
	if out.Nodes == nil {
		out.Nodes = []*Node{}
	}
	b.decorate(l, out, ctx)
	return out
}

func slotRegion(list []gmcpplus.Node, depth int) string {
	for _, n := range list {
		if n.W == "slot" {
			if r, _ := n.Props["region"].Str(); r != "" {
				return r
			}
			return RegionMain
		}
		if depth < gmcpplus.MaxDepth {
			if r := slotRegion(n.Children, depth+1); r != "" {
				return r
			}
		}
	}
	return ""
}

// textportMotion reads a layout's transitions of the textport, which every front end that
// moves it may follow, and returns how many there were.
func (b *builder) textportMotion(l *gmcpplus.Layout) int {
	n := 0
	for _, t := range l.Transitions {
		if t.Ref != "textport" {
			continue
		}
		n++
		m := Motion{MS: 200, Ease: t.Ease}
		if t.MS != nil {
			m.MS = max(0, min(*t.MS, gmcpplus.MaxMS))
		}
		if b.w.e.caps.ReducedMotion {
			m.MS = 0
		}
		for on := range strings.SplitSeq(t.On, "|") {
			switch on {
			case "expand":
				b.expand = &m
			case "shrink":
				b.shrink = &m
			}
		}
	}
	return n
}

// declaredTriggers drops the gmcp:<name> triggers no <listen> of the package covers (SPEC.3
// 3.2.17).
func declaredTriggers(p *pack, on string) string {
	var out []string
	for t := range strings.SplitSeq(on, "|") {
		t = strings.TrimSpace(t)
		if name, ok := strings.CutPrefix(t, "gmcp:"); !ok || gmcp.Listened(p.set.GMCP.Listen, name) {
			out = append(out, t)
		}
	}
	return strings.Join(out, "|")
}

// decorate adds a layout's drawing, hits, effects, transitions and states to a screen.
func (b *builder) decorate(l *gmcpplus.Layout, out *Screen, ctx *layoutCtx) {
	sc := ctx.sc
	pkg := sc.pkg.id
	caps := b.w.e.caps
	if l.Art != "" {
		parts, hits := map[string]any{}, map[string]any{}
		for _, p := range l.Parts {
			a := map[string]any{}
			for name, v := range map[string]*gmcpplus.Value{"fill": p.Fill, "stroke": p.Stroke} {
				if v != nil {
					if x := sc.eval(*v); x != nil {
						a[name] = Text(x)
					}
				}
			}
			parts[p.Ref] = merge(parts[p.Ref], a)
		}
		id := b.unique(pkg, ctx.layout, ctx.prefix, "art")
		d := &Drawing{Package: pkg, Art: l.Art, Target: id}
		d.Hits = b.hitInfo(sc, l.Hits, hits)
		states, anims := []any{}, []any{}
		if caps.has("animation") {
			for _, a := range l.ArtStates {
				if sc.holds(a.Condition) {
					states = append(states, a.Name)
				}
			}
			for _, p := range l.Plays {
				if sc.holds(p.Condition) {
					anims = append(anims, map[string]any{"id": p.Animation, "play": true})
				}
			}
		}
		d.State = mudart.State{Parts: parts, Hits: hits, States: states, Animations: anims}
		out.Art = d
		b.targets[id] = &target{pkg: sc.pkg, nav: sc.nav, region: ctx.show, reads: sc.reads, tokens: sc.tokens, hits: l.Hits}
	}
	known := map[string]bool{"textport": true}
	var walk func(list []*Node)
	walk = func(list []*Node) {
		for _, n := range list {
			known[n.Local], known[n.Anchor] = true, true
			walk(n.Children)
		}
	}
	walk(out.Nodes)
	for _, p := range l.Parts {
		known[p.Ref] = true
	}
	for _, h := range l.Hits {
		known[h.Ref] = true
	}
	moves := b.textportMotion(l)
	animation := caps.has("animation")
	if !animation && len(l.Animate)+len(l.Transitions)-moves+len(l.States)+len(l.ArtStates)+len(l.Plays) > 0 {
		b.w.report(pkg, "feature", "animation", "unsupported_animation")
		return
	}
	for _, a := range l.Animate {
		switch {
		case !slices.Contains(gmcpplus.Effects, a.Effect):
			b.w.code(pkg, "EFFECT_UNKNOWN", a.Effect)
			continue
		case !known[a.Ref] && l.Art == "":
			b.w.code(pkg, "EFFECT_NO_TARGET", a.Ref)
			continue
		}
		if a.On == "" && !sc.holds(a.Condition) {
			continue
		}
		if a.On != "" {
			if a.On = declaredTriggers(sc.pkg, a.On); a.On == "" {
				continue // it must not become an effect that always holds
			}
		}
		e := Effect{Ref: a.Ref, Effect: a.Effect, Period: a.Period, On: a.On, For: a.For}
		if caps.ReducedMotion {
			e.Period *= 4
			e.Static = a.Effect == "flicker" || a.Effect == "blink" || a.Effect == "scan"
		}
		out.Effects = append(out.Effects, e)
	}
	cycle := gmcpplus.AfterCycle(l.Transitions) != ""
	if cycle {
		b.w.report(pkg, "feature", l.ID, "transition_cycle")
	}
	budget := gmcpplus.MaxTransitions
	valid := func(ref, ease string, ms *int, sets ...map[string]any) bool {
		if !gmcpplus.ValidEase(ease) {
			b.w.report(pkg, "feature", ease, "unknown_easing")
			return false
		}
		if ms != nil && (*ms < 0 || *ms > gmcpplus.MaxMS) || budget <= 0 {
			b.w.report(pkg, "feature", ref, "limit_exceeded")
			return false
		}
		for _, m := range sets {
			for k := range m {
				if !slices.Contains(gmcpplus.Properties, k) {
					b.w.report(pkg, "feature", k, "unsupported_property")
					return false
				}
			}
		}
		budget--
		return true
	}
	for _, t := range l.Transitions {
		if t.On != "" {
			if t.On = declaredTriggers(sc.pkg, t.On); t.On == "" {
				continue
			}
		}
		if !(cycle && t.After != "") && valid(t.Ref, t.Ease, t.MS, t.To, t.From) {
			out.Transitions = append(out.Transitions, t)
			if t.OnFinish != "" && !b.static && (!sc.pkg.Skin || len(b.w.deps(sc.pkg)) > 0) {
				b.finishes[ctx.region+"\x00"+t.Ref] = finish{pkg, t.OnFinish}
			}
		}
	}
	for _, s := range l.States {
		if valid(s.Ref, s.Ease, s.MS, s.Set) {
			out.States = append(out.States, s)
		}
	}
}

// common is what every node takes; a layout that requires "flex" takes its properties too.
func common(flex bool) map[string]propKind {
	if !flex {
		return commonProps
	}
	out := maps.Clone(commonProps)
	maps.Copy(out, flexProps)
	return out
}

// requires marks what a layout alternative asks of the component system.
func (c *layoutCtx) requires(a gmcpplus.Alternative) {
	needs := a.Needs()
	c.components, c.flex = slices.Contains(needs, ComponentsFeature), slices.Contains(needs, FlexFeature)
}
