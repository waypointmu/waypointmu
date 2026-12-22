// SPDX-License-Identifier: GPL-3.0-or-later

package config

// worldfile.go: the world list both clients share, ~/.wpmu/worlds.tf.
//
// It is TinyFugue: one "/test addworld(...)" line per world, exactly what TF's /saveworld writes,
// so wpmu loads it with its own interpreter and saves it with /saveworld, and a person can edit it
// as they always edited a TF world file. It holds what TinyFugue knows of a world: name, type,
// host, port, character, TLS and (only when wpmu wrote one there) a password. The WaypointMU
// Client never writes a password into it: its passwords stay in the OS keychain. What only the
// client uses (group, notes, login template, layout, overrides) lives in client.json, keyed by the
// TF world name, so a /saveworld from wpmu loses none of it.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/waypointmu/gtfparser"
)

// WorldFileName is the shared world list in ~/.wpmu.
const WorldFileName = "worlds.tf"

// TFWorldName is the TinyFugue world name of a world's display name: characters TF macros
// cannot quote become "_" (the engine names its worlds the same way).
func TFWorldName(name string) string {
	n := strings.TrimSpace(name)
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '%' || r == '$' || r == '\\' || r == ';' || r == '"' || r == '\'' || r == '`' {
			return '_'
		}
		return r
	}, n)
}

type quietHost struct{}

func (quietHost) Echo(string)              {}
func (quietHost) Send(string, string) bool { return false }

// readWorldFile reads the TF worlds of path (none when it does not exist).
func readWorldFile(path string) ([]gtfparser.WorldInfo, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	in := gtfparser.New(quietHost{}, gtfparser.WithoutEnvironment())
	if err := in.LoadFile(path); err != nil {
		return nil, err
	}
	var out []gtfparser.WorldInfo
	for _, w := range in.Worlds() {
		if w.Temp || strings.EqualFold(w.Name, "default") {
			continue
		}
		out = append(out, w)
	}
	return out, nil
}

// writeWorldFile writes ws as /saveworld does.
// ids are the worlds' ids by name (nil: none written): each goes in front of its world's line.
func writeWorldFile(path string, ws []gtfparser.WorldInfo, ids map[string]string) error {
	in := gtfparser.New(quietHost{}, gtfparser.WithoutEnvironment())
	for _, w := range ws {
		if _, err := in.PutWorld(w); err != nil {
			return err
		}
	}
	var b strings.Builder
	b.WriteString(";;; The worlds of wpmu and the WaypointMU Client (TinyFugue's /saveworld format).\n")
	b.WriteString(";;; The WaypointMU Client keeps its passwords in the OS keychain, never here.\n")
	for _, l := range in.WorldDefinitions() {
		if id := ids[strings.ToLower(LineWorld(l))]; idUsable(id) {
			b.WriteString(marker(id) + "\n")
		}
		b.WriteString(l + "\n")
	}
	return atomicWrite(path, []byte(b.String()))
}

// tfWorld is the shared part of a client world (pw: a password wpmu keeps in the file).
func tfWorld(w World, tfType, pw string) gtfparser.WorldInfo {
	t := gtfparser.WorldInfo{Name: TFWorldName(w.Name), Type: tfType, Host: w.Host, Port: strconv.Itoa(w.Port), SSL: w.TLS, Password: pw}
	if w.Login != nil {
		t.Character = w.Login.CharName
	}
	return t
}

// WorldFileLine is a world as TinyFugue's /saveworld writes it: one "/test addworld(...)" line.
func WorldFileLine(w gtfparser.WorldInfo) (string, error) {
	in := gtfparser.New(quietHost{}, gtfparser.WithoutEnvironment())
	put, err := in.PutWorld(w)
	if err != nil {
		return "", err
	}
	for _, l := range in.WorldDefinitions() {
		if strings.EqualFold(LineWorld(l), put.Name) {
			return l, nil
		}
	}
	return "", fmt.Errorf("config: no /saveworld line for world %s", w.Name)
}

// LineWorld is the name of the world a world file line defines: /test addworld("name", ...) as
// /saveworld writes it, or /addworld [options] name ... as a person types it; "" for any other line.
func LineWorld(l string) string {
	t := strings.TrimSpace(l)
	low := strings.ToLower(t)
	switch {
	case strings.HasPrefix(low, "/test addworld("):
		rest := strings.TrimSpace(t[len("/test addworld("):])
		if !strings.HasPrefix(rest, `"`) {
			return ""
		}
		var b strings.Builder
		for i := 1; i < len(rest); i++ {
			switch rest[i] {
			case '\\':
				if i+1 < len(rest) {
					i++
					b.WriteByte(rest[i])
				}
			case '"':
				return b.String()
			default:
				b.WriteByte(rest[i])
			}
		}
	case strings.HasPrefix(low, "/addworld ") || strings.HasPrefix(low, "/addworld\t"):
		words := strings.Fields(t)[1:]
		for i := 0; i < len(words); i++ {
			w := words[i]
			if w == "--" {
				if i+1 < len(words) {
					return words[i+1]
				}
				return ""
			}
			if !strings.HasPrefix(w, "-") {
				return w
			}
			if w == "-T" || w == "-s" { // the option's argument is the next word
				i++
			}
		}
	}
	return ""
}

// SaveWorldLine writes w into the TinyFugue world file at path in /saveworld's format: the line
// that defines w (or a world named in also: its name before a rename) is replaced by w's line, or
// w's line is appended; every other line of the file (comments, other worlds, other commands)
// stays as it was. The file is created when missing, readable only by its owner.
func SaveWorldLine(path string, w gtfparser.WorldInfo, also ...string) error {
	line, err := WorldFileLine(w)
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real // a linked world file (dotfiles) stays a link: write the file it points to
	}
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("config: %w", err)
	}
	names := append([]string{w.Name}, also...)
	match := func(l string) bool {
		n := LineWorld(l)
		if n == "" {
			return false
		}
		for _, x := range names {
			if x != "" && strings.EqualFold(n, x) {
				return true
			}
		}
		return false
	}
	var out []string
	done := false
	if text := strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"); text != "" {
		for _, l := range strings.Split(text, "\n") {
			if !match(l) {
				out = append(out, l)
				continue
			}
			if !done {
				out = append(out, line)
				done = true
			}
		}
	}
	if !done {
		out = append(out, line)
	}
	return atomicWrite(path, []byte(strings.Join(out, "\n")+"\n"))
}
