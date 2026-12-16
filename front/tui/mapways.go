// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import "github.com/waypointmu/waypointmu/ui"

// ways draws the links the cell views do not get from their rooms' sides: a corridor between two
// rooms with cells between them, and a dotted line under the exit's name for a link whose direction
// nobody has given. The box of the room at x, y is w by h cells at ox+x*pw, oy+y*ph; nothing is
// drawn inside a room's box. base gives the background.
func (d *mapDraw) ways(ox, oy, pw, ph, w, h int, base Style) {
	b := d.c.b
	floor := func(n, m int) int {
		if n < 0 {
			return -((-n + m - 1) / m)
		}
		return n / m
	}
	inRoom := func(x, y int) bool {
		// boxes of neighbouring rooms may share their edge cells
		rx, ry := floor(x-ox, pw), floor(y-oy, ph)
		for i := rx - 1; i <= rx; i++ {
			for j := ry - 1; j <= ry; j++ {
				if d.rooms[[2]int{i, j}] != nil && x >= ox+i*pw && x < ox+i*pw+w && y >= oy+j*ph && y < oy+j*ph+h {
					return true
				}
			}
		}
		return false
	}
	style := func(c Style) Style {
		c.BG, c.HasBG = base.BG, base.HasBG
		return c
	}
	abs := func(n int) int { return max(n, -n) }
	sign := func(n int) int { return min(1, max(-1, n)) }
	for _, lv := range d.links {
		m := valMap(lv)
		from, _ := m["from"].(string)
		to, _ := m["to"].(string)
		a, z := d.byID[from], d.byID[to]
		if a == nil || z == nil || a == z {
			continue
		}
		named := m["named"] == true
		if !named && abs(z.x-a.x) <= 1 && abs(z.y-a.y) <= 1 {
			continue
		}
		// from the middle of one box to the middle of the other: straight, or with one corner
		x0, y0 := ox+a.x*pw+w/2, oy+a.y*ph+(h-1)/2
		x1, y1 := ox+z.x*pw+w/2, oy+z.y*ph+(h-1)/2
		type cell struct {
			x, y int
			ch   rune
		}
		var path []cell
		hz, vt, corner := d.g.h, d.g.v, d.g.h
		if named {
			dot := '·'
			if !d.t.UTF8 || d.t.Box {
				dot = '.'
			}
			hz, vt, corner = dot, dot, dot
		} else if x0 != x1 && y0 != y1 {
			mask := 0
			if y1 > y0 {
				mask |= 1
			} else {
				mask |= 4
			}
			if x1 > x0 {
				mask |= 2
			} else {
				mask |= 8
			}
			corner = d.junction(mask)
		}
		if named {
			// across first, so that it does not lie along a corridor leaving the same room
			for x := x0; x != x1; x += sign(x1 - x0) {
				path = append(path, cell{x, y0, hz})
			}
			for y := y0; y != y1; y += sign(y1 - y0) {
				path = append(path, cell{x1, y, vt})
			}
		} else {
			for y := y0; y != y1; y += sign(y1 - y0) {
				path = append(path, cell{x0, y, vt})
			}
			if x0 != x1 {
				path = append(path, cell{x0, y1, corner})
				for x := x0 + sign(x1-x0); x != x1; x += sign(x1 - x0) {
					path = append(path, cell{x, y1, hz})
				}
			}
		}
		st := style(d.fg(mapLink))
		switch valMap(m["slots"])["door"] {
		case "closed":
			st = style(d.fg(mapAmber))
		case "locked":
			st = style(d.fg(mapRed))
		}
		if named {
			st = style(d.fg(mapWall))
		}
		var free []cell
		for _, c := range path {
			if !inRoom(c.x, c.y) {
				free = append(free, c)
				b.Set(c.x, c.y, c.ch, st)
			}
		}
		label := []rune(d.plainText(ui.Format(m["label"])))
		if !named || m["label"] == nil || len(label) == 0 || len(free) == 0 {
			continue
		}
		// the name, centred on the middle of the line where it fits between the rooms
		mid := free[len(free)/2]
		for n := len(label); n >= min(2, len(label)); n-- {
			lx, fits := mid.x-n/2, true
			for i := range n {
				if inRoom(lx+i, mid.y) {
					fits = false
					break
				}
			}
			if fits {
				for i, ch := range label[:n] {
					ls := st
					ls.Attr |= Bold
					b.Set(lx+i, mid.y, ch, ls)
				}
				break
			}
		}
	}
}
