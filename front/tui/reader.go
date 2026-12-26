// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"math"
	"strings"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
)

var (
	hintFG = display.RGB{R: 0, G: 0, B: 0}
	hintBG = display.RGB{R: 255, G: 215, B: 0}
)

// Linear is the screen-reader form of a Scene (docs/design/04, accessibility): one line per
// meaningful element, in reading order, with its role and value and no drawing characters, so a
// screen reader on the terminal reads it as text. Decorative LCARS shapes are skipped; a frame
// reads as its title bands and navigation.
func Linear(sc Scene) string {
	var out []string
	if f := sc.Frame; f != nil {
		vars, _ := f.Props["vars"].(map[string]ui.Value)
		if top := listText(f.Props["top"]); len(top) > 0 {
			out = append(out, "Screen: "+fill(strings.Join(top, ", "), vars))
		}
		if navs, ok := f.Props["nav"].([]ui.Value); ok && len(navs) > 0 {
			var ls []string
			for _, nv := range navs {
				m, _ := nv.(map[string]ui.Value)
				l := ui.Format(m["label"])
				if ui.Format(m["show"]) == str(f, "current") {
					l += " (current)"
				}
				ls = append(ls, l)
			}
			out = append(out, "Navigation: "+strings.Join(ls, ", "))
		}
	}
	for _, v := range sc.Views {
		title := v.Title
		if title == "" {
			title = v.Window
		}
		head := "Window: " + title
		if sc.Arrange.Focus == v.Window {
			head += " (focused)"
		}
		out = append(out, head)
		out = linearNode(out, v.Root, 1)
	}
	if sc.State != "" && sc.State != "normal" {
		out = append([]string{"Alert: " + sc.State}, out...)
	}
	return strings.Join(out, "\n")
}

func linearNode(out []string, n *ui.Node, depth int) []string {
	if ui.CondHidden(n) {
		return out
	}
	if n.Layout.Hidden {
		return out
	}
	if l := describe(n); l != "" {
		out = append(out, strings.Repeat("  ", depth)+l)
	}
	kids := n.Children
	if n.Widget == "tabs" && len(kids) > 0 {
		sel := 0
		if s, ok := num(n.Props["selected"]); ok {
			sel = int(s)
		}
		kids = kids[min(max(sel, 0), len(kids)-1):][:1]
	}
	for _, k := range kids {
		out = linearNode(out, k, depth+1)
	}
	return out
}

// describe is one element as the reader hears it, or "" for decoration and plain containers.
func describe(n *ui.Node) string {
	if a, ok := n.Props["a11y"].(map[string]ui.Value); ok {
		if l := ui.Format(a["label"]); l != "" {
			return l
		}
	}
	switch n.Widget {
	case "box", "dialog":
		if t := str(n, "title"); t != "" {
			return "Group: " + t
		}
	case "text", "heading", "code", "rich", "notice", "label", "badge":
		return str(n, "value", "text", "template")
	case "link":
		return "Link: " + str(n, "text", "href", "cmd")
	case "console", "textport":
		lines := listText(n.Props["lines"])
		if len(lines) == 0 {
			return "Game text"
		}
		return "Game text, last line: " + lines[len(lines)-1]
	case "gauge", "meter":
		v, _ := num(n.Props["value"])
		mx, ok := num(n.Props["max"])
		if !ok || mx == 0 {
			mx = 100
		}
		pct := ui.Format(math.Round(math.Max(0, math.Min(1, v/mx)) * 100))
		return strings.TrimSpace(str(n, "label", "text") + " " + pct + " percent")
	case "button":
		return "Button: " + str(n, "text", "label")
	case "toggle":
		state := "off"
		if v, _ := n.Props["value"].(bool); v {
			state = "on"
		}
		return "Switch: " + str(n, "text") + ", " + state
	case "select":
		return "Choice: " + str(n, "value")
	case "slider":
		return "Slider: " + str(n, "value")
	case "input":
		return "Text field: " + str(n, "placeholder")
	case "cmdline":
		return "Command line"
	case "list", "bar-list", "table":
		rows, _ := n.Props["rows"].([]ui.Value)
		return "List, " + ui.Format(float64(len(rows))) + " items"
	case "tree":
		return "Tree: " + strings.Join(listText(n.Props["nodes"]), ", ")
	case "kv":
		return "Details"
	case "menu":
		return "Menu: " + strings.Join(listText(n.Props["items"]), ", ")
	case "menubar":
		return "Menu bar: " + strings.ReplaceAll(strings.Join(listText(n.Props["menus"]), ", "), "&", "")
	case "statusbar":
		return "Status: " + strings.Join(listText(n.Props["segments"]), ", ")
	case "editor":
		return "Editor, " + ui.Format(float64(strings.Count(str(n, "value"), "\n")+1)) + " lines"
	case "radar":
		cs, _ := n.Props["contacts"].([]ui.Value)
		return "Radar, " + ui.Format(float64(len(cs))) + " contacts"
	case "image", "sprite", "scene", "canvas", "mud3d":
		return "Image: " + str(n, "alt")
	case "mapview":
		return "Map: " + str(n, "alt")
	case "map":
		return "Map: " + str(n, "here")
	case "band":
		if t := str(n, "text"); t != "" {
			return t
		}
	}
	return ""
}
