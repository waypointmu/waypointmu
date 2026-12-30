// SPDX-License-Identifier: GPL-3.0-or-later

package config

// worldids.go: a world's id in the shared world file.
//
// The id is the world's identity for history, settings and layouts, so it must survive a rename
// and a hand edit of its line. It is written in the same -i<id> spelling the web client's world
// file uses on its /addworld lines:
//
//	/addworld [-Ttype] [-x] [-i<id>] name [char pass] host port [file]     (the web client's line; read here)
//	;;; -i<id>                                                             (written here, before the world's line)
//
// The desktop keeps its worlds as TF /saveworld lines ("/test addworld(...)"), which the
// interpreters (stock TinyFugue and gtfparser) read, and which cannot carry a switch. The id is
// therefore a comment line right before the world's line: stock TF and gtfparser ignore it, and a
// person editing the file sees it next to the world. A world line written by the web client
// (/addworld ... -i<id> ...) carries its id inline and is read as it is.

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/tfe"
)

const idMarker = ";;; -i"

// markerID is the id a marker line holds, "" for any other line.
func markerID(l string) string {
	t := strings.TrimSpace(l)
	if !strings.HasPrefix(t, idMarker) {
		return ""
	}
	f := strings.Fields(t[len(idMarker):])
	if len(f) == 0 {
		return ""
	}
	return strings.Trim(f[0], `"`)
}

func idUsable(id string) bool {
	return id != "" && !strings.ContainsAny(id, " \t\r\n\"\\")
}

func marker(id string) string { return idMarker + id }

// shellWords splits a line as the web client's world file reader does: double quotes group, a
// backslash escapes.
func shellWords(s string) ([]string, bool) {
	var out []string
	var cur strings.Builder
	in, has := false, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s):
			i++
			switch s[i] {
			case 'n':
				cur.WriteByte('\n')
			case '"', '\\':
				cur.WriteByte(s[i])
			default:
				cur.WriteByte('\\')
				cur.WriteByte(s[i])
			}
			has = true
		case c == '"':
			in, has = !in, true
		case (c == ' ' || c == '\t') && !in:
			if has {
				out, has = append(out, cur.String()), false
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
			has = true
		}
	}
	if in {
		return nil, false
	}
	if has {
		out = append(out, cur.String())
	}
	return out, true
}

// parseAddworldCommand reads "/addworld [-Ttype] [-pxe] [-s<src>] [-g..] [-i<id>] [-n..] [-o..] name
// [char pass] host port [file]" (the web client's spelling) into the /test addworld() line the
// interpreters read and the id the line carries.
func parseAddworldCommand(text string) (line, id string, ok bool) {
	f, ok := shellWords(strings.TrimSpace(text))
	if !ok || len(f) == 0 || !strings.EqualFold(f[0], "/addworld") {
		return "", "", false
	}
	f = f[1:]
	var typ, src, flags string
	for end := false; !end && len(f) > 0 && strings.HasPrefix(f[0], "-"); {
		opt := f[0]
		f = f[1:]
		switch {
		case opt == "--":
			end = true
		case strings.HasPrefix(opt, "-T"):
			typ = strings.Trim(opt[2:], `"'`)
		case strings.HasPrefix(opt, "-s"):
			src = opt[2:]
		case strings.HasPrefix(opt, "-i"):
			id = opt[2:]
		case strings.HasPrefix(opt, "-g"), strings.HasPrefix(opt, "-n"):
			// the web client's own fields: not TinyFugue's
		case strings.HasPrefix(opt, "-o"):
			if k, _, found := strings.Cut(opt[2:], "="); !found || k == "" {
				return "", "", false
			}
		case strings.Trim(opt, "-pxe") == "":
			flags += opt[1:]
		default:
			return "", "", false
		}
	}
	var name, char, pass, host, port, mfile string
	switch len(f) {
	case 3, 4:
		name, host, port = f[0], f[1], f[2]
		if len(f) == 4 {
			mfile = f[3]
		}
	case 5, 6:
		name, char, pass, host, port = f[0], f[1], f[2], f[3], f[4]
		if len(f) == 6 {
			mfile = f[5]
		}
	default:
		return "", "", false
	}
	args := []string{name, typ, host, port, char, pass, mfile, flags, src}
	n := len(args)
	for n > 2 && args[n-1] == "" {
		n--
	}
	q := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	var b strings.Builder
	b.WriteString("/test addworld(")
	for i, a := range args[:n] {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(`"` + q.Replace(a) + `"`)
	}
	b.WriteString(")")
	return b.String(), id, true
}

// readWorldFileIDs is readWorldFile plus the id each world's line carries, by lower-cased world
// name ("" or absent: the line has none). A world line of the web client's /addworld spelling is
// read too.
func readWorldFileIDs(path string) ([]tfe.WorldInfo, map[string]string, error) {
	ids := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		tfs, e := readWorldFile(path) // missing file: none
		return tfs, ids, e
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	changed := false
	pending, at := "", -1
	seen := map[string]bool{}
	for i, l := range lines {
		if id := markerID(l); id != "" {
			pending, at = id, i
			continue
		}
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, ";") {
			continue
		}
		own := ""
		if strings.HasPrefix(strings.ToLower(t), "/addworld") {
			if tl, id, ok := parseAddworldCommand(t); ok {
				lines[i], own, changed = tl, id, true
			}
		}
		if name := LineWorld(lines[i]); name != "" {
			id := own
			if pending != "" {
				id = pending
				// the script engine refuses a world whose id another has: read it without
				// one, and the store gives it its own
				if seen[id] {
					lines[at], changed = "", true
				}
				seen[id] = true
			}
			if idUsable(id) {
				ids[strings.ToLower(name)] = id
			}
		}
		pending = ""
	}
	if !changed {
		tfs, err := readWorldFile(path)
		return tfs, ids, err
	}
	// gtfparser has no /addworld command: it reads the same worlds as /test addworld() lines
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".read-*")
	if err != nil {
		return nil, nil, err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.WriteString(strings.Join(lines, "\n"))
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return nil, nil, werr
	}
	_ = os.Chmod(tmp.Name(), 0o600)
	tfs, err := readWorldFile(tmp.Name())
	return tfs, ids, err
}

// stampWorldIDs writes the id of each world (by lower-cased name) into the world file as a marker
// line before the world's line, replacing a marker already there, and leaves every other line as
// it is. Nothing is written when every world already carries its id.
func stampWorldIDs(path string, ids map[string]string) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	trail := strings.HasSuffix(text, "\n")
	var out []string
	changed := false
	for _, l := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		name := LineWorld(l)
		id := ids[strings.ToLower(name)]
		if name == "" || !idUsable(id) {
			out = append(out, l)
			continue
		}
		if n := len(out); n > 0 && markerID(out[n-1]) != "" {
			if markerID(out[n-1]) != id {
				out[n-1], changed = marker(id), true
			}
		} else if _, inline, ok := parseAddworldCommand(l); ok && inline == id {
			// the line carries it
		} else {
			out = append(out, marker(id))
			changed = true
		}
		out = append(out, l)
	}
	if !changed {
		return nil
	}
	s := strings.Join(out, "\n")
	if trail {
		s += "\n"
	}
	return atomicWrite(path, []byte(s))
}
