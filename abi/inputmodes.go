// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/head"
)

// wpmu.input.modes, setMode and placeholder: a package decorates the input line without reading or
// rewriting it. Permission input:modes, a world package in its own world.

const (
	maxInputModes  = 8
	maxModePrefix  = 32
	maxModeLabel   = 10
	maxPlaceholder = 60
	modeName       = "{name}"
)

var modeID = regexp.MustCompile(`^[a-z0-9_-]{1,16}$`)

// printable reports whether s is at most max printable characters on one line.
func printable(s string, max int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= max &&
		!strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// ParseInputModes checks a package's list of modes. CMD is the client's own and cannot be named.
func ParseInputModes(v any) ([]head.InputMode, error) {
	list, ok := v.([]any)
	if !ok {
		if m, empty := v.(map[string]any); v == nil || empty && len(m) == 0 {
			return nil, nil
		}
		return nil, errors.New("input.modes: a list of {id, label, prefix} expected")
	}
	if len(list) > maxInputModes {
		return nil, fmt.Errorf("input.modes: at most %d modes", maxInputModes)
	}
	out, seen := []head.InputMode{}, map[string]bool{}
	for _, x := range list {
		m, ok := x.(map[string]any)
		if !ok {
			return nil, errors.New("input.modes: each mode is {id, label, prefix}")
		}
		id, _ := m["id"].(string)
		label, _ := m["label"].(string)
		prefix, _ := m["prefix"].(string)
		switch {
		case !modeID.MatchString(id) || id == "cmd" || seen[id]:
			return nil, fmt.Errorf("input.modes: %q is not a usable mode id (cmd is the client's own)", id)
		case strings.TrimSpace(label) == "" || !printable(label, maxModeLabel) || strings.EqualFold(strings.TrimSpace(label), "cmd"):
			return nil, fmt.Errorf("input.modes: %q: a label of 1 to %d characters, not CMD", id, maxModeLabel)
		case strings.TrimSpace(prefix) == "" || !printable(prefix, maxModePrefix) || strings.ContainsAny(prefix, ";%$"):
			return nil, fmt.Errorf("input.modes: %q: a prefix of 1 to %d printable characters without ; %% $", id, maxModePrefix)
		case strings.ContainsAny(strings.Replace(prefix, modeName, "", 1), "{}"):
			return nil, fmt.Errorf("input.modes: %q: the only placeholder is one %s", id, modeName)
		}
		seen[id] = true
		out = append(out, head.InputMode{ID: id, Label: label, Prefix: prefix})
	}
	return out, nil
}

// inputModesFor is the client's modes and the calling package's name, once it may use them.
func inputModesFor(c Ctx) (head.InputModes, string, error) {
	im, ok := c.Hosts().Input.(head.InputModes)
	if !ok {
		return nil, "", errors.New("input modes are not available in this client")
	}
	if c.ClientLevel() || c.World() == "" || c.Owner() == "" {
		return nil, "", WrapPermission("input modes are for a world's package, in its own world")
	}
	if err := c.Ask("input:modes"); err != nil {
		return nil, "", err
	}
	world, owner := c.World(), c.Owner()
	if st := c.State(); st["input.modes"] == nil {
		st["input.modes"] = true
		c.OnClose(func() { im.SetModes(world, owner, nil) }) // stopped or crashed: the line is plain again
	}
	return im, owner, nil
}

func init() {
	Register(
		&Entry{Path: "input.modes", Kind: Sync, Params: []Param{{Name: "modes", Type: "array", Doc: "The modes, [{id, label, prefix}]; an empty list removes them."}}, Result: "boolean", Needs: []string{"input:modes"}, Effects: true,
			PermDoc: "input:modes",
			Doc:     "Offers modes on the input line: [{id, label, prefix}]. The player picks one and the client puts its prefix in front of what they send; the package never sees the line. CMD is the client's own and always first. A prefix is literal text of at most 32 characters; {name} in it is one word the player gives. An empty list removes them.",
			Handler: func(c Ctx, a Args) (any, error) {
				var v any
				if a.Has(0) {
					v = a[0]
				}
				modes, err := ParseInputModes(v)
				if err != nil {
					return nil, err
				}
				im, owner, err := inputModesFor(c)
				if err != nil {
					return nil, err
				}
				im.SetModes(c.World(), owner, modes)
				return true, nil
			}},
		&Entry{Path: "input.setMode", Kind: Sync, Params: []Param{{Name: "id", Type: "string"}}, Result: "boolean", Needs: []string{"input:modes"}, Effects: true,
			PermDoc: "input:modes",
			Doc:     "Puts the input line back to plain commands: the only id accepted is \"cmd\". Only the player enters any other mode.",
			Handler: func(c Ctx, a Args) (any, error) {
				if a.Str(0) != "cmd" {
					return nil, errors.New(`input.setMode: only "cmd"; the player chooses the others`)
				}
				im, owner, err := inputModesFor(c)
				if err != nil {
					return nil, err
				}
				im.SelectCommandMode(c.World(), owner)
				return true, nil
			}},
		&Entry{Path: "input.placeholder", Kind: Sync, Params: []Param{{Name: "text", Type: "string"}}, Result: "boolean", Needs: []string{"input:modes"}, Effects: true,
			PermDoc: "input:modes",
			Doc:     "Sets the hint the empty input line shows with this package's modes (at most 60 characters).",
			Handler: func(c Ctx, a Args) (any, error) {
				if !printable(a.Str(0), maxPlaceholder) {
					return nil, fmt.Errorf("input.placeholder: at most %d printable characters", maxPlaceholder)
				}
				im, owner, err := inputModesFor(c)
				if err != nil {
					return nil, err
				}
				im.SetPlaceholder(c.World(), owner, a.Str(0))
				return true, nil
			}},
	)
}
