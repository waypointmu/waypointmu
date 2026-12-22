// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"strings"

	"github.com/waypointmu/waypointmu/statetree"
)

// wpmu.state: the app-state tree, read-only. Every answer is {path, value, version}; the value is
// plain data with secret-looking names hidden. The caller needs state:read for the path: the blank
// permission covers every path, "state:read:worlds" the paths below worlds. Only official client
// extensions (and the player's own console, which holds everything) can have it: a world package
// or a game never can.
//
//	state.get(path)                  {path, value, version}
//	state.list(path)                 [{name, kind, size?, doc?}]: what is below a path ("" is the top)
//	state.changed(path, version)     null while the version is the same, else the new {path, value, version}
//	state.providers()                [{pattern, doc}]: every registered path pattern
//
// Paths are "/"-separated and may carry a query for paged streams: "worlds/trek/textports/main/lines?before=120&limit=50".

// StateHost is the app-state tree of the client (statetree.Registry).
type StateHost interface {
	Get(path string) (statetree.Value, error)
	List(path string) ([]statetree.Child, error)
	Providers() []statetree.ProviderInfo
}

var errNoState = errors.New("the app-state tree is not available in this client")

// stateAllowed checks state:read for path: the blank permission, or a target that is the path or
// one of its parents (state:read:worlds covers worlds/trek/widgets).
func stateAllowed(c Ctx, path string) error {
	path, _, _ = strings.Cut(path, "?")
	path = strings.Trim(path, "/")
	first := c.Check("state:read")
	if first == nil {
		return nil
	}
	segs := strings.Split(path, "/")
	for i := 1; i <= len(segs) && path != ""; i++ {
		if c.Check("state:read:"+strings.Join(segs[:i], "/")) == nil {
			return nil
		}
	}
	return first
}

func stateHost(c Ctx) (StateHost, error) {
	h := c.Hosts().State
	if h == nil {
		return nil, errNoState
	}
	return h, nil
}

func statePath(a Args, i int, optional bool) (string, error) {
	if !a.Has(i) && optional {
		return "", nil
	}
	if !a.IsStr(i) || len(a.Str(i)) > 512 {
		return "", errors.New("state: a path (a string) expected")
	}
	return a.Str(i), nil
}

func init() {
	Register(
		&Entry{Path: "state.get", Kind: Sync, Params: []Param{{Name: "path", Type: "string"}}, Result: "object",
			PermDoc: "state:read (or state:read:<path>; official client extensions only)",
			Doc:     "Reads the app-state tree at path: {path, value, version}. The value is plain data with secrets removed (names like token, password, key); version changes when the value does. Paths: worlds, worlds/<w>/{windows,slots,widgets,packages,settings,textports}, vars/tf, client/{engine,settings,packages}, permissions, providers (state.providers lists them all). Big streams page with a query: worlds/<w>/textports/main/lines?before=<seq>&limit=50.",
			Handler: func(c Ctx, a Args) (any, error) {
				p, err := statePath(a, 0, false)
				if err != nil {
					return nil, err
				}
				if err := stateAllowed(c, p); err != nil {
					return nil, err
				}
				h, err := stateHost(c)
				if err != nil {
					return nil, err
				}
				return h.Get(p)
			}},
		&Entry{Path: "state.list", Kind: Sync, Params: []Param{{Name: "path", Type: "string", Optional: true}}, Result: "array",
			PermDoc: "state:read (or state:read:<path>; official client extensions only)",
			Doc:     "Lists what is below a path of the app-state tree: [{name, kind, size?, doc?}], kind being object, array, value or provider (a registered path below it). An empty path lists the top.",
			Handler: func(c Ctx, a Args) (any, error) {
				p, err := statePath(a, 0, true)
				if err != nil {
					return nil, err
				}
				if err := stateAllowed(c, p); err != nil {
					return nil, err
				}
				h, err := stateHost(c)
				if err != nil {
					return nil, err
				}
				l, err := h.List(p)
				if l == nil {
					l = []statetree.Child{}
				}
				return l, err
			}},
		&Entry{Path: "state.changed", Kind: Sync, Params: []Param{{Name: "path", Type: "string"}, {Name: "version", Type: "string"}}, Result: "object",
			PermDoc: "state:read (or state:read:<path>; official client extensions only)",
			Doc:     "Reads path again and returns null while its version is still version, else the new {path, value, version}: a versioned snapshot a script asks for when it wakes, with no callback to keep.",
			Handler: func(c Ctx, a Args) (any, error) {
				p, err := statePath(a, 0, false)
				if err != nil {
					return nil, err
				}
				if !a.IsStr(1) {
					return nil, errors.New("state.changed(path, version): a version string expected")
				}
				if err := stateAllowed(c, p); err != nil {
					return nil, err
				}
				h, err := stateHost(c)
				if err != nil {
					return nil, err
				}
				v, err := h.Get(p)
				if err != nil || v.Version == a.Str(1) {
					return nil, err
				}
				return v, nil
			}},
		&Entry{Path: "state.providers", Kind: Sync, Result: "array",
			PermDoc: "state:read (the blank permission)",
			Doc:     "Lists every registered path pattern of the app-state tree with its description: [{pattern, doc}]; a * matches one segment.",
			Handler: func(c Ctx, a Args) (any, error) {
				if err := stateAllowed(c, ""); err != nil {
					return nil, err
				}
				h, err := stateHost(c)
				if err != nil {
					return nil, err
				}
				return h.Providers(), nil
			}},
	)
}
