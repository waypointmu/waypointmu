// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"slices"
	"strconv"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
)

// Surfaces: which arrangement of the choices file a front end uses.
const (
	Desktop  = "desktop"  // logical pixels
	Terminal = "terminal" // cells
)

// Colour tiers (section 3.2.14), lowest first.
var colourTiers = []string{"mono", "ansi16", "ansi256", "truecolor"}

// BaseFeatures are the cairn feature sets the engine implements for any front end that draws
// the model. A front end adds "animation" and "frames" only when it implements all of them
// (section 3.2.11, rule 1).
var BaseFeatures = []string{"layout", "widgets", "fallbacks", "actions", "panels", "localdata", "hit", "widgetdefs", "slots", "skins", "linked", ComponentsFeature}

// Caps is what a front end can draw. Layouts are chosen by it.
type Caps struct {
	Client  string   // the name sent in Core.Hello, for audience="client"
	Surface string   // Desktop or Terminal
	Classes []string // "graphical", "cell", "text"
	Colour  string   // "mono", "ansi16", "ansi256", "truecolor"
	Cols    int      // width in cells
	// Features are the claimed feature sets; nil means BaseFeatures.
	Features []string
	// Widgets are the optional widgets drawn: "joystick", "radar", "lights", "viewscreen".
	Widgets []string
	// Anchored is a front end that places a drawing's children over the drawing's anchors (3.2.21)
	// without being "graphical": a terminal that paints the art in sub-cell pixels. It is given a
	// package's widget whether or not the drawing has character art.
	Anchored      bool
	ReducedMotion bool
	// Compact is a window with no room for a whole screen (a phone, an upright tablet): a place
	// shows its widgets instead, and what the player chose is kept for when there is room.
	Compact bool
}

func (c Caps) features() []string {
	if c.Features == nil {
		return BaseFeatures
	}
	return c.Features
}

func (c Caps) has(feature string) bool { return slices.Contains(c.features(), feature) }

// meets reports whether the front end meets one requirement token.
func (c Caps) meets(token string) bool {
	if i := slices.Index(colourTiers, token); i >= 0 {
		have := slices.Index(colourTiers, c.Colour)
		if slices.Contains(c.Classes, "graphical") {
			have = len(colourTiers) - 1
		}
		return max(have, 0) >= i
	}
	switch token {
	case "graphical", "cell", "text":
		return slices.Contains(c.Classes, token)
	}
	return c.has(token)
}

func (c Caps) meetsAll(tokens []string) bool {
	return !slices.ContainsFunc(tokens, func(t string) bool { return !c.meets(t) })
}

// choose picks an alternative of one kind ("layout" or "widgets") of a view: a client one
// first, else the most specific whose requirements are met, ties in document order.
func (c Caps) choose(v gmcpplus.View, kind string) (gmcpplus.Alternative, bool) {
	var best gmcpplus.Alternative
	found := false
	for _, a := range v.Layouts {
		k := a.Kind
		if k == "" {
			k = "layout"
		}
		if k != kind || !c.meetsAll(a.Needs()) {
			continue
		}
		if a.Audience == "client" {
			if strings.EqualFold(a.For, c.Client) {
				return a, true
			}
			continue
		}
		if !found || len(a.Needs()) > len(best.Needs()) {
			best, found = a, true
		}
	}
	return best, found
}

// switchAttrs are the tests of <when> and <variant>; their other attributes override props.
var switchAttrs = []string{"class", "color", "above", "below", "feature", "client"}

// matches evaluates a <when> or <variant> node.
func (c Caps) matches(n gmcpplus.Node) bool {
	for _, k := range switchAttrs {
		v, ok := n.Props[k]
		if !ok {
			continue
		}
		s, _ := v.Str()
		switch k {
		case "class", "color", "feature":
			if !c.meetsAll(strings.Fields(s)) {
				return false
			}
		case "client":
			if !strings.EqualFold(s, c.Client) {
				return false
			}
		case "above", "below":
			w, err := strconv.Atoi(strings.TrimSuffix(s, "c"))
			if err != nil || k == "above" && c.Cols <= w || k == "below" && c.Cols >= w {
				return false
			}
		}
	}
	return true
}
