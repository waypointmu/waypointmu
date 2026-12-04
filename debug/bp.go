// SPDX-License-Identifier: GPL-3.0-or-later

package debug

import (
	"strconv"
	"strings"
)

// HitOK reports whether a breakpoint whose hit count is now hits (1 for the first hit) passes
// its hitCondition: "" always; "N" or "== N" on the Nth hit; ">= N", "> N", "< N", "<= N";
// "% N" every Nth hit. A condition that does not parse always passes.
func HitOK(cond string, hits int) bool {
	c := strings.TrimSpace(cond)
	if c == "" {
		return true
	}
	op := ""
	for _, o := range []string{">=", "<=", "==", ">", "<", "%", "="} {
		if strings.HasPrefix(c, o) {
			op, c = o, strings.TrimSpace(c[len(o):])
			break
		}
	}
	n, err := strconv.Atoi(c)
	if err != nil {
		return true
	}
	switch op {
	case "", "==", "=":
		return hits == n
	case ">=":
		return hits >= n
	case "<=":
		return hits <= n
	case ">":
		return hits > n
	case "<":
		return hits < n
	case "%":
		return n > 0 && hits%n == 0
	}
	return true
}

// Interpolate substitutes every {expr} in a Lua or JS logpoint message with eval(expr); "{{"
// and "}}" are literal braces.
func Interpolate(msg string, eval func(expr string) string) string {
	var b strings.Builder
	for i := 0; i < len(msg); i++ {
		c := msg[i]
		switch {
		case c == '{' && i+1 < len(msg) && msg[i+1] == '{':
			b.WriteByte('{')
			i++
		case c == '}' && i+1 < len(msg) && msg[i+1] == '}':
			b.WriteByte('}')
			i++
		case c == '{':
			end := strings.IndexByte(msg[i+1:], '}')
			if end < 0 {
				b.WriteString(msg[i:])
				return b.String()
			}
			b.WriteString(eval(msg[i+1 : i+1+end]))
			i += end + 1
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// Hits counts breakpoint hits for an agent. Not safe for concurrent use (an agent's state lives
// on its context's loop).
type Hits map[string]int

// Hit counts one hit of bp and reports whether it passes its hit condition.
func (h Hits) Hit(bp *Breakpoint) bool {
	h[bp.ID]++
	return HitOK(bp.HitCondition, h[bp.ID])
}

// ForAgent filters a breakpoint table to the enabled breakpoints of one context and language.
func ForAgent(bps []Breakpoint, ctx, lang string) []Breakpoint {
	var out []Breakpoint
	for _, b := range bps {
		if b.Enabled && (b.Ctx == "" || b.Ctx == ctx) && b.Lang() == lang {
			out = append(out, b)
		}
	}
	return out
}
