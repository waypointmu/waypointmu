// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// gametype.go is game-type detection: what kind of game a connection reached (PennMUSH,
// CobraMUSH, Evennia, CircleMUD...), shared by the WaypointMU Client and wpmu. It is a port of
// squatClientDaemon's pkg/engine/gametype.go with the same kinds, families and banner patterns,
// plus MSSP FAMILY, GMCP Cobra.Server, the TF world type as a weak hint, and a confidence value
// so a stronger signal replaces a weaker one (squatClient kept the first). A world's or the
// player's choice (the override) always wins. The Detector is loop-owned and does no I/O: the
// client feeds it lines and protocol messages and sends the probe command it asks for.

// GameKind is one kind of game.
type GameKind struct {
	Type   string // stable id: worlds.json gameType, /worldset game_type
	Family string // module family: "mush" gets the Object Editor and the mushcode tools
	Name   string // for menus
	banner *regexp.Regexp
}

func kind(t, family, name, banner string) GameKind {
	k := GameKind{Type: t, Family: family, Name: name}
	if banner != "" {
		k.banner = regexp.MustCompile(`(?i)` + banner)
	}
	return k
}

// GameKinds are the kinds, in the order banner patterns are tried (the first match wins). The
// list and the patterns are squatClient's; "other" is valid as an override but is not a kind
// (its family is empty, so it gets no modules).
var GameKinds = []GameKind{
	// CobraMUSH comes first: it is derived from PennMUSH and its text may name PennMUSH too.
	kind("cobramush", "mush", "CobraMUSH", `\bcobra\s?mush\b`),
	kind("pennmush", "mush", "PennMUSH", `\bpenn\s?mush\b`),
	kind("tinymux", "mush", "TinyMUX", `\b(tiny\s?mux|mux\s+[23]\.\d)`),
	kind("tinymush", "mush", "TinyMUSH", `\btiny\s?mush\b`),
	kind("rhostmush", "mush", "RhostMUSH", `\brhost\s?(mush|msh)`),
	kind("tinymuse", "mush", "TinyMUSE (MicroMUSE, PernMUSE...)", `\b(tiny\s?muse|micro\s?muse|pern\s?muse|muse\s+(version|\d))`),
	kind("mush", "mush", "Other MU*", ""),
	kind("circlemud", "diku", "CircleMUD / tbaMUD", `\b(circle\s?mud|tba\s?mud)\b`),
	kind("rom", "diku", "ROM / Merc / Envy", `\b(rom\s+2\.\d|merc\s?mud|envy\s?mud|ROM\s+\(?c\)?\s+1993)`),
	kind("smaug", "diku", "SMAUG / SWR", `\b(smaug|star\s?wars\s+reality)\b`),
	kind("diku", "diku", "Other Diku-style", `(\bdiku\s?mud\b|by what name do you wish to be known\?)`),
	kind("lpmud", "lp", "LPmud (MudOS, FluffOS, DGD, LDMud)", `\b(lp\s?mud|mudos|fluffos|ldmud|dgd\s+\d|dworkin'?s generic driver)\b`),
	kind("lambdamoo", "moo", "MOO (LambdaMOO, ToastStunt)", `\b(lambda\s?(moo|core)|toast\s?stunt|stunt\s?moo)\b`),
	kind("evennia", "evennia", "Evennia", `\bevennia\b`),
	kind("muck", "muck", "MUCK (Fuzzball, TinyMUCK)", `\b(fuzzball|tiny\s?muck|tiny\s?mud)\b`),
	kind("coldmud", "cold", "ColdMUD", `\bcold\s?(mud|c)\b`),
	kind("coffeemud", "coffeemud", "CoffeeMUD", `\bcoffee\s?mud\b`),
	kind("ironrealms", "ironrealms", "Iron Realms (Achaea, Aetolia...)", `\biron\s+realms\b`),
	kind("custom", "custom", "Other MUD (not listed)", ""),
}

// GameTypeOther is the override for "something else": valid, no family, no modules.
const GameTypeOther = "other"

// Game type sources, strongest first. world and user are overrides; the rest are detection.
const (
	GameSourceWorld  = "world"  // the world's setting (worlds.json gameType, /worldset game_type)
	GameSourceUser   = "user"   // chosen for this connection (/gametype, the tab's settings)
	GameSourceMSSP   = "mssp"   // MSSP CODEBASE, FAMILY or NAME
	GameSourceGMCP   = "gmcp"   // the game's GNext.Core.Welcome names the server
	GameSourceProbe  = "probe"  // the game's answer to think [version()]
	GameSourceBanner = "banner" // the welcome text
	GameSourceHint   = "hint"   // the TF world type (tiny.mush, lp, diku...): a guess
)

// Confidence of each signal, 0..1. A detection replaces the current one only when it is more
// confident, or as confident and more specific (a kind rather than its family's generic kind).
const (
	confOverride = 1.0
	confCodebase = 0.95 // MSSP CODEBASE names the server software
	confGMCP     = 0.9  // GNext.Core.Welcome {"server": {"name": "CobraMUSH"}}
	confProbe    = 0.9  // version() answered with a name
	confProbeMU  = 0.6  // version() answered, but no name we know: some MU*
	confBanner   = 0.7  // the welcome screen names the software
	confFamily   = 0.6  // MSSP FAMILY: the family, not the server
	confName     = 0.5  // MSSP NAME happens to name the software
	confHint     = 0.3  // TF world type
)

// GameKindOf returns a kind by type.
func GameKindOf(t string) (GameKind, bool) {
	for _, k := range GameKinds {
		if k.Type == t {
			return k, true
		}
	}
	return GameKind{}, false
}

// GameTypeFamily is the type's family ("" for unknown types and "other").
func GameTypeFamily(t string) string {
	k, _ := GameKindOf(t)
	return k.Family
}

// GameTypeName is the type's menu name ("Something else" for other, the type itself when unknown).
func GameTypeName(t string) string {
	if t == GameTypeOther {
		return "Something else"
	}
	if k, ok := GameKindOf(t); ok {
		return k.Name
	}
	return t
}

// ValidGameType accepts "", "auto", "other" and every kind.
func ValidGameType(t string) bool {
	if t == "" || t == "auto" || t == GameTypeOther {
		return true
	}
	_, ok := GameKindOf(t)
	return ok
}

// GameTypeNames lists the valid values for messages: every kind, other and auto.
func GameTypeNames() string {
	n := make([]string, 0, len(GameKinds)+2)
	for _, k := range GameKinds {
		n = append(n, k.Type)
	}
	return strings.Join(append(n, GameTypeOther, "auto"), ", ")
}

// SniffGameType returns the first kind whose banner pattern matches text ("" when none).
func SniffGameType(text string) string {
	for _, k := range GameKinds {
		if k.banner != nil && k.banner.MatchString(text) {
			return k.Type
		}
	}
	return ""
}

// ParseVersionReply reads a game's answer to the version probe: a MU* kind it names, else "mush"
// (any answer to think [version()] means a MU*); "" for no lines.
func ParseVersionReply(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	if t := SniffGameType(strings.Join(lines, " ")); GameTypeFamily(t) == "mush" {
		return t
	}
	return "mush"
}

// msspFamilies maps MSSP FAMILY values (the MSSP specification's list) to a kind.
// PennMUSH reports FAMILY "TinyMUD" (the TinyMUD series), TinyMUX "TinyMUX": a family says the series,
// so "tinymud" is the generic MU* kind and only a server's own name is a specific one.
var msspFamilies = map[string]string{
	"dikumud": "diku", "lpmud": "lpmud", "moo": "lambdamoo", "tinymud": "mush", "evennia": "evennia",
	"coffeemud": "coffeemud", "coldmud": "coldmud", "mush": "mush", "mux": "tinymux", "muck": "muck",
	"tinymux": "tinymux", "tinymush": "tinymush", "pennmush": "pennmush", "cobramush": "cobramush",
	"rhostmush": "rhostmush", "rhost": "rhostmush", "circlemud": "circlemud", "rom": "rom", "merc": "rom",
	"smaug": "smaug", "tinymuse": "tinymuse", "tinymuck": "muck", "fuzzball": "muck",
}

// codebaseWords are bare MSSP CODEBASE values the banner patterns do not match: "MUX", "Rhost", "Penn".
var codebaseWords = map[string]string{
	"mux": "tinymux", "tinymux": "tinymux", "mux2": "tinymux", "rhost": "rhostmush", "penn": "pennmush",
	"cobra": "cobramush", "tinymush": "tinymush",
}

// codebaseKind is the kind an MSSP CODEBASE (or NAME) value names: the banner patterns first, then
// a bare short name ("MUX 2.13", "Rhost").
func codebaseKind(v string) string {
	if t := SniffGameType(v); t != "" {
		return t
	}
	w := strings.ToLower(strings.TrimSpace(v))
	if i := strings.IndexAny(w, " \t/-_0123456789"); i > 0 {
		w = w[:i]
	}
	return codebaseWords[w]
}

// hintTypes maps the TF world type (its part before the first dot, or the dot suffix) to a kind.
var hintTypes = map[string]string{
	"mush": "mush", "mux": "tinymux", "tinymux": "tinymux", "tinymush": "tinymush", "rhostmush": "rhostmush", "penn": "pennmush", "pennmush": "pennmush", "cobra": "cobramush",
	"cobramush": "cobramush", "rhost": "rhostmush", "muck": "muck", "moo": "lambdamoo", "lp": "lpmud",
	"lpp": "lpmud", "diku": "diku", "circle": "circlemud", "evennia": "evennia",
}

// GameType is a connection's game type as scripts and the window see it.
type GameType struct {
	Type       string  `json:"type"`       // "" until something is known
	Family     string  `json:"family"`     // "mush" for the MU* family; "" when unknown or other
	Name       string  `json:"name"`       // menu name
	Source     string  `json:"source"`     // world, user, mssp, gmcp, probe, banner, hint
	Confidence float64 `json:"confidence"` // 0..1; 1 for an override
	Signal     string  `json:"signal"`     // what decided it, for DevTools ("MSSP CODEBASE=PennMUSH 1.8.8")
	// Detected is what detection found, also while an override is in force (the Worlds dialog shows
	// it next to "Detect automatically").
	Detected           string  `json:"detected,omitempty"`
	DetectedSource     string  `json:"detectedSource,omitempty"`
	DetectedConfidence float64 `json:"detectedConfidence,omitempty"`
}

// Fields returns the value as a map (for Lua tables, JS objects, TF's gametype_info).
func (g GameType) Fields() map[string]any {
	return map[string]any{"type": g.Type, "family": g.Family, "name": g.Name, "source": g.Source,
		"confidence": g.Confidence, "signal": g.Signal, "detected": g.Detected,
		"detectedSource": g.DetectedSource, "detectedConfidence": g.DetectedConfidence}
}

type finding struct {
	typ    string
	source string
	conf   float64
	signal string
}

// Detector follows one connection's signals. The zero value is not ready: use NewDetector.
type Detector struct {
	override finding // world or user; typ "" = none
	found    finding // the best detection so far
	lines    int     // lines looked at for a banner
	probes   int     // probes sent
	probeTag string  // the marker the pending probe's answer starts with ("" = none pending)
	huh      int     // lines left in which an unknown-command answer to the probe is hidden
}

// BannerLines is how many lines are looked at for a banner while nothing is known (squatClient's 120).
const BannerLines = 120

// ProbeMaxTries is how many times a connection is probed.
const ProbeMaxTries = 3

// NewDetector starts detection for a connection. worldType is the world's override (worlds.json
// gameType, /worldset game_type: "" or auto detect); tfType is the TF world type (/addworld -T),
// a weak hint.
func NewDetector(worldType, tfType string) *Detector {
	d := &Detector{}
	if worldType != "" && worldType != "auto" && ValidGameType(worldType) {
		d.override = finding{worldType, GameSourceWorld, confOverride, "the world's game type"}
	}
	d.hint(tfType)
	return d
}

func (d *Detector) hint(tfType string) {
	tfType = strings.ToLower(strings.TrimSpace(tfType))
	if tfType == "" {
		return
	}
	parts := strings.Split(tfType, ".")
	for i := len(parts) - 1; i >= 0; i-- { // the most specific part first: tiny.mush is a mush
		if t, ok := hintTypes[parts[i]]; ok {
			d.offer(finding{t, GameSourceHint, confHint, "TF world type " + tfType})
			return
		}
	}
}

// offer keeps f when it beats the current detection; it reports a change.
func (d *Detector) offer(f finding) bool {
	if f.typ == "" {
		return false
	}
	cur := d.found
	if cur.typ != "" {
		fam := GameTypeFamily(f.typ)
		sameFam := fam != "" && fam == GameTypeFamily(cur.typ)
		switch {
		case f.typ == cur.typ:
			if f.conf <= cur.conf {
				return false
			}
		case sameFam && specific(cur.typ) && !specific(f.typ):
			return false // "some MU*" never replaces "PennMUSH"
		case sameFam && specific(f.typ) && !specific(cur.typ):
			// the family's server named: more specific, whatever the confidence
		case f.conf <= cur.conf:
			return false
		}
	}
	d.found = f
	return true
}

// specific reports a kind that names one server (not the family's catch-all).
func specific(t string) bool {
	switch t {
	case "mush", "diku", "custom", "":
		return false
	}
	return true
}

// Result is the effective game type: the override, else the detection.
func (d *Detector) Result() GameType {
	f := d.found
	if d.override.typ != "" {
		f = d.override
	}
	g := GameType{Type: f.typ, Family: GameTypeFamily(f.typ), Source: f.source, Confidence: f.conf, Signal: f.signal,
		Detected: d.found.typ, DetectedSource: d.found.source, DetectedConfidence: d.found.conf}
	if f.typ != "" {
		g.Name = GameTypeName(f.typ)
	}
	return g
}

// Known reports whether anything (override or detection) gives a type.
func (d *Detector) Known() bool { return d.override.typ != "" || d.found.typ != "" }

// SetOverride sets the world's (source world) or the player's (source user) choice; "" or "auto"
// clears it so detection decides. An unknown type is refused. It reports a change.
func (d *Detector) SetOverride(t, source string) (bool, error) {
	t = strings.ToLower(strings.TrimSpace(t))
	if !ValidGameType(t) {
		return false, fmt.Errorf("unknown game type %q (known: %s)", t, GameTypeNames())
	}
	old := d.Result()
	if t == "" || t == "auto" {
		d.override = finding{}
		if d.found.typ == "" || d.found.source == GameSourceHint {
			d.probes = 0 // detection again from the start: a probe may be sent
		}
	} else {
		if source != GameSourceWorld {
			source = GameSourceUser
		}
		d.override = finding{t, source, confOverride, "chosen: " + source}
	}
	return d.Result() != old, nil
}

// Line looks at one line of the game's text (plain, no markup; not a prompt). It reports whether the
// result changed, and whether the line is the probe's answer and should not be shown (gag).
func (d *Detector) Line(text string) (changed, gag bool) {
	if d.probeTag != "" {
		if i := strings.Index(text, d.probeTag); i >= 0 {
			d.probeTag, d.huh = "", 0
			reply := strings.TrimSpace(text[i+len(d.probeTag):])
			t := ParseVersionReply([]string{reply})
			conf := confProbe
			if t == "mush" {
				conf = confProbeMU
			}
			return d.offer(finding{t, GameSourceProbe, conf, "version(): " + reply}), true
		}
		if d.huh > 0 {
			d.huh--
			if unknownCommand.MatchString(text) {
				d.probeTag, d.huh = "", 0 // not a MU*: the game did not know think
				return false, true
			}
		}
	}
	if d.lines >= BannerLines || d.found.conf >= confBanner {
		return false, false
	}
	d.lines++
	if t := SniffGameType(text); t != "" {
		s := strings.TrimSpace(text)
		if len(s) > 80 {
			s = s[:80] + "..."
		}
		return d.offer(finding{t, GameSourceBanner, confBanner, "banner: " + s}), false
	}
	return false, false
}

// unknownCommand is what common servers say to a command they do not have (the probe's think on
// a game that is not a MU*): hidden when it follows a probe.
var unknownCommand = regexp.MustCompile(`(?i)^\s*(huh\?|what\?|unknown command|i don'?t understand|that is not a command|command not found|arglebargle|i beg your pardon)`)

// MSSP looks at one MSSP variable. It reports a change.
func (d *Detector) MSSP(name, value string) bool {
	v := strings.TrimSpace(value)
	if v == "" {
		return false
	}
	switch strings.ToUpper(name) {
	case "CODEBASE":
		return d.offer(finding{codebaseKind(v), GameSourceMSSP, confCodebase, "MSSP CODEBASE=" + v})
	case "FAMILY":
		return d.offer(finding{msspFamilies[strings.ToLower(v)], GameSourceMSSP, confFamily, "MSSP FAMILY=" + v})
	case "NAME":
		return d.offer(finding{SniffGameType(v), GameSourceMSSP, confName, "MSSP NAME=" + v})
	}
	return false
}

// GMCP looks at one GMCP message the game sent (its package name and JSON text). GNext.Core.Welcome
// carries {"server": {"name": "CobraMUSH", "version": ...}}, the game saying what it is. It reports
// a change.
func (d *Detector) GMCP(pkg, raw string) bool {
	if !strings.EqualFold(pkg, "GNext.Core.Welcome") || raw == "" {
		return false
	}
	var m struct {
		Server struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"server"`
	}
	if json.Unmarshal([]byte(raw), &m) != nil || m.Server.Name == "" {
		return false
	}
	return d.offer(finding{codebaseKind(m.Server.Name), GameSourceGMCP, confGMCP,
		strings.TrimSpace("GMCP GNext.Core.Welcome server=" + m.Server.Name + " " + m.Server.Version)})
}

// ProbeDue reports whether a version probe should be sent now: nothing better than a guess is
// known (or only the generic MU*), no override is set, no probe is pending and the tries are not
// used up. Clients ask after the automatic login (and after the player types a connect line),
// a few seconds later, as squatClient did.
func (d *Detector) ProbeDue() bool {
	if d.override.typ != "" || d.probeTag != "" || d.probes >= ProbeMaxTries {
		return false
	}
	return d.found.typ == "" || d.found.conf <= confHint || (d.found.typ == "mush" && d.found.conf < confProbe)
}

// Probe returns the command to send for the version probe and marks it pending. A MU* answers
// with one line that starts with the marker (it is hidden and read); a game that does not know
// think answers with an unknown-command line, which is hidden too.
func (d *Detector) Probe() string {
	d.probes++
	d.probeTag = "WPMU-GT" + strconv.Itoa(d.probes) + ":"
	d.huh = 3
	return "think " + d.probeTag + "[version()]"
}

// ProbeExpired drops a pending probe that was not answered (call it a few seconds after Probe).
func (d *Detector) ProbeExpired() { d.probeTag, d.huh = "", 0 }

// IsConnectLine reports a line the player typed that logs in (connect, conn, co): squatClient
// probed a few seconds after one.
func IsConnectLine(s string) bool { return connectLineRe.MatchString(s) }

var connectLineRe = regexp.MustCompile(`(?i)^\s*(connect|conn|co)\s+\S`)
