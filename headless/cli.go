// SPDX-License-Identifier: GPL-3.0-or-later

package headless

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// CLIInput is what a shell entry point receives as its ctx (docs/design/33-cli-entry-points.md).
// A JavaScript function gets {argv, cwd, env, stdin()}: stdin() is a promise of the text Stdin
// gives, called only when the function asks for it; a Lua function gets the same fields with stdin
// as that text, read before it runs.
type CLIInput struct {
	Argv  []string               `json:"argv"`
	Cwd   string                 `json:"cwd"`
	Env   map[string]string      `json:"env"`
	Stdin func() (string, error) `json:"-"` // nil: ""
}

// CLIResult is what an entry point returned: {exitCode, stdout, stderr}.
type CLIResult struct {
	ExitCode int
	Stdout   string
	Stderr   string
}

// ResultError says an entry point's result was not usable. The CLIResult that comes with it holds
// what could be read (the output is still to be written) and ExitCode 1.
type ResultError struct{ Msg string }

func (e *ResultError) Error() string { return e.Msg }

// ErrNoCLIExport is returned by RunCLI when the loaded package does not export the function.
var ErrNoCLIExport = errors.New("headless: the package does not export that function")

// ErrCLITimeout is returned by RunCLI when the entry point has not settled in time.
var ErrCLITimeout = errors.New("headless: the entry point did not finish in time")

func kindOf(raw json.RawMessage) string {
	switch {
	case len(raw) == 0:
		return "nothing"
	case raw[0] == '"':
		return "a string"
	case raw[0] == '[':
		return "an array"
	case raw[0] == '{':
		return "an object"
	case raw[0] == 't' || raw[0] == 'f':
		return "a boolean"
	case raw[0] == 'n':
		return "null"
	}
	return "a number"
}

// DecodeCLIResult reads what an entry point returned. Nothing (undefined, null) is exit 0.
// exitCode must be an integer: it is masked to 0 to 255 (a nonzero value never becomes 0: 256 is
// 255). A fractional, non-numeric or null (JSON for NaN and Infinity) exitCode, or a stdout or
// stderr that is not a string, is a *ResultError with the usable output and exit code 1. The error
// never repeats the result itself.
func DecodeCLIResult(raw json.RawMessage) (CLIResult, error) {
	var r CLIResult
	if len(raw) == 0 || string(raw) == "null" {
		return r, nil
	}
	var o map[string]json.RawMessage
	if err := json.Unmarshal(raw, &o); err != nil {
		return r, &ResultError{"the entry point returned " + kindOf(raw) + ", not {exitCode, stdout, stderr}"}
	}
	var bad []string
	text := func(name string, to *string) {
		v, ok := o[name]
		if !ok || string(v) == "null" {
			return
		}
		if err := json.Unmarshal(v, to); err != nil {
			bad = append(bad, name+" is "+kindOf(v)+", not a string")
		}
	}
	text("stdout", &r.Stdout)
	text("stderr", &r.Stderr)
	if v, ok := o["exitCode"]; ok {
		var f float64
		switch err := json.Unmarshal(v, &f); {
		case err != nil || string(v) == "null":
			bad = append(bad, "exitCode is "+kindOf(v)+", not an integer (NaN and Infinity come out as null)")
		case f != math.Trunc(f):
			bad = append(bad, "exitCode is not an integer")
		default:
			n := int64(f) & 255
			if n == 0 && f != 0 {
				n = 255
			}
			r.ExitCode = int(n)
		}
	}
	if len(bad) > 0 {
		r.ExitCode = 1
		return r, &ResultError{"the entry point's result is not usable: " + strings.Join(bad, "; ")}
	}
	return r, nil
}

// Installed finds an installed package: its folder, and the permissions the player already
// allowed it (what a shell run needs no --allow for).
func (h *Host) Installed(id string) (dir string, remembered []string, err error) {
	if h.o.DataDir == "" {
		return "", nil, errors.New("headless: Options.DataDir is needed for an installed package")
	}
	g, err := mpkg.NewManager(mpkg.Options{DataDir: h.o.DataDir}).Std()
	if err != nil {
		return "", nil, err
	}
	world := h.world
	l, err := g.Load(world, id)
	if err != nil {
		world = ""
		if l, err = g.Load(world, id); err != nil {
			return "", nil, err
		}
	}
	for _, p := range l.Manifest.Permissions {
		if ok, err := g.Allowed(world, id, p.Name); err == nil && ok {
			remembered = append(remembered, p.Name)
		}
	}
	return l.Dir, remembered, nil
}

// RunCLI calls the loaded package's exported function export with in, waits up to timeout for what
// it returns (a promise is awaited) and gives the result. A function that is missing is
// ErrNoCLIExport; one that throws or rejects is an error with its message.
func (h *Host) RunCLI(export string, in CLIInput, timeout time.Duration) (CLIResult, error) {
	var id, lang string
	if err := h.do(func() {
		if h.loaded != nil {
			id, lang = h.loaded.ID, h.loaded.Lang
		}
	}); err != nil {
		return CLIResult{}, err
	}
	if id == "" {
		return CLIResult{}, errors.New("headless: no package is loaded")
	}
	if in.Argv == nil {
		in.Argv = []string{}
	}
	if in.Env == nil {
		in.Env = map[string]string{}
	}
	switch lang {
	case "lua":
		var v any
		var err error
		text := ""
		if in.Stdin != nil {
			var serr error
			if text, serr = in.Stdin(); serr != nil {
				return CLIResult{}, fmt.Errorf("reading standard input: %w", serr)
			}
		}
		ctx := map[string]any{"argv": in.Argv, "cwd": in.Cwd, "env": in.Env, "stdin": text}
		if derr := h.do(func() { v, err = h.callExport(h.world, id, export, []any{ctx}) }); derr != nil {
			return CLIResult{}, derr
		}
		if err != nil {
			if errors.Is(err, gplus.ErrNoFunction) {
				return CLIResult{}, ErrNoCLIExport
			}
			return CLIResult{}, err
		}
		raw, _ := json.Marshal(v)
		return DecodeCLIResult(raw)
	case "js":
		return h.runJS(id, export, in, timeout)
	}
	return CLIResult{}, fmt.Errorf("headless: %s has no entry that runs", id)
}

type cliTarget interface {
	FeedCLI(id, text string) error
	StartCLI(id, export string, ctx []byte) error
	PollCLI(id string) (js.CLIOutcome, bool, error)
}

func (h *Host) runJS(id, export string, in CLIInput, timeout time.Duration) (CLIResult, error) {
	if h.js == nil {
		return CLIResult{}, h.jsErr
	}
	t, ok := h.js.PackageTarget(h.world).(cliTarget)
	if !ok {
		return CLIResult{}, errors.New("headless: this JavaScript runtime has no shell entry points")
	}
	ctx, err := json.Marshal(in)
	if err != nil {
		return CLIResult{}, err
	}
	var serr error
	if derr := h.do(func() {
		defer h.act(id)()
		serr = t.StartCLI(id, export, ctx)
	}); derr != nil {
		return CLIResult{}, derr
	}
	if errors.Is(serr, mpkg.ErrNoExport) {
		return CLIResult{}, ErrNoCLIExport
	}
	if serr != nil {
		return CLIResult{}, serr
	}
	deadline := time.Now().Add(timeout)
	for {
		var out js.CLIOutcome
		var done bool
		var perr error
		if derr := h.do(func() {
			defer h.act(id)()
			out, done, perr = t.PollCLI(id)
		}); derr != nil {
			return CLIResult{}, derr
		}
		if perr != nil {
			return CLIResult{}, perr
		}
		if out.NeedStdin {
			text := ""
			if in.Stdin != nil {
				var serr error
				if text, serr = in.Stdin(); serr != nil {
					return CLIResult{}, fmt.Errorf("reading standard input: %w", serr)
				}
			}
			var ferr error
			if derr := h.do(func() { defer h.act(id)(); ferr = t.FeedCLI(id, text) }); derr != nil {
				return CLIResult{}, derr
			}
			if ferr != nil {
				return CLIResult{}, ferr
			}
			continue
		}
		if done {
			if out.Err != "" {
				return CLIResult{}, errors.New(out.Err)
			}
			return DecodeCLIResult(out.Value)
		}
		if timeout > 0 && time.Now().After(deadline) {
			return CLIResult{}, ErrCLITimeout
		}
		time.Sleep(2 * time.Millisecond)
	}
}
