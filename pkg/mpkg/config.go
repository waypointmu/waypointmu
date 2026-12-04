// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"fmt"
	"strings"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// ReadConfig runs a package's config.lua the way Mudlet's Host::getPackageConfig does: in a bare
// Lua state (base, table, string and math, without the functions that reach files, modules or
// the environment), stopped after a second, and returns every global whose key is a string and
// whose value is a string or a number. mpackage, title, version, author, description, icon,
// created and dependencies are the fields Mudlet's package manager shows.
func ReadConfig(src string) (map[string]string, error) {
	L := glua.NewState(glua.Options{SkipOpenLibs: true})
	defer L.Close()
	for _, lib := range []struct {
		name string
		fn   glua.LGFunction
	}{{glua.BaseLibName, glua.OpenBase}, {glua.TabLibName, glua.OpenTable}, {glua.StringLibName, glua.OpenString}, {glua.MathLibName, glua.OpenMath}} {
		L.Push(L.NewFunction(lib.fn))
		L.Push(glua.LString(lib.name))
		L.Call(1, 0)
	}
	g := L.Get(glua.GlobalsIndex).(*glua.LTable)
	for _, n := range []string{"dofile", "loadfile", "load", "loadstring", "require", "module", "io", "os", "debug",
		"getfenv", "setfenv", "collectgarbage", "rawget", "rawset", "rawequal", "package", "_VERSION", "print"} {
		g.RawSetString(n, glua.LNil)
	}
	before := map[string]bool{}
	g.ForEach(func(k, _ glua.LValue) { before[k.String()] = true })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	L.SetContext(ctx)
	fn, err := L.LoadString(src)
	if err != nil {
		return nil, fmt.Errorf("config.lua: %w", err)
	}
	L.Push(fn)
	if err := L.PCall(0, 0, nil); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("config.lua: it ran for too long and was stopped")
		}
		return nil, fmt.Errorf("config.lua: %w", err)
	}
	out := map[string]string{}
	g.ForEach(func(k, v glua.LValue) {
		ks, ok := k.(glua.LString)
		if !ok || (before[string(ks)] && string(ks) != "mpackage") {
			return
		}
		switch v := v.(type) {
		case glua.LString:
			out[string(ks)] = string(v)
		case glua.LNumber:
			out[string(ks)] = v.String()
		}
	})
	return out, nil
}

// SanitizeName is Mudlet's Host::sanitizePackageName: the last path element without the
// .trigger, .xml, .zip and .mpackage endings (repeated until nothing changes) and backslashes.
func SanitizeName(s string) string {
	prev := ""
	for s != prev {
		prev = s
		if i := strings.LastIndex(s, "/"); i >= 0 {
			s = s[i+1:]
		}
		for _, ext := range []string{".trigger", ".xml", ".zip", ".mpackage"} {
			s = removeFold(s, ext)
		}
		s = strings.ReplaceAll(s, `\`, "")
	}
	return s
}

func removeFold(s, sub string) string {
	for {
		i := strings.Index(strings.ToLower(s), sub)
		if i < 0 {
			return s
		}
		s = s[:i] + s[i+len(sub):]
	}
}

// reserved are names a package cannot take: folders of the world's Mudlet area that are not a
// package's (Mudlet refuses its profile's own folders the same way).
var reserved = map[string]bool{"packages": true, "map": true, "log": true, "logs": true, "current": true, "media": true,
	"mudlet-lua": true, "translations": true, "wpk": true}

// CheckName refuses a package name that cannot be a folder of its own.
func CheckName(name string) error {
	switch {
	case strings.TrimSpace(name) == "", strings.Trim(name, ".") == "":
		return fmt.Errorf("the package has no name left once its file's endings are taken off; rename the file")
	case strings.ContainsAny(name, "/\\:\x00"):
		return fmt.Errorf("%q is not a name a package can have", name)
	case reserved[strings.ToLower(name)]:
		return fmt.Errorf("a package cannot be called %q: the world's Mudlet folder keeps its own files there", name)
	case len(name) > 200:
		return fmt.Errorf("package name too long")
	}
	return nil
}
