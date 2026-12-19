// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// varvalue.go: the typed value of a registry item (design note 34, "Scope, names and types").
// TinyFugue is dynamically typed at the value (integer, real, string), Lua and JavaScript also
// have booleans, lists and objects, so one item carries a kind with its value. A scalar passes
// between the languages exactly; a JSON value reaches TinyFugue as its text.

// VarKind is what an item's value is.
type VarKind int

const (
	KindNull   VarKind = iota // no value
	KindBool                  // true or false
	KindInt                   // a 64-bit integer
	KindReal                  // a floating-point number
	KindString                // text
	KindJSON                  // a list or an object, as JSON text
)

func (k VarKind) String() string {
	switch k {
	case KindBool:
		return "bool"
	case KindInt:
		return "int"
	case KindReal:
		return "real"
	case KindString:
		return "string"
	case KindJSON:
		return "json"
	}
	return "null"
}

// VarValue is one typed value. Only the field for its Kind is meaningful.
type VarValue struct {
	Kind VarKind
	B    bool
	I    int64
	F    float64
	S    string // a string, or the JSON text of a KindJSON value
}

func VarNull() VarValue           { return VarValue{} }
func VarBool(b bool) VarValue     { return VarValue{Kind: KindBool, B: b} }
func VarInt(i int64) VarValue     { return VarValue{Kind: KindInt, I: i} }
func VarReal(f float64) VarValue  { return VarValue{Kind: KindReal, F: f} }
func VarString(s string) VarValue { return VarValue{Kind: KindString, S: s} }

// JSONValue is a list or an object. It fails if text is not valid JSON.
func JSONValue(text string) (VarValue, error) {
	if !json.Valid([]byte(text)) {
		return VarValue{}, fmt.Errorf("not valid JSON: %q", text)
	}
	return VarValue{Kind: KindJSON, S: text}, nil
}

// Equal reports whether two values are the same kind and the same value.
func (v VarValue) Equal(o VarValue) bool { return v == o }

// String is the value as TinyFugue sees it: the text a /set would store.
func (v VarValue) String() string {
	switch v.Kind {
	case KindBool:
		if v.B {
			return "1"
		}
		return "0"
	case KindInt:
		return strconv.FormatInt(v.I, 10)
	case KindReal:
		return strconv.FormatFloat(v.F, 'g', -1, 64)
	case KindString, KindJSON:
		return v.S
	}
	return ""
}

// fromTF types a TinyFugue variable's text by its content: an integer, then a real, else a string.
// TinyFugue stores no type with a user variable, so the content is all there is to go on.
func fromTF(s string) VarValue {
	if t := strings.TrimSpace(s); t != "" {
		if i, err := strconv.ParseInt(t, 10, 64); err == nil {
			return VarInt(i)
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return VarReal(f)
		}
	}
	return VarString(s)
}

// resolveTF reads TinyFugue's text as the kind an item declares, so a script's "on", "1" and "yes" are all
// the boolean true to a package. TinyFugue is never refused: text that does not fit the declared kind
// stays a string rather than failing. An item with no declared kind is typed by its content (fromTF).
func resolveTF(kind VarKind, declared bool, s string) VarValue {
	if !declared {
		return fromTF(s)
	}
	t := strings.TrimSpace(s)
	switch kind {
	case KindBool:
		switch strings.ToLower(t) {
		case "", "0", "off", "no", "false":
			return VarBool(false)
		}
		return VarBool(true)
	case KindInt:
		if i, err := strconv.ParseInt(t, 10, 64); err == nil {
			return VarInt(i)
		}
	case KindReal:
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return VarReal(f)
		}
	case KindJSON:
		if v, err := JSONValue(s); err == nil {
			return v
		}
	}
	return VarString(s)
}
