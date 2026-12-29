// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// HistoryEvent is the bus event the engine raises with what a game sent while nobody was looking
// (docs/design/42-history-load.md).
const HistoryEvent = "history.load"

func init() {
	Register(
		&Entry{Path: "history.on", Kind: Sync, Params: []Param{
			{Name: "fn", Type: "function", Doc: "Called with the batch: {world, gap, truncated, lines: [{text}], gmcp: [{package, data}]}, oldest first."},
			{Name: "opts", Type: "table", Optional: true, Doc: "{lines = true} to be given the text lines (needs the lines permission); {gmcp = {\"Comm.Channel\"}} for those packages only (default: all)."},
		}, Result: "number", Tier: Shaped, Shapes: []string{"callback", "handle"},
			PermDoc: "none (lines with opts.lines)",
			Doc: "Calls fn once with everything a relay sent again or kept while this world's game was not being watched: draw it in one go and keep what you need. " +
				"Those messages raise no gmcp or line events; the present state (vitals, room) still arrives through gmcp.on. Returns a handle for events.off.",
			Handler: func(c Ctx, a Args) (any, error) {
				fn, ok := a.at(0).(Func)
				if !ok {
					return nil, errors.New("history.on(fn, opts): fn must be a function")
				}
				opts, _ := a.at(1).(map[string]any)
				lines := opts["lines"] == true
				if lines {
					if err := c.Check("lines"); err != nil {
						return nil, err
					}
				}
				var only []string
				if l, ok := opts["gmcp"].([]any); ok {
					only = []string{}
					for _, v := range l {
						if s, ok := v.(string); ok {
							only = append(only, strings.ToLower(s))
						}
					}
				}
				bus := c.Hosts().Events
				if bus == nil {
					return nil, errors.New("events are not available")
				}
				// which subscription of which caller this is: a kept batch is given to each once,
				// also to the same package loaded again
				st := c.State()
				n, _ := st["history"].(int)
				st["history"] = n + 1
				if n == 0 {
					c.OnClose(func() { delete(st, "history") })
				}
				key := fmt.Sprintf("%s#%d", c.UIOwner(), n)
				cancel := bus.Subscribe(c.Session(), HistoryEvent, func(ev ...any) {
					if len(ev) == 0 {
						return
					}
					all, ok := ev[0].(map[string]any)
					if !ok {
						return
					}
					if taken, _ := all["taken"].(map[string]bool); taken != nil {
						if taken[key] {
							return
						}
						taken[key] = true
					}
					// a copy of its own for each listener, with what it asked for
					out := map[string]any{"world": all["world"], "gap": all["gap"], "truncated": all["truncated"],
						"lines": []any{}, "gmcp": []any{}}
					if l, ok := all["lines"].([]any); ok && lines && len(l) > 0 {
						out["lines"] = slices.Clone(l)
					}
					if l, ok := all["gmcp"].([]any); ok && len(l) > 0 {
						kept := slices.DeleteFunc(slices.Clone(l), func(v any) bool {
							m, _ := v.(map[string]any)
							name, _ := m["package"].(string)
							return only != nil && !slices.ContainsFunc(only, func(p string) bool {
								n := strings.ToLower(name)
								return n == p || strings.HasPrefix(n, p+".")
							})
						})
						if len(kept) > 0 {
							out["gmcp"] = kept
						}
					}
					_, _ = fn.Call(out)
				})
				return c.Hold(cancel), nil
			}},
	)
}
