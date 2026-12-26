// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/ui"
)

// animClk is a fake engine clock: Now reads now, and After arms frames the test runs by hand.
type animClk struct {
	now     time.Time
	reduced bool
	frames  []func()
}

func (c *animClk) clock() AnimClock {
	return AnimClock{
		Now:     func() time.Time { return c.now },
		After:   func(_ time.Duration, fn func()) { c.frames = append(c.frames, fn) },
		Reduced: func() bool { return c.reduced },
	}
}

// advance moves the clock by d and steps every animation to it.
func (c *animClk) advance(e *Elements, d time.Duration) int {
	c.now = c.now.Add(d)
	return e.StepAnimations(c.now)
}

func animFixture(t *testing.T) (*Elements, *animClk) {
	t.Helper()
	w, _, _, _ := newWM(t)
	e := w.Elements()
	c := &animClk{now: time.Unix(1000, 0)}
	e.SetAnimClock(c.clock())
	mustEl(t, e, "engine", "label", "hp", "", map[string]ui.Value{"text": "HP"})
	return e, c
}

func drawn(t *testing.T, e *Elements, name, prop string) ui.Value {
	t.Helper()
	el := e.els[name]
	if el == nil {
		t.Fatalf("no element %s", name)
	}
	return el.drawn[prop]
}

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9 }

// TestTweenReachesItsEndAfterItsDuration: a linear tween steps to its end on the fake clock and
// holds there, and the frame timer runs only while it is running.
func TestTweenReachesItsEndAfterItsDuration(t *testing.T) {
	e, c := animFixture(t)
	a, err := e.Tween("engine", "hp", map[string]ui.Value{"opacity": 0.0, "x": 50.0},
		TweenOpts{MS: 200, Ease: "linear"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Done() {
		t.Fatal("a 200 ms tween is done at once")
	}
	if len(c.frames) != 1 {
		t.Fatalf("frames armed: %d, want 1", len(c.frames))
	}
	c.advance(e, 100*time.Millisecond)
	if got := drawn(t, e, "hp", "opacity"); !near(got.(float64), 0.5) {
		t.Fatalf("opacity at 100 ms: %v, want 0.5", got)
	}
	if got := drawn(t, e, "hp", "x"); !near(got.(float64), 25) {
		t.Fatalf("x at 100 ms: %v, want 25", got)
	}
	if n := c.advance(e, 100*time.Millisecond); n != 0 || !a.Done() {
		t.Fatalf("running %d, done %v after 200 ms", n, a.Done())
	}
	if got := drawn(t, e, "hp", "opacity"); got != 0.0 {
		t.Fatalf("opacity at the end: %v, want 0", got)
	}
	if got := drawn(t, e, "hp", "x"); got != 50.0 {
		t.Fatalf("x at the end: %v, want 50", got)
	}
	if got := e.els["hp"].Props["x"]; got != nil {
		t.Fatalf("a tween wrote the data: x = %v", got)
	}
}

// TestStopWithFinishJumpsToTheEnd: stop(finish) sets the end values and runs the done listener once.
func TestStopWithFinishJumpsToTheEnd(t *testing.T) {
	e, c := animFixture(t)
	a, err := e.Tween("engine", "hp", map[string]ui.Value{"opacity": 0.0}, TweenOpts{MS: 1000, Ease: "linear"})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	a.OnDone(func() { calls++ })
	c.advance(e, 300*time.Millisecond)
	if err := e.Stop("engine", a, true); err != nil {
		t.Fatal(err)
	}
	if !a.Done() || calls != 1 {
		t.Fatalf("done %v, listener calls %d", a.Done(), calls)
	}
	if got := drawn(t, e, "hp", "opacity"); got != 0.0 {
		t.Fatalf("opacity after stop with finish: %v, want 0", got)
	}
	e.Stop("engine", a, true)
	if calls != 1 {
		t.Fatalf("a second stop ran the listener again: %d", calls)
	}
	if n := c.advance(e, time.Second); n != 0 {
		t.Fatalf("a stopped tween still runs: %d", n)
	}
}

// TestStopWithoutFinishKeepsTheDrawnValue: a plain stop leaves the drawn value where it is.
func TestStopWithoutFinishKeepsTheDrawnValue(t *testing.T) {
	e, c := animFixture(t)
	a, _ := e.Tween("engine", "hp", map[string]ui.Value{"opacity": 0.0}, TweenOpts{MS: 1000, Ease: "linear"})
	c.advance(e, 250*time.Millisecond)
	e.Stop("engine", a, false)
	if got := drawn(t, e, "hp", "opacity"); !near(got.(float64), 0.75) {
		t.Fatalf("opacity after a plain stop: %v, want 0.75", got)
	}
}

// TestReducedMotionCompletesAtOnce: under reduced motion a tween is at its end before it returns,
// and a listener added afterwards runs at once.
func TestReducedMotionCompletesAtOnce(t *testing.T) {
	e, c := animFixture(t)
	c.reduced = true
	a, err := e.Tween("engine", "hp", map[string]ui.Value{"opacity": 0.0, "x": 9.0}, TweenOpts{MS: 500})
	if err != nil {
		t.Fatal(err)
	}
	if !a.Done() {
		t.Fatal("a reduced-motion tween is still running")
	}
	if got := drawn(t, e, "hp", "opacity"); got != 0.0 {
		t.Fatalf("opacity: %v, want 0", got)
	}
	ran := false
	a.OnDone(func() { ran = true })
	if !ran {
		t.Fatal("a listener on a finished tween did not run")
	}
	if len(c.frames) != 0 {
		t.Fatalf("a reduced-motion tween armed %d frames", len(c.frames))
	}
}

// TestReducedMotionEffects: effects keep four times their period, and flicker, blink and scan
// are drawn static.
func TestReducedMotionEffects(t *testing.T) {
	e, c := animFixture(t)
	c.reduced = true
	if _, err := e.Effect("engine", "hp", "sweep", EffectOpts{Period: 1000}); err != nil {
		t.Fatal(err)
	}
	c.advance(e, 1000*time.Millisecond)
	fx := drawn(t, e, "hp", "effect").(map[string]ui.Value)
	if !near(fx["phase"].(float64), 0.25) || fx["static"] != false {
		t.Fatalf("reduced sweep at 1 s: %+v, want phase 0.25 of 4000 ms", fx)
	}
	e.Stop("engine", e.els["hp"].effect, false)
	if _, err := e.Effect("engine", "hp", "blink", EffectOpts{Period: 1000}); err != nil {
		t.Fatal(err)
	}
	c.advance(e, 300*time.Millisecond)
	fx = drawn(t, e, "hp", "effect").(map[string]ui.Value)
	if fx["static"] != true || fx["phase"].(float64) != 0 {
		t.Fatalf("reduced blink: %+v, want static at phase 0", fx)
	}
}

// TestEffectTimingAndEnd: an effect's phase is its elapsed time over its period, and it ends
// after its total time, clearing its drawn value.
func TestEffectTimingAndEnd(t *testing.T) {
	e, c := animFixture(t)
	a, err := e.Effect("engine", "hp", "pulse", EffectOpts{Period: 1000, MS: 600})
	if err != nil {
		t.Fatal(err)
	}
	c.advance(e, 250*time.Millisecond)
	fx := drawn(t, e, "hp", "effect").(map[string]ui.Value)
	if !near(fx["phase"].(float64), 0.25) || !near(fx["level"].(float64), 0.5) {
		t.Fatalf("pulse at 250 ms: %+v, want phase 0.25, level 0.5", fx)
	}
	c.advance(e, 400*time.Millisecond)
	if !a.Done() {
		t.Fatal("an effect of 600 ms runs past it")
	}
	if drawn(t, e, "hp", "effect") != nil {
		t.Fatal("a finished effect still draws")
	}
}

// TestChainByCompletion: after waits for the one before it, its delay counts from that finish,
// and a stopped animation counts as finished.
func TestChainByCompletion(t *testing.T) {
	e, c := animFixture(t)
	first, _ := e.Tween("engine", "hp", map[string]ui.Value{"opacity": 0.0}, TweenOpts{MS: 100, Ease: "linear"})
	second, err := e.Tween("engine", "hp", map[string]ui.Value{"opacity": 1.0},
		TweenOpts{MS: 100, Ease: "linear", Delay: 50, After: first})
	if err != nil {
		t.Fatal(err)
	}
	if second.Done() || second.elapsed != 0 {
		t.Fatal("a chained tween started before its predecessor finished")
	}
	c.advance(e, 100*time.Millisecond) // first finishes; second's delay of 50 ms starts
	if !first.Done() || second.Done() {
		t.Fatalf("after 100 ms: first done %v, second done %v", first.Done(), second.Done())
	}
	c.advance(e, 100*time.Millisecond) // 100 ms into the chain: 50 ms of delay, 50 ms of the tween
	if got := drawn(t, e, "hp", "opacity"); !near(got.(float64), 0.5) {
		t.Fatalf("chained opacity at 200 ms: %v, want 0.5", got)
	}
	c.advance(e, 50*time.Millisecond)
	if !second.Done() {
		t.Fatal("the chained tween did not finish")
	}
	// a stop releases the one after it too
	third, _ := e.Tween("engine", "hp", map[string]ui.Value{"x": 4.0}, TweenOpts{MS: 100, Ease: "linear", After: second})
	fourth, _ := e.Tween("engine", "hp", map[string]ui.Value{"x": 8.0}, TweenOpts{MS: 100, Ease: "linear", After: third})
	e.Stop("engine", third, false)
	if fourth.Done() || fourth.elapsed != 0 || fourth.state != animRunning {
		t.Fatalf("a stopped predecessor did not release the next: state %v", fourth.state)
	}
}

// TestLoopAndYoyo: a yoyo tween runs back on odd passes and ends at its start when it ends on one.
func TestLoopAndYoyo(t *testing.T) {
	e, c := animFixture(t)
	a, _ := e.Tween("engine", "hp", map[string]ui.Value{"x": 100.0}, TweenOpts{MS: 100, Ease: "linear", Loop: 1, Yoyo: true})
	c.advance(e, 50*time.Millisecond)
	if got := drawn(t, e, "hp", "x"); !near(got.(float64), 50) {
		t.Fatalf("pass one at 50 ms: %v", got)
	}
	c.advance(e, 100*time.Millisecond) // pass two runs back
	if got := drawn(t, e, "hp", "x"); !near(got.(float64), 50) {
		t.Fatalf("pass two at 150 ms: %v, want 50", got)
	}
	c.advance(e, 50*time.Millisecond)
	if !a.Done() || drawn(t, e, "hp", "x") != 0.0 {
		t.Fatalf("yoyo ended done %v at %v, want done at 0", a.Done(), drawn(t, e, "hp", "x"))
	}
}

// TestDataWinsAtOnce: a data write to an animated property stops its tween and shows the data.
func TestDataWinsAtOnce(t *testing.T) {
	e, c := animFixture(t)
	a, _ := e.Tween("engine", "hp", map[string]ui.Value{"x": 50.0}, TweenOpts{MS: 500, Ease: "linear"})
	c.advance(e, 100*time.Millisecond)
	if err := e.Set("engine", "hp", map[string]ui.Value{"x": 7.0}); err != nil {
		t.Fatal(err)
	}
	if !a.Done() || drawn(t, e, "hp", "x") != nil {
		t.Fatalf("a data write left the tween running (done %v) or drawn (%v)", a.Done(), drawn(t, e, "hp", "x"))
	}
	if got := e.els["hp"].Props["x"]; got != "7px" {
		t.Fatalf("data x: %v", got)
	}
}

// TestRefusals: an unknown easing, a property that is not animatable, a ms out of bounds, a
// geometry that is not a plain number, and too many animations are refused.
func TestRefusals(t *testing.T) {
	e, _ := animFixture(t)
	bad := []struct {
		name string
		to   map[string]ui.Value
		opts TweenOpts
	}{
		{"unknown easing", map[string]ui.Value{"opacity": 0.0}, TweenOpts{Ease: "wobble"}},
		{"steps out of range", map[string]ui.Value{"opacity": 0.0}, TweenOpts{Ease: "steps(0)"}},
		{"cubic x out of range", map[string]ui.Value{"opacity": 0.0}, TweenOpts{Ease: "cubic(2,0,0,0)"}},
		{"not animatable", map[string]ui.Value{"text": "x"}, TweenOpts{}},
		{"colour for a number", map[string]ui.Value{"opacity": "#fff"}, TweenOpts{}},
		{"ms too long", map[string]ui.Value{"opacity": 0.0}, TweenOpts{MS: 5001}},
		{"ms negative", map[string]ui.Value{"opacity": 0.0}, TweenOpts{MS: -1}},
		{"geometry not plain", map[string]ui.Value{"w": 4.0}, TweenOpts{MS: 10}},
		{"loop below -1", map[string]ui.Value{"opacity": 0.0}, TweenOpts{MS: 10, Loop: -2}},
	}
	for _, b := range bad {
		if _, err := e.Tween("engine", "hp", b.to, b.opts); err == nil {
			t.Errorf("%s: accepted", b.name)
		}
	}
	if _, err := e.Effect("engine", "hp", "wobble", EffectOpts{Period: 100}); err == nil {
		t.Error("an unknown effect was accepted")
	}
	if _, err := e.Effect("engine", "hp", "sweep", EffectOpts{Period: 0}); err == nil {
		t.Error("a zero period was accepted")
	}
	// the glow and fill of an element with no colour have nothing to start from
	if _, err := e.Tween("engine", "hp", map[string]ui.Value{"fill": "#ff0000"}, TweenOpts{MS: 10}); err == nil {
		t.Error("a colour tween with no start colour was accepted")
	}
	for i := 0; i < MaxAnimsPerOwner; i++ {
		if _, err := e.Tween("engine", "hp", map[string]ui.Value{"opacity": 0.0}, TweenOpts{MS: 1000}); err != nil {
			t.Fatalf("animation %d refused: %v", i, err)
		}
	}
	if _, err := e.Tween("engine", "hp", map[string]ui.Value{"opacity": 0.0}, TweenOpts{MS: 1000}); err == nil {
		t.Error("the 65th animation of an owner was accepted")
	}
}

// TestEaseMatchesCairnJS: the easing curves at t 0.25, 0.5 and 0.75 equal cairn-js's ease.ts
// (src/ease.ts), whose values were read from it by running the module.
func TestEaseMatchesCairnJS(t *testing.T) {
	ref := []struct {
		name string
		want [3]float64
	}{
		{"linear", [3]float64{0.25, 0.5, 0.75}},
		{"smooth", [3]float64{0.15625, 0.5, 0.84375}},
		{"inQuad", [3]float64{0.0625, 0.25, 0.5625}},
		{"outQuad", [3]float64{0.4375, 0.75, 0.9375}},
		{"inOutQuad", [3]float64{0.125, 0.5, 0.875}},
		{"inCubic", [3]float64{0.015625, 0.125, 0.421875}},
		{"outCubic", [3]float64{0.578125, 0.875, 0.984375}},
		{"inOutCubic", [3]float64{0.0625, 0.5, 0.9375}},
		{"inQuart", [3]float64{0.00390625, 0.0625, 0.31640625}},
		{"outQuart", [3]float64{0.68359375, 0.9375, 0.99609375}},
		{"inOutQuart", [3]float64{0.03125, 0.5, 0.96875}},
		{"inQuint", [3]float64{0.0009765625, 0.03125, 0.2373046875}},
		{"outQuint", [3]float64{0.7626953125, 0.96875, 0.9990234375}},
		{"inOutQuint", [3]float64{0.015625, 0.5, 0.984375}},
		{"inSine", [3]float64{0.07612046748871326, 0.2928932188134524, 0.6173165676349102}},
		{"outSine", [3]float64{0.3826834323650898, 0.7071067811865475, 0.9238795325112867}},
		{"inOutSine", [3]float64{0.1464466094067262, 0.49999999999999994, 0.8535533905932737}},
		{"inExpo", [3]float64{0.005524271728019902, 0.03125, 0.17677669529663687}},
		{"outExpo", [3]float64{0.8232233047033631, 0.96875, 0.99447572827198}},
		{"inOutExpo", [3]float64{0.015625, 0.5, 0.984375}},
		{"inCirc", [3]float64{0.031754163448145745, 0.1339745962155614, 0.3385621722338523}},
		{"outCirc", [3]float64{0.6614378277661477, 0.8660254037844386, 0.9682458365518543}},
		{"inOutCirc", [3]float64{0.0669872981077807, 0.5, 0.9330127018922193}},
		{"inBack", [3]float64{-0.06413656250000001, -0.08769750000000004, 0.18259031249999969}},
		{"outBack", [3]float64{0.8174096875000003, 1.0876975, 1.0641365625}},
		{"inOutBack", [3]float64{-0.09968184375, 0.5, 1.09968184375}},
		{"inElastic", [3]float64{-0.005524271728019902, -0.015625000000000045, 0.08838834764831831}},
		{"outElastic", [3]float64{0.9116116523516816, 1.015625, 1.00552427172802}},
		{"inOutElastic", [3]float64{0.011969444423734044, 0.5, 0.988030555576266}},
		{"inBounce", [3]float64{0.02734375, 0.234375, 0.52734375}},
		{"outBounce", [3]float64{0.47265625, 0.765625, 0.97265625}},
		{"inOutBounce", [3]float64{0.1171875, 0.5, 0.8828125}},
		{"steps(4)", [3]float64{0.25, 0.5, 0.75}},
		{"cubic(0.2,0.5,0.8,0.9)", [3]float64{0.3985606283360933, 0.6499999999995225, 0.8459927271967987}},
	}
	for _, r := range ref {
		f, err := Ease(r.name)
		if err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		for i, tt := range []float64{0.25, 0.5, 0.75} {
			if got := f(tt); math.Abs(got-r.want[i]) > 1e-12 {
				t.Errorf("%s(%v) = %v, cairn-js gives %v", r.name, tt, got, r.want[i])
			}
		}
	}
	if f, err := Ease(""); err != nil || !near(f(0.5), 1-math.Pow(0.5, 3)) {
		t.Errorf("the default easing is not outCubic")
	}
	names := make([]string, 0, len(Easings))
	for n := range Easings {
		names = append(names, n)
	}
	slices.Sort(names)
	if len(names) != len(ref)-2 {
		t.Errorf("the vocabulary has %d named easings; the table has %d", len(names), len(ref)-2)
	}
}

// An effect plays on a node of the owner's own tree that is no element (a layout's <animate>):
// it is drawn into the node, stops cleanly, and ends when the node goes. Nobody else's node.
func TestEffectOnAnOrdinaryNode(t *testing.T) {
	w, trees, _, _ := newWM(t)
	e := w.Elements()
	c := &animClk{now: time.Unix(1000, 0)}
	e.SetAnimClock(c.clock())
	tree, err := trees.Mount("pkg:dev/a/b", "s1", ui.Surface{Kind: "window"}, node("root", "box", nil, node("lamp", "label", map[string]ui.Value{"text": "x"})))
	if err != nil {
		t.Fatal(err)
	}
	fx := func() map[string]ui.Value {
		s, _ := trees.Tree(tree)
		d, _ := s.Root.Children[0].Props["drawn"].(map[string]ui.Value)
		m, _ := d["effect"].(map[string]ui.Value)
		return m
	}
	if _, err := e.Effect("pkg:other/x", "lamp", "pulse", EffectOpts{Period: 1000}); err == nil {
		t.Fatal("an effect on another package's node")
	}
	a, err := e.Effect("pkg:dev/a/b", "lamp", "pulse", EffectOpts{Period: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if fx()["name"] != "pulse" {
		t.Fatal("no first frame", fx())
	}
	c.advance(e, 500*time.Millisecond)
	if got := fx()["level"]; got != 1.0 {
		t.Fatal("level", got)
	}
	if err := e.Stop("pkg:dev/a/b", a, false); err != nil || fx() != nil || len(e.nodes) != 0 {
		t.Fatal("stopped", err, fx(), len(e.nodes))
	}
	a, err = e.Effect("pkg:dev/a/b", "lamp", "blink", EffectOpts{Period: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if err := trees.Unmount(tree); err != nil {
		t.Fatal(err)
	}
	if n := c.advance(e, 100*time.Millisecond); n != 0 || !a.Done() || len(e.nodes) != 0 {
		t.Fatal("the effect outlived its node", n, a.Done(), len(e.nodes))
	}
}
