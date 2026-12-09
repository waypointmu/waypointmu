// SPDX-License-Identifier: GPL-3.0-or-later

package display

import (
	"strconv"
	"strings"
)

// Env is layer 1: hints from the environment at start (04, section 10).
type Env struct {
	Term, ColorTerm             string
	TermProgram, TermProgramVer string
	Tmux, Screen, SSH, NoColor  bool
	UTF8                        bool
	WPMUColor                   string // WPMU_COLOR, same values as /set color_depth
	ScreenVersion               int    // WPMU_SCREEN_VERSION: what screen answered a probe, kept across a restart
	// TerminfoRGB and TerminfoColors come from the terminfo entry when the caller can read one
	// (RGB or Tc capability; the colors number). Zero values mean unknown.
	TerminfoRGB    bool
	TerminfoColors int
	TTY            bool // stdin and stdout are a terminal
}

// ParseEnv reads the environment through get (os.Getenv in a program, a map in tests).
func ParseEnv(get func(string) string) Env {
	e := Env{
		Term:           get("TERM"),
		ColorTerm:      strings.ToLower(get("COLORTERM")),
		TermProgram:    get("TERM_PROGRAM"),
		TermProgramVer: get("TERM_PROGRAM_VERSION"),
		Tmux:           get("TMUX") != "",
		Screen:         get("STY") != "",
		SSH:            get("SSH_CONNECTION") != "",
		NoColor:        get("NO_COLOR") != "",
		WPMUColor:      get("WPMU_COLOR"),
	}
	if strings.HasPrefix(e.Term, "tmux") {
		e.Tmux = true
	}
	if strings.HasPrefix(e.Term, "screen") && !e.Tmux {
		e.Screen = true
	}
	loc := get("LC_ALL")
	if loc == "" {
		loc = get("LC_CTYPE")
	}
	if loc == "" {
		loc = get("LANG")
	}
	l := strings.ToLower(loc)
	e.UTF8 = strings.Contains(l, "utf-8") || strings.Contains(l, "utf8")
	e.ScreenVersion, _ = strconv.Atoi(get("WPMU_SCREEN_VERSION"))
	return e
}

// Mux is "tmux", "screen" or "none".
func (e Env) Mux() string {
	switch {
	case e.Tmux:
		return "tmux"
	case e.Screen:
		return "screen"
	}
	return "none"
}

// envDepth is the colour depth layer 1 alone gives (rows 3, 4, 6 and 7 of section 5's table).
func (e Env) envDepth() int {
	if e.ColorTerm == "truecolor" || e.ColorTerm == "24bit" || e.TerminfoRGB || strings.HasSuffix(e.Term, "-direct") {
		return Depth24
	}
	if e.TerminfoColors >= 256 || strings.Contains(e.Term, "256") {
		return Depth256
	}
	return Depth16
}

// knownTerm reports facts about a terminal recognised by name (XTVERSION or TERM_PROGRAM).
type knownTerm struct{ osc8, octants, iterm bool }

func lookupTerm(name string) knownTerm {
	n := strings.ToLower(name)
	switch {
	case strings.HasPrefix(n, "kitty"):
		return knownTerm{osc8: true, octants: true}
	case strings.HasPrefix(n, "wezterm"):
		return knownTerm{osc8: true, octants: true, iterm: true}
	case strings.HasPrefix(n, "foot"):
		return knownTerm{osc8: true, octants: true}
	case strings.HasPrefix(n, "iterm"):
		return knownTerm{osc8: true, iterm: true}
	case strings.HasPrefix(n, "ghostty"), strings.HasPrefix(n, "vscode"), strings.HasPrefix(n, "xterm"),
		strings.HasPrefix(n, "konsole"), strings.HasPrefix(n, "gnome"), strings.HasPrefix(n, "vte"),
		strings.HasPrefix(n, "alacritty"), strings.HasPrefix(n, "contour"):
		return knownTerm{osc8: true}
	}
	return knownTerm{}
}
