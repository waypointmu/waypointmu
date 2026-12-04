// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/world"
)

// getConfig and setConfig (TLuaInterpreter::getConfig / setConfig) over the world's settings
// (lua.SettingsHost: wpmu.settings; docs/design/14-mudlet-functions.md, "Profile settings").
//
// Each of Mudlet's keys keeps Mudlet's type, default, checks and messages. Where WaypointMU has
// the setting the key maps onto it:
//
//   - showSentText: the client's %kecho (typed and sent commands shown); "never" is kecho off,
//     "always" and "script" kecho on, the mode itself kept as below;
//   - logDirectory: the world's log folder in the virtual file system, /profile/log (read-only).
//
// Every other key belongs to a part WaypointMU does not have (the mapper's drawing, IRC, the
// editor, telnet options it negotiates by itself): it answers Mudlet's default and keeps what a
// script sets, per world, as the world's own setting scriptvar_mudlet_<key> (a /worldset value,
// saved), so setConfig then getConfig round-trips. Without a settings host (headless) the values
// live in the layer for the session.
//
// Not stored: ircPassword. getConfig answers "" and setConfig refuses: a credential, and there is
// no IRC client to give it to.

// cfgPrefix starts the world settings that hold Mudlet's profile keys.
const cfgPrefix = world.ScriptSettingPrefix + "mudlet_"

type cfgKind int

const (
	cfgBool cfgKind = iota
	cfgInt
	cfgNum
	cfgStr
	cfgColor
)

type cfgKey struct {
	kind    cfgKind
	def     string   // the default, encoded as stored (bool "true"/"false", numbers, "r,g,b,a")
	choices []string // a string key's allowed values (warnArgumentChoice)
	// check validates a value before it is stored ("" when fine; else the message)
	check func(m *Layer, v string) string
}

func boolKey(def bool) cfgKey { return cfgKey{kind: cfgBool, def: strconv.FormatBool(def)} }

// mudletExperiments are Host::mValidExperiments (sorted, as getConfig("experiment.list") gives
// them). They are kept but change nothing here.
var mudletExperiments = []string{"experiment.3d-player-icon", "experiment.3dmap.modernmapper",
	"experiment.render-in-out-exits", "experiment.rendering.more-transparent", "experiment.rendering.originalish"}

// mapStyles are MapStyle::ids() in Mudlet's order; "tiles" is the default.
var mapStyles = []string{"tiles", "blueprint", "terminal", "transit", "hologram", "inkwash", "diorama"}

func ircSingleWord(what string) func(*Layer, string) string {
	return func(_ *Layer, v string) string {
		if v == "" {
			return what + " must not be empty"
		}
		if strings.ContainsAny(v, " \t\r\n\x00") {
			if what == "nick" {
				return fmt.Sprintf("nick name \"%s\" must be a single word, without a line break or a null character", v)
			}
			return fmt.Sprintf("%s \"%s\" must not hold a space or a line break", what, v)
		}
		return ""
	}
}

var cfgKeys = map[string]cfgKey{
	"accessibleLabels":               boolKey(false),
	"advertiseScreenReader":          boolKey(false),
	"ambiguousEAsianWidthCharacters": {kind: cfgStr, def: "auto", choices: []string{"narrow", "wide", "auto"}},
	"announceIncomingText":           boolKey(true),
	"askTlsAvailable":                boolKey(true),
	"autoClearInputLine":             boolKey(false),
	"blankLinesBehaviour":            {kind: cfgStr, def: "show", choices: []string{"show", "hide", "replacewithspace"}},
	"caretShortcut":                  {kind: cfgStr, def: "none", choices: []string{"none", "tab", "ctrltab", "f6"}},
	"commandLineHistorySaveSize": {kind: cfgInt, def: "500", check: func(_ *Layer, v string) string {
		if n, _ := strconv.Atoi(v); n < 0 || n > 1000000 {
			return fmt.Sprintf("commandLineHistorySaveSize %s is outside of the supported range of 0 to 1000000", v)
		}
		return ""
	}},
	"compactInputLine":           boolKey(false),
	"controlCharacterHandling":   {kind: cfgStr, def: "asis", choices: []string{"asis", "oem", "picture"}},
	"editorAutoComplete":         boolKey(true),
	"editorFont":                 {kind: cfgStr}, // default: the main console's font (editorFontFollowsDisplay)
	"editorFontSize":             {kind: cfgInt}, // default: the main console's size
	"editorFontFollowsDisplay":   boolKey(true),
	"enableBlinkText":            boolKey(false),
	"enableCHARSET":              boolKey(true),
	"enableClosedCaption":        boolKey(false),
	"enableGMCP":                 boolKey(true),
	"enableMNES":                 boolKey(false),
	"enableMSDP":                 boolKey(false),
	"enableMSP":                  boolKey(true),
	"enableMSSP":                 boolKey(true),
	"enableMTTS":                 boolKey(true),
	"enableMXP":                  boolKey(true),
	"enableNAWS":                 boolKey(true),
	"enableNEWENVIRON":           boolKey(true),
	"f3SearchEnabled":            boolKey(false),
	"fixUnnecessaryLinebreaks":   boolKey(false),
	"inputLineStrictUnixEndings": boolKey(false),
	"ircChannels": {kind: cfgStr, def: "#mudlet", check: func(_ *Layer, v string) string {
		var chans []string
		for _, c := range strings.Split(v, " ") { // QString::split(' ', SkipEmptyParts)
			if c != "" {
				chans = append(chans, c)
			}
		}
		if len(chans) == 0 {
			return "no (valid) channel names provided"
		}
		for _, c := range chans {
			if !strings.ContainsAny(c[:1], "#&+!") || strings.ContainsAny(c, ", \t\r\n") {
				return fmt.Sprintf("channel name \"%s\" must start with #, &, + or ! and hold no space or comma", c)
			}
		}
		return ""
	}},
	"ircHostName": {kind: cfgStr, def: "irc.libera.chat", check: ircSingleWord("hostname")},
	"ircHostPort": {kind: cfgInt, def: "6667", check: func(_ *Layer, v string) string {
		if n, _ := strconv.Atoi(v); n < 1 || n > 65535 {
			return fmt.Sprintf("invalid port number %s given, it must be in range 1 to 65535", v)
		}
		return ""
	}},
	"ircHostSecure":      boolKey(false),
	"ircNickName":        {kind: cfgStr, check: ircSingleWord("nick")}, // default: a random Mudlet nick, kept once read
	"lazyCaptureGlobals": boolKey(true),
	"logInHTML":          boolKey(false),
	"mapExitSize": {kind: cfgNum, def: "10", check: func(_ *Layer, v string) string {
		if f, _ := strconv.ParseFloat(v, 64); math.IsNaN(f) || math.IsInf(f, 0) || f < 1 {
			return "mapExitSize must be a number of at least 1, got " + v
		}
		return ""
	}},
	"mapInfoColor":       {kind: cfgColor, def: "150,150,150,120"},
	"mapperButton":       {kind: cfgStr, def: "default", choices: []string{"default", "scripted", "disabled"}},
	"mapperPanelVisible": boolKey(true),
	"mapRoomSize": {kind: cfgInt, def: "5", check: func(_ *Layer, v string) string {
		if n, _ := strconv.Atoi(v); n < 1 {
			return "mapRoomSize must be at least 1, got " + v
		}
		return ""
	}},
	"mapRoundRooms":                boolKey(false),
	"mapShowGrid":                  boolKey(false),
	"mapShowRoomBorders":           boolKey(true),
	"mapStitchAreas":               boolKey(true),
	"mapStyle":                     {kind: cfgStr, def: "tiles", choices: mapStyles},
	"mapSymbolFont":                {kind: cfgStr, def: "Bitstream Vera Sans Mono"},
	"mapSymbolFontOnlyUseSelected": boolKey(false),
	"mapSymbolFontScaling": {kind: cfgNum, def: "1", check: func(_ *Layer, v string) string {
		if f, _ := strconv.ParseFloat(v, 64); math.IsNaN(f) || f < 0.5 || f > 2 {
			return fmt.Sprintf("mapSymbolFontScaling %s is out of range, it must be between 0.50 and 2.00", v)
		}
		return ""
	}},
	"muteMediaAPI":                boolKey(false),
	"muteMediaGame":               boolKey(false),
	"promptForMXPProcessorOn":     boolKey(false),
	"promptForVersionInTTYPE":     boolKey(false),
	"show3dMapView":               boolKey(false),
	"showRoomIdsOnMap":            boolKey(false),
	"showTabConnectionIndicators": boolKey(true),
	"showUpperLowerLevels":        boolKey(true),
	"specialForceCompressionOff":  boolKey(false),
	"specialForceGAOff":           boolKey(false),
	"specialForceMXPProcessorOn":  boolKey(false),
	"undoServerWrap":              boolKey(false),
	"versionInTTYPE":              boolKey(false),
	"undoServerWrapWidth": {kind: cfgInt, def: "80", check: func(_ *Layer, v string) string {
		if n, _ := strconv.Atoi(v); n < 20 || n > 500 {
			return fmt.Sprintf("width %s is outside of the supported range of 20 to 500", v)
		}
		return ""
	}},
}

// cfgInverse are the old negative keys Mudlet still answers: each reads and writes the inverse
// of a key above.
var cfgInverse = map[string]string{
	"specialForceMxpNegotiationOff":     "enableMXP",
	"specialForceCharsetNegotiationOff": "enableCHARSET",
	"forceNewEnvironNegotiationOff":     "enableNEWENVIRON",
}

// cfgStoreName is the world setting that holds key: scriptvar_mudlet_<key>, with the characters a
// setting name cannot have (an experiment's dots and dashes) as underscores.
func cfgStoreName(key string) string {
	return cfgPrefix + strings.Map(func(r rune) rune {
		if r == '.' || r == '-' {
			return '_'
		}
		return r
	}, key)
}

// cfgRead is the stored value of key ("", false when it was never set).
func (m *Layer) cfgRead(key string) (string, bool) {
	name := cfgStoreName(key)
	if sh := m.r.Settings(); sh != nil {
		return sh.Setting(m.world(), name)
	}
	v, ok := m.conf.mem[m.world()][name]
	return v, ok
}

// cfgWrite stores the value of key; the error is the settings host's (a value it cannot keep).
func (m *Layer) cfgWrite(key, value string) error {
	name := cfgStoreName(key)
	if err := world.CheckScriptWrite(name, value); err != nil {
		return err
	}
	if sh := m.r.Settings(); sh != nil {
		return sh.SetSetting(m.world(), name, value)
	}
	w := m.world()
	if m.conf.mem == nil {
		m.conf.mem = map[string]map[string]string{}
	}
	if m.conf.mem[w] == nil {
		m.conf.mem[w] = map[string]string{}
	}
	m.conf.mem[w][name] = value
	return nil
}

// cfgValue is key's current value as stored (the default when unset).
func (m *Layer) cfgValue(key string) string {
	if v, ok := m.cfgRead(key); ok {
		return v
	}
	k := cfgKeys[key]
	switch key {
	case "editorFont":
		return m.ws.mainFont
	case "editorFontSize":
		return strconv.Itoa(m.ws.mainSize)
	case "ircNickName":
		// Mudlet makes up a nick when none is stored, and keeps it once it is used
		nick := fmt.Sprintf("Mudlet%d", 100+rand.IntN(900))
		_ = m.cfgWrite(key, nick)
		return nick
	}
	return k.def
}

func cfgBoolOf(v string) bool { b, _ := strconv.ParseBool(v); return b }

// pushCfg pushes a stored value as getConfig answers it.
func pushCfg(L *glua.LState, kind cfgKind, v string) {
	switch kind {
	case cfgBool:
		L.Push(glua.LBool(cfgBoolOf(v)))
	case cfgInt, cfgNum:
		f, _ := strconv.ParseFloat(v, 64)
		L.Push(glua.LNumber(f))
	case cfgColor:
		t := L.CreateTable(4, 0)
		for _, c := range strings.Split(v, ",") {
			n, _ := strconv.Atoi(c)
			t.Append(glua.LNumber(n))
		}
		L.Push(t)
	default:
		L.Push(glua.LString(v))
	}
}

// showSentText is the command echo mode: never, always or script. The client's %kecho decides
// whether typed and sent commands are shown at all; the mode keeps the always/script difference.
func (m *Layer) showSentText() string {
	mode, ok := m.cfgRead("showSentText")
	if !ok {
		mode = "script" // Host::mCommandEchoMode = ScriptControl
	}
	if sh := m.r.Settings(); sh != nil {
		if v, set := sh.Setting(m.world(), "kecho"); set {
			on := isOn(v)
			switch {
			case !on:
				return "never"
			case mode == "never":
				return "always" // turned on outside a script: every command shows
			}
		}
	}
	return mode
}

func (m *Layer) setShowSentText(mode string) error {
	if err := m.cfgWrite("showSentText", mode); err != nil {
		return err
	}
	if sh := m.r.Settings(); sh != nil {
		if _, set := sh.Setting(m.world(), "kecho"); set {
			return sh.SetSetting(m.world(), "kecho", map[bool]string{true: "on", false: "off"}[mode != "never"])
		}
	}
	return nil
}

// isOn reads a TF-style flag.
func isOn(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}

func (m *Layer) installConfig() {
	m.fn("getConfig", func(L *glua.LState) int {
		key := strArg(L, "getConfig", 1, "key")
		if key == "" {
			return warn(L, false, "you must provide a key")
		}
		asString := L.GetTop() >= 2 && L.Get(2).Type() == glua.LTBool && L.ToBool(2)
		switch key {
		case "showSentText":
			mode := m.showSentText()
			if asString {
				L.Push(glua.LString(mode))
			} else {
				L.Push(glua.LBool(mode != "never"))
			}
			return 1
		case "logDirectory":
			L.Push(glua.LString(HomeDir + "/log"))
			return 1
		case "ircPassword":
			L.Push(glua.LString(""))
			return 1
		case "experiment.list":
			t := L.CreateTable(len(mudletExperiments), 0)
			for _, e := range mudletExperiments {
				t.Append(glua.LString(e))
			}
			L.Push(t)
			return 1
		}
		if inv, ok := cfgInverse[key]; ok {
			L.Push(glua.LBool(!cfgBoolOf(m.cfgValue(inv))))
			return 1
		}
		if strings.HasPrefix(key, "experiment.") {
			if group, ok := strings.CutSuffix(key, ".active"); ok {
				for _, e := range mudletExperiments {
					if strings.HasPrefix(e, group+".") && cfgBoolOf(m.cfgValue(e)) {
						L.Push(glua.LString(strings.TrimPrefix(e, group+".")))
						return 1
					}
				}
				L.Push(glua.LNil)
				return 1
			}
			L.Push(glua.LBool(slices.Contains(mudletExperiments, key) && cfgBoolOf(m.cfgValue(key))))
			return 1
		}
		k, ok := cfgKeys[key]
		if !ok {
			return warn(L, false, "'%s' isn't a valid configuration option", key)
		}
		pushCfg(L, k.kind, m.cfgValue(key))
		return 1
	})

	m.fn("setConfig", func(L *glua.LState) int {
		const fn = "setConfig"
		if _, ok := L.Get(1).(glua.LString); !ok {
			if _, isNum := L.Get(1).(glua.LNumber); !isNum {
				L.RaiseError("%s: bad argument #1 type (key as string expected, got %s!)", fn, L.Get(1).Type().String())
			}
		}
		key := L.ToStringMeta(L.Get(1)).String()
		if key == "" {
			return warn(L, false, "you must provide key")
		}
		store := func(k, v string) int {
			if err := m.cfgWrite(k, v); err != nil {
				return warn(L, false, "%s: %v", key, err)
			}
			return pushTrue(L)
		}
		switch key {
		case "showMapInfo", "hideMapInfo":
			strArg(L, fn, 2, "value") // the map's info contributors: no mapper to show them yet
			return pushTrue(L)
		case "showSentText":
			var mode string
			switch v := L.Get(2).(type) {
			case glua.LBool:
				mode = map[bool]string{true: "script", false: "never"}[bool(v)]
			case glua.LString, glua.LNumber:
				mode = v.String()
				if !slices.Contains([]string{"never", "always", "script"}, mode) {
					return warnChoice(L, "showSentText", []string{"never", "always", "script"}, mode)
				}
			default:
				return warn(L, false, "showSentText must be a boolean or a string, got %s", L.Get(2).Type().String())
			}
			if err := m.setShowSentText(mode); err != nil {
				return warn(L, false, "%s: %v", key, err)
			}
			return pushTrue(L)
		case "ircPassword":
			strArg(L, fn, 2, "value")
			return warn(L, false, "ircPassword is not kept by WaypointMU: it has no IRC client, and a password is not stored for scripts")
		}
		if inv, ok := cfgInverse[key]; ok {
			return store(inv, strconv.FormatBool(!boolArgCfg(L, fn, 2)))
		}
		if strings.HasPrefix(key, "experiment.") {
			on := boolArgCfg(L, fn, 2)
			if !slices.Contains(mudletExperiments, key) {
				return warn(L, false, "Invalid experiment name: %s", key)
			}
			if on { // one experiment per group (experiment.<group>.<name>)
				if i := strings.LastIndexByte(key, '.'); strings.Count(key, ".") >= 2 {
					for _, e := range mudletExperiments {
						if e != key && strings.HasPrefix(e, key[:i+1]) {
							_ = m.cfgWrite(e, "false")
						}
					}
				}
			}
			return store(key, strconv.FormatBool(on))
		}
		k, ok := cfgKeys[key]
		if !ok {
			return warn(L, false, "'%s' isn't a valid configuration option", key)
		}
		var v string
		switch k.kind {
		case cfgBool:
			v = strconv.FormatBool(boolArgCfg(L, fn, 2))
		case cfgInt:
			v = strconv.Itoa(intArg(L, fn, 2, "value"))
		case cfgNum:
			v = strconv.FormatFloat(numArg(L, fn, 2, "value"), 'g', -1, 64)
		case cfgColor:
			c, msg := colorTableArg(L, 2)
			if msg != "" {
				return warn(L, false, "%s", msg)
			}
			v = c
		default:
			v = strArg(L, fn, 2, "value")
			if k.choices != nil && !slices.Contains(k.choices, v) {
				return warnChoice(L, key, k.choices, v)
			}
		}
		if k.check != nil {
			if msg := k.check(m, v); msg != "" {
				return warn(L, false, "%s", msg)
			}
		}
		switch key {
		case "mapSymbolFont", "editorFont":
			if strings.TrimSpace(v) == "" {
				return warn(L, false, "%s must not be empty", key)
			}
			found := ""
			for _, f := range m.availableFonts() {
				if strings.EqualFold(f, v) {
					found = f
					break
				}
			}
			if found == "" {
				return warn(L, false, "font '%s' is not available", v)
			}
			v = found
			if key == "editorFont" && !strings.EqualFold(m.cfgValue("editorFont"), v) {
				_ = m.cfgWrite("editorFontFollowsDisplay", "false")
			}
		case "editorFontSize":
			if n, _ := strconv.Atoi(v); n < 1 || n > 1000 {
				return warn(L, false, "editorFontSize %s is out of range, it must be between 1 and 1000", v)
			}
			if m.cfgValue("editorFontSize") != v {
				_ = m.cfgWrite("editorFontFollowsDisplay", "false")
			}
		}
		if settingEvents[key] {
			before := m.cfgValue(key)
			if r := store(key, v); r != 1 || before == v {
				return r
			}
			// Host::raiseSettingChangedEvent: after the change, with the new value
			m.raise(m.world(), "sysSettingChanged", glua.LString(key), glua.LBool(cfgBoolOf(v)))
			return 1
		}
		return store(key, v)
	})
}

// settingEvents are the setConfig keys whose change Mudlet's Host reports with sysSettingChanged
// (Host::raiseSettingChangedEvent, changeSetting).
var settingEvents = map[string]bool{"muteMediaAPI": true, "muteMediaGame": true, "compactInputLine": true,
	"mapperPanelVisible": true, "enableClosedCaption": true, "advertiseScreenReader": true,
	"accessibleLabels": true, "announceIncomingText": true}

// boolArgCfg is getVerifiedBool for setConfig's value.
func boolArgCfg(L *glua.LState, fn string, n int) bool {
	b, ok := L.Get(n).(glua.LBool)
	if !ok {
		L.RaiseError("%s: bad argument #%d type (value as boolean expected, got %s!)", fn, n, L.Get(n).Type().String())
	}
	return bool(b)
}

// warnChoice is TLuaInterpreter::warnArgumentChoice.
func warnChoice(L *glua.LState, name string, choices []string, got string) int {
	q := make([]string, len(choices))
	for i, c := range choices {
		q[i] = `"` + c + `"`
	}
	if len(q) == 1 {
		return warn(L, false, "%s must be %s, got \"%s\"", name, q[0], got)
	}
	return warn(L, false, "%s must be %s or %s, got \"%s\"", name, strings.Join(q[:len(q)-1], ", "), q[len(q)-1], got)
}

// colorTableArg reads mapInfoColor's {r, g, b[, a]} as setConfig does: "r,g,b,a", or the message.
func colorTableArg(L *glua.LState, n int) (string, string) {
	t, ok := L.Get(n).(*glua.LTable)
	if !ok {
		return "", "mapInfoColor requires a table {r, g, b} or {r, g, b, a}"
	}
	names := []string{"red", "green", "blue"}
	out := make([]string, 4)
	for i := 1; i <= 4; i++ {
		f, isNum := numberOf(t.RawGetInt(i))
		if !isNum {
			if i == 4 {
				out[3] = "255"
				break
			}
			return "", fmt.Sprintf("mapInfoColor table must have %s component at index %d", names[i-1], i)
		}
		c := int(f)
		if c < 0 || c > 255 {
			what := []string{"red", "green", "blue", "alpha"}[i-1]
			return "", fmt.Sprintf("%s value %d needs to be between 0-255", what, c)
		}
		out[i-1] = strconv.Itoa(c)
	}
	return strings.Join(out, ","), ""
}
