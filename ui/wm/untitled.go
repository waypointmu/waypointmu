// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import "github.com/waypointmu/waypointmu/ui"

// Untitled reports whether a window asks for no title bar of its own: its chrome has no title
// ("none", or "border" for edges only), or its content says so with the style
// "-wpmu-titlebar: off", on the root or just inside it. A front end then draws the bar only while
// the window is pointed at or has the focus. The player's own "Title bar" choice wins over this.
func Untitled(chrome string, root *ui.Node) bool {
	return chrome == "none" || chrome == "border" || untitledNode(root, 0)
}

func untitledNode(n *ui.Node, depth int) bool {
	if n == nil {
		return false
	}
	st, _ := n.Props["style"].(map[string]ui.Value)
	css, _ := st["css"].(map[string]ui.Value)
	if css["-wpmu-titlebar"] == "off" {
		return true
	}
	if depth >= 2 {
		return false
	}
	for _, k := range n.Children {
		if untitledNode(k, depth+1) {
			return true
		}
	}
	return false
}
