// SPDX-License-Identifier: GPL-3.0-or-later

package gfx

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"slices"
)

// The limits of doc 32 section 6. A call over one raises an error that names it.
const (
	MaxCommands   = 20000   // commands per frame
	MaxFrameBytes = 4 << 20 // bytes per frame
	MaxSide       = 4096    // width or height of a surface
	MaxSurfaces   = 8       // surfaces per package per world
)

// SurfaceID names a surface within the Store that made it. Ids are never reused by one Store.
type SurfaceID int

// Sink receives the frames the scripts present. The engine calls it on the engine loop, so it must not
// block. A nil Sink in NewStore is headless: calls are recorded and checked, and nothing is shown.
type Sink interface {
	// Present is called with the whole frame of surface id: list is the encoded frame (encode.go). The
	// receiver owns list; the engine does not reuse it.
	Present(world, owner string, surface SurfaceID, list []byte)
	// Clear is called when a surface is closed or its owner is dropped (the package is unloaded or its
	// realm closes). The head drops what it holds for the surface.
	Clear(world, owner string, surface SurfaceID)
}

// Errors the bindings raise. Limit errors wrap none of these; they name the limit in their text.
var (
	ErrClosed = errors.New("gfx: the surface is closed")
)

// blendModes are the values blend accepts (doc 32 section 4.3).
var blendModes = map[string]bool{
	"source-over": true, "multiply": true, "screen": true, "overlay": true,
	"darken": true, "lighten": true, "lighter": true,
}

// lineCaps are the values lineCap accepts.
var lineCaps = map[string]bool{"butt": true, "round": true, "square": true}

type owner struct{ world, name string }

// Store holds the surfaces of one engine: per owner and world. It is not safe for concurrent use; the
// engine loop calls it.
type Store struct {
	sink    Sink
	next    SurfaceID
	surface map[owner]map[SurfaceID]*Surface
}

// NewStore returns an empty store that presents to sink (nil: headless).
func NewStore(sink Sink) *Store {
	return &Store{sink: sink, surface: map[owner]map[SurfaceID]*Surface{}}
}

// Create makes a surface of width by height for owner in world. alt is the text a headless or
// screen-reader head shows for it.
func (st *Store) Create(world, name string, w, h int, alt string) (*Surface, error) {
	if w < 1 || h < 1 || w > MaxSide || h > MaxSide {
		return nil, fmt.Errorf("gfx: a surface is at most %d by %d (the surface-size limit); got %d by %d", MaxSide, MaxSide, w, h)
	}
	o := owner{world, name}
	m := st.surface[o]
	if len(m) >= MaxSurfaces {
		return nil, fmt.Errorf("gfx: a package may hold at most %d surfaces per world (the surfaces-per-package limit)", MaxSurfaces)
	}
	if m == nil {
		m = map[SurfaceID]*Surface{}
		st.surface[o] = m
	}
	st.next++
	s := &Surface{store: st, own: o, id: st.next, w: w, h: h, alt: alt}
	s.reset()
	m[s.id] = s
	return s, nil
}

// Lookup returns the open surface id of owner in world.
func (st *Store) Lookup(world, name string, id SurfaceID) (*Surface, error) {
	s := st.surface[owner{world, name}][id]
	if s == nil {
		return nil, ErrClosed
	}
	return s, nil
}

// DropOwner closes every surface of owner in world (its package unloaded or its realm closed).
func (st *Store) DropOwner(world, name string) {
	o := owner{world, name}
	for _, s := range st.surface[o] {
		s.drop()
	}
	delete(st.surface, o)
}

// Drop closes every surface whose owner match accepts.
func (st *Store) Drop(match func(world, name string) bool) {
	for o := range st.surface {
		if match(o.world, o.name) {
			st.DropOwner(o.world, o.name)
		}
	}
}

// state is the drawing state a frame has so far. Only changes are written (doc 32 section 7 rule 3).
type state struct {
	fill                           uint32
	strokeCol                      uint32
	strokeW                        float64
	font                           string
	alpha                          float64
	blend                          string
	lineCap                        string
	dash                           []float64
	shadowCol                      uint32
	shadowBlur, shadowDX, shadowDY float64
}

func defaultState() state {
	return state{fill: 0xFFFFFFFF, alpha: 1, blend: "source-over", lineCap: "butt"}
}

// Surface records the frame a script paints and presents it. Its methods return errors that name a
// limit or a bad argument; a failed call records nothing.
type Surface struct {
	store  *Store
	own    owner
	id     SurfaceID
	w, h   int
	alt    string
	closed bool

	st    state
	stack []state
	frame []byte
	n     int

	sent    bool
	lastSum [sha256.Size]byte
	last    []byte // the frame of the latest present, for a head that binds the surface later
}

// Last is the frame of the latest present (nil before the first), for a head that starts showing
// the surface after it was presented. The caller must not change it.
func (s *Surface) Last() []byte { return s.last }

// ID is the surface's id in its store.
func (s *Surface) ID() SurfaceID { return s.id }

// Size returns the surface's width and height.
func (s *Surface) Size() (int, int) { return s.w, s.h }

// Alt is the surface's alt text.
func (s *Surface) Alt() string { return s.alt }

// reset starts a new frame from the default state.
func (s *Surface) reset() {
	s.st = defaultState()
	s.stack = nil
	s.frame = Header()
	s.n = 0
}

func (s *Surface) live() error {
	if s.closed {
		return ErrClosed
	}
	return nil
}

// commit appends cmds to the frame and makes st the frame's state, unless a limit would be passed; then
// nothing is recorded.
func (s *Surface) commit(cmds []Command, st state, stack []state) error {
	if err := s.live(); err != nil {
		return err
	}
	if s.n+len(cmds) > MaxCommands {
		return fmt.Errorf("gfx: a frame holds at most %d commands (the commands-per-frame limit)", MaxCommands)
	}
	b := s.frame
	var err error
	for _, c := range cmds {
		if b, err = AppendCommand(b, c); err != nil {
			return err
		}
	}
	if len(b) > MaxFrameBytes {
		return fmt.Errorf("gfx: a frame is at most %d bytes (the frame-size limit)", MaxFrameBytes)
	}
	s.frame = b
	s.n += len(cmds)
	s.st = st
	s.stack = stack
	return nil
}

func (s *Surface) shape(c Command) error {
	return s.commit([]Command{c}, s.st, s.stack)
}

func finite(vs ...float64) error {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return errors.New("gfx: a number must be finite")
		}
	}
	return nil
}

func nonNegative(what string, vs ...float64) error {
	if err := finite(vs...); err != nil {
		return err
	}
	for _, v := range vs {
		if v < 0 {
			return fmt.Errorf("gfx: %s must not be negative", what)
		}
	}
	return nil
}

// Clear paints the whole surface with colour (0 is transparent).
func (s *Surface) Clear(colour uint32) error {
	return s.commit([]Command{{Op: OpClear, Colour: colour}}, s.st, s.stack)
}

// Fill sets the fill colour. It writes only when the colour changes.
func (s *Surface) Fill(colour uint32) error {
	st := s.st
	var pre []Command
	if st.fill != colour {
		st.fill = colour
		pre = append(pre, Command{Op: OpFill, Colour: colour})
	}
	return s.commit(pre, st, s.stack)
}

// Stroke sets the stroke colour and width. A width of 0 means no stroke.
func (s *Surface) Stroke(colour uint32, width float64) error {
	if err := nonNegative("the stroke width", width); err != nil {
		return err
	}
	st := s.st
	var pre []Command
	if st.strokeCol != colour || st.strokeW != width {
		st.strokeCol, st.strokeW = colour, width
		pre = append(pre, Command{Op: OpStroke, Colour: colour, Nums: []float64{width}})
	}
	return s.commit(pre, st, s.stack)
}

// Font sets the font name. The head resolves it.
func (s *Surface) Font(name string) error {
	st := s.st
	var pre []Command
	if st.font != name {
		st.font = name
		pre = append(pre, Command{Op: OpFont, Str: name})
	}
	return s.commit(pre, st, s.stack)
}

// Alpha sets the global alpha, 0 to 1.
func (s *Surface) Alpha(a float64) error {
	if err := finite(a); err != nil {
		return err
	}
	if a < 0 || a > 1 {
		return errors.New("gfx: alpha must be from 0 to 1")
	}
	st := s.st
	var pre []Command
	if st.alpha != a {
		st.alpha = a
		pre = append(pre, Command{Op: OpAlpha, Nums: []float64{a}})
	}
	return s.commit(pre, st, s.stack)
}

// Blend sets the blend mode (one of blendModes).
func (s *Surface) Blend(mode string) error {
	if !blendModes[mode] {
		return fmt.Errorf("gfx: unknown blend mode %q", mode)
	}
	st := s.st
	var pre []Command
	if st.blend != mode {
		st.blend = mode
		pre = append(pre, Command{Op: OpBlend, Str: mode})
	}
	return s.commit(pre, st, s.stack)
}

// LineCap sets the line cap: butt, round or square.
func (s *Surface) LineCap(cap string) error {
	if !lineCaps[cap] {
		return fmt.Errorf("gfx: unknown line cap %q", cap)
	}
	st := s.st
	var pre []Command
	if st.lineCap != cap {
		st.lineCap = cap
		pre = append(pre, Command{Op: OpLineCap, Str: cap})
	}
	return s.commit(pre, st, s.stack)
}

// LineDash sets the dash list; an empty list is solid.
func (s *Surface) LineDash(list []float64) error {
	if err := nonNegative("a dash length", list...); err != nil {
		return err
	}
	st := s.st
	var pre []Command
	if !slices.Equal(st.dash, list) {
		st.dash = slices.Clone(list)
		pre = append(pre, Command{Op: OpLineDash, Nums: slices.Clone(list)})
	}
	return s.commit(pre, st, s.stack)
}

// Shadow sets the shadow: colour, blur, and offsets. A colour of 0 with zero blur and offsets is no shadow.
func (s *Surface) Shadow(colour uint32, blur, dx, dy float64) error {
	if err := nonNegative("the shadow blur", blur); err != nil {
		return err
	}
	if err := finite(dx, dy); err != nil {
		return err
	}
	st := s.st
	var pre []Command
	if st.shadowCol != colour || st.shadowBlur != blur || st.shadowDX != dx || st.shadowDY != dy {
		st.shadowCol, st.shadowBlur, st.shadowDX, st.shadowDY = colour, blur, dx, dy
		pre = append(pre, Command{Op: OpShadow, Colour: colour, Nums: []float64{blur, dx, dy}})
	}
	return s.commit(pre, st, s.stack)
}

// Save pushes the state and the transform and clip the head keeps (SAVE).
func (s *Surface) Save() error {
	stack := append(slices.Clone(s.stack), s.st)
	return s.commit([]Command{{Op: OpSave}}, s.st, stack)
}

// Restore pops the state saved by the matching Save.
func (s *Surface) Restore() error {
	if len(s.stack) == 0 {
		return errors.New("gfx: restore without a matching save")
	}
	top := s.stack[len(s.stack)-1]
	return s.commit([]Command{{Op: OpRestore}}, top, s.stack[:len(s.stack)-1])
}

// Translate moves the origin.
func (s *Surface) Translate(x, y float64) error {
	if err := finite(x, y); err != nil {
		return err
	}
	return s.shape(Command{Op: OpTranslate, Nums: []float64{x, y}})
}

// Rotate turns the drawing by angle radians.
func (s *Surface) Rotate(angle float64) error {
	if err := finite(angle); err != nil {
		return err
	}
	return s.shape(Command{Op: OpRotate, Nums: []float64{angle}})
}

// Scale scales the drawing.
func (s *Surface) Scale(sx, sy float64) error {
	if err := finite(sx, sy); err != nil {
		return err
	}
	return s.shape(Command{Op: OpScale, Nums: []float64{sx, sy}})
}

// ResetTransform sets the transform back to the identity.
func (s *Surface) ResetTransform() error {
	return s.shape(Command{Op: OpResetTransform})
}

// Rect fills and strokes a rectangle.
func (s *Surface) Rect(x, y, w, h float64) error {
	if err := finite(x, y, w, h); err != nil {
		return err
	}
	return s.shape(Command{Op: OpRect, Nums: []float64{x, y, w, h}})
}

// RoundRect is a rectangle with corner radius r.
func (s *Surface) RoundRect(x, y, w, h, r float64) error {
	if err := nonNegative("the corner radius", r); err != nil {
		return err
	}
	if err := finite(x, y, w, h); err != nil {
		return err
	}
	return s.shape(Command{Op: OpRoundRect, Nums: []float64{x, y, w, h, r}})
}

// Circle is a circle of radius r.
func (s *Surface) Circle(x, y, r float64) error {
	if err := nonNegative("the radius", r); err != nil {
		return err
	}
	if err := finite(x, y); err != nil {
		return err
	}
	return s.shape(Command{Op: OpCircle, Nums: []float64{x, y, r}})
}

// Ellipse is an ellipse with radii rx and ry.
func (s *Surface) Ellipse(x, y, rx, ry float64) error {
	if err := nonNegative("the radii", rx, ry); err != nil {
		return err
	}
	if err := finite(x, y); err != nil {
		return err
	}
	return s.shape(Command{Op: OpEllipse, Nums: []float64{x, y, rx, ry}})
}

// Line strokes a line from (x1, y1) to (x2, y2).
func (s *Surface) Line(x1, y1, x2, y2 float64) error {
	if err := finite(x1, y1, x2, y2); err != nil {
		return err
	}
	return s.shape(Command{Op: OpLine, Nums: []float64{x1, y1, x2, y2}})
}

// Polygon fills and strokes a closed polygon of x, y pairs.
func (s *Surface) Polygon(points []float64) error {
	if len(points) < 4 || len(points)%2 != 0 {
		return errors.New("gfx: a polygon takes at least two x, y pairs")
	}
	if err := finite(points...); err != nil {
		return err
	}
	return s.shape(Command{Op: OpPolygon, Nums: slices.Clone(points)})
}

// Arc strokes an arc of radius r from angle a0 to a1 (radians) around (x, y).
func (s *Surface) Arc(x, y, r, a0, a1 float64) error {
	if err := nonNegative("the radius", r); err != nil {
		return err
	}
	if err := finite(x, y, a0, a1); err != nil {
		return err
	}
	return s.shape(Command{Op: OpArc, Nums: []float64{x, y, r, a0, a1}})
}

// Bezier strokes a cubic curve from (x1, y1) with controls c1 and c2 to (x2, y2).
func (s *Surface) Bezier(x1, y1, c1x, c1y, c2x, c2y, x2, y2 float64) error {
	if err := finite(x1, y1, c1x, c1y, c2x, c2y, x2, y2); err != nil {
		return err
	}
	return s.shape(Command{Op: OpBezier, Nums: []float64{x1, y1, c1x, c1y, c2x, c2y, x2, y2}})
}

// Path fills and strokes a path. The first sub-command must be a moveTo. An arcTo radius must not be negative.
func (s *Surface) Path(subs []Sub) error {
	if err := checkPath(subs); err != nil {
		return err
	}
	return s.shape(Command{Op: OpPath, Subs: subs})
}

// Text fills text at (x, y) with the fill colour.
func (s *Surface) Text(text string, x, y float64) error {
	if err := finite(x, y); err != nil {
		return err
	}
	return s.shape(Command{Op: OpText, Str: text, Nums: []float64{x, y}})
}

// TextWrapped fills text wrapped to maxWidth, with lines lineHeight apart.
func (s *Surface) TextWrapped(text string, x, y, maxWidth, lineHeight float64) error {
	if err := finite(x, y, maxWidth, lineHeight); err != nil {
		return err
	}
	if maxWidth <= 0 || lineHeight <= 0 {
		return errors.New("gfx: textWrapped needs a positive width and line height")
	}
	return s.shape(Command{Op: OpTextWrapped, Str: text, Nums: []float64{x, y, maxWidth, lineHeight}})
}

// ClipRect restricts drawing to a rectangle until the matching restore.
func (s *Surface) ClipRect(x, y, w, h float64) error {
	if err := finite(x, y, w, h); err != nil {
		return err
	}
	return s.shape(Command{Op: OpClipRect, Nums: []float64{x, y, w, h}})
}

// ClipCircle restricts drawing to a circle.
func (s *Surface) ClipCircle(x, y, r float64) error {
	if err := nonNegative("the radius", r); err != nil {
		return err
	}
	if err := finite(x, y); err != nil {
		return err
	}
	return s.shape(Command{Op: OpClipCircle, Nums: []float64{x, y, r}})
}

// ClipPath restricts drawing to a path.
func (s *Surface) ClipPath(subs []Sub) error {
	if err := checkPath(subs); err != nil {
		return err
	}
	return s.shape(Command{Op: OpClipPath, Subs: subs})
}

// ResetClip removes the clip set since the matching save.
func (s *Surface) ResetClip() error {
	return s.shape(Command{Op: OpResetClip})
}

func checkPath(subs []Sub) error {
	if len(subs) == 0 || subs[0].Op != SubMoveTo {
		return errors.New("gfx: a path starts with moveTo")
	}
	for _, sb := range subs {
		if err := finite(sb.Nums...); err != nil {
			return err
		}
		if sb.Op == SubArcTo && len(sb.Nums) == 5 && sb.Nums[4] < 0 {
			return errors.New("gfx: an arcTo radius must not be negative")
		}
	}
	return nil
}

// Present sends the frame to the sink, unless it equals the last frame sent (then nothing is sent). Either
// way the next frame starts from the default state.
func (s *Surface) Present() error {
	if err := s.live(); err != nil {
		return err
	}
	sum := sha256.Sum256(s.frame)
	s.last = s.frame
	if !s.sent || sum != s.lastSum {
		if s.store.sink != nil {
			s.store.sink.Present(s.own.world, s.own.name, s.id, s.frame)
		}
		s.lastSum = sum
		s.sent = true
	}
	s.reset()
	return nil
}

// Close ends the surface: its frames stop, the head drops it, and later calls return ErrClosed.
func (s *Surface) Close() error {
	if err := s.live(); err != nil {
		return err
	}
	s.drop()
	delete(s.store.surface[s.own], s.id)
	return nil
}

func (s *Surface) drop() {
	if s.closed {
		return
	}
	s.closed = true
	if s.store.sink != nil {
		s.store.sink.Clear(s.own.world, s.own.name, s.id)
	}
}
