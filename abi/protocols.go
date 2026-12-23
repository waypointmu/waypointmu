// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"

	"github.com/waypointmu/waypointmu/gmcp"
)

// wpmu.gmcp (the tree of GMCP messages, sending, supports) and wpmu.msdp (the variables the game
// reports over MSDP). Reading MSDP takes what reading a GMCP package of that name takes
// (gmcp:MSDP), which a package has in its own world.

var errNoGMCP = errors.New("GMCP is not available")

func gmcpState(c Ctx) *gmcp.State { return c.Hosts().GMCP }

func init() {
	Register(
		&Entry{Path: "gmcp.get", Kind: Sync, Params: []Param{{Name: "path", Type: "string"}}, Result: "any", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Returns the current value at a GMCP path, or undefined.",
			Handler: func(c Ctx, a Args) (any, error) {
				g := gmcpState(c)
				if g == nil {
					return nil, nil
				}
				raw, ok := g.Get(c.Session(), a.Str(0))
				if !ok {
					return nil, nil
				}
				var v any
				return v, json.Unmarshal(raw, &v)
			}},
		&Entry{Path: "gmcp.tree", Kind: Sync, Params: []Param{}, Result: "object", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Returns the whole GMCP state tree of the session.",
			Handler: func(c Ctx, _ Args) (any, error) {
				if g := gmcpState(c); g != nil {
					return g.Tree(c.Session()), nil
				}
				return map[string]any{}, nil
			}},
		&Entry{Path: "gmcp.send", Kind: Sync, Params: []Param{{Name: "pkg", Type: "string"}, {Name: "data", Type: "json", Optional: true}}, Result: "", Needs: nil, Effects: false,
			PermDoc: "gmcp:<pkg>",
			Doc:     "Sends a GMCP message (package name and optional JSON data). A package of the standard must declare gmcp:<name> (or the prefix that covers it).",
			Handler: func(c Ctx, a Args) (any, error) {
				pkg := a.Str(0)
				if err := c.Check("gmcp:send:" + pkg); err != nil {
					return nil, err
				}
				g := gmcpState(c)
				if g == nil {
					return nil, errNoGMCP
				}
				// the script's own JSON goes out as written (the key order it chose is kept); null or
				// no data sends the name alone
				var data any
				if raw := a.JSON(1); raw != nil {
					data = raw
				}
				return nil, g.Send(c.Session(), pkg, data)
			}},
		&Entry{Path: "gmcp.supports.add", Kind: Sync, Params: []Param{{Name: "entry", Type: "string"}}, Result: "", Needs: nil, Effects: false,
			PermDoc: "gmcp:supports",
			Doc:     "Adds a package to the client's GMCP Core.Supports list.",
			Handler: func(c Ctx, a Args) (any, error) {
				if err := c.Check("gmcp:supports"); err != nil {
					return nil, err
				}
				g := gmcpState(c)
				if g == nil {
					return nil, errNoGMCP
				}
				return nil, g.AddSupportsAs(c.Session(), c.OwnerKey(), a.Str(0))
			}},
		&Entry{Path: "gmcp.supports.remove", Kind: Sync, Params: []Param{{Name: "entry", Type: "string"}}, Result: "", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Removes this package's Core.Supports entry.",
			Handler: func(c Ctx, a Args) (any, error) {
				g := gmcpState(c)
				if g == nil {
					return nil, errNoGMCP
				}
				return nil, g.RemoveSupportsAs(c.Session(), c.OwnerKey(), a.Str(0))
			}},
		&Entry{Path: "gmcp.replayed", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}}, Result: "boolean", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Reports whether the value held under name arrived before this package started (after a reload, say) with nothing of that name since.",
			Handler: func(c Ctx, a Args) (any, error) {
				g := gmcpState(c)
				return g != nil && g.Replayed(c.Session(), a.Str(0), c.ReplayMark()), nil
			}},
		&Entry{Path: "msdp.get", Kind: Sync, Params: []Param{{Name: "name", Type: "string", Optional: true}}, Result: "any", Needs: nil, Effects: false,
			PermDoc: "gmcp:MSDP",
			Doc:     "Returns the latest value of an MSDP variable the game reported, or with no name an object of all of them.",
			Handler: func(c Ctx, a Args) (any, error) {
				if err := c.Check("gmcp:MSDP"); err != nil {
					return nil, err
				}
				g := gmcpState(c)
				if g == nil {
					return nil, nil
				}
				vars := g.MSDP(c.Session())
				if name := a.Str(0); name != "" {
					return vars[name], nil
				}
				return vars, nil
			}},
		&Entry{Path: "msdp.on", Kind: Sync, Params: []Param{{Name: "fn", Type: "function"}}, Result: "number", Needs: nil, Effects: false,
			PermDoc: "gmcp:MSDP",
			Doc:     "Calls fn(name, value) for every MSDP variable the game reports; returns a handle for msdp.off.",
			Handler: func(c Ctx, a Args) (any, error) {
				if err := c.Check("gmcp:MSDP"); err != nil {
					return nil, err
				}
				g := gmcpState(c)
				if g == nil {
					return nil, errors.New("MSDP is not available")
				}
				fn, ok := a.at(0).(Func)
				if !ok {
					return nil, errors.New("a function expected")
				}
				cancel := g.OnMSDP(c.Session(), func(name string, value any) {
					if c.Active() {
						_, _ = fn.Call(name, value)
					}
				})
				return c.Hold(cancel), nil
			}},
		&Entry{Path: "msdp.off", Kind: Sync, Params: []Param{{Name: "handle", Type: "number"}}, Result: "", Needs: nil, Effects: false,
			PermDoc: "none",
			Doc:     "Ends a listener made by msdp.on.",
			Handler: func(c Ctx, a Args) (any, error) {
				c.Release(int(a.Num(0)))
				return nil, nil
			}},
		&Entry{Path: "msdp.send", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}, {Name: "value", Type: "json", Optional: true}}, Result: "", Needs: nil, Effects: false,
			PermDoc: "gmcp:MSDP",
			Doc:     "Sends one MSDP variable (name, value) to the game. Fails when the game has not negotiated MSDP.",
			Handler: func(c Ctx, a Args) (any, error) {
				if err := c.Check("gmcp:MSDP"); err != nil {
					return nil, err
				}
				g := gmcpState(c)
				if g == nil {
					return nil, errors.New("MSDP is not available")
				}
				var value any
				if raw := a.JSON(1); raw != nil {
					if err := json.Unmarshal(raw, &value); err != nil {
						return nil, err
					}
				}
				return nil, g.SendMSDP(c.Session(), a.Str(0), value)
			}},
	)
}
