// SPDX-License-Identifier: GPL-3.0-or-later

package world

import (
	"bufio"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/session"
)

// Settings holds the per-world overrides (/worldset), keyed by lower-case world name. They are
// stored as /worldset lines in ~/.wpmu/worldsets.tf (docs/design/06-preferences-security.md,
// "Per-world values"), so TF world files stay stock.
type Settings map[string]*worldSets

type worldSets struct {
	name string // as last written
	vals map[string]string
}

var nameRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// ValidSettingName reports whether n can be a /worldset variable name.
func ValidSettingName(n string) bool { return nameRE.MatchString(n) }

// GameTypeSetting is the per-world game type override (/worldset game_type=cobramush; "" or auto
// detects): session.Detector's world source. worlds.json keeps it as the world's gameType.
const GameTypeSetting = "game_type"

// GroupSetting is the world's group (/worldset group=Trek): the group a world is listed under in a
// World manager, a relay's world book included (docs/design/27). worlds.json keeps it as the
// world's group; in TF it travels as this setting, outside TF's world file format.
const GroupSetting = "group"

// Set sets one override. Script limits are checked with core's parser; other names are free-form
// values the owning feature reads (localEcho, soundMuted, cmcp, devHttp, layout, via, gameType...).
func (b *Book) Set(world, name, value string) error {
	if !validName(world) {
		return fmt.Errorf("%w: world name %q", ErrInvalid, world)
	}
	if !ValidSettingName(name) {
		return fmt.Errorf("%w: setting name %q", ErrInvalid, name)
	}
	if strings.EqualFold(name, GameTypeSetting) && !session.ValidGameType(strings.ToLower(strings.TrimSpace(value))) {
		return fmt.Errorf("%w: unknown game type %q (known: %s)", ErrInvalid, value, session.GameTypeNames())
	}
	if IsScriptLimit(name) {
		var l core.ScriptLimits
		if err := l.Set(name, value); err != nil {
			return err
		}
	}
	k := key(world)
	s := b.sets[k]
	if s == nil {
		s = &worldSets{vals: map[string]string{}}
		b.sets[k] = s
	}
	s.name = world
	if w, ok := b.worlds[k]; ok {
		s.name = w.Name
	}
	s.vals[name] = value
	return nil
}

// Unset removes one override; it reports whether there was one.
func (b *Book) Unset(world, name string) bool {
	k := key(world)
	s := b.sets[k]
	if s == nil {
		return false
	}
	if _, ok := s.vals[name]; !ok {
		return false
	}
	delete(s.vals, name)
	if len(s.vals) == 0 {
		delete(b.sets, k)
	}
	return true
}

// Setting returns one override.
func (b *Book) Setting(world, name string) (string, bool) {
	s := b.sets[key(world)]
	if s == nil {
		return "", false
	}
	v, ok := s.vals[name]
	return v, ok
}

// SettingBool reads an override as a flag ("on", "1", "true", "yes" are true).
func (b *Book) SettingBool(world, name string) (value, set bool) {
	v, ok := b.Setting(world, name)
	if !ok {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "1", "true", "yes":
		return true, true
	}
	return false, true
}

// WorldSettings returns a copy of one world's overrides.
func (b *Book) WorldSettings(world string) map[string]string {
	out := map[string]string{}
	if s := b.sets[key(world)]; s != nil {
		maps.Copy(out, s.vals)
	}
	return out
}

// SettingWorlds returns the names of the worlds with overrides, sorted.
func (b *Book) SettingWorlds() []string {
	var out []string
	for _, s := range b.sets {
		out = append(out, s.name)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// quoteValue writes a value so ParseWorldset reads it back: bare when it has no space, quote or
// backslash, otherwise in double quotes with \" and \\ escaped.
func quoteValue(v string) string {
	if v != "" && !strings.ContainsAny(v, " \t\"\\") {
		return v
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
}

// Line formats one world's overrides as a /worldset command (names sorted). Empty when none.
func (b *Book) Line(world string) string {
	s := b.sets[key(world)]
	if s == nil || len(s.vals) == 0 {
		return ""
	}
	names := make([]string, 0, len(s.vals))
	for n := range s.vals {
		names = append(names, n)
	}
	sort.Strings(names)
	var sb strings.Builder
	sb.WriteString("/worldset " + s.name)
	for _, n := range names {
		sb.WriteString(" " + n + "=" + quoteValue(s.vals[n]))
	}
	return sb.String()
}

// FileHeader starts the worldsets file.
const FileHeader = ";;; wpmu per-world settings, written by /worldset (one line per world).\n;;; TF world files stay stock; these are the fields TF has no slot for.\n"

// SettingsText is the whole worldsets file.
func (b *Book) SettingsText() string {
	var sb strings.Builder
	sb.WriteString(FileHeader)
	for _, w := range b.SettingWorlds() {
		if l := b.Line(w); l != "" {
			sb.WriteString(l + "\n")
		}
	}
	return sb.String()
}

// SaveSettings writes the worldsets file atomically (temp file, then rename).
func (b *Book) SaveSettings(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".worldsets-*")
	if err != nil {
		return err
	}
	if _, err := tmp.WriteString(b.SettingsText()); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// LoadSettings reads a worldsets file without a TF interpreter (the WaypointMU Client's path; wpmu
// /loads the same file through TF so it runs as commands). Lines that are not /worldset commands are
// ignored; a bad pair is reported and the rest of the file still loads.
func (b *Book) LoadSettings(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var bad []string
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		rest, ok := strings.CutPrefix(line, "/worldset ")
		if !ok {
			continue
		}
		a, err := ParseWorldset(rest)
		if err == nil && (a.Remove || a.World == "" || len(a.Pairs) == 0) {
			err = fmt.Errorf("not a set command")
		}
		if err != nil {
			bad = append(bad, fmt.Sprintf("line %d: %v", n, err))
			continue
		}
		for _, p := range a.Pairs {
			if err := b.Set(a.World, p[0], p[1]); err != nil {
				bad = append(bad, fmt.Sprintf("line %d: %v", n, err))
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if len(bad) > 0 {
		return fmt.Errorf("%s: %s", path, strings.Join(bad, "; "))
	}
	return nil
}

// WorldsetArgs is a parsed /worldset command line (without the command name).
type WorldsetArgs struct {
	Remove bool        // -r: remove the named variables
	World  string      // "" lists every world
	Pairs  [][2]string // name=value pairs (set)
	Names  []string    // with -r, the names to remove; without pairs, nothing (list the world)
}

// ParseWorldset parses "[-r] [world [name=value ...]]" or "-r world name ...". Values may be
// double-quoted with \" and \\ escapes.
func ParseWorldset(args string) (WorldsetArgs, error) {
	var a WorldsetArgs
	toks, err := splitArgs(args)
	if err != nil {
		return a, err
	}
	if len(toks) > 0 && toks[0] == "-r" {
		a.Remove = true
		toks = toks[1:]
		if len(toks) < 2 {
			return a, fmt.Errorf("usage: /worldset -r <world> <var> ...")
		}
	}
	if len(toks) == 0 {
		return a, nil
	}
	a.World = toks[0]
	for _, t := range toks[1:] {
		if a.Remove {
			if !ValidSettingName(t) {
				return a, fmt.Errorf("bad variable name %q", t)
			}
			a.Names = append(a.Names, t)
			continue
		}
		n, v, ok := strings.Cut(t, "=")
		if !ok || !ValidSettingName(n) {
			return a, fmt.Errorf("expected <var>=<value>, got %q", t)
		}
		a.Pairs = append(a.Pairs, [2]string{n, v})
	}
	return a, nil
}

// splitArgs splits on blanks; a double quote starts a quoted part (inside a token, so name="a b" is
// one token whose value is a b).
func splitArgs(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	in, have := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case in && c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
		case c == '"':
			in = !in
			have = true
		case !in && (c == ' ' || c == '\t'):
			if have {
				out = append(out, cur.String())
				cur.Reset()
				have = false
			}
		default:
			cur.WriteByte(c)
			have = true
		}
	}
	if in {
		return nil, fmt.Errorf("unterminated quote")
	}
	if have {
		out = append(out, cur.String())
	}
	return out, nil
}

// Describe formats one value for listings.
func Describe(name, value string) string { return name + "=" + quoteValue(value) }
