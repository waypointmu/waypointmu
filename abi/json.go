// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// The limits of json.encode and json.decode, the same in every language. A decoded tree is built
// outside the script's memory limit, so the count of values is capped too.
const (
	MaxJSONBytes  = 4 << 20
	MaxJSONDepth  = 128
	MaxJSONValues = 200_000
)

// CheckJSON says whether text is one JSON value inside the limits.
func CheckJSON(text string) error {
	if len(text) > MaxJSONBytes {
		return fmt.Errorf("the text is over %d bytes", MaxJSONBytes)
	}
	// depth and count first: cheap, and it keeps a hostile text away from the parser
	depth, values, inString := 0, 1, false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if inString {
			if c == '\\' {
				i++
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
			values++
			if depth > MaxJSONDepth {
				return fmt.Errorf("nested over %d deep", MaxJSONDepth)
			}
		case '}', ']':
			depth--
		case ',':
			values++
		}
		if values > MaxJSONValues {
			return fmt.Errorf("over %d values", MaxJSONValues)
		}
	}
	if !json.Valid([]byte(text)) {
		var v any
		err := json.Unmarshal([]byte(text), &v)
		var se *json.SyntaxError
		if errors.As(err, &se) {
			return fmt.Errorf("not JSON at byte %d: %s", se.Offset, se.Error())
		}
		return errors.New("not JSON")
	}
	return nil
}

// WriteJSONString writes s as JSON.stringify writes it: only quotes, backslashes and control
// characters are escaped. Bytes that are not UTF-8 become U+FFFD.
func WriteJSONString(b *bytes.Buffer, s string) {
	const hexDigits = "0123456789abcdef"
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c >= utf8.RuneSelf {
			r, n := utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && n == 1 {
				b.WriteRune(utf8.RuneError)
			} else {
				b.WriteString(s[i : i+n])
			}
			i += n
			continue
		}
		switch c {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if c < 0x20 {
				b.WriteString(`\u00`)
				b.WriteByte(hexDigits[c>>4])
				b.WriteByte(hexDigits[c&15])
			} else {
				b.WriteByte(c)
			}
		}
		i++
	}
	b.WriteByte('"')
}

// JSONNumber is f as JSON.stringify writes it: NaN and the infinities are null, -0 is 0.
func JSONNumber(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "null"
	}
	if f == 0 {
		return "0"
	}
	out, _ := json.Marshal(f) // encoding/json formats floats as ECMAScript does
	return string(out)
}

// IndentJSON applies an indent option (the number of spaces, at most 8) to compact JSON.
func IndentJSON(compact []byte, indent float64) (string, error) {
	n := 0
	if indent >= 1 {
		n = int(math.Min(indent, 8))
	}
	if n == 0 {
		return string(compact), nil
	}
	if indentedSize(compact, n) > MaxJSONBytes { // before it is made: depth times lines is much larger
		return "", fmt.Errorf("the text is over %d bytes", MaxJSONBytes)
	}
	var b bytes.Buffer
	if err := json.Indent(&b, compact, "", strings.Repeat(" ", n)); err != nil {
		return "", err
	}
	return b.String(), nil
}

// indentedSize is how long json.Indent makes compact JSON with n spaces a level.
func indentedSize(compact []byte, n int) int {
	size, depth, inString := len(compact), 0, false
	for i := 0; i < len(compact); i++ {
		c := compact[i]
		if inString {
			if c == '\\' {
				i++
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case ':':
			size++
		case ',':
			size += 1 + depth*n
		case '{', '[':
			if i+1 < len(compact) && (compact[i+1] == '}' || compact[i+1] == ']') {
				i++ // an empty one stays on its line
				continue
			}
			depth++
			size += 1 + depth*n
		case '}', ']':
			depth--
			size += 1 + depth*n
		}
		if size > MaxJSONBytes {
			break
		}
	}
	return size
}

// The handlers here serve JavaScript, whose arguments arrive as the script's own JSON text (key
// order kept). Lua has an adapter of its own (lang/lua/json.go): a Lua table cannot cross the
// plain-value conversion without losing its key order and the difference between [] and {}.
func init() {
	Register(
		&Entry{
			Path: "json.encode", Kind: Sync, Global: true, Raise: true, Tier: Adapter, Family: FamData, Contract: "json",
			Params: []Param{
				{Name: "value", Type: "json", TS: "unknown", Doc: "What to write."},
				{Name: "options", Type: "object", Optional: true, TS: "{ indent?: number; sortKeys?: boolean }", Doc: "indent: spaces per level (0 to 8). sortKeys: write object keys sorted, not in the order they were first set."},
			},
			Result: "string", ResultDoc: "The JSON text.", PermDoc: "none",
			Doc:      "Writes a value as JSON text.",
			Detail:   "Object keys keep the order they were first set in, integer-like keys first and ascending, as JSON.stringify does. NaN and infinities are null. In Lua an empty table is {} unless it came from json.decode or json.array, and json.null writes null. At most 4 MiB, 128 deep, 200000 values.",
			Examples: []Example{{JS: `json.encode({b: 1, a: []})`, Lua: `json.encode({ b = 1, a = json.array({}) })`}},
			Handler: func(_ Ctx, a Args) (any, error) {
				raw, _ := a.at(0).(json.RawMessage)
				if raw == nil {
					raw = json.RawMessage("null")
				}
				if err := CheckJSON(string(raw)); err != nil {
					return nil, err
				}
				opts, _ := a.at(1).(map[string]any)
				if sorted, _ := opts["sortKeys"].(bool); sorted {
					var v any
					d := json.NewDecoder(bytes.NewReader(raw))
					d.UseNumber()
					if err := d.Decode(&v); err != nil {
						return nil, err
					}
					var b bytes.Buffer
					writeSortedJSON(&b, v)
					raw = b.Bytes()
				}
				var compact bytes.Buffer
				if err := json.Compact(&compact, raw); err != nil {
					return nil, err
				}
				indent, _ := opts["indent"].(float64)
				return IndentJSON(compact.Bytes(), indent)
			},
		},
		&Entry{
			Path: "json.decode", Kind: Sync, Global: true, Raise: true, Tier: Adapter, Family: FamData, Contract: "json",
			Params: []Param{
				{Name: "text", Type: "string", Doc: "The JSON text."},
				{Name: "options", Type: "object", Optional: true, TS: "{ keepNull?: boolean }", Doc: "Lua only. keepNull: every null is json.null, also in objects and at the top."},
			},
			Result: "any", ResultDoc: "The value.", PermDoc: "none",
			Doc:      "Reads JSON text.",
			Detail:   "A mistake throws with its byte position. In Lua objects keep their key order, arrays are marked (so an empty one is written back as []), null in an array is json.null and a null member is left out. At most 4 MiB, 128 deep, 200000 values.",
			Examples: []Example{{JS: `const v = json.decode('{"a":[]}')`, Lua: `local v = json.decode('{"a":[]}')`}},
			Handler: func(_ Ctx, a Args) (any, error) {
				s, ok := a.at(0).(string)
				if !ok {
					return nil, &ArgError{Arg: 0, Msg: "text must be a string"}
				}
				if err := CheckJSON(s); err != nil {
					return nil, err
				}
				return json.RawMessage(s), nil
			},
		},
	)
}

// writeSortedJSON writes a decoded value (numbers as json.Number) with its keys sorted.
func writeSortedJSON(b *bytes.Buffer, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		fmt.Fprint(b, x)
	case json.Number:
		b.WriteString(x.String())
	case string:
		WriteJSONString(b, x)
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			writeSortedJSON(b, e)
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			WriteJSONString(b, k)
			b.WriteByte(':')
			writeSortedJSON(b, x[k])
		}
		b.WriteByte('}')
	}
}
