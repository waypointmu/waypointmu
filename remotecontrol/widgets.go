// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

// widgets.go: what the Widget Manager and the Package Manager show, as tools: the widgets of a
// world with why each is on or off, the packages of a world with where each runs, who controls
// an attached relay session, and the Package Manager's switches (act).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// WidgetWindow is a window a widget's package or script has open in a world.
type WidgetWindow struct {
	ID      string `json:"id"`
	Owner   string `json:"owner"`
	Title   string `json:"title,omitempty"`
	Surface string `json:"surface,omitempty"`
	Dock    string `json:"dock,omitempty"`
	Region  string `json:"region,omitempty"`
	Visible bool   `json:"visible"`
	Width   string `json:"width,omitempty"`
	Height  string `json:"height,omitempty"`
}

// WidgetState is one widget of a world as the Widget Manager lists it.
type WidgetState struct {
	ID        string         `json:"id"`
	Title     string         `json:"title"`
	Package   string         `json:"package,omitempty"`
	Script    string         `json:"script,omitempty"`
	BuiltIn   bool           `json:"builtIn,omitempty"`
	Enabled   bool           `json:"enabled"`
	Running   bool           `json:"running"`
	OnForAll  bool           `json:"onForAllWorlds,omitempty"`
	Source    string         `json:"source,omitempty"` // rule, you, default, off or ""
	Label     string         `json:"label"`            // the Manager's words: "On: matched rule ..."
	Rules     string         `json:"rules,omitempty"`  // the suggestion rules in words
	Matched   string         `json:"matchedBecause,omitempty"`
	Suggested bool           `json:"suggested,omitempty"`
	HeldBack  string         `json:"heldBack,omitempty"`
	Missing   string         `json:"missing,omitempty"`
	Region    string         `json:"region,omitempty"`
	Windows   []WidgetWindow `json:"windows"`
	Activated map[string]any `json:"activation,omitempty"`
}

// WidgetReport is a world's widgets.
type WidgetReport struct {
	World   string        `json:"world"`
	Key     string        `json:"worldKey,omitempty"` // what the choices are kept under (a relay world's key)
	Game    string        `json:"gameType,omitempty"`
	Widgets []WidgetState `json:"widgets"`
}

// PackageRealm says where a package's code runs for a world.
type PackageRealm struct {
	Realm   string `json:"realm"` // client or relay
	Running bool   `json:"running"`
	Note    string `json:"note,omitempty"`
}

// PackageRow is a package as the Package Manager shows it, for one world.
type PackageRow struct {
	// Default is the engine's recorded default state ("On by default") and DefaultWhy the manifest's reason for it.
	Default     string          `json:"default,omitempty"`
	DefaultWhy  string          `json:"defaultWhy,omitempty"`
	ID          string          `json:"id"`
	Title       string          `json:"title,omitempty"`
	Kind        string          `json:"kind"`
	Version     string          `json:"version,omitempty"`
	Trust       string          `json:"trust,omitempty"`
	Origin      string          `json:"origin,omitempty"`
	Scope       string          `json:"scope,omitempty"`
	Shipped     bool            `json:"shipped,omitempty"`
	Restorable  bool            `json:"restorable,omitempty"`
	State       string          `json:"state"`     // installed, active, suspended, broken, notinstalled
	StateText   string          `json:"stateText"` // Running, Installed not active, Disabled, ...
	Where       string          `json:"where,omitempty"`
	Enabled     bool            `json:"enabledInWorld"`
	WorldState  string          `json:"worldState,omitempty"` // running, waiting, failed, breached, stopped, excluded, inactive
	WorldWhy    string          `json:"worldWhy,omitempty"`
	Disabled    string          `json:"disabledBecause,omitempty"`
	Widget      bool            `json:"declaresWidget,omitempty"`
	WidgetID    string          `json:"widgetId,omitempty"`
	Descriptor  json.RawMessage `json:"widgetDescriptor,omitempty"`
	CodeRunning bool            `json:"codeRunning"`
	Realms      []PackageRealm  `json:"realms"`
	// Requires are the packages this one needs (as its install resolved them) and Dependents the
	// installed packages that need it; both are left out when empty.
	Requires   []PackageNeed `json:"requires,omitempty"`
	Dependents []string      `json:"dependents,omitempty"`
}

// PackageNeed is one requirement of an installed package.
type PackageNeed struct {
	ID       string `json:"id"`
	Range    string `json:"range,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

// PackageReport is a world's packages.
type PackageReport struct {
	World      string       `json:"world"`
	Key        string       `json:"worldKey,omitempty"`
	AttachedTo string       `json:"attachedViaRelay,omitempty"` // the relay that holds the world, if one does
	Packages   []PackageRow `json:"packages"`
}

// ControlInfo is who controls an attached relay session.
type ControlInfo struct {
	World         string `json:"world"`
	Supported     bool   `json:"supported"`
	Who           string `json:"who,omitempty"`
	Level         string `json:"level,omitempty"`
	Mine          bool   `json:"controlledByThisClient"`
	CanTake       bool   `json:"canTake"`
	CanRelease    bool   `json:"canRelease"`
	CanType       bool   `json:"canType"`
	ObserversType bool   `json:"observersType,omitempty"`
	Text          string `json:"text,omitempty"`
	Say           string `json:"say,omitempty"`
}

// WidgetReporter is a Host that has a Widget Manager.
type WidgetReporter interface {
	Widgets(world string) (WidgetReport, error)
}

// PackageReporter is a Host that has a Package Manager.
type PackageReporter interface {
	PackageReport(world string) (PackageReport, error)
}

// Approver asks the person at the computer, in the client's own dialog, which only they can answer.
type Approver interface {
	Approve(title, text string) bool
}

// PackageOperator runs the Package Manager's operations: activate, deactivate, global-on,
// global-off and restore, by the code the manager's own switches use.
type PackageOperator interface {
	PackageOp(op, id, world string) (string, error)
}

// Controller reads and moves control of attached relay sessions.
type Controller interface {
	ControlStatus(world string) (ControlInfo, error)
	ControlTake(world string, force bool) (ControlInfo, error)
	ControlRelease(world string) (ControlInfo, error)
}

type controlTakeIn struct {
	World string `json:"world"`
	Force bool   `json:"force,omitempty" jsonschema:"take it from another client of the same player"`
}

type packageSwitchIn struct {
	World      string `json:"world,omitempty" jsonschema:"the world to switch it in"`
	ID         string `json:"id" jsonschema:"the package's id, e.g. c/waypointmu/room-inventory"`
	Everywhere bool   `json:"everywhere,omitempty" jsonschema:"client-wide instead of one world (the Package Manager's client-wide switch)"`
}

type packageRestoreIn struct {
	ID string `json:"id" jsonschema:"a package that comes with WaypointMU and is not installed"`
}

// opWait is how long a package operation is waited for: it may ask the person a question.
const opWait = 30 * time.Second

func (s *Server) packageOp(ctx context.Context, op, id, world string) (*mcp.CallToolResult, error) {
	po, ok := s.cfg.Host.(PackageOperator)
	if !ok {
		return nil, errors.New("this client has no Package Manager")
	}
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("which package?")
	}
	if op == "global-on" {
		// the Package Manager's "Run client-wide" asks first (the client-level prompt): so does this
		ap, ok := s.cfg.Host.(Approver)
		if !ok || !ap.Approve("Run "+id+" client-wide?", "Claude Code, through remote control, asks to run the package "+id+" in every world and in the client itself (what the Package Manager's Run client-wide does). Allow it?") {
			return nil, errors.New("the person at the computer did not approve running " + id + " client-wide")
		}
		op = "scope-global"
	}
	type answer struct {
		msg string
		err error
	}
	ch := make(chan answer, 1)
	go func() {
		m, err := po.PackageOp(op, id, world)
		ch <- answer{m, err}
	}()
	select {
	case a := <-ch:
		if a.err != nil {
			return nil, a.err
		}
		return done("%s", s.scrub().Text(strings.TrimPrefix(strings.TrimSpace(a.msg), "% ")))
	case <-time.After(opWait):
		return done("still working after %s: the person at the computer may have to answer a question in the client", opWait)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *Server) control(world string, f func(Controller) (ControlInfo, error)) (*mcp.CallToolResult, error) {
	if _, err := s.world(world); err != nil {
		return nil, err
	}
	c, ok := s.cfg.Host.(Controller)
	if !ok {
		return nil, errors.New("this client has no relay sessions to control")
	}
	ci, err := f(c)
	if err != nil {
		return nil, err
	}
	return jsonResult(s.scrub().Value(ci))
}

func (s *Server) addWidgets(srv *mcp.Server) {
	add(s, srv, "widgets", "A world's widgets as the Widget Manager lists them: each with its package or script, whether it is on and running, Source (rule, you, default, off) and Label (the status text, e.g. 'On: matched rule ...'), the rules in words, why it matched or is held back, its region and the windows it has open (visible or not).", false,
		func(_ context.Context, in worldIn) (*mcp.CallToolResult, error) {
			if _, err := s.world(in.World); err != nil {
				return nil, err
			}
			r, ok := s.cfg.Host.(WidgetReporter)
			if !ok {
				return nil, errors.New("this client has no Widget Manager")
			}
			rep, err := r.Widgets(in.World)
			if err != nil {
				return nil, err
			}
			if rep.Widgets == nil {
				rep.Widgets = []WidgetState{}
			}
			return jsonResult(s.scrub().Value(rep))
		})
	add(s, srv, "package_state", "A world's packages as the Package Manager shows them: state (Running, Installed not active, Disabled), shipped and restorable, the world's activation and why, the widget it declares, and per realm where the code runs (this client, or the relay's engine, which is not inspectable from here), plus who controls an attached relay session.", false,
		func(_ context.Context, in worldIn) (*mcp.CallToolResult, error) {
			if _, err := s.world(in.World); err != nil {
				return nil, err
			}
			r, ok := s.cfg.Host.(PackageReporter)
			if !ok {
				return nil, errors.New("this client has no Package Manager")
			}
			rep, err := r.PackageReport(in.World)
			if err != nil {
				return nil, err
			}
			if rep.Packages == nil {
				rep.Packages = []PackageRow{}
			}
			out := map[string]any{"report": rep}
			if c, ok := s.cfg.Host.(Controller); ok && rep.AttachedTo != "" {
				if ci, err := c.ControlStatus(in.World); err == nil {
					out["control"] = ci
				}
			}
			return jsonResult(s.scrub().Value(out))
		})
	add(s, srv, "control", "Who controls an attached relay session: this client, another client or the relay (whose scripts then run the game effects), and what this client may do.", false,
		func(_ context.Context, in worldIn) (*mcp.CallToolResult, error) {
			return s.control(in.World, func(c Controller) (ControlInfo, error) { return c.ControlStatus(in.World) })
		})
	add(s, srv, "control_take", "Take control of an attached relay session for this client (the relay's scripts stop running game effects for it). Another client of the same player is asked unless force is set.", true,
		func(_ context.Context, in controlTakeIn) (*mcp.CallToolResult, error) {
			return s.control(in.World, func(c Controller) (ControlInfo, error) { return c.ControlTake(in.World, in.Force) })
		})
	add(s, srv, "control_release", "Give control of an attached relay session back to its relay.", true,
		func(_ context.Context, in worldIn) (*mcp.CallToolResult, error) {
			return s.control(in.World, func(c Controller) (ControlInfo, error) { return c.ControlRelease(in.World) })
		})
	add(s, srv, "package_enable", "Switch a package on in a world (or client-wide with everywhere), by the Package Manager's own switch: a package that comes with WaypointMU is enabled again, not installed.", true,
		func(ctx context.Context, in packageSwitchIn) (*mcp.CallToolResult, error) {
			return s.switchPackage(ctx, in, true)
		})
	add(s, srv, "package_disable", "Switch a package off in a world (or client-wide with everywhere), by the Package Manager's own switch: its data and record are kept.", true,
		func(ctx context.Context, in packageSwitchIn) (*mcp.CallToolResult, error) {
			return s.switchPackage(ctx, in, false)
		})
	add(s, srv, "package_restore", "Install a package that comes with WaypointMU and is not installed, from the client's own copy (no network).", true,
		func(ctx context.Context, in packageRestoreIn) (*mcp.CallToolResult, error) {
			return s.packageOp(ctx, "restore", in.ID, "")
		})
}

func (s *Server) switchPackage(ctx context.Context, in packageSwitchIn, on bool) (*mcp.CallToolResult, error) {
	if in.Everywhere {
		op := "global-on"
		if !on {
			op = "global-off"
		}
		return s.packageOp(ctx, op, in.ID, "")
	}
	if in.World == "" {
		return nil, fmt.Errorf("give the world, or everywhere")
	}
	if _, err := s.world(in.World); err != nil {
		return nil, err
	}
	op := "activate"
	if !on {
		op = "deactivate"
	}
	return s.packageOp(ctx, op, in.ID, in.World)
}
