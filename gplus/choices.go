// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// The player's choices file, <world>.gndata.json (section 3.2.23; <host:port>.gndata.json for a
// quick connection). It holds only the player's choices, is written whole to a temporary file and renamed, and everything this client does
// not understand is kept as it was. Only the player's calls write it; no package can.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ChoicesSuffix ends a choices file's name.
const ChoicesSuffix = ".gndata.json"

const maxChoices = 4 << 20

// anyPlace keys the arrangement of a player who is in no place.
const anyPlace = "*"

// ChoicesPath is the file of a world in the client's data folder ("" in memory). A world name
// that is not safe as a file name is percent-encoded.
func ChoicesPath(dataDir, world string) string {
	if dataDir == "" {
		return ""
	}
	name := world
	if name == "" || strings.HasPrefix(name, ".") || len(name) > 120 || strings.ContainsFunc(name, func(r rune) bool {
		return r < 0x20 || strings.ContainsRune(`/\:*?"<>|%`, r)
	}) {
		name = strings.ReplaceAll(url.QueryEscape(name), "*", "%2A")
		if strings.HasPrefix(name, ".") || name == "" {
			name = "%2E" + strings.TrimPrefix(name, ".")
		}
		if len(name) > 180 {
			name = name[:180]
		}
	}
	return filepath.Join(dataDir, name+ChoicesSuffix)
}

// unnamed is TinyFugue's name for the world of "/connect host port".
var unnamed = regexp.MustCompile(`^\(unnamed\d*\)$`)

// temporary reports a quick connection's throwaway name: TinyFugue's (unnamedN), or the address
// itself.
func temporary(world, origin string) bool {
	return unnamed.MatchString(world) || strings.EqualFold(world, origin)
}

// choicesKey is what a connection's choices are filed under: the world's name, or the game's
// address when the name is a throwaway one.
func choicesKey(world, origin string) string {
	if origin != "" && temporary(world, origin) {
		return origin
	}
	return world
}

// Choices is one world's file in memory.
type Choices struct {
	path string
	doc  map[string]any
}

func fresh(game string) map[string]any {
	return map[string]any{"format": json.Number("1"), "game": game}
}

// OpenChoices reads a world's file. A damaged one is kept aside (the error says where) and a
// fresh one started; the Choices is usable either way.
func OpenChoices(path, game string) (*Choices, error) {
	c := &Choices{path: path, doc: fresh(game)}
	if path == "" {
		return c, nil
	}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		c.path = "" // never overwrite what could not be read
		return c, err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxChoices+1))
	f.Close()
	if err != nil {
		c.path = ""
		return c, err
	}
	if doc, ok := parseChoices(b); ok {
		c.doc = doc
		return c, nil
	}
	for i := 1; i <= 100; i++ {
		aside := fmt.Sprintf("%s.damaged-%d", path, i)
		if _, err := os.Lstat(aside); err == nil {
			continue
		}
		if err := os.Rename(path, aside); err != nil {
			c.path = ""
			return c, err
		}
		return c, fmt.Errorf("%s was damaged; it is kept as %s", path, aside)
	}
	c.path = ""
	return c, fmt.Errorf("%s is damaged", path)
}

// parseChoices reads a whole file's bytes: one JSON object within the size limit.
func parseChoices(b []byte) (map[string]any, bool) {
	var doc map[string]any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if len(b) > maxChoices || d.Decode(&doc) != nil || doc == nil {
		return nil, false
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, false
	}
	return doc, true
}

// newestChoices is the content of the most recently written choices file of a game in dataDir,
// nil when there is none. Files that cannot be read are left alone.
func newestChoices(dataDir, origin string) map[string]any {
	list, err := os.ReadDir(dataDir)
	if err != nil || origin == "" {
		return nil
	}
	var best map[string]any
	var at time.Time
	bestChose := false // a file with only widget keys yields to one with choices
	for _, d := range list {
		if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ChoicesSuffix) {
			continue
		}
		st, err := d.Info()
		if err != nil || st.Size() > maxChoices || bestChose && !st.ModTime().After(at) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dataDir, d.Name()))
		if err != nil {
			continue
		}
		if doc, ok := parseChoices(b); ok && doc["game"] == origin {
			chose := (&Choices{doc: doc}).chose()
			if best == nil || chose && !bestChose || chose == bestChose && st.ModTime().After(at) {
				best, at, bestChose = doc, st.ModTime(), chose
			}
		}
	}
	return best
}

// chose reports whether the player has chosen anything.
func (c *Choices) chose() bool {
	for k := range c.doc {
		if k != "format" && k != "game" && k != keysMember {
			return true
		}
	}
	return false
}

// SetGame records the origin connected to.
func (c *Choices) SetGame(origin string) {
	if origin != "" {
		c.doc["game"] = origin
	}
}

// Save writes the file: a temporary file renamed over the old one.
func (c *Choices) Save() error {
	if c.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(c.doc, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(c.path), ".gndata-*")
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if serr := f.Sync(); err == nil {
		err = serr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), c.path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

func object(m map[string]any, key string) map[string]any {
	o, _ := m[key].(map[string]any)
	return o
}

// ensure returns the object at key, making one; a member of another type is left alone and a
// detached object returned.
func ensure(m map[string]any, key string) map[string]any {
	if o, ok := m[key].(map[string]any); ok {
		return o
	}
	o := map[string]any{}
	m[key] = o
	return o
}

func stringsOf(v any) []string {
	l, _ := v.([]any)
	var out []string
	for _, e := range l {
		if s, ok := e.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func (c *Choices) listed(key, id string) bool { return slices.Contains(stringsOf(c.doc[key]), id) }

// list adds or removes an id of "pinned" or "never_offer".
func (c *Choices) list(key, id string, on bool) {
	l, _ := c.doc[key].([]any)
	l = slices.DeleteFunc(slices.Clone(l), func(e any) bool { return e == id })
	if on {
		l = append(l, id)
	}
	if l == nil {
		l = []any{}
	}
	c.doc[key] = l
}

// placeKeys are the entries that apply to a place, the most exact first.
func placeKeys(p PlaceRef) []string {
	switch {
	case p.Kind == "":
		return []string{anyPlace}
	case p.ID == "":
		return []string{p.Kind}
	}
	return []string{p.Kind + ":" + p.ID, p.Kind}
}

// view is the presentation chosen for a place, else the world's.
func (c *Choices) view(keys []string) string {
	for _, k := range keys {
		if v, ok := object(object(c.doc, "places"), k)["view"].(string); ok {
			return v
		}
	}
	v, _ := c.doc["view"].(string)
	return v
}

func (c *Choices) setView(key, view string) {
	if key == anyPlace {
		c.doc["view"] = view
		return
	}
	ensure(ensure(c.doc, "places"), key)["view"] = view
}

// entry is one widget of an arrangement. raw is what the file had, unknown members included.
type entry struct{ raw map[string]any }

func (e entry) str(k string) string { s, _ := e.raw[k].(string); return s }
func (e entry) is(k string) bool    { b, _ := e.raw[k].(bool); return b }
func (e entry) num(k string) float64 {
	var f float64
	switch v := e.raw[k].(type) {
	case json.Number:
		f, _ = v.Float64()
	case float64:
		f = v
	}
	if math.IsNaN(f) || f < 0 || f > 1e6 {
		return 0
	}
	return f
}

func (e entry) put(k string, v any) {
	switch x := v.(type) {
	case string:
		if x == "" {
			delete(e.raw, k)
			return
		}
	case float64:
		if x == 0 {
			delete(e.raw, k)
			return
		}
		v = json.Number(strconv.FormatFloat(x, 'f', -1, 64))
	case bool:
		if !x && k != "titlebar" {
			delete(e.raw, k)
			return
		}
	}
	e.raw[k] = v
}

// arrangement is the widgets of a place for a surface: the exact place's, else the kind's.
// ok is false when the player has arranged neither.
func (c *Choices) arrangement(keys []string, surface string) ([]any, bool) {
	for _, k := range keys {
		a := object(object(object(c.doc, "places"), k), surface)
		if l, ok := a["widgets"].([]any); ok {
			return l, true
		}
	}
	return nil, false
}

func (c *Choices) setArrangement(key, surface string, list []any) {
	if list == nil {
		list = []any{}
	}
	ensure(ensure(ensure(c.doc, "places"), key), surface)["widgets"] = list
}

// find looks for a widget in any place's arrangement, for a pinned widget's looks.
func (c *Choices) find(id, surface string) (map[string]any, bool) {
	places := object(c.doc, "places")
	keys := make([]string, 0, len(places))
	for k := range places {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		l, _ := object(object(places, k), surface)["widgets"].([]any)
		for _, v := range l {
			if m, ok := v.(map[string]any); ok && m["id"] == id {
				return m, true
			}
		}
	}
	return nil, false
}

// reset forgets the arrangement and view of some places for a surface (nil: every place, the
// pinned list and what was not to be offered).
func (c *Choices) reset(keys []string, surface string) {
	places := object(c.doc, "places")
	all := keys == nil
	if all {
		for k := range places {
			keys = append(keys, k)
		}
		delete(c.doc, "pinned")
		delete(c.doc, "never_offer")
		delete(c.doc, "view")
	}
	for _, k := range keys {
		p := object(places, k)
		if p == nil {
			continue
		}
		delete(p, surface)
		delete(p, "view")
		if len(p) == 0 {
			delete(places, k)
		}
	}
}
