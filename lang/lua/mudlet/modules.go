// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

// modules.go: the layer loads the library the world's resolution chose (docs/design/16 2.6,
// phase P3), not a fixed one.
//
// The resolver (pkg/resolve, run by pkg/mpkg per world) picks, per Mudlet library module,
// Mudlet's real module (the mudlet-lua library) or WaypointMU's own (mudlet-compat's lib/). When
// every module is Mudlet's (today always: none of ours is verified, 16 2.9), Mudlet's own
// LuaGlobal.lua runs unchanged, exactly as Mudlet boots. When some are ours, LuaGlobal.lua still
// runs (its preamble and its order are Mudlet's), but the files of a module resolved to ours are
// not run: at that module's first file our module runs instead, once. Mudlet's files are never
// changed; the view of mudlet-lua the boot sees holds only the chosen modules.

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/resolve"
)

// compatPrefix is where our modules appear in chunk names (errors, the debugger).
const compatPrefix = "/mudlet-compat"

// ModulePlanner is the optional part of a PackageHost that resolves a world's runtime: pkg/mpkg's
// Manager (LuaRuntime). It returns the world's shared state and the mudlet-compat folder our
// modules come from; a nil state boots Mudlet's library whole.
type ModulePlanner interface {
	LuaRuntime(world string) (*resolve.State, string)
}

// plan is the resolution the layer loads: Options.Modules, else the package host's.
func (m *Layer) plan() (*resolve.State, string) {
	if m.opts.Modules != nil {
		return m.opts.Modules()
	}
	if p, ok := m.opts.Packages.(ModulePlanner); ok {
		return p.LuaRuntime(m.opts.World)
	}
	return nil, ""
}

// runLibrary runs Mudlet's LuaGlobal.lua (src) with the modules the plan resolved to ours taken
// from compat's lib/<Module>.lua.
func (m *Layer) runLibrary(r *lua.Runtime, src string) error {
	st, compat := m.plan()
	ours := map[string][]byte{}
	if st != nil && !st.LuaGlobal {
		for _, mod := range resolve.Modules {
			if st.Impl(mod) != resolve.WPMU {
				continue
			}
			if compat == "" {
				return fmt.Errorf("mudlet: the world's packages resolved %s to WaypointMU's own, and mudlet-compat is not installed", mod)
			}
			b, err := os.ReadFile(filepath.Join(compat, "lib", mod+".lua"))
			if err != nil {
				return fmt.Errorf("mudlet: WaypointMU's own %s: %w", mod, err)
			}
			ours[mod] = b
		}
	}
	run := func() error {
		return r.Run(m.env, "mudlet-lua", "@"+libPrefix+"/lua/LuaGlobal.lua", src)
	}
	if len(ours) == 0 {
		return run()
	}
	orig := m.env.RawGetString("dofile")
	done := map[string]bool{}
	m.env.RawSetString("dofile", m.L.NewFunction(func(L *glua.LState) int {
		p := path.Clean(strings.ReplaceAll(L.CheckString(1), "\\", "/"))
		if rel, ok := strings.CutPrefix(p, libPrefix+"/lua/"); ok {
			if mod := resolve.ModuleOf(rel); ours[mod] != nil {
				if done[mod] {
					return 0 // the module's other files: ours is one file
				}
				done[mod] = true
				name := "@" + compatPrefix + "/lib/" + mod + ".lua"
				fn, err := lua.Load(L, bytes.NewReader(ours[mod]), name)
				if err != nil {
					L.RaiseError("%s", err.Error())
				}
				fn.Env = m.env
				L.Push(fn)
				L.Call(0, 0)
				return 0
			}
		}
		top := L.GetTop()
		L.Push(orig)
		for i := 1; i <= top; i++ {
			L.Push(L.Get(i))
		}
		L.Call(top, glua.MultRet)
		return L.GetTop() - top
	}))
	defer m.env.RawSetString("dofile", orig)
	return run()
}
