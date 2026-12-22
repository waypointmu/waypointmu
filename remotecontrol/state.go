// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

// state.go: the app-state tree as tools. `state` reads any path of the registry the engine's
// subsystems register providers on (the same tree wpmu.state reads in the inspector realms and in
// client-level scripts); `surfaces`, `vars` and `vars_set` are thin views of it. Nothing here has
// data of its own: a subsystem that registers a provider is readable by every one of them.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/waypointmu/waypointmu/statetree"
)

// StateSource is a Host that has an app-state tree.
type StateSource interface {
	State() *statetree.Registry
}

// VarSetter changes a variable by the player's own authority.
type VarSetter interface {
	SetVar(scope, world, name, value string) error
}

type stateIn struct {
	Path string `json:"path,omitempty" jsonschema:"a path of the tree, e.g. worlds, worlds/<name>/widgets, client/engine; a / inside a name is written %2F; a query pages streams: worlds/<w>/textports/main/lines?before=120&limit=50. Empty: the providers and the top of the tree"`
	List bool   `json:"list,omitempty" jsonschema:"list what is below the path instead of reading it"`
}

type varsIn struct {
	Scope string `json:"scope,omitempty" jsonschema:"tf (TinyFugue globals) or settings (a world's /worldset values); empty: say which scopes there are"`
	World string `json:"world,omitempty" jsonschema:"for settings: the world"`
	Name  string `json:"name,omitempty" jsonschema:"one variable; empty: all of the scope"`
}

type varSetIn struct {
	Scope string `json:"scope" jsonschema:"tf or settings"`
	World string `json:"world,omitempty" jsonschema:"for settings: the world"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

func (s *Server) registry() (*statetree.Registry, error) {
	src, ok := s.cfg.Host.(StateSource)
	if !ok || src.State() == nil {
		return nil, errors.New("this client has no app-state tree")
	}
	return src.State(), nil
}

func (s *Server) stateGet(path string) (statetree.Value, error) {
	r, err := s.registry()
	if err != nil {
		return statetree.Value{}, err
	}
	v, err := r.Get(path)
	if err != nil {
		return v, err
	}
	v.Value = s.scrub().Value(v.Value)
	return v, nil
}

func (s *Server) addState(srv *mcp.Server) {
	add(s, srv, "state", "Read the app-state tree by path: worlds, worlds/<w>/{windows,trees,slots,widgets,packages,settings,textports}, vars/tf, client/{engine,settings,packages}, permissions, providers (every registered pattern). Engine data, JSON, secrets removed by name. With list, the children of a path; with no path, the top of the tree and the providers. The same tree is wpmu.state in scripts.", false,
		func(_ context.Context, in stateIn) (*mcp.CallToolResult, error) {
			r, err := s.registry()
			if err != nil {
				return nil, err
			}
			if in.Path == "" {
				top, _ := r.List("")
				return jsonResult(map[string]any{"top": top, "providers": r.Providers()})
			}
			if in.List {
				l, err := r.List(in.Path)
				if err != nil {
					return nil, err
				}
				return jsonResult(map[string]any{"path": in.Path, "children": l})
			}
			v, err := s.stateGet(in.Path)
			if err != nil {
				return nil, err
			}
			return jsonResult(v)
		})
	add(s, srv, "surfaces", "A world's windows and shell surfaces as the engine's window manager has them: every window (owner, role, surface, dock, region, size, visible or hidden, items attached to it) and the entries of the shell slots, bars and overlays. For what the web shell drew of them use shell and dom_query.", false,
		func(_ context.Context, in worldIn) (*mcp.CallToolResult, error) {
			if _, err := s.world(in.World); err != nil {
				return nil, err
			}
			base := "worlds/" + statetree.Escape(in.World)
			w, err := s.stateGet(base + "/windows")
			if err != nil {
				return nil, err
			}
			sl, err := s.stateGet(base + "/slots")
			if err != nil {
				return nil, err
			}
			return jsonResult(map[string]any{"world": in.World, "windows": w.Value, "slots": sl.Value})
		})
	add(s, srv, "vars", "Variables of the engine: scope tf (TinyFugue globals) or settings (a world's /worldset values), all or one by name. Names that look like secrets are hidden.", false,
		func(_ context.Context, in varsIn) (*mcp.CallToolResult, error) {
			switch in.Scope {
			case "":
				return jsonResult(map[string]any{"scopes": []string{"tf", "settings"}, "note": "more through state: vars/..., worlds/<w>/settings"})
			case "tf":
				path := "vars/tf"
				if in.Name != "" {
					path += "/" + in.Name
				}
				v, err := s.stateGet(path)
				if err != nil {
					return nil, err
				}
				return jsonResult(v)
			case "settings":
				if _, err := s.world(in.World); err != nil {
					return nil, err
				}
				path := "worlds/" + statetree.Escape(in.World) + "/settings"
				if in.Name != "" {
					path += "/" + in.Name
				}
				v, err := s.stateGet(path)
				if err != nil {
					return nil, err
				}
				return jsonResult(v)
			}
			return nil, fmt.Errorf("scope is tf or settings, not %q", in.Scope)
		})
	add(s, srv, "vars_set", "Set a TinyFugue global or a world setting by the player's own authority.", true,
		func(_ context.Context, in varSetIn) (*mcp.CallToolResult, error) {
			vs, ok := s.cfg.Host.(VarSetter)
			if !ok {
				return nil, errors.New("this client cannot set variables")
			}
			if strings.TrimSpace(in.Name) == "" || len(in.Value) > 4096 {
				return nil, errors.New("give a name and a value of at most 4096 bytes")
			}
			if in.World != "" {
				if _, err := s.world(in.World); err != nil {
					return nil, err
				}
			}
			if err := vs.SetVar(in.Scope, in.World, in.Name, in.Value); err != nil {
				return nil, err
			}
			return done("set %s %s", in.Scope, in.Name)
		})
}
