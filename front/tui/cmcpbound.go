// SPDX-License-Identifier: GPL-3.0-or-later

package tui

// A cmcp-0.2 screen as the cell renderer (front/tui/cmcpcell) draws it: the extension translates
// a layout pack's screen into a ui tree (every pack node a "cmcp.<widget>" node, the bindings
// evaluated by ui) and reports, per node, what the CMCP Go SDK's pack.BoundNode carries besides
// the bound props: the node's path, its widget after the fallback rule, its layout with the cell
// hint applied, the hint's order and hidden flag, whether it has a show_if, and its actions.
// CmcpBound puts the two together into the bound tree the renderer draws, as pack.BindNode would.

import (
	"encoding/json"
	"maps"

	"github.com/itsnotyoutoday/cmcp/sdks/go/pack"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// CmcpLayout is a node's layout for the cell class (pack.Layout with the cell hint applied).
type CmcpLayout struct {
	Dir     string  `json:"dir"`
	Gap     float64 `json:"gap"`
	Pad     float64 `json:"pad"`
	Weight  float64 `json:"weight"`
	Size    float64 `json:"size"`
	HasSize bool    `json:"has_size"`
	Cols    int     `json:"cols"`
	Rows    int     `json:"rows"`
	Col     int     `json:"col"`
	Row     int     `json:"row"`
	ColSpan int     `json:"colspan"`
	RowSpan int     `json:"rowspan"`
	Align   string  `json:"align"`
}

// CmcpAction is one action of a node's event: its kind ("cmd", "set", "sound", "show") and, for a
// command, the verb.
type CmcpAction struct {
	Kind string `json:"kind"`
	Cmd  string `json:"cmd,omitempty"`
}

// CmcpNodeMeta is what the extension reports of one translated node (cmcp-0.2 layout.ts NodeMeta).
type CmcpNodeMeta struct {
	Path   string                  `json:"path"`
	ID     string                  `json:"id"`
	Label  string                  `json:"label"`
	Widget string                  `json:"widget"`
	Layout CmcpLayout              `json:"layout"`
	Order  *int                    `json:"order"`
	Hidden bool                    `json:"hidden"`
	ShowIf bool                    `json:"show_if"`
	Bound  []string                `json:"bound"`
	On     map[string][]CmcpAction `json:"on"`
}

// DecodeCmcpMeta reads the extension's node metadata (ui node id -> CmcpNodeMeta) from a JSON value.
func DecodeCmcpMeta(v any) (map[string]CmcpNodeMeta, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]CmcpNodeMeta
	return m, json.Unmarshal(b, &m)
}

var actionKinds = map[string]pack.ActionKind{"cmd": pack.ActCmd, "set": pack.ActSet, "sound": pack.ActSound, "show": pack.ActShow}

// CmcpBound builds the bound tree of a translated screen: root is the mounted window's tree (props
// bound), meta the extension's metadata by node id, canSend says whether a verb may be sent now
// (session.UI.CanSend; nil: every verb). nodes maps each pack.Node of the result back to its ui
// node, so the renderer's widget events go to the tree.
func CmcpBound(root *ui.Node, meta map[string]CmcpNodeMeta, canSend func(string) bool) (b *pack.BoundNode, nodes map[*pack.Node]ui.NodeID) {
	nodes = map[*pack.Node]ui.NodeID{}
	var bind func(n *ui.Node) *pack.BoundNode
	bind = func(n *ui.Node) *pack.BoundNode {
		m := meta[string(n.ID)]
		pn := &pack.Node{ID: m.ID, Path: m.Path, Widget: m.Widget, Label: m.Label}
		if len(m.On) > 0 {
			pn.On = map[string][]pack.Action{}
			for ev, as := range m.On {
				for _, a := range as {
					pn.On[ev] = append(pn.On[ev], pack.Action{Kind: actionKinds[a.Kind], Cmd: a.Cmd})
				}
			}
		}
		nodes[pn] = n.ID
		l := m.Layout
		bn := &pack.BoundNode{Node: pn, Visible: true, Enabled: true, Order: m.Order, Layout: pack.Layout{Dir: l.Dir, Gap: l.Gap, Pad: l.Pad,
			Weight: l.Weight, Size: l.Size, HasSize: l.HasSize, Cols: l.Cols, Rows: l.Rows, Col: l.Col, Row: l.Row, ColSpan: l.ColSpan,
			RowSpan: l.RowSpan, Align: l.Align}}
		if m.Hidden {
			bn.Visible = false
			return bn
		}
		if m.ShowIf && n.Props["show_if"] != true {
			bn.Visible = false
			return bn
		}
		bn.Widget = m.Widget
		bn.Props = make(map[string]any, len(n.Props))
		maps.Copy(bn.Props, n.Props)
		if m.ShowIf {
			delete(bn.Props, "show_if")
		}
		if len(n.Bind) > 0 {
			delete(bn.Props, "scope") // the extension's locals for the bindings, not a prop of the pack's
		}
		for _, k := range m.Bound {
			// a binding that evaluates to null is a prop with a null value (ui leaves such a prop out)
			if _, ok := bn.Props[k]; !ok {
				bn.Props[k] = nil
			}
		}
		if v, ok := bn.Props["enabled"].(bool); ok && !v {
			bn.Enabled = false
		}
		if canSend != nil {
			for _, as := range pn.On {
				for _, a := range as {
					if a.Kind == pack.ActCmd && !canSend(a.Cmd) {
						bn.Enabled = false
					}
				}
			}
		}
		for _, k := range n.Children {
			bn.Children = append(bn.Children, bind(k))
		}
		return bn
	}
	if root == nil {
		return nil, nodes
	}
	return bind(root), nodes
}
