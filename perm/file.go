// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const dateFormat = "2006-01-02"

// WriteTF writes remembered grants as wpmu's ~/.wpmu/grants.tf: one /grant line each,
//
//	/grant [-w world] [-s date] subject key capability
//
// as 06 shows (`/grant -w nexus nexus-ui ed25519:4Qm...b8 net:maps.nexus.example`).
func WriteTF(w io.Writer, gs []Grant) error {
	bw := bufio.NewWriter(w)
	fmt.Fprintln(bw, "; WaypointMU grants, written by wpmu; editable. One /grant per line.")
	for _, g := range gs {
		line := "/grant"
		if g.World != "" {
			line += " -w " + tfWord(g.World)
		}
		if !g.Since.IsZero() {
			line += " -s " + g.Since.UTC().Format(dateFormat)
		}
		line += " " + tfWord(g.Subject) + " " + tfWord(g.Key) + " " + tfWord(string(g.Cap))
		fmt.Fprintln(bw, line)
	}
	return bw.Flush()
}

// ReadTF reads /grant lines; blank lines and ';' comments are skipped.
func ReadTF(r io.Reader) ([]Grant, error) {
	var out []Grant
	sc := bufio.NewScanner(r)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		f, err := tfWords(line)
		if err != nil {
			return nil, fmt.Errorf("perm: grants line %d: %v", n, err)
		}
		if f[0] != "/grant" {
			return nil, fmt.Errorf("perm: grants line %d: not a /grant line", n)
		}
		f = f[1:]
		var g Grant
		for len(f) >= 2 && strings.HasPrefix(f[0], "-") {
			switch f[0] {
			case "-w":
				g.World = f[1]
			case "-s":
				t, err := time.Parse(dateFormat, f[1])
				if err != nil {
					return nil, fmt.Errorf("perm: grants line %d: %v", n, err)
				}
				g.Since = t
			default:
				return nil, fmt.Errorf("perm: grants line %d: unknown option %s", n, f[0])
			}
			f = f[2:]
		}
		if len(f) != 3 {
			return nil, fmt.Errorf("perm: grants line %d: want subject, key and capability", n)
		}
		g.Subject, g.Key, g.Cap, g.Remember = f[0], f[1], Capability(f[2]), true
		out = append(out, g)
	}
	return out, sc.Err()
}

// tfWord quotes a field that would not read back as one word (a world called "My Game", a
// package with no signer or hash).
func tfWord(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\r\n\"\\") {
		return strconv.Quote(s)
	}
	return s
}

// tfWords splits a line into words, reading what tfWord quoted.
func tfWords(line string) ([]string, error) {
	var out []string
	for line = strings.TrimSpace(line); line != ""; line = strings.TrimSpace(line) {
		if line[0] == '"' {
			q, err := strconv.QuotedPrefix(line)
			if err != nil {
				return nil, err
			}
			w, err := strconv.Unquote(q)
			if err != nil {
				return nil, err
			}
			out, line = append(out, w), line[len(q):]
			continue
		}
		i := strings.IndexAny(line, " \t")
		if i < 0 {
			i = len(line)
		}
		out, line = append(out, line[:i]), line[i:]
	}
	return out, nil
}

type jsonFile struct {
	Version int         `json:"version"`
	Grants  []jsonGrant `json:"grants"`
}

type jsonGrant struct {
	World   string `json:"world,omitempty"`
	Subject string `json:"subject"`
	Key     string `json:"key"`
	Perm    string `json:"perm"`
	Since   string `json:"since,omitempty"`
}

// WriteJSON writes the WaypointMU Client's permissions.json.
func WriteJSON(w io.Writer, gs []Grant) error {
	f := jsonFile{Version: 1, Grants: []jsonGrant{}}
	for _, g := range gs {
		j := jsonGrant{World: g.World, Subject: g.Subject, Key: g.Key, Perm: string(g.Cap)}
		if !g.Since.IsZero() {
			j.Since = g.Since.UTC().Format(dateFormat)
		}
		f.Grants = append(f.Grants, j)
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", " ")
	return enc.Encode(f)
}

// ReadJSON reads permissions.json.
func ReadJSON(r io.Reader) ([]Grant, error) {
	var f jsonFile
	if err := json.NewDecoder(r).Decode(&f); err != nil {
		return nil, err
	}
	if f.Version != 1 {
		return nil, fmt.Errorf("perm: permissions.json version %d not supported", f.Version)
	}
	var out []Grant
	for _, j := range f.Grants {
		g := Grant{World: j.World, Subject: j.Subject, Key: j.Key, Cap: Capability(j.Perm), Remember: true}
		if j.Since != "" {
			t, err := time.Parse(dateFormat, j.Since)
			if err != nil {
				return nil, err
			}
			g.Since = t
		}
		out = append(out, g)
	}
	return out, nil
}
