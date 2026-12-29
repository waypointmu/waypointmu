// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/waypointmu/waypointmu/gmcp"
)

// GMCP messages as they arrive: wpmu.gmcp.on (every message of a package, through the event bus),
// wpmu.gmcp.claim (a namespace the script answers: each message as it arrives, not merged into the
// GMCP tree) and wpmu.gmcp.supportReport (the GNext.Support.Report the libraries send).
func init() {
	Register(
		&Entry{Path: "gmcp.on", Kind: Sync, Params: []Param{{Name: "pkg", Type: "string"}, {Name: "fn", Type: "function"}}, Result: "number", Tier: Shaped, Shapes: []string{"callback", "handle"},
			PermDoc: "none",
			Doc:     "Calls fn(name, data) for every GMCP message of the package pkg (\"Char.Vitals\") of this world's session, name being \"gmcp.<pkg>\"; returns a handle for events.off.",
			Handler: func(c Ctx, a Args) (any, error) {
				fn, ok := a.at(1).(Func)
				if !ok {
					return nil, errors.New("gmcp.on(pkg, fn): fn must be a function")
				}
				bus := c.Hosts().Events
				if bus == nil {
					return nil, errors.New("events are not available")
				}
				cancel := bus.Subscribe(c.Session(), "gmcp."+a.Str(0), func(ev ...any) { _, _ = fn.Call(ev...) })
				return c.Hold(cancel), nil
			}},
		&Entry{Path: "gmcp.claim", Kind: Sync, Params: []Param{{Name: "prefix", Type: "string"}, {Name: "fn", Type: "function"}}, Result: "number", Tier: Shaped, Shapes: []string{"callback", "handle"},
			PermDoc: "gmcp:<prefix>",
			Doc:     "Claims a GMCP package prefix of this world's session: fn(pkg, data) runs for each message the prefix covers, as it arrives. Returns a handle for gmcp.release.",
			Handler: func(c Ctx, a Args) (any, error) {
				prefix := a.Str(0)
				if err := c.Check("gmcp:" + prefix); err != nil {
					return nil, err
				}
				g := gmcpState(c)
				if g == nil {
					return nil, errors.New("GMCP is not available")
				}
				fn, ok := a.at(1).(Func)
				if !ok {
					return nil, errors.New("gmcp.claim(prefix, fn): fn must be a function")
				}
				release, err := g.ClaimSession(c.Session(), prefix, func(m gmcp.Message) {
					if c.Active() && !g.Quiet(c.Session()) { // old messages are not for a claim
						var data any = m.Data // JS gets the text as it came (key order); Lua a table
						if c.Language() != "js" {
							var v any
							if json.Unmarshal(m.Data, &v) == nil {
								data = v
							}
						}
						_, _ = fn.Call(m.Package, data)
					}
				})
				if err != nil {
					return nil, err
				}
				return c.Hold(release), nil
			}},
		&Entry{Path: "gmcp.release", Kind: Sync, Params: []Param{{Name: "handle", Type: "number"}}, Result: "",
			PermDoc: "none",
			Doc:     "Releases a claim made with gmcp.claim.",
			Handler: func(c Ctx, a Args) (any, error) { c.Release(int(a.Num(0))); return nil, nil }},
		&Entry{Path: "gmcp.supportReport", Kind: Sync, Params: []Param{{Name: "pkg", Type: "string"}, {Name: "items", Type: "array"}}, Result: "",
			PermDoc: "gmcp:Client.GNext.Support.Report",
			Doc:     "Sends GNext.Support.Report with the items ({name, version, ...}); pkg \"\" is the client as a whole. A game without GMCP just does not hear it.",
			Handler: func(c Ctx, a Args) (any, error) {
				if err := c.Check("gmcp:" + gmcp.SupportReportPkg); err != nil {
					return nil, err
				}
				g := gmcpState(c)
				if g == nil {
					return nil, errors.New("GMCP is not available")
				}
				if !a.Has(1) {
					return nil, errors.New("supportReport(pkg, items): missing items")
				}
				b, _ := json.Marshal(a.at(1))
				var items []gmcp.SupportItem
				if err := json.Unmarshal(b, &items); err != nil {
					return nil, fmt.Errorf("supportReport: items: %w", err)
				}
				// advisory: a game without GMCP just does not hear it, and the library carries on
				err := g.SupportReport(c.Session(), a.Str(0), items)
				if errors.Is(err, gmcp.ErrNotEnabled) {
					err = nil
				}
				return nil, err
			}},
	)
}
