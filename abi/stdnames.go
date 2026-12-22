// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"hash"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"unicode/utf8"
)

// The pure helpers behind the browser-style names (crypto, encoding, navigator): no permission,
// no state. They are the first entries written once for both engines.

const (
	maxRandomBytes = 64 * 1024        // per call, as crypto.getRandomValues
	maxDigestBytes = 16 * 1024 * 1024 // per crypto.subtle.digest input
)

// decode64 reads a base64 string or a list of them as the bytes, parts concatenated.
func decode64(v any) ([]byte, error) {
	var parts []string
	switch x := v.(type) {
	case string:
		parts = []string{x}
	case []any:
		for _, e := range x {
			s, ok := e.(string)
			if !ok {
				return nil, errors.New("base64: input must be a string or an array of strings")
			}
			parts = append(parts, s)
		}
	default:
		return nil, errors.New("base64: input must be a string or an array of strings")
	}
	var out []byte
	for _, p := range parts {
		b, err := base64.StdEncoding.DecodeString(p)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}

// BuildVersion is this build's version: the main module's, "dev" for a development build or a test.
func BuildVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

func navPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "MacIntel"
	case "windows":
		return "Win32"
	case "linux":
		return "Linux"
	}
	return ""
}

func navLanguage() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := os.Getenv(k)
		if i := strings.IndexAny(v, ".@"); i >= 0 {
			v = v[:i]
		}
		if v == "" || v == "C" || v == "POSIX" || len(v) > 35 {
			continue
		}
		return strings.ReplaceAll(v, "_", "-")
	}
	return "en-US"
}

func init() {
	Register(
		&Entry{Path: "crypto.random", Kind: Sync, Params: []Param{{Name: "n", Type: "number"}}, Result: "string",
			PermDoc: "none",
			Doc:     "Returns n secure random bytes (1 to 65536) as base64; backs crypto.getRandomValues and crypto.randomUUID (api_stdnames.go).",
			Handler: func(_ Ctx, a Args) (any, error) {
				n := int(a.Num(0))
				if n < 1 || n > maxRandomBytes {
					return nil, errors.New("random: n must be 1..65536")
				}
				b := make([]byte, n)
				if _, err := rand.Read(b); err != nil {
					return nil, err
				}
				return base64.StdEncoding.EncodeToString(b), nil
			}},
		&Entry{Path: "crypto.digest", Kind: Async, Params: []Param{{Name: "algo", Type: "string"}, {Name: "data", Type: "string"}}, Result: "string",
			PermDoc: "none",
			Doc:     "Promise of the base64 SHA-1, SHA-256, SHA-384 or SHA-512 digest of base64 input (up to 16 MiB); backs crypto.subtle.digest (api_stdnames.go).",
			Handler: func(_ Ctx, a Args) (any, error) {
				var h hash.Hash
				switch a.Str(0) {
				case "SHA-1":
					h = sha1.New()
				case "SHA-256":
					h = sha256.New()
				case "SHA-384":
					h = sha512.New384()
				case "SHA-512":
					h = sha512.New()
				default:
					return nil, errors.New("digest: unsupported algorithm")
				}
				s := a.Str(1)
				if len(s) > maxDigestBytes/3*4+8 {
					return nil, errors.New("digest: input is larger than 16 MiB")
				}
				b, err := base64.StdEncoding.DecodeString(s)
				if err != nil || len(b) > maxDigestBytes {
					return nil, errors.New("digest: invalid input")
				}
				h.Write(b)
				return base64.StdEncoding.EncodeToString(h.Sum(nil)), nil
			}},
		&Entry{Path: "crypto.sha256", Kind: Sync, Params: []Param{{Name: "input", Type: "any"}}, Result: "string",
			PermDoc: "none",
			Doc:     "Returns the hex SHA-256 of a string.",
			Handler: func(_ Ctx, a Args) (any, error) {
				var b []byte
				switch x := a.at(0).(type) {
				case string:
					b = []byte(x)
				case map[string]any:
					v, ok := x["base64"]
					if !ok || v == nil {
						return nil, errors.New("sha256: input must be a string or {base64}")
					}
					var err error
					if b, err = decode64(v); err != nil {
						return nil, err
					}
				default:
					return nil, errors.New("sha256: input must be a string or {base64}")
				}
				s := sha256.Sum256(b)
				return hex.EncodeToString(s[:]), nil
			}},
		&Entry{Path: "encoding.base64ToText", Kind: Sync, Params: []Param{{Name: "b64", Type: "any"}}, Result: "string",
			PermDoc: "none",
			Doc:     "Decodes a base64 string to UTF-8 text.",
			Handler: func(_ Ctx, a Args) (any, error) {
				if len(a) < 1 {
					return nil, errors.New("base64: missing input")
				}
				b, err := decode64(a[0])
				if err != nil {
					return nil, err
				}
				if !utf8.Valid(b) {
					return nil, errors.New("base64ToText: not UTF-8")
				}
				return string(b), nil
			}},
		&Entry{Path: "navigator.info", Kind: Sync, Params: []Param{}, Result: "object",
			PermDoc: "none",
			Doc:     "Returns {version, front, platform, language} for the navigator global (api_stdnames.go).",
			Handler: func(c Ctx, _ Args) (any, error) {
				v := c.Version()
				if v == "" {
					v = BuildVersion()
				}
				return map[string]any{"version": v, "front": c.Front(), "platform": navPlatform(), "language": navLanguage()}, nil
			}},
	)
}
