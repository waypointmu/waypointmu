// SPDX-License-Identifier: GPL-3.0-or-later

package js

// api_anim.go: wpmu.ui._raw.anim, the renderer-side animation of elements (ui/wm/anim.go; GMCP+
// section 3.2.17). The entries are the calls cairn-js makes through its abi.anim host object: a
// tween and an effect start, and each answers a handle id; stop (with finish), pause, resume and
// done act on that id. The frame runs on the engine's loop clock, so no script runs per frame and
// a finished animation's done callback runs on a later loop turn, as ui.el's callbacks do.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

var uiAnimAPI = []APIEntry{
	{"ui._raw.anim.tween", Sync, []string{"target", "to", "opts"}},
	{"ui._raw.anim.effect", Sync, []string{"target", "name", "opts"}},
	{"ui._raw.anim.stop", Sync, []string{"id", "opts"}},
	{"ui._raw.anim.pause", Sync, []string{"id"}},
	{"ui._raw.anim.resume", Sync, []string{"id"}},
	{"ui._raw.anim.done", Sync, []string{"id", "fn"}},
}

// animTweenOpts are a tween's options as cairn-js passes them. Numbers arrive as JSON numbers; a
// missing ms is the default, and a loop must be a whole number (-1 for ever).
type animTweenOpts struct {
	MS    *float64 `json:"ms"`
	Ease  string   `json:"ease"`
	Delay float64  `json:"delay"`
	Loop  float64  `json:"loop"`
	Yoyo  bool     `json:"yoyo"`
}

type animEffectOpts struct {
	Period *float64 `json:"period"`
	MS     float64  `json:"ms"`
}

type animStopOpts struct {
	Finish bool `json:"finish"`
}

func init() {
	API = append(API, uiAnimAPI...)
	fns := map[string]syncFn{
		"ui._raw.anim.tween": func(r *Realm, a args) (any, error) {
			e, err := r.animElements()
			if err != nil {
				return nil, err
			}
			var o animTweenOpts
			if len(a) > 2 {
				if err := json.Unmarshal(a[2], &o); err != nil {
					return nil, fmt.Errorf("anim.tween: opts: %w", err)
				}
			}
			var to map[string]ui.Value
			if len(a) < 2 || json.Unmarshal(a[1], &to) != nil {
				return nil, errors.New("anim.tween(target, to, opts): to must be an object of property values")
			}
			if o.Loop != math.Trunc(o.Loop) || math.IsInf(o.Loop, 0) || o.Loop < math.MinInt32 || o.Loop > math.MaxInt32 {
				return nil, fmt.Errorf("anim.tween: loop is a count, or -1 for ever, not %v", o.Loop)
			}
			opts := wm.TweenOpts{MS: wm.DefaultTweenMS, Ease: o.Ease, Delay: o.Delay, Loop: int(o.Loop), Yoyo: o.Yoyo}
			if o.MS != nil {
				opts.MS = *o.MS
			}
			anim, err := e.Tween(r.elOwner(), a.str(0), to, opts)
			if err != nil {
				return nil, err
			}
			return anim.ID, nil
		},
		"ui._raw.anim.effect": func(r *Realm, a args) (any, error) {
			e, err := r.animElements()
			if err != nil {
				return nil, err
			}
			var o animEffectOpts
			if len(a) > 2 {
				if err := json.Unmarshal(a[2], &o); err != nil {
					return nil, fmt.Errorf("anim.effect: opts: %w", err)
				}
			}
			opts := wm.EffectOpts{Period: wm.DefaultPeriodMS, MS: o.MS}
			if o.Period != nil {
				opts.Period = *o.Period
			}
			anim, err := e.Effect(r.elOwner(), a.str(0), a.str(1), opts)
			if err != nil {
				return nil, err
			}
			return anim.ID, nil
		},
		"ui._raw.anim.stop": func(r *Realm, a args) (any, error) {
			e, anim, err := r.animHandle(a)
			if err != nil {
				return nil, err
			}
			var o animStopOpts
			if len(a) > 1 {
				_ = json.Unmarshal(a[1], &o)
			}
			return nil, e.Stop(r.elOwner(), anim, o.Finish)
		},
		"ui._raw.anim.pause": func(r *Realm, a args) (any, error) {
			e, anim, err := r.animHandle(a)
			if err != nil {
				return nil, err
			}
			return nil, e.Pause(r.elOwner(), anim)
		},
		"ui._raw.anim.resume": func(r *Realm, a args) (any, error) {
			e, anim, err := r.animHandle(a)
			if err != nil {
				return nil, err
			}
			return nil, e.Resume(r.elOwner(), anim)
		},
		"ui._raw.anim.done": func(r *Realm, a args) (any, error) {
			_, anim, err := r.animHandle(a)
			if err != nil {
				return nil, err
			}
			cb, err := a.cb(1)
			if err != nil {
				return nil, err
			}
			loop := r.rt.rs.o.Loop
			anim.OnDone(func() {
				loop.After(0, func() {
					if !r.closed && !r.off {
						_, _ = r.fire(callHandler, "anim done", cb)
					}
				})
			})
			return nil, nil
		},
	}
	for k, v := range fns {
		syncFns[k] = v
	}
}

// animElements is the window model's element registry, with the engine's loop clock and the
// realm's reduced-motion setting given to it (the same setting ui._raw.wm.info reports).
func (r *Realm) animElements() (*wm.Elements, error) {
	m, err := r.needWM()
	if err != nil {
		return nil, err
	}
	loop := r.rt.rs.o.Loop
	e := m.Elements()
	e.SetAnimClock(wm.AnimClock{
		Now:     loop.Clock().Now,
		After:   func(d time.Duration, fn func()) { loop.After(d, fn) },
		Reduced: r.reducedMotion,
	})
	return e, nil
}

// animHandle reads the handle id at argument 0 and returns the animation it names.
func (r *Realm) animHandle(a args) (*wm.Elements, *wm.Anim, error) {
	e, err := r.animElements()
	if err != nil {
		return nil, nil, err
	}
	anim, err := e.Anim(r.elOwner(), int(a.num(0)))
	if err != nil {
		return nil, nil, err
	}
	return e, anim, nil
}
