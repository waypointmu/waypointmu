// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// stdnames.go: the small JS functions Lua lacked, with the same names, arguments and results
// (lang/js api_stdnames.go, api_claim.go, api.go):
//
//	wpmu.crypto.random(n)              -> n bytes (1..65536) as base64
//	wpmu.crypto.digest(algo, base64)   -> the SHA-1/256/384/512 digest of the bytes, base64
//	wpmu.crypto.sha256(input)          -> hex SHA-256 of a string or of {base64 = string | {string...}}
//	wpmu.encoding.base64ToText(b64)    -> the decoded bytes, parts of a list concatenated, as UTF-8 text
//	wpmu.navigator.info()              -> {version, front, platform, language}
//	wpmu.perm.has(cap)                 -> whether this script holds the permission cap
//	wpmu.log.info/warn/error(text)     (wpmu.log(text [, level]) still works: log is a callable table)
//
// Errors are nil and a message. wpmu.perm.request is not offered: it waits for the player's
// answer, and Lua has no promise (the first use of a guarded call asks, as before).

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

	"github.com/waypointmu/gmcpkg"
	glua "github.com/waypointmu/gopher-lua"
)

const (
	maxRandomBytes = 64 * 1024
	maxDigestBytes = 16 * 1024 * 1024
)

func (r *Runtime) stdNames(L *glua.LState, so *scriptEnv, sq *glua.LTable) {
	fail := func(L *glua.LState, err error) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	// decode64 reads a base64 string or a list of them.
	decode64 := func(v glua.LValue) ([]byte, error) {
		var parts []string
		switch x := v.(type) {
		case glua.LString:
			parts = []string{string(x)}
		case *glua.LTable:
			for i := 1; i <= x.Len(); i++ {
				s, ok := x.RawGetInt(i).(glua.LString)
				if !ok {
					return nil, errors.New("base64: input must be a string or an array of strings")
				}
				parts = append(parts, string(s))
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

	crypto := L.CreateTable(0, 3)
	crypto.RawSetString("random", L.NewFunction(func(L *glua.LState) int {
		n := int(L.CheckNumber(1))
		if n < 1 || n > maxRandomBytes {
			return fail(L, errors.New("random: n must be 1..65536"))
		}
		b := make([]byte, n)
		if _, err := rand.Read(b); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LString(base64.StdEncoding.EncodeToString(b)))
		return 1
	}))
	crypto.RawSetString("digest", L.NewFunction(func(L *glua.LState) int {
		var h hash.Hash
		switch L.CheckString(1) {
		case "SHA-1":
			h = sha1.New()
		case "SHA-256":
			h = sha256.New()
		case "SHA-384":
			h = sha512.New384()
		case "SHA-512":
			h = sha512.New()
		default:
			return fail(L, errors.New("digest: unsupported algorithm"))
		}
		s := L.CheckString(2)
		if len(s) > maxDigestBytes/3*4+8 {
			return fail(L, errors.New("digest: input is larger than 16 MiB"))
		}
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil || len(b) > maxDigestBytes {
			return fail(L, errors.New("digest: invalid input"))
		}
		h.Write(b)
		L.Push(glua.LString(base64.StdEncoding.EncodeToString(h.Sum(nil))))
		return 1
	}))
	crypto.RawSetString("sha256", L.NewFunction(func(L *glua.LState) int {
		var b []byte
		switch x := L.Get(1).(type) {
		case glua.LString:
			b = []byte(x)
		case *glua.LTable:
			v := x.RawGetString("base64")
			if v == glua.LNil {
				return fail(L, errors.New("sha256: input must be a string or {base64}"))
			}
			var err error
			if b, err = decode64(v); err != nil {
				return fail(L, err)
			}
		default:
			return fail(L, errors.New("sha256: input must be a string or {base64}"))
		}
		s := sha256.Sum256(b)
		L.Push(glua.LString(hex.EncodeToString(s[:])))
		return 1
	}))
	sq.RawSetString("crypto", crypto)

	enc := L.CreateTable(0, 1)
	enc.RawSetString("base64ToText", L.NewFunction(func(L *glua.LState) int {
		b, err := decode64(L.Get(1))
		if err != nil {
			return fail(L, err)
		}
		if !utf8.Valid(b) {
			return fail(L, errors.New("base64ToText: not UTF-8"))
		}
		L.Push(glua.LString(b))
		return 1
	}))
	sq.RawSetString("encoding", enc)

	nav := L.CreateTable(0, 1)
	nav.RawSetString("info", L.NewFunction(func(L *glua.LState) int {
		t := L.CreateTable(0, 4)
		t.RawSetString("version", glua.LString(buildVersion()))
		t.RawSetString("front", glua.LString(r.opts.Front))
		t.RawSetString("platform", glua.LString(navPlatform()))
		t.RawSetString("language", glua.LString(navLanguage()))
		L.Push(t)
		return 1
	}))
	sq.RawSetString("navigator", nav)

	pt := L.CreateTable(0, 1)
	pt.RawSetString("has", L.NewFunction(func(L *glua.LState) int {
		cap := L.CheckString(1)
		if strings.HasPrefix(cap, "exec:") {
			L.Push(glua.LFalse) // Lua has no wpmu.exec
			return 1
		}
		L.Push(glua.LBool(r.may(so, gmcpkg.EnginePermission(cap))))
		return 1
	}))
	sq.RawSetString("perm", pt)

	// wpmu.log stays callable; the JS names are its fields
	logFn, _ := sq.RawGetString("log").(*glua.LFunction)
	if logFn != nil {
		lt := L.CreateTable(0, 3)
		for _, lvl := range []string{"info", "warn", "error"} {
			lvl := lvl
			lt.RawSetString(lvl, L.NewFunction(func(L *glua.LState) int {
				L.Push(logFn)
				L.Push(L.Get(1))
				L.Push(glua.LString(lvl))
				L.Call(2, 0)
				return 0
			}))
		}
		mt := L.CreateTable(0, 1)
		mt.RawSetString("__call", L.NewFunction(func(L *glua.LState) int {
			n := L.GetTop()
			L.Push(logFn)
			for i := 2; i <= n; i++ {
				L.Push(L.Get(i))
			}
			L.Call(n-1, 0)
			return 0
		}))
		L.SetMetatable(lt, mt)
		sq.RawSetString("log", lt)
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

func buildVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}
