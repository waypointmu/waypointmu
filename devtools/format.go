// SPDX-License-Identifier: GPL-3.0-or-later

package devtools

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// Summary is a frame in one line, for text views and filters: "WILL GMCP",
// "SB GMCP Char.Vitals {\"hp\":92}", "text You see a door.", "GA".
func Summary(f Frame) string {
	switch f.Kind {
	case KindText:
		if f.Redacted && f.Len > 0 {
			return fmt.Sprintf("text (typed with echo off: %d bytes, not recorded)", f.Len)
		}
		return "text " + Printable(f.Text)
	case KindCmd:
		return f.Cmd
	case KindNeg:
		return f.Cmd + " " + f.OptName
	case KindSB:
		s := "SB " + f.OptName
		if f.Name != "" {
			s += " " + f.Name
		}
		switch {
		case f.Value != nil:
			s += " " + Compact(f.Value)
		case f.Text != "":
			s += " " + Printable(f.Text)
		case f.Proto == "":
			s += " " + HexString(rawPayload(f))
		}
		return s
	case KindMCCP, KindNote:
		return f.Text
	}
	return f.Kind
}

// rawPayload is a subnegotiation's bytes between IAC SB <opt> and IAC SE.
func rawPayload(f Frame) []byte {
	if len(f.Raw) >= 5 {
		return f.Raw[3 : len(f.Raw)-2]
	}
	return nil
}

// Compact is v as one line of JSON, cut at 400 bytes.
func Compact(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	s := string(b)
	if len(s) > 400 {
		s = s[:400] + "…"
	}
	return s
}

// Printable shows control characters as \r, \n, \e, \xNN.
func Printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == 0x1b:
			b.WriteString(`\e`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case !unicode.IsPrint(r) && r != ' ':
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// HexString is b as space-separated hex bytes.
func HexString(b []byte) string {
	var s strings.Builder
	for i, c := range b {
		if i > 0 {
			s.WriteByte(' ')
		}
		fmt.Fprintf(&s, "%02x", c)
	}
	return s.String()
}

// HexDump is b as lines of 16 bytes: offset, hex, and the printable characters.
func HexDump(b []byte) []string {
	var out []string
	for off := 0; off < len(b); off += 16 {
		end := min(off+16, len(b))
		row := b[off:end]
		var asc strings.Builder
		for _, c := range row {
			if c >= 0x20 && c < 0x7f {
				asc.WriteByte(c)
			} else {
				asc.WriteByte('.')
			}
		}
		out = append(out, fmt.Sprintf("%04x  %-47s  %s", off, HexString(row), asc.String()))
	}
	return out
}

// Matches reports whether a frame passes a text filter: every space-separated word must appear in
// the frame's summary, its direction, kind or protocol (case-insensitive). "-word" excludes.
func Matches(f Frame, filter string) bool {
	if strings.TrimSpace(filter) == "" {
		return true
	}
	hay := strings.ToLower(f.Dir + " " + f.Kind + " " + f.Proto + " " + f.Session + " " + Summary(f))
	if f.CMCP {
		hay += " cmcp"
	}
	for _, w := range strings.Fields(strings.ToLower(filter)) {
		if neg, ok := strings.CutPrefix(w, "-"); ok && neg != "" {
			if strings.Contains(hay, neg) {
				return false
			}
			continue
		}
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// TreeLine is one row of a flattened object tree.
type TreeLine struct {
	Depth int
	Key   string
	Value Value
	Path  string // "0/hp/2": the row's identity, for remembering what is open
	Open  bool
	Leaf  bool
}

// Preview is a closed node's one-line look inside, as a browser console shows a collapsed
// object: {hp: 92, maxhp: 100, effects: […]} (at most about 80 characters).
func Preview(v Value) string {
	if len(v.Children) == 0 {
		return v.Text
	}
	arr := v.Type == "array" || (v.Type == "table" && strings.HasPrefix(v.Text, "table ["))
	var b strings.Builder
	open, end := "{", "}"
	if arr {
		open, end = "[", "]"
	}
	b.WriteString(open)
	for i, c := range v.Children {
		if i > 0 {
			b.WriteString(", ")
		}
		if b.Len() > 70 {
			b.WriteString("…")
			break
		}
		if !arr {
			b.WriteString(c.Key + ": ")
		}
		switch {
		case len(c.Value.Children) > 0 || c.Value.More > 0:
			b.WriteString("{…}")
		case len(c.Value.Text) > 30:
			b.WriteString(c.Value.Text[:30] + "…")
		default:
			b.WriteString(c.Value.Text)
		}
	}
	if v.More > 0 {
		b.WriteString(", …")
	}
	b.WriteString(end)
	return b.String()
}

// Flatten lists the rows of tree v that are visible when the paths in open are expanded; root is
// the root row's path. The root itself is always listed.
func Flatten(v Value, key, root string, open map[string]bool) []TreeLine {
	var out []TreeLine
	var walk func(v Value, key, path string, depth int)
	walk = func(v Value, key, path string, depth int) {
		leaf := len(v.Children) == 0
		o := open[path] && !leaf
		out = append(out, TreeLine{Depth: depth, Key: key, Value: v, Path: path, Open: o, Leaf: leaf})
		if !o {
			return
		}
		for _, c := range v.Children {
			walk(c.Value, c.Key, path+"/"+c.Key, depth+1)
		}
		if v.More > 0 {
			out = append(out, TreeLine{Depth: depth + 1, Value: Value{Type: "more", Text: fmt.Sprintf("… %d more", v.More)}, Path: path + "/…", Leaf: true})
		}
	}
	walk(v, key, root, 0)
	return out
}
