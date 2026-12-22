// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"

	"github.com/waypointmu/waypointmu/hints"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.hints (docs/design/19-window-management.md section 8.5): the hints service names the
// caller's hints by its owner ("user", "ext:<id>", "pkg:<id>").

// HintsFunc is the client's hints service for one world: op show (with h), clear (h.ID, "" for all
// of owner's), on (whether owner's category is on).
type HintsFunc func(world, owner, op string, h hints.Hint) (any, error)

func init() {
	Register(
		&Entry{Path: "hints.show", Kind: Sync, Params: []Param{{Name: "hint", Type: "object"}}, Result: "any", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Shows a hint to the player (needs a window manager).",
			Handler: func(c Ctx, a Args) (any, error) {
				f := c.Hosts().Hints
				if f == nil {
					return nil, errors.New("hints are not available in this client")
				}
				in, ok := a.at(0).(map[string]any)
				if !ok {
					return nil, errors.New("hints.show: give {id, text, context?, panel?, priority?, once?, short?}")
				}
				str := func(k string) string { s, _ := in[k].(string); return s }
				prio, _ := in["priority"].(float64)
				owner := c.HintsOwner()
				h := hints.Hint{ID: str("id"), Text: str("text"), Short: str("short"), Context: str("context"), Priority: int(prio),
					Owner: owner, Category: str("category")}
				if str("context") == "panel" || str("panel") != "" {
					// a panel of the caller's own: its id becomes the panel's key
					h.Context = "panel:" + wm.PanelKeyFor(c.UIOwner(), str("panel"))
					if owner == "user" {
						h.Context = "panel:" + wm.PanelKeyFor("user", str("panel"))
					}
				}
				if once, _ := in["once"].(bool); once {
					h.Kind = hints.Once
				}
				return f(c.World(), owner, "show", h)
			}},
		&Entry{Path: "hints.clear", Kind: Sync, Params: []Param{{Name: "id", Type: "string", Optional: true}}, Result: "any", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Removes a hint by id.",
			Handler: func(c Ctx, a Args) (any, error) {
				f := c.Hosts().Hints
				if f == nil {
					return nil, nil
				}
				return f(c.World(), c.HintsOwner(), "clear", hints.Hint{ID: a.Str(0)})
			}},
		&Entry{Path: "hints.on", Kind: Sync, Params: []Param{}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Listens to hint events (activation, dismissal).",
			Handler: func(c Ctx, _ Args) (any, error) {
				f := c.Hosts().Hints
				if f == nil {
					return false, nil
				}
				return f(c.World(), c.HintsOwner(), "on", hints.Hint{})
			}},
	)
}
