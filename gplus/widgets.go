// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import "slices"

type propKind int

const (
	anyProp propKind = iota
	textProp
	numberProp
	boolProp
	rowsProp // an array, or an object keyed by id
)

type widgetSpec struct {
	props     map[string]propKind
	events    []string
	required  []string
	container bool
	optional  bool // drawn only when Caps lists it; takes any property and event
}

// vocabulary is the core widget vocabulary, version 1 (section 3.2.4), and the containers.
var vocabulary = map[string]widgetSpec{
	"vbox":     {container: true, props: map[string]propKind{}},
	"hbox":     {container: true, props: map[string]propKind{}},
	"grid":     {container: true, props: map[string]propKind{"cols": numberProp, "columns": numberProp}},
	"stack":    {container: true, props: map[string]propKind{}},
	"textport": {props: map[string]propKind{"side": textProp}},
	"slot":     {props: map[string]propKind{"region": textProp}},
	"label":    {props: map[string]propKind{"text": textProp}},
	"bar":      {props: map[string]propKind{"value": numberProp, "max": numberProp}, required: []string{"value"}},
	"gauge":    {props: map[string]propKind{"value": numberProp, "max": numberProp}, required: []string{"value"}},
	"graph": {props: map[string]propKind{"value": anyProp, "min": numberProp, "max": numberProp, "samples": numberProp},
		required: []string{"value"}},
	"list": {props: map[string]propKind{"rows": rowsProp, "selectable": boolProp}, events: []string{"select"}, required: []string{"rows"}},
	"table": {props: map[string]propKind{"rows": rowsProp, "selectable": boolProp}, events: []string{"select"},
		required: []string{"rows", "columns"}},
	"button": {props: map[string]propKind{"text": textProp, "enabled": boolProp}, events: []string{"click"}, required: []string{"text"}},
	"toggle": {props: map[string]propKind{"text": textProp, "value": boolProp, "enabled": boolProp}, events: []string{"change"},
		required: []string{"text", "value"}},
	"slider": {props: map[string]propKind{"value": numberProp, "min": numberProp, "max": numberProp, "step": numberProp},
		events: []string{"change"}, required: []string{"value"}},
	"log":        {props: map[string]propKind{"rows": rowsProp, "max": numberProp}, events: []string{"select"}, required: []string{"rows"}},
	"joystick":   {optional: true},
	"radar":      {optional: true},
	"lights":     {optional: true},
	"viewscreen": {optional: true},
}

// commonProps every node takes: layout hints, naming and looks.
var commonProps = map[string]propKind{
	"weight": numberProp, "size": textProp, "gap": textProp, "pad": textProp, "order": numberProp, "label": textProp,
	"title": textProp, "style": textProp, "tone": textProp, "color": textProp, "fill": textProp, "stroke": textProp,
	"side": textProp, "tip": textProp,
}

// metaAttrs are read by the engine and are not properties.
var metaAttrs = []string{"fallback", "show-if", "accessible-name", "key", "on-change", "format", "xmlns"}

// CoreWidgets lists the widgets every client of a class draws.
func CoreWidgets() []string {
	return []string{"bar", "button", "gauge", "graph", "label", "list", "log", "slider", "table", "textport", "toggle"}
}

func (c Caps) draws(widget string) bool {
	s, ok := vocabulary[widget]
	return ok && (!s.optional || slices.Contains(c.Widgets, widget))
}
