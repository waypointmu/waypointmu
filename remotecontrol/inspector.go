// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

// inspector.go: the inspector realms. eval runs Lua, JavaScript or a TinyFugue line in a world's
// own console realm, which is the player's authority (the Developer Tools console): everything
// the player may do, with no prompt. abi_call is the structured form (a wpmu.* entry and its
// arguments), abi_read the read-only variant that inspect mode may use, abi_list the table of
// entries. This is the owner's own machine and an explicit opt-in: the tools exist only while
// acting is allowed (abi_read and abi_list excepted), every call is written to the activity log
// with its code and a clip of the answer, and what comes back is cleaned of secrets.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/statetree"
)

const (
	evalDefaultTimeout = 10 * time.Second
	evalMaxTimeout     = 30 * time.Second
	maxEvalCode        = 64 << 10
)

// Evaluator is a Host whose scripting realms can be reached: lang is lua, js or tf, and world the
// session ("" the client's own realm where there is one). Eval may block until the engine's loop
// has run the code; the server bounds the wait.
type Evaluator interface {
	Eval(lang, world, code string) devtools.Result
}

// Resetter is a Host whose console realms can be started afresh: the globals the inspector made
// there are gone.
type Resetter interface {
	ResetRealm(lang, world string) error
}

// ABIEntry is one callable entry of wpmu.*.
type ABIEntry struct {
	Kind   string `json:"kind"` // sync, async or stub
	Name   string `json:"name"` // without the wpmu. prefix
	Params string `json:"params"`
}

// ABITable is a Host that can list the API table it runs.
type ABITable interface {
	ABITable() (version string, entries []ABIEntry)
}

type evalIn struct {
	Lang    string `json:"lang,omitempty" jsonschema:"lua (default), js or tf"`
	Code    string `json:"code" jsonschema:"an expression or statements; for tf a command line, or =expr for an expression"`
	World   string `json:"world,omitempty" jsonschema:"the world whose realm runs it (for the client's own realm: leave out where the client has one)"`
	Timeout int    `json:"timeoutSeconds,omitempty" jsonschema:"default 10, at most 30"`
	Reset   bool   `json:"reset,omitempty" jsonschema:"start the realm afresh first: what earlier evals left as globals is gone (the realm is kept between calls otherwise)"`
}

type abiCallIn struct {
	Path    string `json:"path" jsonschema:"the entry without the wpmu. prefix, e.g. widgets.list or world.control"`
	Args    []any  `json:"args,omitempty" jsonschema:"the arguments, as JSON values"`
	World   string `json:"world,omitempty"`
	Lang    string `json:"lang,omitempty" jsonschema:"js (default) or lua"`
	As      string `json:"as,omitempty" jsonschema:"inspector (default): the realm holds every capability. player is not available yet."`
	Timeout int    `json:"timeoutSeconds,omitempty"`
}

type abiListIn struct {
	Match string `json:"match,omitempty" jsonschema:"only entries whose name contains this"`
}

var abiPath = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// readVerbs are the last names of entries that only read. The API table does not mark effects, so
// this is a judgement by name: abi_read accepts these and nothing else.
var readVerbs = map[string]bool{
	"get": true, "list": true, "read": true, "has": true, "info": true, "available": true, "allowed": true,
	"recent": true, "supports": true, "windows": true, "worlds": true, "state": true, "status": true,
	"size": true, "names": true, "find": true, "query": true, "count": true, "exists": true, "version": true,
	"now": true, "control": true, "gplus": true, "peek": true, "windowSize": true, "mainSize": true,
	"pointer": true, "replayed": true, "targets": true, "slots": true, "keys": true, "getField": true,
	"random": true, "sha256": true, "digest": true, "mode": true, "packs": true,
}

// ReadOnlyEntry says whether abi_read may call path.
func ReadOnlyEntry(path string) bool {
	i := strings.LastIndexByte(path, '.')
	return readVerbs[path[i+1:]]
}

func (s *Server) evaluator() (Evaluator, error) {
	ev, ok := s.cfg.Host.(Evaluator)
	if !ok {
		return nil, errors.New("this client has no script realms to evaluate in")
	}
	return ev, nil
}

// run evaluates with a bound on the wait, and cleans the answer.
func (s *Server) run(ctx context.Context, lang, world, code string, timeout int) (*mcp.CallToolResult, error) {
	ev, err := s.evaluator()
	if err != nil {
		return nil, err
	}
	lang = strings.ToLower(strings.TrimSpace(lang))
	switch lang {
	case "":
		lang = "lua"
	case "lua", "js", "tf":
	default:
		return nil, fmt.Errorf("lang is lua, js or tf, not %q", lang)
	}
	if strings.TrimSpace(code) == "" || len(code) > maxEvalCode {
		return nil, errors.New("give some code, of at most 64 KiB")
	}
	if world != "" {
		if _, err := s.world(world); err != nil {
			return nil, err
		}
	}
	d := evalDefaultTimeout
	if timeout > 0 {
		d = min(time.Duration(timeout)*time.Second, evalMaxTimeout)
	}
	ch := make(chan devtools.Result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- devtools.Result{Error: &devtools.ScriptError{Message: fmt.Sprint("panic: ", r)}}
			}
		}()
		ch <- ev.Eval(lang, world, code)
	}()
	var r devtools.Result
	select {
	case r = <-ch:
	case <-time.After(d):
		return nil, fmt.Errorf("no answer in %s: the code may still be running in the world's realm", d)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return jsonResult(s.cleanResult(r))
}

// cleanResult makes a console answer safe to send: secrets out, values named like a secret hidden.
func (s *Server) cleanResult(r devtools.Result) map[string]any {
	sc := s.scrub()
	out := map[string]any{"lang": r.Lang, "micros": r.Micros}
	vals := []devtools.Value{}
	for _, v := range r.Values {
		vals = append(vals, cleanValue(sc, v, false))
	}
	out["values"] = vals
	if r.Error != nil {
		out["error"] = sc.Text(r.Error.Message)
	}
	return out
}

func cleanValue(sc *Scrubber, v devtools.Value, hide bool) devtools.Value {
	if hide {
		return devtools.Value{Type: v.Type, Text: "[redacted]"}
	}
	v.Text = sc.Text(v.Text)
	if len(v.Children) > 0 {
		kids := make([]devtools.Field, len(v.Children))
		for i, c := range v.Children {
			kids[i] = devtools.Field{Key: c.Key, Value: cleanValue(sc, c.Value, statetree.SecretName(c.Key))}
		}
		v.Children = kids
	}
	return v
}

// jsLiteral is v as JavaScript source: JSON is that.
func jsLiteral(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

// luaLiteral is a JSON value as Lua source.
func luaLiteral(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "nil", nil
	case bool:
		return strconv.FormatBool(x), nil
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64), nil
	case string:
		return strconv.Quote(x), nil
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			p, err := luaLiteral(e)
			if err != nil {
				return "", err
			}
			parts[i] = p
		}
		return "{" + strings.Join(parts, ", ") + "}", nil
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, len(keys))
		for i, k := range keys {
			p, err := luaLiteral(x[k])
			if err != nil {
				return "", err
			}
			parts[i] = "[" + strconv.Quote(k) + "] = " + p
		}
		return "{" + strings.Join(parts, ", ") + "}", nil
	}
	return "", fmt.Errorf("unsupported argument %T", v)
}

// abiCode is the source of a call of wpmu.<path>(args...).
func abiCode(lang, path string, args []any) (string, error) {
	if !abiPath.MatchString(path) {
		return "", fmt.Errorf("%q is not an entry name", path)
	}
	lit := jsLiteral
	if lang == "lua" {
		lit = luaLiteral
	}
	parts := make([]string, len(args))
	for i, a := range args {
		p, err := lit(a)
		if err != nil {
			return "", err
		}
		parts[i] = p
	}
	return "wpmu." + path + "(" + strings.Join(parts, ", ") + ")", nil
}

func (s *Server) abiCall(ctx context.Context, in abiCallIn, readOnly bool) (*mcp.CallToolResult, error) {
	if in.As != "" && in.As != "inspector" {
		return nil, errors.New("as: only inspector is available; the player's own prompts cannot be driven from here yet")
	}
	lang := strings.ToLower(in.Lang)
	if lang == "" {
		lang = "js"
	}
	if lang != "js" && lang != "lua" {
		return nil, errors.New("lang is js or lua")
	}
	if readOnly {
		if !abiPath.MatchString(in.Path) || !ReadOnlyEntry(in.Path) {
			return nil, fmt.Errorf("wpmu.%s is not an entry that only reads (abi_read takes %s); acting calls it with abi_call", in.Path, "get, list, read, info, windows, worlds, state, ...")
		}
		if t, ok := s.cfg.Host.(ABITable); ok {
			_, es := t.ABITable()
			found := false
			for _, e := range es {
				if e.Name == in.Path && e.Kind != "stub" {
					found = true
				}
			}
			if !found {
				return nil, fmt.Errorf("wpmu.%s is not in the API table (abi_list)", in.Path)
			}
		}
	}
	code, err := abiCode(lang, in.Path, in.Args)
	if err != nil {
		return nil, err
	}
	return s.run(ctx, lang, in.World, code, in.Timeout)
}

func (s *Server) addInspector(srv *mcp.Server) {
	add(s, srv, "abi_list", "The callable entries of the wpmu.* API this client runs (kind sync/async/stub, name, parameters), from the engine's API table; the JS shape, most have a Lua twin. Use with abi_read and abi_call.", false,
		func(_ context.Context, in abiListIn) (*mcp.CallToolResult, error) {
			t, ok := s.cfg.Host.(ABITable)
			if !ok {
				return nil, errors.New("this client lists no API table")
			}
			v, es := t.ABITable()
			out := []ABIEntry{}
			for _, e := range es {
				if in.Match == "" || strings.Contains(e.Name, in.Match) {
					out = append(out, e)
				}
			}
			return jsonResult(map[string]any{"apiVersion": v, "entries": out, "readOnlyByName": "abi_read accepts entries whose last name is a read verb (get, list, read, info, ...)"})
		})
	add(s, srv, "abi_read", "Call a wpmu.* entry that only reads (get, list, info, windows, worlds, ...) in a world's console realm and return its value. Read-only variant of abi_call for inspect mode.", false,
		func(ctx context.Context, in abiCallIn) (*mcp.CallToolResult, error) { return s.abiCall(ctx, in, true) })
	add(s, srv, "abi_call", "Call any wpmu.* entry in a world's console realm, which holds every capability (the player's own authority, no prompts): widgets, ui, pkg, store, var, gmcp, send ... Returns the value or the error. The owner's own machine; every call is logged with its arguments.", true,
		func(ctx context.Context, in abiCallIn) (*mcp.CallToolResult, error) { return s.abiCall(ctx, in, false) })
	add(s, srv, "eval", "Run Lua, JavaScript or a TinyFugue line in a world's console realm (as Developer Tools' console does) with every capability, and return the value or the error. Timeout 10 s (at most 30). The owner's own machine; every call is logged with its code.", true,
		func(ctx context.Context, in evalIn) (*mcp.CallToolResult, error) {
			if in.Reset {
				rs, ok := s.cfg.Host.(Resetter)
				if !ok {
					return nil, errors.New("this client cannot reset a realm")
				}
				lang := strings.ToLower(in.Lang)
				if lang == "" {
					lang = "lua"
				}
				if err := rs.ResetRealm(lang, in.World); err != nil {
					return nil, err
				}
			}
			return s.run(ctx, in.Lang, in.World, in.Code, in.Timeout)
		})
}
