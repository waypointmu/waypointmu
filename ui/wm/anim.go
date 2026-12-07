// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/ui"
)

// Renderer-side animation of elements (GMCP+ section 3.2.17). A tween changes an element's drawn
// properties over time; an effect plays one of the six standard effects. The engine steps every
// running animation on the frame, from the engine's clock (AnimClock), never a sleep. Animation
// is presentation: it writes the element's drawn values, not its data (Element.Props), and a data
// write to a property clears the drawn value at once (data wins).

// Limits and defaults of the version-1 animation vocabulary.
const (
	MaxAnimMS        = 5000 // the longest ms a tween or effect may take
	MaxAnimsPerOwner = 64   // running and held animations one owner may hold at once
	DefaultTweenMS   = 200
	DefaultPeriodMS  = 1000 // an effect's period when it names none (cairn-js's default)
	AnimFrame        = 16 * time.Millisecond
	reducedPeriods   = 4 // under reduced motion an effect is drawn at four times its period
)

// Effects are the six standard effects (section 3.2.2). Under reduced motion flicker, blink and
// scan are drawn static (section 3.2.17, rule 1).
var (
	Effects       = []string{"sweep", "pulse", "blink", "scan", "shimmer", "flicker"}
	staticEffects = map[string]bool{"flicker": true, "blink": true, "scan": true}
)

// animNumProps and animColourProps are the animatable properties (version 1). glow takes a number
// or a colour, as its value is the one the renderer draws.
var (
	animNumProps    = []string{"x", "y", "w", "h", "opacity", "scale", "scaleX", "scaleY", "rotation"}
	animColourProps = []string{"fill", "stroke", "glow"}
	animDefaults    = map[string]float64{"opacity": 1, "scale": 1, "scaleX": 1, "scaleY": 1, "rotation": 0, "x": 0, "y": 0}
	colourRe        = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
)

// AnimClock is the engine's clock and frame timer. The loop's Clock and After serve (lang/js).
// Reduced reports the reducedMotion setting of the world (ui._raw.wm.info's reducedMotion).
type AnimClock struct {
	Now     func() time.Time
	After   func(d time.Duration, fn func())
	Reduced func() bool
}

type animState int

const (
	animRunning animState = iota
	animHeld              // waits for the one before it in a chain
	animPaused
	animDone
)

// Anim is one running animation: a tween or an effect on an element. Read it on the loop only.
type Anim struct {
	ID      int
	Owner   ui.Owner
	Element string
	Effect  string // "" for a tween, else the effect's name

	el      *Element
	state   animState
	last    time.Time     // the clock when it was last stepped
	elapsed time.Duration // time since it started (including its delay)
	delay   time.Duration
	ms      time.Duration // a tween's duration; an effect's total time (0 until stopped)
	loop    int           // -1 for ever
	yoyo    bool
	ease    EaseFn
	period  time.Duration // an effect's period
	reduced bool
	from    map[string]ui.Value
	to      map[string]ui.Value
	next    []*Anim // chained after this one
	onDone  []func()
}

// Done reports whether the animation has finished or been stopped.
func (a *Anim) Done() bool { return a.state == animDone }

// OnDone adds a listener for the animation's end. A listener added after the end runs at once.
func (a *Anim) OnDone(fn func()) {
	if a.Done() {
		fn()
		return
	}
	a.onDone = append(a.onDone, fn)
}

// TweenOpts are a tween's options (section 3.2.17). MS is the duration as written (0 is a jump);
// the JavaScript binding defaults an omitted ms to DefaultTweenMS. An empty Ease is outCubic.
type TweenOpts struct {
	MS    float64
	Ease  string
	Delay float64
	Loop  int
	Yoyo  bool
	After *Anim // start when this one finishes or is stopped (its delay counts from then)
}

// EffectOpts are an effect's options: the period, and the total time (0 runs until it is stopped).
type EffectOpts struct {
	Period float64
	MS     float64
	After  *Anim
}

// ErrAnimClock is returned when animations are started before the engine's clock is set.
var ErrAnimClock = errors.New("wm: the animation clock is not set")

// SetAnimClock sets the clock and frame timer the element animations run on (each call replaces it).
func (e *Elements) SetAnimClock(c AnimClock) { e.animClock = c }

func (e *Elements) clockNow() (time.Time, error) {
	if e.animClock.Now == nil {
		return time.Time{}, ErrAnimClock
	}
	return e.animClock.Now(), nil
}

func (e *Elements) reduced() bool {
	return e.animClock.Reduced != nil && e.animClock.Reduced()
}

// Tween starts a tween of an element's animatable properties to the values in to, from their
// current drawn values. Unknown easings, properties or values, a ms outside 0..5000 and too many
// animations for the owner are refused. Under reduced motion it completes at once.
func (e *Elements) Tween(owner ui.Owner, name string, to map[string]ui.Value, opts TweenOpts) (*Anim, error) {
	now, err := e.clockNow()
	if err != nil {
		return nil, err
	}
	el, err := e.el(owner, name)
	if err != nil {
		return nil, err
	}
	if len(to) == 0 {
		return nil, errors.New("wm: a tween needs at least one property")
	}
	if err := checkMS(opts.MS); err != nil {
		return nil, err
	}
	if opts.Delay < 0 || math.IsNaN(opts.Delay) || math.IsInf(opts.Delay, 0) {
		return nil, fmt.Errorf("wm: delay must be 0 or more, not %v", opts.Delay)
	}
	if opts.Loop < -1 {
		return nil, fmt.Errorf("wm: loop is a count, or -1 for ever, not %d", opts.Loop)
	}
	ease, err := Ease(opts.Ease)
	if err != nil {
		return nil, err
	}
	a := &Anim{Owner: owner, Element: name, el: el, delay: ms(opts.Delay), ms: ms(opts.MS),
		loop: opts.Loop, yoyo: opts.Yoyo, ease: ease, from: map[string]ui.Value{}, to: map[string]ui.Value{}}
	for prop, v := range to {
		tv, fv, err := e.tweenEnds(el, prop, v)
		if err != nil {
			return nil, err
		}
		a.to[prop], a.from[prop] = tv, fv
	}
	if err := e.admit(owner); err != nil {
		return nil, err
	}
	e.newAnim(el, a)
	a.last = now
	return a, e.begin(a, opts.After)
}

// Effect plays one of the six standard effects on an element, for opts.MS (or until stopped). The
// name may also be the id of a node in one of the owner's own trees (a layout's <animate> on an
// ordinary widget).
func (e *Elements) Effect(owner ui.Owner, name, effect string, opts EffectOpts) (*Anim, error) {
	now, err := e.clockNow()
	if err != nil {
		return nil, err
	}
	el, err := e.el(owner, name)
	if errors.Is(err, ErrNoElement) {
		if n := e.plainNode(owner, name); n != nil {
			el, err = n, nil
		}
	}
	if err != nil {
		return nil, err
	}
	if !slices.Contains(Effects, effect) {
		return nil, fmt.Errorf("wm: unknown effect: %s", effect)
	}
	if err := checkMS(opts.MS); err != nil {
		return nil, err
	}
	if opts.Period <= 0 || math.IsNaN(opts.Period) || math.IsInf(opts.Period, 0) {
		return nil, fmt.Errorf("wm: an effect's period must be above 0, not %v", opts.Period)
	}
	if err := e.admit(owner); err != nil {
		return nil, err
	}
	a := &Anim{Owner: owner, Element: name, Effect: effect, el: el, ms: ms(opts.MS), period: ms(opts.Period)}
	if el.tree != "" {
		if e.nodes == nil {
			e.nodes = map[string]*Element{}
		}
		e.nodes[el.tree+"\x00"+el.Name] = el
	}
	e.newAnim(el, a)
	a.last = now
	return a, e.begin(a, opts.After)
}

// begin starts an animation, or holds it until after finishes.
func (e *Elements) begin(a, after *Anim) error {
	if after == nil {
		e.start(a)
		return nil
	}
	if !e.w.mayTouch(a.Owner, after.Owner) {
		return ErrNotYours
	}
	return e.chain(after, a)
}

// Chain makes next wait until prev has finished or been stopped (a stopped animation counts as
// finished); next's delay then counts from that finish. If prev is already done, next starts now.
// TweenOpts.After and EffectOpts.After do the same when the animation is made.
func (e *Elements) Chain(owner ui.Owner, prev, next *Anim) error {
	for _, a := range []*Anim{prev, next} {
		if a == nil || !e.w.mayTouch(owner, a.Owner) {
			return ErrNoElement
		}
	}
	if next.elapsed > 0 || next.Done() {
		return errors.New("wm: only an animation that has not started can be chained after another")
	}
	return e.chain(prev, next)
}

// chain holds next until prev is done; a done prev releases it at once.
func (e *Elements) chain(prev, next *Anim) error {
	if prev.Done() {
		e.release(next)
		return nil
	}
	prev.next = append(prev.next, next)
	next.state = animHeld
	return nil
}

// Stop ends an animation. With finish a tween jumps to its end values first; without it the
// properties stay where they are drawn. Either way it is done and its listeners run.
func (e *Elements) Stop(owner ui.Owner, a *Anim, finish bool) error {
	if !e.w.mayTouch(owner, a.Owner) {
		return ErrNotYours
	}
	if a.Done() {
		return nil
	}
	if finish && a.Effect == "" {
		e.finishTween(a, true)
	}
	e.retire(a)
	e.changed()
	return nil
}

// Pause freezes an animation's clock; Resume lets it run on from where it was.
func (e *Elements) Pause(owner ui.Owner, a *Anim) error {
	if !e.w.mayTouch(owner, a.Owner) {
		return ErrNotYours
	}
	if a.state == animRunning {
		a.state = animPaused
	}
	return nil
}

// Resume restarts a paused animation from the current clock.
func (e *Elements) Resume(owner ui.Owner, a *Anim) error {
	if !e.w.mayTouch(owner, a.Owner) {
		return ErrNotYours
	}
	if a.state != animPaused {
		return nil
	}
	now, err := e.clockNow()
	if err != nil {
		return err
	}
	a.state = animRunning
	a.last = now
	e.schedule()
	return nil
}

// Anim returns a live animation by its handle id, if owner may see it.
func (e *Elements) Anim(owner ui.Owner, id int) (*Anim, error) {
	a, ok := e.anims[id]
	if !ok {
		return nil, fmt.Errorf("wm: no such animation: %d", id)
	}
	if !e.w.mayTouch(owner, a.Owner) {
		return nil, ErrNotYours
	}
	return a, nil
}

// StepAnimations advances every running animation to now and redraws the elements that moved. It
// reports how many animations are still running. The frame timer calls it; tests call it with a
// fake clock.
func (e *Elements) StepAnimations(now time.Time) int {
	var finished []*Anim
	all := make([]*Element, 0, len(e.els)+len(e.nodes))
	for _, name := range sortedKeys(e.els) {
		all = append(all, e.els[name])
	}
	for _, key := range sortedKeys(e.nodes) {
		all = append(all, e.nodes[key])
	}
	for _, el := range all {
		for _, a := range slices.Clone(el.anims) {
			if a.state != animRunning {
				continue
			}
			if e.advance(a, now) {
				finished = append(finished, a)
			}
		}
	}
	for _, a := range finished {
		e.retire(a)
	}
	if len(e.anims) > 0 || len(finished) > 0 {
		e.changed()
	}
	return e.running()
}

// running counts the animations that are stepping (not held or paused).
func (e *Elements) running() int {
	n := 0
	for _, a := range e.anims {
		if a.state == animRunning {
			n++
		}
	}
	return n
}

// schedule arms the next frame when animations are running and none is armed.
func (e *Elements) schedule() {
	if e.animFrameArmed || e.animClock.After == nil || e.running() == 0 {
		return
	}
	e.animFrameArmed = true
	e.animClock.After(AnimFrame, func() {
		e.animFrameArmed = false
		if now, err := e.clockNow(); err == nil {
			e.StepAnimations(now)
		}
		e.schedule()
	})
}

// start begins a new animation (or a held one's release) and arms the frame.
func (e *Elements) start(a *Anim) {
	a.reduced = e.reduced()
	if a.Effect != "" {
		e.showEffect(a)
		e.schedule()
		return
	}
	if a.reduced {
		// reduced motion completes a transition at once (section 3.2.17, rule 1)
		e.finishTween(a, true)
		e.retire(a)
		e.changed()
		return
	}
	if a.Effect == "" {
		e.snapshotFrom(a)
	}
	e.schedule()
}

// snapshotFrom takes a tween's start values: the drawn values as they are when it starts, so a
// chained tween starts from where its predecessor left things. A value that can no longer be
// read keeps the start taken when the tween was made.
func (e *Elements) snapshotFrom(a *Anim) {
	for prop := range a.to {
		if v, err := e.startValue(a.el, prop, a.to[prop]); err == nil {
			a.from[prop] = v
		}
	}
}

// release starts a held animation now.
func (e *Elements) release(a *Anim) {
	if a.state != animHeld {
		return
	}
	if now, err := e.clockNow(); err == nil {
		a.last = now
	}
	a.state = animRunning
	a.elapsed = 0
	e.start(a)
}

// retire ends an animation: it leaves its element, releases the animations chained after it, and
// runs its listeners (run is false for a finish the caller runs itself).
func (e *Elements) retire(a *Anim) {
	if a.state == animDone {
		return
	}
	a.state = animDone
	if a.Effect != "" && a.el != nil && a.el.effect == a {
		a.el.effect = nil
		delete(a.el.drawn, "effect")
		a.el.moved = true
	}
	if a.el != nil {
		a.el.anims = slices.DeleteFunc(a.el.anims, func(x *Anim) bool { return x == a })
	}
	delete(e.anims, a.ID)
	for _, n := range a.next {
		e.release(n)
	}
	a.next = nil
	listeners := a.onDone
	a.onDone = nil
	for _, fn := range listeners {
		fn()
	}
}

// advance moves one running animation to now and reports whether it finished.
func (e *Elements) advance(a *Anim, now time.Time) bool {
	dt := now.Sub(a.last)
	if dt < 0 {
		dt = 0
	}
	a.last = now
	a.elapsed += dt
	if a.Effect != "" {
		return e.stepEffect(a)
	}
	t := a.elapsed - a.delay
	if t < 0 {
		return false
	}
	if a.ms <= 0 {
		e.finishTween(a, true)
		return true
	}
	p := t / a.ms
	if a.loop >= 0 && int64(p) > int64(a.loop) {
		e.finishTween(a, a.endForward())
		return true
	}
	frac := float64(t-time.Duration(p)*a.ms) / float64(a.ms)
	forward := !a.yoyo || p%2 == 0
	pr := frac
	if !forward {
		pr = 1 - frac
	}
	e.drawTween(a, a.ease(pr))
	return false
}

// endForward is the direction a finite tween ends on: a yoyo's last pass runs back when its
// count is odd. A tween with no loops ends forward.
func (a *Anim) endForward() bool {
	return !a.yoyo || a.loop%2 == 0
}

// finishTween writes a tween's end state (forward: its to values) and marks nothing: the caller
// retires it. A stop with finish passes forward true.
func (e *Elements) finishTween(a *Anim, forward bool) {
	if a.Effect != "" || a.el == nil {
		return
	}
	for prop := range a.to {
		if forward {
			e.setDrawn(a.el, prop, a.to[prop])
		} else {
			e.setDrawn(a.el, prop, a.from[prop])
		}
	}
}

func (e *Elements) drawTween(a *Anim, t float64) {
	for prop := range a.to {
		e.setDrawn(a.el, prop, mixValue(a.from[prop], a.to[prop], t))
	}
}

// stepEffect draws an effect's phase, or ends it once its total time has run.
func (e *Elements) stepEffect(a *Anim) bool {
	if a.ms > 0 && a.elapsed >= a.ms {
		return true
	}
	period := a.period
	if a.reduced {
		period *= reducedPeriods
	}
	phase := float64(a.elapsed%period) / float64(period)
	static := a.reduced && staticEffects[a.Effect]
	if static {
		phase = 0
	}
	e.setDrawn(a.el, "effect", map[string]ui.Value{"name": a.Effect, "phase": phase,
		"level": effectLevel(a.Effect, phase), "static": static})
	return false
}

// showEffect draws an effect's first frame so it shows before the next step.
func (e *Elements) showEffect(a *Anim) {
	a.el.effect = a
	e.stepEffect(a)
	e.changed()
}

// effectLevel is the drawn level of an effect at a phase from 0 to 1: sweep ramps, pulse is a
// sine, shimmer is a triangle, blink is a square, scan steps in eighths and flicker is a
// deterministic jitter per sixteenth of its period. The renderer draws it.
func effectLevel(name string, phase float64) float64 {
	switch name {
	case "sweep":
		return phase
	case "pulse":
		return 0.5 - 0.5*math.Cos(2*math.Pi*phase)
	case "shimmer":
		return 1 - math.Abs(2*phase-1)
	case "blink":
		if phase < 0.5 {
			return 1
		}
		return 0
	case "scan":
		return math.Floor(phase*8) / 8
	case "flicker":
		step := uint32(math.Floor(phase * 16))
		h := (step + 1) * 2654435761
		h ^= h >> 15
		return float64(h%1000) / 1000
	}
	return 0
}

// setDrawn writes a drawn value and clears nothing else; the render reads drawn values.
func (e *Elements) setDrawn(el *Element, prop string, v ui.Value) {
	if el.drawn == nil {
		el.drawn = map[string]ui.Value{}
	}
	el.drawn[prop] = v
	el.moved = true
}

// plainNode is a node of one of owner's own trees, as something an effect can play on.
func (e *Elements) plainNode(owner ui.Owner, name string) *Element {
	var find func(n *ui.Node) bool
	find = func(n *ui.Node) bool {
		return n != nil && (string(n.ID) == name || slices.ContainsFunc(n.Children, find))
	}
	for _, t := range e.w.o.Trees.Snapshot(e.w.o.Session).Trees {
		if t.Owner != owner || !find(t.Root) {
			continue
		}
		if el := e.nodes[t.ID+"\x00"+name]; el != nil {
			return el
		}
		return &Element{Name: name, Owner: owner, tree: t.ID}
	}
	return nil
}

// drawNodes patches the plain nodes whose effect moved, one batch a tree. A node that has gone
// (its window closed, its package stopped) ends its effects.
func (e *Elements) drawNodes() {
	var gone []*Element
	patches := map[string][]ui.Patch{}
	moved := map[string][]*Element{}
	for _, key := range sortedKeys(e.nodes) {
		el := e.nodes[key]
		if el.moved {
			el.moved = false
			var v ui.Value
			if len(el.drawn) > 0 {
				v = maps.Clone(el.drawn)
			}
			patches[el.tree] = append(patches[el.tree], ui.Patch{Op: ui.OpSetProp, Node: ui.NodeID(el.Name), Prop: "drawn", Value: v})
			moved[el.tree] = append(moved[el.tree], el)
		}
		if len(el.anims) == 0 {
			delete(e.nodes, key)
		}
	}
	for _, tree := range sortedKeys(patches) {
		if e.w.o.Trees.Apply(tree, patches[tree]) == nil {
			continue
		}
		// one of them has gone: the others still draw
		for i, p := range patches[tree] {
			if e.w.o.Trees.Apply(tree, []ui.Patch{p}) != nil {
				gone = append(gone, moved[tree][i])
			}
		}
	}
	for _, el := range gone {
		delete(e.nodes, el.tree+"\x00"+el.Name)
		for _, a := range slices.Clone(el.anims) {
			e.retire(a)
		}
	}
}

// dataWins runs when a data write sets a property: a running tween on it stops, and its drawn
// value gives way to the data at once (section 3.2.17, rule 3).
func (e *Elements) dataWins(el *Element, dataProp string) {
	prop := drawnName(dataProp)
	for _, a := range slices.Clone(el.anims) {
		if a.Effect == "" {
			if _, ok := a.to[prop]; ok {
				e.retire(a)
			}
		}
	}
	delete(el.drawn, prop)
}

// drawnName maps a data property to its drawn name: width and height are w and h.
func drawnName(dataProp string) string {
	switch dataProp {
	case "width":
		return "w"
	case "height":
		return "h"
	}
	return dataProp
}

// dataName is the data property a drawn property reads its start from.
func dataName(prop string) string {
	switch prop {
	case "w":
		return "width"
	case "h":
		return "height"
	}
	return prop
}

// tweenEnds validates one property of a tween: the value it is to reach (colours normalised) and
// the value it starts from now.
func (e *Elements) tweenEnds(el *Element, prop string, to ui.Value) (ui.Value, ui.Value, error) {
	from, err := e.startValue(el, prop, to)
	if err != nil {
		return nil, nil, err
	}
	if s, ok := to.(string); ok {
		to = normColour(s)
	}
	return to, from, nil
}

// startValue checks that prop is animatable and that to is a value of its kind, and returns the
// property's current value to start from. A geometry property must start from a plain px number,
// and a colour from a colour; glow takes a number or a colour.
func (e *Elements) startValue(el *Element, prop string, to ui.Value) (ui.Value, error) {
	if slices.Contains(animNumProps, prop) {
		if f, ok := to.(float64); !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("wm: %s takes a number, not %v", prop, to)
		}
		return e.startNumber(el, prop)
	}
	if !slices.Contains(animColourProps, prop) {
		return nil, fmt.Errorf("wm: %q is not an animatable property", prop)
	}
	if f, ok := to.(float64); ok && prop == "glow" && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return e.startNumber(el, prop)
	}
	s, ok := to.(string)
	if !ok || !colourRe.MatchString(s) {
		return nil, fmt.Errorf("wm: %s takes a colour (#rgb or #rrggbb), not %v", prop, to)
	}
	cur, ok := e.currentDrawn(el, prop).(string)
	if !ok || !colourRe.MatchString(cur) {
		return nil, fmt.Errorf("wm: %s has no colour to animate from", prop)
	}
	return normColour(cur), nil
}

// startNumber is a numeric property's current value: its drawn value, else its data (a plain px
// number for the geometry), else its default.
func (e *Elements) startNumber(el *Element, prop string) (float64, error) {
	v := e.currentDrawn(el, prop)
	switch x := v.(type) {
	case float64:
		return x, nil
	case string:
		if f, ok := plainPx(x); ok {
			return f, nil
		}
	case nil:
		if d, ok := animDefaults[prop]; ok {
			return d, nil
		}
	}
	return 0, fmt.Errorf("wm: %s has no plain numeric value to animate from", prop)
}

// currentDrawn is a property's current drawn value: its drawn value, else its data.
func (e *Elements) currentDrawn(el *Element, prop string) ui.Value {
	if v, ok := el.drawn[prop]; ok {
		return v
	}
	data := dataName(prop)
	if v, ok := el.Props[data]; ok && v != nil {
		return v
	}
	if p, ok := el.spec.Prop(data); ok && p.Default != nil {
		return p.Default
	}
	return nil
}

// plainPx reads a constraint that is one px number ("12", "12px"), the only form a geometry
// tween can start from.
func plainPx(s string) (float64, bool) {
	l, err := ui.ParseConstraint(s)
	if err != nil || len(l.Terms) != 1 || l.Terms[0].Unit != "px" || l.FromEnd {
		return 0, false
	}
	return l.Terms[0].Val, true
}

func normColour(s string) string {
	s = strings.ToLower(s)
	if len(s) == 4 {
		return "#" + string([]byte{s[1], s[1], s[2], s[2], s[3], s[3]})
	}
	return s
}

// mixValue interpolates two drawn values of the same kind at t (numbers, or colours channel by
// channel with rounding).
func mixValue(a, b ui.Value, t float64) ui.Value {
	fa, aok := a.(float64)
	fb, bok := b.(float64)
	if aok && bok {
		return fa + (fb-fa)*t
	}
	sa, _ := a.(string)
	sb, _ := b.(string)
	var out [3]int
	for i := range out {
		ca := channel(sa, i)
		cb := channel(sb, i)
		out[i] = int(math.Round(float64(ca) + (float64(cb)-float64(ca))*t))
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}

func channel(hex string, i int) int {
	v, _ := strconv.ParseInt(hex[1+2*i:3+2*i], 16, 0)
	return int(v)
}

// pxString writes a drawn geometry value as a constraint the layout reads.
func pxString(v ui.Value) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64) + "px"
	}
	s, _ := v.(string)
	return s
}

// drawnInto writes an element's drawn values into its node: geometry into the layout, the rest
// (and the effect) into the node's drawn prop, which the catalogue declares on every widget.
func (e *Elements) drawnInto(el *Element, n *ui.Node) {
	var rest map[string]ui.Value
	for k, v := range el.drawn {
		switch k {
		case "x":
			n.Layout.X = pxString(v)
		case "y":
			n.Layout.Y = pxString(v)
		case "w":
			n.Layout.W = pxString(v)
		case "h":
			n.Layout.H = pxString(v)
		default:
			if rest == nil {
				rest = map[string]ui.Value{}
			}
			rest[k] = v
		}
	}
	if rest != nil {
		n.Props["drawn"] = rest
	}
}

// admit refuses an animation past the owner's limit.
func (e *Elements) admit(owner ui.Owner) error {
	n := 0
	for _, a := range e.anims {
		if a.Owner == owner {
			n++
		}
	}
	if n >= MaxAnimsPerOwner {
		return fmt.Errorf("wm: %s has %d animations running; the limit is %d", owner, n, MaxAnimsPerOwner)
	}
	return nil
}

// newAnim registers an animation on its element and under its handle id.
func (e *Elements) newAnim(el *Element, a *Anim) int {
	if e.anims == nil {
		e.anims = map[int]*Anim{}
	}
	e.animSeq++
	a.ID = e.animSeq
	e.anims[a.ID] = a
	el.anims = append(el.anims, a)
	return a.ID
}

func checkMS(f float64) error {
	if math.IsNaN(f) || f < 0 || f > MaxAnimMS {
		return fmt.Errorf("wm: ms must be from 0 to %d, not %v", MaxAnimMS, f)
	}
	return nil
}

func ms(f float64) time.Duration { return time.Duration(f * float64(time.Millisecond)) }
