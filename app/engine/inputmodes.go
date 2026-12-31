// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/head"
)

// Input modes (wpmu.input.modes): what each package offers per world, the "input-modes" event that
// tells the window, and the send that puts the player's chosen prefix in front of their line.

// InputModesView is the "input-modes" event's data. Command: go back to plain commands now.
type InputModesView struct {
	Session string              `json:"session"`
	Sets    []head.InputModeSet `json:"sets"`
	Command bool                `json:"command,omitempty"`
}

// ModeLine is a submitted input box with a mode chosen: the mode as the window showed it, so that
// nothing is sent with another prefix than the player saw. Name fills "{name}".
type ModeLine struct {
	Package string `json:"package"`
	Mode    string `json:"mode"`
	Prefix  string `json:"prefix"`
	Name    string `json:"name"`
}

func (e *Engine) modeSets(world string) []head.InputModeSet {
	out := []head.InputModeSet{}
	for _, owner := range slices.Sorted(maps.Keys(e.inputModes[world])) {
		if s := e.inputModes[world][owner]; len(s.Modes) > 0 {
			out = append(out, *s)
		}
	}
	return out
}

func (e *Engine) modesChanged(world string, command bool) {
	win := e.attWin(world)
	v := InputModesView{Session: win, Sets: e.modeSets(world), Command: command}
	if command {
		e.emitOnce(win, "input-modes", v)
		return
	}
	e.emitEvent(win, "input-modes:"+win, "input-modes", v)
}

func (e *Engine) modeSet(world, owner string) *head.InputModeSet {
	if e.inputModes == nil {
		e.inputModes = map[string]map[string]*head.InputModeSet{}
	}
	if e.inputModes[world] == nil {
		e.inputModes[world] = map[string]*head.InputModeSet{}
	}
	s := e.inputModes[world][owner]
	if s == nil {
		s = &head.InputModeSet{Package: owner, Modes: []head.InputMode{}}
		e.inputModes[world][owner] = s
	}
	return s
}

func (t engineInput) SetModes(world, owner string, modes []head.InputMode) {
	if len(modes) == 0 {
		if t.e.inputModes[world][owner] == nil {
			return
		}
		delete(t.e.inputModes[world], owner)
	} else {
		t.e.modeSet(world, owner).Modes = modes
	}
	t.e.modesChanged(world, false)
}

func (t engineInput) SetPlaceholder(world, owner, text string) {
	t.e.modeSet(world, owner).Placeholder = text
	t.e.modesChanged(world, false)
}

func (t engineInput) SelectCommandMode(world, _ string) { t.e.modesChanged(world, true) }

// InputModes are the modes of the world a window session shows (also the "input-modes" event).
func (e *Engine) InputModes(session string) []head.InputModeSet {
	out := []head.InputModeSet{}
	_ = e.Do(func() { out = e.modeSets(e.attKey(session)) })
	return out
}

var errModeGone = errors.New("that input mode changed or is gone: nothing was sent")

// modePrefix is the text in front of the line, checked against what the package offers now.
func (e *Engine) modePrefix(world string, m ModeLine) (string, error) {
	s := e.inputModes[world][m.Package]
	if s == nil || !slices.ContainsFunc(s.Modes, func(x head.InputMode) bool { return x.ID == m.Mode && x.Prefix == m.Prefix }) {
		return "", errModeGone
	}
	if !strings.Contains(m.Prefix, "{name}") {
		return m.Prefix, nil
	}
	bad := func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("_'-", r)
	}
	if m.Name == "" || len(m.Name) > 32 || strings.ContainsFunc(m.Name, bad) {
		return "", errors.New("this mode needs one name (letters, digits, - _ '): nothing was sent")
	}
	return strings.Replace(m.Prefix, "{name}", m.Name, 1), nil
}

// SendInMode sends what the player submitted while a mode was chosen. A line starting "/" or an
// empty one runs as typed; "\" runs the rest as typed; every other line goes to the game with the
// prefix in front, not read as a command, an alias or a macro, and unseen by any package.
func (e *Engine) SendInMode(session, text string, m ModeLine, byPlayer bool) (err error) {
	if derr := e.Do(func() {
		world := e.attKey(session)
		var prefix string
		if prefix, err = e.modePrefix(world, m); err != nil {
			return
		}
		aw, s := e.att.worlds[world], e.sessions[session]
		if s != nil && s.remoteEcho {
			err = errors.New("the game is asking for a password: nothing was sent")
			return
		}
		for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
			plain, escaped := strings.CutPrefix(l, `\`)
			switch {
			case escaped, strings.HasPrefix(l, "/"), strings.TrimSpace(l) == "":
				if aw != nil {
					e.attachedTyped(session, plain, byPlayer)
				} else {
					e.typed(session, plain, byPlayer)
				}
				continue
			}
			line := prefix + l
			switch {
			case aw != nil && aw.link != nil && aw.open:
				err = aw.link.SendTyped(aw.key, line)
			case aw == nil && s != nil && s.open():
				if err = s.sendLine(line); err == nil && e.echoesInput(s) {
					e.typedIn(session, func() { e.echo(line) })
				}
			default:
				err = errors.New("not connected")
			}
			if err != nil {
				return
			}
		}
	}); derr != nil {
		return derr
	}
	return err
}

// echoesInput is the world's Local echo setting, else TF's %kecho.
func (e *Engine) echoesInput(s *session) bool {
	switch s.localEcho {
	case "on":
		return true
	case "off":
		return false
	}
	v := e.in.Var("kecho")
	return v == "1" || v == "on"
}

// EchoesTyped is %kecho (the Local echo preference, /kecho), read off the loop: whether this
// client shows the lines a relay echoes back (internal/attach).
func (e *Engine) EchoesTyped() bool { return e.kecho.Load() }
