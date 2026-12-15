// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/display"
)

// Renderer turns Scenes into terminal output. It keeps the last frame and writes only the cells
// that changed, inside a synchronized update (mode 2026) when the terminal supports it. It also
// owns keyboard focus and link hints (input.go). A Renderer is used from one goroutine at a time.
type Renderer struct {
	out      io.Writer
	caps     display.Caps
	q        *display.Quantizer
	prev     *Buffer
	scene    Scene
	have     bool
	nav      navigator
	lastText string
	// Written counts the cells written by the last Render (damage tracking, for tests).
	Written int
}

// NewRenderer writes to out for a terminal with caps.
func NewRenderer(out io.Writer, caps display.Caps) *Renderer {
	var p16 *[16]display.RGB
	if caps.Color.HavePalette16 {
		p := caps.Color.Palette16
		p16 = &p
	}
	return &Renderer{out: out, caps: caps, q: display.NewQuantizer(p16)}
}

// SetCaps changes the terminal's capabilities (resize, re-probe) and forces a full repaint.
func (r *Renderer) SetCaps(c display.Caps) {
	r.caps = c
	r.prev = nil
}

// Invalidate forces the next Render to repaint every cell (after the terminal was cleared).
func (r *Renderer) Invalidate() { r.prev = nil }

// Render draws sc, writing only what changed since the last frame.
func (r *Renderer) Render(sc Scene) error {
	r.scene, r.have = sc, true
	return r.redraw()
}

func (r *Renderer) redraw() error {
	if !r.have {
		return nil
	}
	if r.caps.Reader {
		return r.renderReader()
	}
	sc := r.scene
	sc.NoArt = !r.caps.UTF8 || r.caps.Depth < display.Depth256
	tier := MapTierFor(r.caps)
	sc.Map = &tier
	buf, targets := Compose(sc)
	r.nav.setTargets(targets, r.scene.Arrange.Focus)
	r.nav.decorate(buf)
	var sb strings.Builder
	n := r.diff(&sb, r.prev, buf)
	r.prev, r.Written = buf, n
	if n == 0 {
		return nil
	}
	s := sb.String()
	if r.caps.Features.Sync {
		s = "\x1b[?2026h" + s + "\x1b[?2026l"
	}
	_, err := io.WriteString(r.out, s)
	return err
}

func sameLook(a, b Cell) bool {
	return a.R == b.R && a.Cont == b.Cont && a.Attr == b.Attr && a.HasFG == b.HasFG && a.HasBG == b.HasBG &&
		(!a.HasFG || a.FG == b.FG) && (!a.HasBG || a.BG == b.BG)
}

// diff writes the cells of cur that differ from prev (all of them when prev is nil or another size)
// and returns how many it wrote.
func (r *Renderer) diff(sb *strings.Builder, prev, cur *Buffer) int {
	full := prev == nil || prev.W != cur.W || prev.H != cur.H
	if full {
		sb.WriteString("\x1b[0m\x1b[2J")
	}
	written := 0
	curX, curY := -1, -1
	last := ""
	for y := range cur.H {
		for x := range cur.W {
			c := cur.Cells[y*cur.W+x]
			if c.Cont {
				continue
			}
			if !full && sameLook(c, prev.Cells[y*prev.W+x]) {
				// a wide rune whose right half changed is rewritten through its left half
				if !(x+1 < cur.W && cur.Cells[y*cur.W+x+1].Cont && !sameLook(cur.Cells[y*cur.W+x+1], prev.Cells[y*prev.W+x+1])) {
					continue
				}
			}
			if full && c.R == ' ' && !c.HasBG && c.Attr == 0 {
				continue // the clear left it blank
			}
			if x != curX || y != curY {
				sb.WriteString("\x1b[" + strconv.Itoa(y+1) + ";" + strconv.Itoa(x+1) + "H")
			}
			if s := r.sgr(c); s != last {
				sb.WriteString(s)
				last = s
			}
			sb.WriteRune(c.R)
			written++
			curX, curY = x+RuneWidth(c.R), y
		}
	}
	if written > 0 {
		sb.WriteString("\x1b[0m")
	}
	return written
}

// sgr is the escape that selects c's attributes and colours at the terminal's depth.
func (r *Renderer) sgr(c Cell) string {
	parts := []string{"0"}
	for _, a := range []struct {
		a Attr
		s string
	}{{Bold, "1"}, {Dim, "2"}, {Italic, "3"}, {Underline, "4"}, {Reverse, "7"}, {Strike, "9"}} {
		if c.Attr&a.a != 0 {
			parts = append(parts, a.s)
		}
	}
	depth := r.caps.Depth
	if depth > display.DepthMono {
		switch {
		case depth >= display.Depth24:
			if c.HasFG {
				parts = append(parts, "38;2;"+rgb(c.FG))
			}
			if c.HasBG {
				parts = append(parts, "48;2;"+rgb(c.BG))
			}
		default:
			var fi, bi uint8
			if c.HasFG && c.HasBG && c.R == '▀' {
				// two pixels, not ink on paper: each to its nearest colour, no contrast wanted
				fi, bi = r.q.Index(c.FG, depth), r.q.Index(c.BG, depth)
			} else if c.HasFG && c.HasBG {
				fi, bi = r.q.Pair(c.FG, c.BG, c.FG, depth)
			} else if c.HasFG {
				fi = r.q.Index(c.FG, depth)
			} else if c.HasBG {
				bi = r.q.Index(c.BG, depth)
			}
			if c.HasFG {
				parts = append(parts, indexSGR(fi, depth, false))
			}
			if c.HasBG {
				parts = append(parts, indexSGR(bi, depth, true))
			}
		}
	}
	return "\x1b[" + strings.Join(parts, ";") + "m"
}

func rgb(c display.RGB) string {
	return strconv.Itoa(int(c.R)) + ";" + strconv.Itoa(int(c.G)) + ";" + strconv.Itoa(int(c.B))
}

func indexSGR(i uint8, depth int, bg bool) string {
	if depth <= display.Depth16 {
		base := 30
		if bg {
			base = 40
		}
		if i >= 8 {
			return strconv.Itoa(base + 60 + int(i) - 8)
		}
		return strconv.Itoa(base + int(i))
	}
	if bg {
		return "48;5;" + strconv.Itoa(int(i))
	}
	return "38;5;" + strconv.Itoa(int(i))
}

// renderReader writes the linear screen-reader form, only when it changed.
func (r *Renderer) renderReader() error {
	text := Linear(r.scene)
	if text == r.lastText {
		r.Written = 0
		return nil
	}
	r.lastText = text
	r.Written = strings.Count(text, "\n") + 1
	_, err := io.WriteString(r.out, text+"\n")
	return err
}

// Targets returns the current focusable targets in keyboard order.
func (r *Renderer) Targets() []Target { return slices.Clone(r.nav.targets) }

// Focused returns the focused target and whether there is one.
func (r *Renderer) Focused() (Target, bool) { return r.nav.focused() }
