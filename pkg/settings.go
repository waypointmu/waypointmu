// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Package settings (docs/design/25-package-scope-activation.md 5.1 "Package settings", phase H):
// a manifest's optional "settings" list declares typed values the user sets per world (world
// packages) or once for the client (client-wide packages), and the package reads. The schema is
// checked when the package is installed; a package whose schema does not pass is refused.
//
//	"settings": [
//	  {"key": "room_size", "type": "int", "default": 3, "label": "Room size", "min": 1, "max": 9},
//	  {"key": "show_exits", "type": "bool", "default": true, "label": "Show exits"},
//	  {"key": "style", "type": "choice", "choices": ["plain", "fancy"], "default": "plain"},
//	  {"key": "accent", "type": "colour", "default": "#ffcc66"},
//	  {"key": "token", "type": "string", "secret": true, "label": "API token"},
//	  {"key": "scale", "type": "number", "default": 1.5, "min": 0.5, "max": 4, "perWorld": true}
//	]
//
// Types: bool, int, number, string, choice ("enum" is the same), colour ("color" is the same).
// A secret value is never shown in a list (the package reads it; /package settings and the
// Settings section say only whether it is set) and never leaves the computer over ext.head.
// perWorld matters to a client-wide package only: that setting is kept per world (a world
// package's settings always are).

// Setting types.
const (
	SettingBool   = "bool"
	SettingInt    = "int"
	SettingNumber = "number"
	SettingString = "string"
	SettingChoice = "choice"
	SettingColour = "colour"
)

// Limits of a settings schema and its values.
const (
	MaxSettings      = 64
	MaxSettingKey    = 64
	MaxSettingLabel  = 200
	MaxSettingHelp   = 2000
	MaxSettingChoice = 100 // choices per setting
	MaxSettingString = 4096
)

// SettingSpec is one declared setting.
type SettingSpec struct {
	Key      string   `json:"key"`
	Type     string   `json:"type"`
	Default  any      `json:"default,omitempty"` // bool, int64, float64 or string after ParseSettings
	Label    string   `json:"label,omitempty"`
	Help     string   `json:"help,omitempty"`
	Choices  []string `json:"choices,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Secret   bool     `json:"secret,omitempty"`
	PerWorld bool     `json:"perWorld,omitempty"`
}

// Title is the setting's label, else its key.
func (s SettingSpec) Title() string {
	if s.Label != "" {
		return s.Label
	}
	return s.Key
}

var settingKeyRx = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*$`)

// ParseSettings reads and checks a manifest's "settings" (nil or empty: none). Defaults are
// coerced to their type (a missing default is the type's zero value: false, 0, "" or the first
// choice).
func ParseSettings(raw json.RawMessage) ([]SettingSpec, error) {
	if len(strings.TrimSpace(string(raw))) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var specs []SettingSpec
	if err := json.Unmarshal(raw, &specs); err != nil {
		return nil, fmt.Errorf("settings: not a list of {key, type, default, ...}: %v", err)
	}
	if err := CheckSettings(specs); err != nil {
		return nil, err
	}
	return specs, nil
}

// CheckSettings checks a schema and normalises it in place: type aliases, default values.
func CheckSettings(specs []SettingSpec) error {
	if len(specs) > MaxSettings {
		return fmt.Errorf("settings: %d declared, at most %d", len(specs), MaxSettings)
	}
	seen := map[string]bool{}
	for i := range specs {
		s := &specs[i]
		if len(s.Key) > MaxSettingKey || !settingKeyRx.MatchString(s.Key) {
			return fmt.Errorf("settings: key %q: a letter, then letters, digits, _ . or - (at most %d)", s.Key, MaxSettingKey)
		}
		lk := strings.ToLower(s.Key)
		if seen[lk] {
			return fmt.Errorf("settings: key %q twice", s.Key)
		}
		seen[lk] = true
		where := "settings." + s.Key
		switch t := strings.ToLower(strings.TrimSpace(s.Type)); t {
		case "enum":
			s.Type = SettingChoice
		case "color":
			s.Type = SettingColour
		case SettingBool, SettingInt, SettingNumber, SettingString, SettingChoice, SettingColour:
			s.Type = t
		default:
			return fmt.Errorf("%s: unknown type %q (bool, int, number, string, choice, colour)", where, s.Type)
		}
		if len(s.Label) > MaxSettingLabel || len(s.Help) > MaxSettingHelp {
			return fmt.Errorf("%s: label or help too long", where)
		}
		if s.Type == SettingChoice {
			if len(s.Choices) == 0 || len(s.Choices) > MaxSettingChoice {
				return fmt.Errorf("%s: a choice needs 1 to %d choices", where, MaxSettingChoice)
			}
			cs := map[string]bool{}
			for _, c := range s.Choices {
				if c == "" || len(c) > MaxSettingLabel || cs[strings.ToLower(c)] {
					return fmt.Errorf("%s: choice %q is empty, too long or given twice", where, c)
				}
				cs[strings.ToLower(c)] = true
			}
		} else if len(s.Choices) > 0 {
			return fmt.Errorf("%s: choices are for a choice setting", where)
		}
		if s.Min != nil || s.Max != nil {
			if s.Type != SettingInt && s.Type != SettingNumber {
				return fmt.Errorf("%s: min and max are for int and number settings", where)
			}
			for _, b := range []*float64{s.Min, s.Max} {
				if b != nil && (math.IsNaN(*b) || math.IsInf(*b, 0)) {
					return fmt.Errorf("%s: min or max is not a number", where)
				}
			}
			if s.Min != nil && s.Max != nil && *s.Min > *s.Max {
				return fmt.Errorf("%s: min is above max", where)
			}
		}
		if s.Default == nil {
			s.Default = s.zero()
			if s.Type == SettingInt || s.Type == SettingNumber {
				// zero may be out of range: the nearest bound
				if s.Min != nil && *s.Min > 0 {
					s.Default = s.number(*s.Min)
				} else if s.Max != nil && *s.Max < 0 {
					s.Default = s.number(*s.Max)
				}
			}
		}
		d, err := s.Coerce(s.Default)
		if err != nil {
			return fmt.Errorf("%s: default: %v", where, err)
		}
		s.Default = d
	}
	return nil
}

func (s SettingSpec) zero() any {
	switch s.Type {
	case SettingBool:
		return false
	case SettingInt:
		return int64(0)
	case SettingNumber:
		return float64(0)
	case SettingChoice:
		return s.Choices[0]
	case SettingColour:
		return "#000000"
	}
	return ""
}

func (s SettingSpec) number(f float64) any {
	if s.Type == SettingInt {
		return int64(math.Ceil(f))
	}
	return f
}

// ErrSettingValue is wrapped by every refusal of a value.
var ErrSettingValue = errors.New("not a valid value")

// Coerce turns a value from a script or JSON (bool, a number type, string) into the setting's
// type, checking the bounds and choices. Strings are parsed as Parse does.
func (s SettingSpec) Coerce(v any) (any, error) {
	if str, ok := v.(string); ok && s.Type != SettingString && s.Type != SettingChoice && s.Type != SettingColour {
		return s.Parse(str)
	}
	switch s.Type {
	case SettingBool:
		if b, ok := v.(bool); ok {
			return b, nil
		}
		return nil, fmt.Errorf("%w: %s wants on or off", ErrSettingValue, s.Key)
	case SettingInt, SettingNumber:
		f, ok := toFloat(v)
		if !ok {
			return nil, fmt.Errorf("%w: %s wants a number", ErrSettingValue, s.Key)
		}
		return s.checkNumber(f)
	case SettingString, SettingChoice, SettingColour:
		str, ok := v.(string)
		if !ok {
			if s.Type != SettingString {
				return nil, fmt.Errorf("%w: %s wants text", ErrSettingValue, s.Key)
			}
			switch x := v.(type) {
			case bool:
				str = strconv.FormatBool(x)
			default:
				f, ok := toFloat(v)
				if !ok {
					return nil, fmt.Errorf("%w: %s wants text", ErrSettingValue, s.Key)
				}
				str = strconv.FormatFloat(f, 'g', -1, 64)
			}
		}
		return s.Parse(str)
	}
	return nil, fmt.Errorf("%w: %s has an unknown type", ErrSettingValue, s.Key)
}

// Parse reads a value typed by the user (/package settings): bool takes on/off, true/false,
// yes/no, 1/0; a choice matches in any case; a colour is #rgb or #rrggbb.
func (s SettingSpec) Parse(text string) (any, error) {
	switch s.Type {
	case SettingBool:
		switch strings.ToLower(strings.TrimSpace(text)) {
		case "on", "true", "yes", "1":
			return true, nil
		case "off", "false", "no", "0":
			return false, nil
		}
		return nil, fmt.Errorf("%w: %s wants on or off, not %q", ErrSettingValue, s.Key, text)
	case SettingInt, SettingNumber:
		f, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
		if err != nil {
			return nil, fmt.Errorf("%w: %s wants a number, not %q", ErrSettingValue, s.Key, text)
		}
		return s.checkNumber(f)
	case SettingChoice:
		for _, c := range s.Choices {
			if strings.EqualFold(c, strings.TrimSpace(text)) {
				return c, nil
			}
		}
		return nil, fmt.Errorf("%w: %s is one of %s, not %q", ErrSettingValue, s.Key, strings.Join(s.Choices, ", "), text)
	case SettingColour:
		c, ok := colour(text)
		if !ok {
			return nil, fmt.Errorf("%w: %s wants a colour like #ffcc66, not %q", ErrSettingValue, s.Key, text)
		}
		return c, nil
	case SettingString:
		if len(text) > MaxSettingString {
			return nil, fmt.Errorf("%w: %s is longer than %d bytes", ErrSettingValue, s.Key, MaxSettingString)
		}
		return text, nil
	}
	return nil, fmt.Errorf("%w: %s has an unknown type", ErrSettingValue, s.Key)
}

func (s SettingSpec) checkNumber(f float64) (any, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("%w: %s wants a number", ErrSettingValue, s.Key)
	}
	if s.Type == SettingInt {
		if f != math.Trunc(f) || math.Abs(f) > 1<<53 {
			return nil, fmt.Errorf("%w: %s wants a whole number, not %v", ErrSettingValue, s.Key, f)
		}
	}
	if s.Min != nil && f < *s.Min || s.Max != nil && f > *s.Max {
		return nil, fmt.Errorf("%w: %s is %s, not %v", ErrSettingValue, s.Key, s.Range(), f)
	}
	if s.Type == SettingInt {
		return int64(f), nil
	}
	return f, nil
}

// Range is the bounds as text ("1 to 9", "at least 0", "at most 10"; "" none).
func (s SettingSpec) Range() string {
	f := func(p *float64) string { return strconv.FormatFloat(*p, 'g', -1, 64) }
	switch {
	case s.Min != nil && s.Max != nil:
		return f(s.Min) + " to " + f(s.Max)
	case s.Min != nil:
		return "at least " + f(s.Min)
	case s.Max != nil:
		return "at most " + f(s.Max)
	}
	return ""
}

// Format is a value as the user types it (on/off for bool).
func Format(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "on"
		}
		return "off"
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case int32:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func colour(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if !strings.HasPrefix(s, "#") {
		return "", false
	}
	h := s[1:]
	for _, c := range h {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return "", false
		}
	}
	switch len(h) {
	case 6:
		return s, true
	case 3:
		return "#" + string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]}), true
	}
	return "", false
}
