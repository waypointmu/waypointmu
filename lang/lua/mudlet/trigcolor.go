// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/trigger"
)

// Colour matching for the layer's triggers runs on the engine's generic colour conditions
// (trigger.ColorCond): this file turns the main console's cells into trigger.CellColor and gives
// the palette Mudlet compares with (TTrigger::match_color_pattern compares what the colours look
// like: the 16 ANSI colours, the 256-colour cube and grey ramp, the console's default colours).

// toLineColor converts a cell's colour (nil: the default) to the engine's line.Color.
func toLineColor(c *proto.Color) line.Color {
	if c == nil {
		return line.Color{}
	}
	if c.IsTrueColor() {
		r, g, b := c.Components()
		return line.RGBColor(uint32(r)<<16 | uint32(g)<<8 | uint32(b))
	}
	return line.IndexColor(c.Index())
}

// fromLineColor is the inverse of toLineColor.
func fromLineColor(c line.Color) *proto.Color {
	switch c.Kind {
	case line.Indexed:
		p := proto.Palette(c.Index)
		return &p
	case line.RGB:
		p := proto.RGB(uint8(c.RGB>>16), uint8(c.RGB>>8), uint8(c.RGB))
		return &p
	}
	return nil
}

// palette is the layer's trigger.Palette: what a colour shows as on the main console.
func palette(c line.Color, bg bool) uint32 {
	def := defaultFg
	if bg {
		def = defaultBg
	}
	v := rgbOf(fromLineColor(c), def)
	return uint32(v[0])<<16 | uint32(v[1])<<8 | uint32(v[2])
}

// passColors are the colours of the line's characters as the trigger pass found them: a
// character recoloured since by an earlier trigger keeps the colours it arrived with (Mudlet
// matches colour patterns against the line as it came from the game), inserted text has its own.
func (l *mline) passColors() []trigger.CellColor {
	out := make([]trigger.CellColor, len(l.cells))
	for i, c := range l.cells {
		fg, bg := c.f.fg, c.f.bg
		if c.pre != nil {
			fg, bg = c.pre[0], c.pre[1]
		}
		out[i] = trigger.CellColor{Fg: toLineColor(fg), Bg: toLineColor(bg)}
	}
	return out
}

// colorCond reads Mudlet's colour numbers (-1 ignore, -2 default, 0-255) into a generic condition.
func colorCond(fg, bg int) (trigger.ColorCond, error) {
	f, err := trigger.ColorSelANSI(fg)
	if err != nil {
		return trigger.ColorCond{}, err
	}
	b, err := trigger.ColorSelANSI(bg)
	if err != nil {
		return trigger.ColorCond{}, err
	}
	c := trigger.ColorCond{Fg: f, Bg: b}
	return c, c.Valid()
}
