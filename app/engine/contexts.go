// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// contexts.go: execution contexts, phase P2 (waypointmu docs/design/24-execution-contexts.md, 6.1
// "P2 as built"). Every context is inline (it shares the loop's goroutine), so behaviour is as
// before; what changes is that every interpreter call is entered in its context, so the debugger
// and the accounting see who is running, and the boundary later phases move to their own
// goroutines is already in place:
//
//   - the TF context ("tf"), opened at start, runs TF's part of each game line;
//   - each world's Lua state and JS realms share the world's context ("world:<name>"; "user" for
//     the console's), opened with the runtime (lua.Worlds.SetContexts, js.Runtimes.SetContexts);
//   - a world's game lines go through a core.LineSequencer: TF in the TF context, the trigger
//     dispatch (Lua, then JS) in the world context on a hit, display on the loop, so a line a
//     script feeds while another is handled is shown after it, in order;
//   - main publishes each world's WorldState (core.WorldMirrors) with every line;
//   - TF's sends reach main through the TF context's MainPort.

import (
	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// ctxState is the engine's contexts (loop-owned, except what core makes safe).
type ctxState struct {
	cs      *core.Contexts
	tf      *core.Context
	lines   *core.LineSequencer
	mirrors core.WorldMirrors
}

// initContexts opens the registry and the TF context, and builds the line pipeline. In New,
// before any runtime exists.
func (e *Engine) initContexts() {
	cs, err := core.NewContexts(e.loop, core.ContextsOptions{Excluded: e.excludedAt})
	if err != nil { // only ContextsThreads fails, and the GUI runs inline
		panic(err)
	}
	e.ctx.cs = cs
	e.ctx.tf = cs.Open(core.KindTF, "")
	e.confinedFn = mpkg.Confined // world packages stay in their world (25 phase F)
	e.ctx.lines = core.NewLineSequencer(core.LineStages{
		PreMatch: func(j *core.LineJob) bool { return e.scriptsActive(j.World) },
		TF:       e.lineTF,
		World:    e.lineWorld,
		Commit:   e.lineCommit,
	}, core.LineSequencerOptions{
		Contexts: cs,
		TF:       func() *core.Context { return e.ctx.tf },
		World: func(world string) *core.Context {
			c, _ := cs.World(world)
			return c
		},
	})
}

// Contexts is the engine's execution contexts (tests, the debugger).
func (e *Engine) Contexts() *core.Contexts { return e.ctx.cs }

// WorldState is world's latest published state (nil: none yet). Safe from any goroutine.
func (e *Engine) WorldState(world string) *core.WorldState { return e.ctx.mirrors.Load(world) }

// excludedAt is core.ContextsOptions.Excluded: whether a package's owner is refused in world
// because the world is excluded from its activation (packages.go supplies the Manager's answer).
// Safe from any goroutine.
func (e *Engine) excludedAt(owner, world string) bool {
	if f := e.excludedFn.Load(); f != nil {
		return (*f)(owner, world)
	}
	return false
}

// freeze publishes s's world state for line seq (0: between lines) and returns it.
func (e *Engine) freeze(s *session, seq uint64) *core.WorldState {
	st := &core.WorldState{World: s.id(), Seq: seq, Connected: s.open(), Prompt: s.prompt,
		LastInput: s.lastSend, LastRecv: s.lastRecv, At: e.o.Now()}
	e.ctx.mirrors.Mirror(s.id()).Publish(st)
	return st
}

// lineIn is a game line on its way through the stages.
type lineIn struct {
	s     *session
	spans []gui.Span
	plain string
	old   bool // replayed: display effects only
}

// tfVerdict is TF's part of a line: its triggers' result and the line with TF's attributes.
type tfVerdict struct {
	res   *gtfparser.LineResult
	shown []gui.Span
	note  *gui.A11y // what /a11y said about the line (a11ycmd.go)
}

// lineTF is the TF stage, in the TF context: TF's triggers and gags, then its watchdog and
// watchname.
func (e *Engine) lineTF(j *core.LineJob, done func(any)) {
	in := j.Line.(*lineIn)
	var res *gtfparser.LineResult
	if in.old { // TF's gags and highlights, and no macro body
		e.withWorld(in.s, func() {
			res = e.in.ProcessText(gtfparser.LineInput{Text: in.plain, World: in.s.id(), Dry: true})
		})
		done(&tfVerdict{res: res, shown: e.overlay(in.spans, res)})
		return
	}
	e.withWorld(in.s, func() {
		e.a11yBegin(in.s.id())
		res = e.in.ProcessText(gtfparser.LineInput{Text: in.plain, World: in.s.id()})
		// tf gags a line its watchdog or watchname catches, after the triggers ran
		if !res.Gag && e.in.CheckWatch(in.s.id(), res.Line.Text) {
			res.Gag = true
		}
	})
	done(&tfVerdict{res: res, shown: e.overlay(in.spans, res), note: e.a11yTake(in.s.id())})
}

// lineWorld is the world stage, in the world's context on a hit: Lua's triggers, then JS's.
func (e *Engine) lineWorld(j *core.LineJob, done func(any)) {
	v := j.TF.(*tfVerdict)
	if j.Line.(*lineIn).old {
		r := e.oldScriptLine(j.World, v.shown, v.res.Gag)
		done(&r)
		return
	}
	r := e.scriptLine(j.World, v.shown, v.res.Gag)
	done(&r)
}

// lineCommit shows the line as TF and the scripts left it, on the loop.
func (e *Engine) lineCommit(j *core.LineJob) {
	in, v := j.Line.(*lineIn), j.TF.(*tfVerdict)
	s, res := in.s, v.res
	if res.Bell && !in.old {
		e.emitOnce(s.id(), "bell", map[string]any{"session": s.id()})
	}
	var r lineResult
	if f, ok := j.Final.(*lineResult); ok && f != nil {
		r = *f
	}
	defer e.showAfter(s, r.after)
	defer e.a11yLeftover(s) // a gagged or quiet line is not shown: its say and sound still go out
	s.nextNote = v.note
	if r.gag {
		return
	} else if in.old {
		switch {
		case r.changed && !res.Gag:
			e.showOldLine(s, r.spans, spansText(r.spans), res)
		case !res.Gag:
			e.showOldLine(s, v.shown, res.Line.Text, res)
		}
		return
	} else if r.changed && !res.Gag {
		e.showWorldLine(s, r.spans, spansText(r.spans), res)
		return
	}
	if res.Gag || s.isQuiet(in.plain) {
		return
	}
	e.showWorldLine(s, v.shown, res.Line.Text, res)
}

// viaTFPort runs fn, through the TF context's MainPort when TF is the context running now (its
// world check: the TF context names any world).
func (e *Engine) viaTFPort(world string, fn func()) bool {
	if e.ctx.cs == nil || e.ctx.cs.Current() != e.ctx.tf {
		fn()
		return true
	}
	return e.ctx.tf.Port().Send(world, fn) == nil
}

// confinedAt is lua.Worlds.SetContexts's confined hook: whether owner, running in world's
// context, is confined to that world (packages.go supplies the Manager's answer; nil: no one).
func (e *Engine) confinedAt(world, owner string) bool {
	if f := e.confinedFn; f != nil {
		return f(world, owner)
	}
	return false
}
