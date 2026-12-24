// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// ScriptLimits are the configurable limits that stop a runaway package without stopping the game
// (docs/design/06-preferences-security.md, "Limits ..."; decision C7). The JSON names are the
// setting names: the WaypointMU Client stores them in its settings, wpmu sets them with /set.
// A zero field means "inherit" in Merge and "use the default" in WithDefaults.
//
// Memory is enforced differently per language: QuickJS has an exact per-runtime limit, so for JS
// Memory is the world runtime's ceiling; gopher-lua cannot account memory per Lua state, so for
// Lua Memory caps how much the process heap may grow during one call.
type ScriptLimits struct {
	// SoftDeadline: a Lua or JS handler call running longer is logged (default 100 ms).
	SoftDeadline Duration `json:"script_soft_deadline,omitempty"`
	// Deadline: a Lua or JS handler call running longer is interrupted (default 1000 ms). For JS this
	// counts time the script ran (a stall of the process or machine in the call is not counted; a wall-clock
	// backstop at five times the limit stops a call blocked in a host function).
	Deadline Duration `json:"script_deadline,omitempty"`
	// AliasDeadline: hard limit for alias handlers of typed input and the console (default 5 s).
	AliasDeadline Duration `json:"script_alias_deadline,omitempty"`
	// LoadDeadline: hard limit for loading a script or package (default 5 s).
	LoadDeadline Duration `json:"script_load_deadline,omitempty"`
	// Memory for world packages (default 64M); see the type comment for how each language applies it.
	Memory Size `json:"script_memory,omitempty"`
	// MemoryExt is Memory for client extensions (default 128M).
	MemoryExt Size `json:"script_memory_ext,omitempty"`
	// LuaMaxInstructions per Lua call (default 50,000,000).
	LuaMaxInstructions int64 `json:"lua_max_instructions,omitempty"`
	// SendRate: commands a package may send per second (default 50); the excess is dropped.
	SendRate int `json:"script_send_rate,omitempty"`
	// BreachMax hard breaches within BreachWindow disable the package (defaults 3 and 60 s).
	BreachMax    int      `json:"script_breach_max,omitempty"`
	BreachWindow Duration `json:"script_breach_window,omitempty"`
	// MudletMaxWindows: Mudlet windows (labels, miniconsoles, gauges, user windows, command lines...)
	// a world may have at once (default 1000).
	MudletMaxWindows int `json:"mudlet_max_windows,omitempty"`
	// MudletMaxNodes: UI elements a world's Mudlet windows may hold in all, Geyser's containers and
	// toolbar buttons included (default 5000; the windows count too).
	MudletMaxNodes int `json:"mudlet_max_nodes,omitempty"`
	// MudletUIRate: changes to Mudlet windows per second (default 20000); calls over it fail.
	MudletUIRate int `json:"mudlet_ui_rate,omitempty"`
	// MaxWaits: scripts that may be waiting at once in a world (Mudlet's wait, wpmu.sleep in Lua and
	// JavaScript; default 256). A wait over it is a script error.
	MaxWaits int `json:"script_max_waits,omitempty"`
	// MaxWaitsPackage: scripts of one package (or the player's own) that may be waiting at once in
	// a world (default 64).
	MaxWaitsPackage int `json:"script_max_waits_package,omitempty"`
	// MaxWaitTime: how long one script run may wait in all, its waits added up (default 1 hour).
	MaxWaitTime Duration `json:"script_max_wait_time,omitempty"`
	// LuaDebugReflection allows the Mudlet layer's debug reflection functions (debug.getupvalue,
	// setupvalue, setlocal, getfenv, setfenv, setmetatable, getregistry, sethook, gethook): they
	// read and change other functions' captured variables in the world's shared Lua state, across
	// packages (docs/design/06-preferences-security.md). Default off; "ask" makes it a
	// per-package grant (perm.LuaReflect), asked at the first gated call and remembered per world
	// (docs/design/25-package-scope-activation.md 3.5).
	LuaDebugReflection Reflection `json:"lua_debug_reflection,omitempty"`
}

// DefaultScriptLimits returns the owner-approved defaults.
func DefaultScriptLimits() ScriptLimits {
	return ScriptLimits{
		SoftDeadline:       Duration(100 * time.Millisecond),
		Deadline:           Duration(time.Second),
		AliasDeadline:      Duration(5 * time.Second),
		LoadDeadline:       Duration(5 * time.Second),
		Memory:             64 << 20,
		MemoryExt:          128 << 20,
		LuaMaxInstructions: 50_000_000,
		SendRate:           50,
		BreachMax:          3,
		BreachWindow:       Duration(60 * time.Second),
		MudletMaxWindows:   1000,
		MudletMaxNodes:     5000,
		MudletUIRate:       20000,
		MaxWaits:           256,
		MaxWaitsPackage:    64,
		MaxWaitTime:        Duration(time.Hour),
		LuaDebugReflection: ReflectionOff,
	}
}

// Merge returns l with every non-zero field of o applied: o is a per-world override, l the global
// settings.
func (l ScriptLimits) Merge(o ScriptLimits) ScriptLimits {
	if o.SoftDeadline != 0 {
		l.SoftDeadline = o.SoftDeadline
	}
	if o.Deadline != 0 {
		l.Deadline = o.Deadline
	}
	if o.AliasDeadline != 0 {
		l.AliasDeadline = o.AliasDeadline
	}
	if o.LoadDeadline != 0 {
		l.LoadDeadline = o.LoadDeadline
	}
	if o.Memory != 0 {
		l.Memory = o.Memory
	}
	if o.MemoryExt != 0 {
		l.MemoryExt = o.MemoryExt
	}
	if o.LuaMaxInstructions != 0 {
		l.LuaMaxInstructions = o.LuaMaxInstructions
	}
	if o.SendRate != 0 {
		l.SendRate = o.SendRate
	}
	if o.BreachMax != 0 {
		l.BreachMax = o.BreachMax
	}
	if o.BreachWindow != 0 {
		l.BreachWindow = o.BreachWindow
	}
	if o.MudletMaxWindows != 0 {
		l.MudletMaxWindows = o.MudletMaxWindows
	}
	if o.MudletMaxNodes != 0 {
		l.MudletMaxNodes = o.MudletMaxNodes
	}
	if o.MudletUIRate != 0 {
		l.MudletUIRate = o.MudletUIRate
	}
	if o.MaxWaits != 0 {
		l.MaxWaits = o.MaxWaits
	}
	if o.MaxWaitsPackage != 0 {
		l.MaxWaitsPackage = o.MaxWaitsPackage
	}
	if o.MaxWaitTime != 0 {
		l.MaxWaitTime = o.MaxWaitTime
	}
	if o.LuaDebugReflection != 0 {
		l.LuaDebugReflection = o.LuaDebugReflection
	}
	return l
}

// WithDefaults fills zero fields from DefaultScriptLimits.
func (l ScriptLimits) WithDefaults() ScriptLimits { return DefaultScriptLimits().Merge(l) }

// Minimums accepted by Validate: low enough for any real use, high enough that a typo
// ("1" meaning one second, read as 1 ms) is caught instead of making every package fail.
const (
	minDeadline     = 10 * time.Millisecond
	minMemory       = 1 << 20
	minInstructions = 100_000
	minWindow       = time.Second
)

// Validate reports the first setting that is out of range. Call it on the merged limits.
func (l ScriptLimits) Validate() error {
	for _, d := range []struct {
		name string
		v    Duration
	}{
		{"script_soft_deadline", l.SoftDeadline}, {"script_deadline", l.Deadline},
		{"script_alias_deadline", l.AliasDeadline}, {"script_load_deadline", l.LoadDeadline},
	} {
		if time.Duration(d.v) < minDeadline {
			return fmt.Errorf("%s must be at least %v", d.name, minDeadline)
		}
	}
	if l.SoftDeadline > l.Deadline {
		return errors.New("script_soft_deadline must not exceed script_deadline")
	}
	if l.Memory < minMemory || l.MemoryExt < minMemory {
		return errors.New("script_memory and script_memory_ext must be at least 1M")
	}
	if l.LuaMaxInstructions < minInstructions {
		return fmt.Errorf("lua_max_instructions must be at least %d", minInstructions)
	}
	if l.SendRate < 1 {
		return errors.New("script_send_rate must be at least 1")
	}
	if l.BreachMax < 1 {
		return errors.New("script_breach_max must be at least 1")
	}
	if time.Duration(l.BreachWindow) < minWindow {
		return fmt.Errorf("script_breach_window must be at least %v", minWindow)
	}
	if l.MudletMaxWindows < 1 || l.MudletMaxNodes < 1 || l.MudletUIRate < 1 {
		return errors.New("mudlet_max_windows, mudlet_max_nodes and mudlet_ui_rate must be at least 1")
	}
	if l.MaxWaits < 1 || l.MaxWaitsPackage < 1 {
		return errors.New("script_max_waits and script_max_waits_package must be at least 1")
	}
	if time.Duration(l.MaxWaitTime) < minDeadline {
		return fmt.Errorf("script_max_wait_time must be at least %v", minDeadline)
	}
	return nil
}

// CallLimitSet is one CallLimits per kind of call.
type CallLimitSet struct {
	TF, Handler, Alias, Load CallLimits
}

// CallLimits derives the per-kind wall-clock limits. TF is always exempt (no wall clock, only
// gtfparser's max_iter and max_recur, as in TinyFugue).
func (l ScriptLimits) CallLimits() CallLimitSet {
	l = l.WithDefaults()
	return CallLimitSet{
		Handler: CallLimits{Soft: time.Duration(l.SoftDeadline), Hard: time.Duration(l.Deadline)},
		Alias:   CallLimits{Hard: time.Duration(l.AliasDeadline)},
		Load:    CallLimits{Hard: time.Duration(l.LoadDeadline)},
	}
}

// Set assigns one setting by its name from a TF-style value ("64M", "1000", "1s"), as /set does.
func (l *ScriptLimits) Set(name, value string) error {
	value = strings.TrimSpace(value)
	dur := func(p *Duration) error {
		d, err := ParseDuration(value)
		if err == nil {
			*p = d
		}
		return err
	}
	size := func(p *Size) error {
		s, err := ParseSize(value)
		if err == nil {
			*p = s
		}
		return err
	}
	count := func(set func(int64)) error {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 0 {
			return fmt.Errorf("%q is not a whole number", value)
		}
		set(n)
		return nil
	}
	switch name {
	case "script_soft_deadline":
		return dur(&l.SoftDeadline)
	case "script_deadline":
		return dur(&l.Deadline)
	case "script_alias_deadline":
		return dur(&l.AliasDeadline)
	case "script_load_deadline":
		return dur(&l.LoadDeadline)
	case "script_breach_window":
		return dur(&l.BreachWindow)
	case "script_max_wait_time":
		return dur(&l.MaxWaitTime)
	case "script_max_waits":
		return count(func(n int64) { l.MaxWaits = int(min(n, math.MaxInt32)) })
	case "script_max_waits_package":
		return count(func(n int64) { l.MaxWaitsPackage = int(min(n, math.MaxInt32)) })
	case "script_memory":
		return size(&l.Memory)
	case "script_memory_ext":
		return size(&l.MemoryExt)
	case "lua_max_instructions":
		return count(func(n int64) { l.LuaMaxInstructions = n })
	case "script_send_rate":
		return count(func(n int64) { l.SendRate = int(min(n, math.MaxInt32)) })
	case "script_breach_max":
		return count(func(n int64) { l.BreachMax = int(min(n, math.MaxInt32)) })
	case "mudlet_max_windows":
		return count(func(n int64) { l.MudletMaxWindows = int(min(n, math.MaxInt32)) })
	case "mudlet_max_nodes":
		return count(func(n int64) { l.MudletMaxNodes = int(min(n, math.MaxInt32)) })
	case "mudlet_ui_rate":
		return count(func(n int64) { l.MudletUIRate = int(min(n, math.MaxInt32)) })
	case "lua_debug_reflection":
		sw, err := ParseReflection(value)
		if err == nil {
			l.LuaDebugReflection = sw
		}
		return err
	}
	return fmt.Errorf("unknown script limit %q", name)
}

// ScriptLimitNames lists the setting names Set accepts, in display order.
var ScriptLimitNames = []string{
	"script_soft_deadline", "script_deadline", "script_alias_deadline", "script_load_deadline",
	"script_memory", "script_memory_ext", "lua_max_instructions", "script_send_rate",
	"script_breach_max", "script_breach_window",
	"mudlet_max_windows", "mudlet_max_nodes", "mudlet_ui_rate", "lua_debug_reflection",
	"script_max_waits", "script_max_waits_package", "script_max_wait_time",
}

// Get formats one setting as Set accepts it.
func (l ScriptLimits) Get(name string) (string, bool) {
	switch name {
	case "script_soft_deadline":
		return l.SoftDeadline.String(), true
	case "script_deadline":
		return l.Deadline.String(), true
	case "script_alias_deadline":
		return l.AliasDeadline.String(), true
	case "script_load_deadline":
		return l.LoadDeadline.String(), true
	case "script_breach_window":
		return l.BreachWindow.String(), true
	case "script_max_wait_time":
		return l.MaxWaitTime.String(), true
	case "script_max_waits":
		return strconv.Itoa(l.MaxWaits), true
	case "script_max_waits_package":
		return strconv.Itoa(l.MaxWaitsPackage), true
	case "script_memory":
		return l.Memory.String(), true
	case "script_memory_ext":
		return l.MemoryExt.String(), true
	case "lua_max_instructions":
		return strconv.FormatInt(l.LuaMaxInstructions, 10), true
	case "script_send_rate":
		return strconv.Itoa(l.SendRate), true
	case "script_breach_max":
		return strconv.Itoa(l.BreachMax), true
	case "mudlet_max_windows":
		return strconv.Itoa(l.MudletMaxWindows), true
	case "mudlet_max_nodes":
		return strconv.Itoa(l.MudletMaxNodes), true
	case "mudlet_ui_rate":
		return strconv.Itoa(l.MudletUIRate), true
	case "lua_debug_reflection":
		return l.LuaDebugReflection.String(), true
	}
	return "", false
}

// Duration is a time.Duration that reads and writes TF-style text: a plain number is
// milliseconds ("1000"), otherwise Go's form ("100ms", "5s", "1m").
type Duration time.Duration

// ParseDuration parses a TF-style duration.
func ParseDuration(s string) (Duration, error) {
	s = strings.TrimSpace(s)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if n < 0 || n > math.MaxInt64/int64(time.Millisecond) {
			return 0, fmt.Errorf("%q is out of range", s)
		}
		return Duration(time.Duration(n) * time.Millisecond), nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%q is not a duration (examples: 1000, 500ms, 5s)", s)
	}
	return Duration(d), nil
}

func (d Duration) String() string {
	t := time.Duration(d)
	if t%time.Second == 0 && t != 0 {
		return strconv.FormatInt(int64(t/time.Second), 10) + "s"
	}
	return strconv.FormatInt(int64(t/time.Millisecond), 10) + "ms"
}

func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

func (d *Duration) UnmarshalText(b []byte) error {
	v, err := ParseDuration(string(b))
	if err == nil {
		*d = v
	}
	return err
}

// Size is a byte count that reads and writes "64M"-style text: K, M and G are powers of 1024
// (an optional trailing "iB" or "B" is accepted), a plain number is bytes.
type Size int64

// ParseSize parses a TF-style size.
func ParseSize(s string) (Size, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	t = strings.TrimSuffix(strings.TrimSuffix(t, "IB"), "B")
	mult := int64(1)
	if n := len(t); n > 0 {
		switch t[n-1] {
		case 'K':
			mult, t = 1<<10, t[:n-1]
		case 'M':
			mult, t = 1<<20, t[:n-1]
		case 'G':
			mult, t = 1<<30, t[:n-1]
		}
	}
	n, err := strconv.ParseInt(t, 10, 64)
	if err != nil || n < 0 || n > math.MaxInt64/mult {
		return 0, fmt.Errorf("%q is not a size (examples: 64M, 128M, 1G)", s)
	}
	return Size(n * mult), nil
}

func (s Size) String() string {
	switch {
	case s != 0 && s%(1<<30) == 0:
		return strconv.FormatInt(int64(s>>30), 10) + "G"
	case s != 0 && s%(1<<20) == 0:
		return strconv.FormatInt(int64(s>>20), 10) + "M"
	case s != 0 && s%(1<<10) == 0:
		return strconv.FormatInt(int64(s>>10), 10) + "K"
	}
	return strconv.FormatInt(int64(s), 10)
}

func (s Size) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

func (s *Size) UnmarshalText(b []byte) error {
	v, err := ParseSize(string(b))
	if err == nil {
		*s = v
	}
	return err
}

// Reflection is lua_debug_reflection: off, on, or ask, and unset (zero: inherit in Merge, the
// default in WithDefaults). Off and on have a Switch's values and spellings.
type Reflection int8

// The values of a Reflection.
const (
	ReflectionInherit            = Reflection(SwitchInherit)
	ReflectionOff                = Reflection(SwitchOff)
	ReflectionOn                 = Reflection(SwitchOn)
	ReflectionAsk     Reflection = 3
)

// On reports whether reflection is allowed for every package (today's "on").
func (r Reflection) On() bool { return r == ReflectionOn }

// Ask reports whether reflection is a per-package grant.
func (r Reflection) Ask() bool { return r == ReflectionAsk }

// ParseReflection reads off, on (a Switch's spellings) or ask ("" is inherit).
func ParseReflection(v string) (Reflection, error) {
	if strings.EqualFold(strings.TrimSpace(v), "ask") {
		return ReflectionAsk, nil
	}
	sw, err := ParseSwitch(v)
	if err != nil {
		return 0, fmt.Errorf("%q is not off, ask or on", v)
	}
	return Reflection(sw), nil
}

func (r Reflection) String() string {
	if r == ReflectionAsk {
		return "ask"
	}
	return Switch(r).String()
}

func (r Reflection) MarshalText() ([]byte, error) { return []byte(r.String()), nil }

func (r *Reflection) UnmarshalText(b []byte) error {
	v, err := ParseReflection(string(b))
	if err == nil {
		*r = v
	}
	return err
}

// Switch is an on/off setting that can also be unset (zero: inherit in Merge, the default in
// WithDefaults). It reads and writes "on" and "off" (TF's flags: 1/0, true/false, yes/no too).
type Switch int8

// The values of a Switch.
const (
	SwitchInherit Switch = iota
	SwitchOff
	SwitchOn
)

// On reports whether the switch is on.
func (s Switch) On() bool { return s == SwitchOn }

// ParseSwitch reads on/off ("" is inherit).
func ParseSwitch(v string) (Switch, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return SwitchInherit, nil
	case "on", "1", "true", "yes":
		return SwitchOn, nil
	case "off", "0", "false", "no":
		return SwitchOff, nil
	}
	return 0, fmt.Errorf("%q is not on or off", v)
}

func (s Switch) String() string {
	switch s {
	case SwitchOn:
		return "on"
	case SwitchOff:
		return "off"
	}
	return ""
}

func (s Switch) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

func (s *Switch) UnmarshalText(b []byte) error {
	v, err := ParseSwitch(string(b))
	if err == nil {
		*s = v
	}
	return err
}
