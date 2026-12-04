// SPDX-License-Identifier: GPL-3.0-or-later

package js

// api_uiel.go: wpmu.ui.el, the native window model's elements (docs/design/16-standard-library.md
// 4.1, 2.14, 2.15), generated from wm.APIOps so JS and Lua have the same functions (Lua in
// snake_case). Event handlers run on the next loop turn; wpmu.ui.el.batch(fn) runs fn between
// _begin and _end in the prelude, so every change in it is one patch and one change event per
// element.

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// elOwner is who a realm's elements belong to: the user's scripts, or its package or extension.
func (r *Realm) elOwner() ui.Owner {
	if r.owner.Kind == perm.User {
		return wm.UserScripts
	}
	return r.uiOwner()
}

func (r *Realm) elBy() string { return fmt.Sprintf("js:%p", r) }

// uielPrelude overrides the generated batch with one that brackets the function.
const uielPrelude = `put("ui.el.batch", (fn) => { const b = sync("ui.el._begin"), e = sync("ui.el._end"); b(); try { return fn(); } finally { e(); } });
`

func init() {
	for _, op := range wm.APIOps {
		op := op
		path := "ui.el." + op.Name
		API = append(API, APIEntry{path, Sync, op.Params})
		syncFns[path] = func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			if op.Name == "batch" {
				return nil, errors.New("wpmu.ui.el.batch runs in the prelude")
			}
			c := wm.Call{Owner: r.elOwner(), By: r.elBy(), Lang: "js"}
			for i := range a {
				if i == op.FnArg {
					cb, err := a.cb(i)
					if err != nil {
						return nil, err
					}
					loop := r.rt.rs.o.Loop
					c.Fn = func(args ...any) error {
						loop.After(0, func() {
							if !r.closed && !r.off {
								_, _ = r.fire(callHandler, "ui.el "+op.Name, cb, args...)
							}
						})
						return nil
					}
					c.Args = append(c.Args, nil)
					continue
				}
				var v any
				_ = json.Unmarshal(a[i], &v)
				c.Args = append(c.Args, v)
			}
			return wm.Do(m.Elements(), op, c)
		}
	}
	API = append(API, APIEntry{"ui.el._begin", Sync, nil}, APIEntry{"ui.el._end", Sync, nil})
	syncFns["ui.el._begin"] = func(r *Realm, _ args) (any, error) {
		m, err := r.needWM()
		if err != nil {
			return nil, err
		}
		m.Elements().Begin()
		return nil, nil
	}
	syncFns["ui.el._end"] = func(r *Realm, _ args) (any, error) {
		m, err := r.needWM()
		if err != nil {
			return nil, err
		}
		m.Elements().End()
		return nil, nil
	}
}
