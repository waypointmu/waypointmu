// SPDX-License-Identifier: GPL-3.0-or-later

// Package themes is the client colour themes: the standard ones, which ship as JSON in
// standard/<id>.json, and the player's own, which are JSON files in the themes folder of the data
// folder (~/.wpmu/themes on a normal install). docs/guide/themes.md describes the format.
package themes

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Chrome is the colours of the window around the game text.
type Chrome struct {
	Panel      string `json:"panel"`
	PanelAlt   string `json:"panelAlt"`
	Border     string `json:"border"`
	Text       string `json:"text"`
	TextDim    string `json:"textDim"`
	Accent     string `json:"accent"`
	AccentText string `json:"accentText"`
	Danger     string `json:"danger"`
	Warn       string `json:"warn"`
	OK         string `json:"ok"`
	// Optional. The clients derive these from the colours above when a theme leaves them out.
	Shadow       string `json:"shadow,omitempty"`
	Scrim        string `json:"scrim,omitempty"`
	DangerText   string `json:"dangerText,omitempty"`
	Edit         string `json:"edit,omitempty"`
	EditText     string `json:"editText,omitempty"`
	Tertiary     string `json:"tertiary,omitempty"`
	Quaternary   string `json:"quaternary,omitempty"`
	HeaderAccent string `json:"headerAccent,omitempty"`
	RowSurface   string `json:"rowSurface,omitempty"`
}

// Theme is one theme. Every colour is "#rgb" or "#rrggbb".
type Theme struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"` // dark or light
	FG        string   `json:"fg"`
	BG        string   `json:"bg"`
	Cursor    string   `json:"cursor"`
	Selection string   `json:"selection"`
	Link      string   `json:"link"`
	ANSI      []string `json:"ansi"` // exactly 16
	Chrome    Chrome   `json:"chrome"`
	// Schema v2, all optional (standard/README.md). Passed to the clients as written; they use the
	// values they understand.
	Shape   json.RawMessage `json:"shape,omitempty"`
	Widgets json.RawMessage `json:"widgets,omitempty"`
	Layout  json.RawMessage `json:"layout,omitempty"`
	// Effects are the see-through and glow effects, all optional; the player can turn them off.
	Effects *Effects `json:"effects,omitempty"`
}

// Effects is the glass look of a theme. It is data only: bounded numbers, a parsed colour and a switch.
type Effects struct {
	// Blur is the blur behind see-through surfaces in pixels, 0 to 40.
	Blur *float64 `json:"blur,omitempty"`
	// CardOpacity is how solid panels, cards and floating windows are, 0 to 1 (clients keep enough to read the text).
	CardOpacity *float64 `json:"cardOpacity,omitempty"`
	// BorderOpacity is how solid their borders are, 0 to 1.
	BorderOpacity *float64 `json:"borderOpacity,omitempty"`
	// ShadowIntensity is the strength of the shadow under them, 0 to 1.
	ShadowIntensity *float64 `json:"shadowIntensity,omitempty"`
	// Radius is the corner radius in pixels, 0 to 32 (shape.radius wins).
	Radius *float64 `json:"radius,omitempty"`
	// GlowColor is the colour of a soft glow around them.
	GlowColor string `json:"glowColor,omitempty"`
	// FrostedHeader makes title bars and the header see-through and blurred too.
	FrostedHeader bool `json:"frostedHeader,omitempty"`
}

// check clamps the numbers to their bounds and checks the colour.
func (e *Effects) check() error {
	for _, f := range []struct {
		v   *float64
		max float64
	}{{e.Blur, 40}, {e.CardOpacity, 1}, {e.BorderOpacity, 1}, {e.ShadowIntensity, 1}, {e.Radius, 32}} {
		if f.v != nil {
			*f.v = min(f.max, max(0, *f.v))
		}
	}
	if e.GlowColor != "" {
		if !hexRe.MatchString(e.GlowColor) {
			return errors.New("theme: effects.glowColor must be a #rgb or #rrggbb colour")
		}
		e.GlowColor = strings.ToLower(e.GlowColor)
	}
	return nil
}

// MaxFileSize is the largest theme file that is read.
const MaxFileSize = 256 << 10

// maxFiles bounds how many entries of a themes folder are looked at.
const maxFiles = 512

// DefaultID is the theme used when a saved id names nothing.
const DefaultID = "waypointmu"

// standardIDs is the order the standard themes are listed in.
var standardIDs = []string{"waypointmu", "dark", "light", "high-contrast", "dungeon", "sci-fi", "parchment", "cyberpunk", "deep-sea", "forest", "vampire"}

//go:embed standard/*.json
var standardFS embed.FS

var (
	hexRe  = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
	idChar = regexp.MustCompile(`[^a-z0-9_-]`)
)

// Parse reads and validates one theme. The id is lower-cased and anything but a-z, 0-9, _ and -
// becomes -; colours are lower-cased. Unknown fields are ignored.
func Parse(data []byte) (Theme, error) {
	var t Theme
	if len(data) > MaxFileSize {
		return t, fmt.Errorf("theme: larger than %d KB", MaxFileSize>>10)
	}
	if err := json.Unmarshal(data, &t); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) && te.Field != "" {
			return t, fmt.Errorf("theme: %s has the wrong type", te.Field)
		}
		return t, errors.New("theme: not valid JSON")
	}
	if strings.TrimSpace(t.ID) == "" {
		return t, errors.New("theme: id must be a non-empty string")
	}
	t.ID = idChar.ReplaceAllString(strings.ToLower(t.ID), "-")
	if strings.TrimSpace(t.Name) == "" {
		return t, errors.New("theme: name must be a non-empty string")
	}
	if t.Kind != "dark" && t.Kind != "light" {
		return t, errors.New(`theme: kind must be "dark" or "light"`)
	}
	if len(t.ANSI) != 16 {
		return t, errors.New("theme: ansi must be an array of 16 colours")
	}
	type field struct {
		path string
		v    *string
	}
	c := &t.Chrome
	fields := []field{
		{"fg", &t.FG}, {"bg", &t.BG}, {"cursor", &t.Cursor}, {"selection", &t.Selection}, {"link", &t.Link},
		{"chrome.panel", &c.Panel}, {"chrome.panelAlt", &c.PanelAlt}, {"chrome.border", &c.Border},
		{"chrome.text", &c.Text}, {"chrome.textDim", &c.TextDim}, {"chrome.accent", &c.Accent},
		{"chrome.accentText", &c.AccentText}, {"chrome.danger", &c.Danger}, {"chrome.warn", &c.Warn}, {"chrome.ok", &c.OK},
	}
	for i := range t.ANSI {
		fields = append(fields, field{fmt.Sprintf("ansi[%d]", i), &t.ANSI[i]})
	}
	for _, f := range fields {
		if !hexRe.MatchString(*f.v) {
			return t, fmt.Errorf("theme: %s must be a #rgb or #rrggbb colour", f.path)
		}
		*f.v = strings.ToLower(*f.v)
	}
	for _, f := range []struct {
		path string
		v    json.RawMessage
	}{{"shape", t.Shape}, {"widgets", t.Widgets}, {"layout", t.Layout}} {
		var o map[string]any
		if len(f.v) > 0 && json.Unmarshal(f.v, &o) != nil {
			return t, fmt.Errorf("theme: %s must be an object", f.path)
		}
	}
	if t.Effects != nil {
		if err := t.Effects.check(); err != nil {
			return t, err
		}
	}
	for _, f := range []field{
		{"chrome.shadow", &c.Shadow}, {"chrome.scrim", &c.Scrim}, {"chrome.dangerText", &c.DangerText},
		{"chrome.edit", &c.Edit}, {"chrome.editText", &c.EditText}, {"chrome.tertiary", &c.Tertiary},
		{"chrome.quaternary", &c.Quaternary}, {"chrome.headerAccent", &c.HeaderAccent}, {"chrome.rowSurface", &c.RowSurface},
	} {
		if *f.v == "" {
			continue
		}
		if !hexRe.MatchString(*f.v) {
			return t, fmt.Errorf("theme: %s must be a #rgb or #rrggbb colour", f.path)
		}
		*f.v = strings.ToLower(*f.v)
	}
	return t, nil
}

// Standard returns the themes that ship with WaypointMU, in list order.
func Standard() []Theme {
	out := make([]Theme, 0, len(standardIDs))
	for _, id := range standardIDs {
		b, err := standardFS.ReadFile("standard/" + id + ".json")
		if err != nil {
			panic(err)
		}
		t, err := Parse(b)
		if err != nil {
			panic(id + ": " + err.Error())
		}
		out = append(out, t)
	}
	return out
}

// Dir is the themes folder inside a wpmu data folder.
func Dir(dataDir string) string { return filepath.Join(dataDir, "themes") }

// Entry is a theme that can be chosen, and where it came from.
type Entry struct {
	Theme
	// File is the file it was read from, relative to the themes folder; empty for a standard theme.
	File string `json:"file,omitempty"`
}

// Problem is a file in the themes folder that was skipped.
type Problem struct {
	File  string `json:"file"`
	Error string `json:"error"`
}

// Set is what Load found.
type Set struct {
	Themes   []Entry   `json:"themes"`
	Problems []Problem `json:"problems"`
}

// Find returns the theme with that id.
func (s Set) Find(id string) (Theme, bool) {
	for _, e := range s.Themes {
		if e.ID == id {
			return e.Theme, true
		}
	}
	return Theme{}, false
}

// Load returns the standard themes plus every valid theme in dir: "<name>.json", or
// "<name>/theme.json" in a sub-folder of its own. A file whose id is a standard one replaces that
// theme in the list; of two files with the same id the first by file name is used. Files that
// cannot be used are reported in Problems. Links that lead outside dir are not followed. An empty
// or missing dir gives the standard themes.
func Load(dir string) Set {
	set := Set{Problems: []Problem{}}
	for _, t := range Standard() {
		set.Themes = append(set.Themes, Entry{Theme: t})
	}
	if dir == "" {
		return set
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			set.Problems = append(set.Problems, Problem{File: dir, Error: err.Error()})
		}
		return set
	}
	defer root.Close()
	d, err := root.Open(".")
	if err != nil {
		set.Problems = append(set.Problems, Problem{File: dir, Error: err.Error()})
		return set
	}
	ents, err := d.ReadDir(maxFiles)
	d.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		set.Problems = append(set.Problems, Problem{File: dir, Error: err.Error()})
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
	from := map[string]string{} // id -> the file it came from
	for _, e := range ents {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		rel, sub := name, false
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := root.Stat(name); err == nil {
				isDir = st.IsDir()
			}
		}
		switch {
		case isDir:
			rel, sub = filepath.Join(name, "theme.json"), true
		case !strings.HasSuffix(name, ".json"):
			continue
		}
		b, err := read(root, rel)
		if sub && errors.Is(err, os.ErrNotExist) {
			continue // a folder without a theme.json is not a theme
		}
		file := filepath.ToSlash(rel)
		if err != nil {
			set.Problems = append(set.Problems, Problem{file, err.Error()})
			continue
		}
		t, err := Parse(b)
		if err != nil {
			set.Problems = append(set.Problems, Problem{file, err.Error()})
			continue
		}
		if prev, ok := from[t.ID]; ok {
			set.Problems = append(set.Problems, Problem{file, fmt.Sprintf("theme: id %q is already used by %s", t.ID, prev)})
			continue
		}
		from[t.ID] = file
		replaced := false
		for i := range set.Themes {
			if set.Themes[i].ID == t.ID {
				set.Themes[i], replaced = Entry{t, file}, true
				break
			}
		}
		if !replaced {
			set.Themes = append(set.Themes, Entry{t, file})
		}
	}
	return set
}

func read(root *os.Root, rel string) ([]byte, error) {
	st, err := root.Stat(rel)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("theme: not a regular file")
	}
	if st.Size() > MaxFileSize {
		return nil, fmt.Errorf("theme: larger than %d KB", MaxFileSize>>10)
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err == nil && len(b) > MaxFileSize {
		return nil, fmt.Errorf("theme: larger than %d KB", MaxFileSize>>10)
	}
	return b, err
}
