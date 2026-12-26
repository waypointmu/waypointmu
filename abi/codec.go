// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/ui/qss"
)

// The pure text codecs: base64, hex, url and color. No I/O and no permissions.

const maxCodecBytes = 4 << 20

// codecText is argument i as a string inside the size limit.
func codecText(a Args, i int, name string) (string, error) {
	s, ok := a.at(i).(string)
	if !ok {
		return "", &ArgError{Arg: i, Msg: name + " must be a string"}
	}
	if len(s) > maxCodecBytes {
		return "", &ArgError{Arg: i, Msg: fmt.Sprintf("%s is over %d bytes", name, maxCodecBytes)}
	}
	return s, nil
}

// decodedText is the bytes a decoder made, as a script's string. A Lua string holds any bytes; a
// JavaScript string cannot, so there bytes that are not UTF-8 are an error.
func decodedText(c Ctx, b []byte) (any, error) {
	if c.Language() == "js" && !utf8.Valid(b) {
		return nil, errors.New("the result is not UTF-8 text (use atob for bytes)")
	}
	return string(b), nil
}

func decodeBase64Loose(s string) ([]byte, error) {
	s = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\r', '\n':
			return -1
		case '-':
			return '+'
		case '_':
			return '/'
		}
		return r
	}, s)
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}

// percentEncode leaves only RFC 3986's unreserved characters.
func percentEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// cssColor reads a CSS colour. #rgba and #rrggbbaa have the alpha last, as CSS writes them (Qt
// style sheets, which ui/qss reads, have it first).
func cssColor(s string) (qss.Color, bool) {
	s = strings.TrimSpace(s)
	if h, ok := strings.CutPrefix(s, "#"); ok && (len(h) == 4 || len(h) == 8) {
		if len(h) == 4 {
			h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2], h[3], h[3]})
		}
		n, err := strconv.ParseUint(h, 16, 32)
		return qss.Color{R: uint8(n >> 24), G: uint8(n >> 16), B: uint8(n >> 8), A: uint8(n)}, err == nil
	}
	return qss.ParseColor(s)
}

func cssHex(r, g, b, a uint8) string {
	if a == 255 {
		return fmt.Sprintf("#%02x%02x%02x", r, g, b)
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", r, g, b, a)
}

func init() {
	str := func(name, doc string) Param { return Param{Name: name, Type: "string", Doc: doc} }
	entry := func(path, doc, detail, result string, params []Param, js, lua string, h func(Ctx, Args) (any, error)) *Entry {
		return &Entry{Path: path, Kind: Sync, Global: true, Raise: true, Params: params, Result: result,
			PermDoc: "none", Doc: doc, Detail: detail, Examples: []Example{{JS: js, Lua: lua}}, Handler: h}
	}
	textCall := func(f func(c Ctx, s string, a Args) (any, error)) func(Ctx, Args) (any, error) {
		return func(c Ctx, a Args) (any, error) {
			s, err := codecText(a, 0, "text")
			if err != nil {
				return nil, err
			}
			return f(c, s, a)
		}
	}
	text := []Param{str("text", "The text (in Lua, any bytes).")}
	Register(
		entry("base64.encode", "Writes text as base64.", "Lua strings may hold any bytes; a JavaScript string is written as UTF-8. With url = true: the URL alphabet and no padding.", "string",
			[]Param{str("text", "The text (in Lua, any bytes)."), {Name: "options", Type: "object", Optional: true, TS: "{ url?: boolean }", Doc: "url: the URL-safe form."}},
			`base64.encode("hi")`, `base64.encode("hi")`,
			textCall(func(_ Ctx, s string, a Args) (any, error) {
				opts, _ := a.at(1).(map[string]any)
				if u, _ := opts["url"].(bool); u {
					return base64.RawURLEncoding.EncodeToString([]byte(s)), nil
				}
				return base64.StdEncoding.EncodeToString([]byte(s)), nil
			})),
		entry("base64.decode", "Reads base64.", "Either alphabet, padded or not; white space is skipped. In JavaScript the result must be UTF-8 (atob gives bytes).", "string",
			text, `base64.decode("aGk=")`, `base64.decode("aGk=")`,
			textCall(func(c Ctx, s string, _ Args) (any, error) {
				b, err := decodeBase64Loose(s)
				if err != nil {
					return nil, errors.New("not base64")
				}
				return decodedText(c, b)
			})),
		entry("hex.encode", "Writes the bytes of a text as hexadecimal.", "", "string", text, `hex.encode("hi")`, `hex.encode("hi")`,
			textCall(func(_ Ctx, s string, _ Args) (any, error) { return hex.EncodeToString([]byte(s)), nil })),
		entry("hex.decode", "Reads hexadecimal.", "In JavaScript the result must be UTF-8.", "string", text, `hex.decode("6869")`, `hex.decode("6869")`,
			textCall(func(c Ctx, s string, _ Args) (any, error) {
				b, err := hex.DecodeString(s)
				if err != nil {
					return nil, errors.New("not hexadecimal")
				}
				return decodedText(c, b)
			})),
		entry("url.encode", "Percent-encodes a text for use in a URL.", "Everything but letters, digits and - . _ ~ is encoded.", "string", text, `url.encode("a b&c")`, `url.encode("a b&c")`,
			textCall(func(_ Ctx, s string, _ Args) (any, error) { return percentEncode(s), nil })),
		entry("url.decode", "Reads percent-encoding.", "A + stays a +. A % that is not followed by two hex digits is an error.", "string", text, `url.decode("a%20b")`, `url.decode("a%20b")`,
			textCall(func(c Ctx, s string, _ Args) (any, error) {
				d, err := url.PathUnescape(s)
				if err != nil {
					return nil, errors.New("bad percent-encoding")
				}
				return decodedText(c, []byte(d))
			})),
		entry("url.parse", "Splits a URL into its parts.", "Returns {scheme, user, host, port, path, query, fragment, params}; a part that is absent is an empty string. params has the first value of each name. Nothing is fetched. JavaScript also has URL.", "object",
			text, `url.parse("https://h.test/p?q=1").params.q`, `url.parse("https://h.test/p?q=1").params.q`,
			textCall(func(_ Ctx, s string, _ Args) (any, error) {
				u, err := url.Parse(s)
				if err != nil {
					return nil, errors.New("not a URL")
				}
				params := map[string]any{}
				for k, v := range u.Query() {
					params[k] = v[0]
				}
				user, path := "", u.Path
				if u.User != nil {
					user = u.User.Username()
				}
				if u.Opaque != "" {
					path = u.Opaque
				}
				return map[string]any{"scheme": u.Scheme, "user": user, "host": u.Hostname(), "port": u.Port(), "path": path,
					"query": u.RawQuery, "fragment": u.Fragment, "params": params}, nil
			})),
		entry("color.parse", "Reads a CSS colour.", "#rgb, #rgba, #rrggbb, #rrggbbaa, rgb(), rgba(), hsl(), hsla(), hsv() and colour names. Returns {r, g, b, a, hex} (r g b a are 0 to 255), or nothing when it is not a colour.", "object",
			[]Param{str("color", "The colour.")}, `color.parse("hsl(0, 100%, 50%)").hex`, `color.parse("hsl(0, 100%, 50%)").hex`,
			textCall(func(_ Ctx, s string, _ Args) (any, error) {
				c, ok := cssColor(s)
				if !ok {
					return nil, nil
				}
				return map[string]any{"r": float64(c.R), "g": float64(c.G), "b": float64(c.B), "a": float64(c.A), "hex": cssHex(c.R, c.G, c.B, c.A)}, nil
			})),
		entry("color.hex", "Writes a colour from its parts as #rrggbb (#rrggbbaa when not opaque).", "Each part is 0 to 255; others are clamped.", "string",
			[]Param{{Name: "r", Type: "number", Doc: "Red."}, {Name: "g", Type: "number", Doc: "Green."}, {Name: "b", Type: "number", Doc: "Blue."}, {Name: "a", Type: "number", Optional: true, Doc: "Alpha."}},
			`color.hex(255, 128, 0)`, `color.hex(255, 128, 0)`,
			func(_ Ctx, a Args) (any, error) {
				v := [4]uint8{0, 0, 0, 255}
				for i := range v {
					n, ok := a.at(i).(float64)
					if !ok {
						if i == 3 && a.at(i) == nil {
							continue
						}
						return nil, &ArgError{Arg: i, Msg: "a colour part must be a number"}
					}
					if !math.IsNaN(n) {
						v[i] = uint8(math.Round(math.Max(0, math.Min(255, n))))
					} else {
						v[i] = 0
					}
				}
				return cssHex(v[0], v[1], v[2], v[3]), nil
			}),
	)
}
