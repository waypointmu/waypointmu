// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"hash"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
)

// The browser-style names (api_stdnames_prelude.go, WEBAPIS_SECURITY.md "Standard names") and the
// three host primitives they need: random bytes, digests and the navigator facts. Everything else
// is pure JavaScript over the existing wpmu.* primitives.
const (
	maxRandomBytes = 64 * 1024        // per call, as crypto.getRandomValues
	maxDigestBytes = 16 * 1024 * 1024 // per crypto.subtle.digest input
)

var stdNamesAPI = []APIEntry{
	{"crypto.random", Sync, []string{"n"}},
	{"crypto.digest", Async, []string{"algo", "data"}},
	{"navigator.info", Sync, nil},
}

func init() {
	API = append(API, stdNamesAPI...)
	// crypto.random(n): n bytes (1..65536) from crypto/rand, base64.
	syncFns["crypto.random"] = func(_ *Realm, a args) (any, error) {
		n := int(a.num(0))
		if n < 1 || n > maxRandomBytes {
			return nil, errors.New("random: n must be 1..65536")
		}
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		return base64.StdEncoding.EncodeToString(b), nil
	}
	// crypto.digest(algo, base64): the SHA-1/256/384/512 digest of the bytes, base64.
	asyncFns["crypto.digest"] = func(_ *Realm, a args, done func(any, error)) {
		var h hash.Hash
		switch a.str(0) {
		case "SHA-1":
			h = sha1.New()
		case "SHA-256":
			h = sha256.New()
		case "SHA-384":
			h = sha512.New384()
		case "SHA-512":
			h = sha512.New()
		default:
			done(nil, errors.New("digest: unsupported algorithm"))
			return
		}
		s := a.str(1)
		if len(s) > maxDigestBytes/3*4+8 {
			done(nil, errors.New("digest: input is larger than 16 MiB"))
			return
		}
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(b) > maxDigestBytes {
			done(nil, errors.New("digest: invalid input"))
			return
		}
		h.Write(b)
		done(base64.StdEncoding.EncodeToString(h.Sum(nil)), nil)
	}
	// navigator.info(): the little navigator exposes: waypointmu version, front end, platform, language.
	syncFns["navigator.info"] = func(r *Realm, _ args) (any, error) {
		o := r.rt.rs.o
		v := ""
		if o.Cache != nil {
			v = o.Cache.Version
		}
		if v == "" {
			v = buildVersion() // headless and hosts without a code cache still have a version
		}
		return map[string]any{"version": v, "front": o.Front, "platform": navPlatform(), "language": navLanguage()}, nil
	}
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

// navLanguage is the locale of the environment as a BCP 47 tag ("en_US.UTF-8" is "en-US"); en-US when unset or C.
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

// buildVersion is this build's waypointmu version: the module's when it is a dependency, the main
// module's when this is the waypointmu binary, "dev" for a development build or a test.
func buildVersion() string {
	if v := moduleVersion("github.com/waypointmu/waypointmu"); v != "unknown" && v != "" && v != "(devel)" {
		return v
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}
