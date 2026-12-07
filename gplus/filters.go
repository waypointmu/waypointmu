// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// maxText bounds the text a value becomes.
const maxText = 64 << 10

// Text is the text of a data value: integers without a decimal point, arrays joined with
// ", ", objects as JSON with sorted keys, a missing value as "".
func Text(v any) string {
	var s string
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		s = x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return Text(f)
		}
		return x.String()
	case []any:
		var b strings.Builder
		for i, e := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			if b.WriteString(Text(e)); b.Len() > maxText {
				break
			}
		}
		s = b.String()
	default:
		b, _ := json.Marshal(x)
		s = string(b)
	}
	if len(s) > maxText {
		s = strings.ToValidUTF8(s[:maxText], "")
	}
	return s
}

func number(s string) (float64, bool) {
	if strings.ContainsAny(s, "xXpP_nNiI") { // no hex, NaN or Inf
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil && !math.IsInf(f, 0)
}

func asciiCase(s string, upper bool) string {
	from, to := byte('a'), byte('z')
	if !upper {
		from, to = 'A', 'Z'
	}
	b := []byte(s)
	for i, c := range b {
		if c >= from && c <= to {
			b[i] = c ^ 0x20
		}
	}
	return string(b)
}

func si(x float64, unit string) string {
	prefixes := []string{"", "k", "M", "G", "T", "P"}
	neg := x < 0
	x = math.Abs(x)
	i := 0
	// the prefix is chosen after rounding: 999.96 W is 1 kW
	for i < len(prefixes)-1 {
		r, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 1, 64), 64)
		if r < 1000 {
			break
		}
		x /= 1000
		i++
	}
	s := strings.TrimSuffix(strconv.FormatFloat(x, 'f', 1, 64), ".0")
	if neg && s != "0" {
		s = "-" + s
	}
	return s + " " + prefixes[i] + unit
}

// applyFilter applies one filter of section 3.2.2. An unknown filter passes the value through.
func applyFilter(f, v string, present bool) string {
	switch {
	case f == "upper":
		return asciiCase(v, true)
	case f == "lower":
		return asciiCase(v, false)
	case f == "%d":
		if x, ok := number(v); ok {
			r := math.Round(x)
			if r == 0 {
				return "0"
			}
			return strconv.FormatFloat(r, 'f', 0, 64)
		}
	case len(f) == 4 && strings.HasPrefix(f, "%.") && f[3] == 'f' && f[2] >= '0' && f[2] <= '6':
		if x, ok := number(v); ok {
			return strconv.FormatFloat(x, 'f', int(f[2]-'0'), 64)
		}
	case strings.HasPrefix(f, "si:"):
		if x, ok := number(v); ok {
			return si(x, f[3:])
		}
	case strings.HasPrefix(f, "default:"):
		if !present || v == "" {
			return f[len("default:"):]
		}
	case strings.HasPrefix(f, "map:"):
		def := ""
		for pair := range strings.SplitSeq(f[len("map:"):], ",") {
			k, val, ok := strings.Cut(pair, "=")
			switch {
			case !ok:
			case k == v:
				return val
			case k == "*":
				def = val
			}
		}
		return def
	}
	return v
}

func filtered(raw any, filters []string) string {
	present := raw != nil
	s := Text(raw)
	for _, f := range filters {
		s = applyFilter(f, s, present)
		present = present || s != ""
		if len(s) > maxText {
			s = strings.ToValidUTF8(s[:maxText], "")
		}
	}
	return s
}

// lookup follows a dot path into a document. An empty path is the whole document.
func lookup(doc any, path string) any {
	if path == "" {
		return doc
	}
	for part := range strings.SplitSeq(path, ".") {
		switch x := doc.(type) {
		case map[string]any:
			doc = x[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			doc = x[i]
		default:
			return nil
		}
	}
	return doc
}
