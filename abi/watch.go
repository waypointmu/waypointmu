// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/fswatch"
)

// MaxFileWatches is how many files a package may watch at once (wpmu.fs.watch).
const MaxFileWatches = 32

func init() {
	Register(
		&Entry{Path: "fs.watch", Kind: Sync, Params: []Param{{Name: "path", Type: "string"}, {Name: "fn", Type: "function"}}, Result: "number", Tier: Shaped, Shapes: []string{"callback", "handle"},
			PermDoc: "none (own folder)",
			Doc:     "Calls fn(path) when the file in the package's own files folder changes (looked at once a second); returns a handle for fs.unwatch. Only the package's own storage: a shared path or one outside it is refused. A package may watch 32 files.",
			Handler: func(c Ctx, a Args) (any, error) {
				fn, ok := a.at(1).(Func)
				if !ok {
					return nil, errors.New("fs.watch(path, fn): fn must be a function")
				}
				st := c.State()
				set, _ := st["fsWatches"].(map[int]bool)
				if len(set) >= MaxFileWatches {
					return nil, fmt.Errorf("a package may watch %d files", MaxFileWatches)
				}
				own := c.Hosts().OwnFS
				if own == nil {
					return nil, errors.New("files are not available")
				}
				fsys, err := own()
				if err != nil {
					return nil, err
				}
				name := a.Str(0)
				w, err := fswatch.New(fsys.Stat, name)
				if err != nil {
					return nil, err
				}
				cancel := c.Every(fswatch.Interval, func() {
					if c.Active() && w.Changed() {
						_, _ = fn.Call(name)
					}
				})
				h := c.Hold(cancel)
				if set == nil {
					set = map[int]bool{}
					st["fsWatches"] = set
				}
				set[h] = true
				return h, nil
			}},
		&Entry{Path: "fs.unwatch", Kind: Sync, Params: []Param{{Name: "handle", Type: "number"}}, Result: "",
			PermDoc: "none",
			Doc:     "Ends a watch made by fs.watch.",
			Handler: func(c Ctx, a Args) (any, error) {
				h := int(a.Num(0))
				if set, _ := c.State()["fsWatches"].(map[int]bool); set[h] {
					delete(set, h)
					c.Release(h)
				}
				return nil, nil
			}},
		&Entry{Path: "dialog.prompt", Kind: Async, Params: []Param{{Name: "opts", Type: "object", Optional: true}}, Result: "string", Tier: Shaped, Shapes: []string{"options", "promise", "callback"},
			PermDoc: "none (the client says which package is asking)",
			Doc:     "Asks the player for a line of text: opts {title, label, value}, all text. Answers the text, or null when the player cancels. Lua may pass a callback as the last argument or wait for the answer.",
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				var p core.PromptSpec
				if o, ok := a.at(0).(map[string]any); ok {
					for k, v := range o {
						s, isStr := v.(string)
						if !isStr {
							done(nil, errors.New("prompt: {title, label, value} expected, all text"))
							return
						}
						switch k {
						case "title":
							p.Title = s
						case "label":
							p.Label = s
						case "value":
							p.Value = s
						}
					}
				} else if a.at(0) != nil {
					done(nil, errors.New("prompt: {title, label, value} expected, all text"))
					return
				}
				ask := c.Hosts().Prompt
				if ask == nil {
					done(nil, errors.New("this client has no dialogs"))
					return
				}
				err := ask(c.World(), strings.TrimPrefix(c.Owner(), "pkg:"), p.Clean(), func(text string, ok bool) {
					if !c.Active() {
						return
					}
					if !ok {
						done(nil, nil)
						return
					}
					done(text, nil)
				})
				if err != nil {
					done(nil, err)
				}
			}},
	)
}
