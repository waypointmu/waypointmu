// SPDX-License-Identifier: GPL-3.0-or-later

// Package clirun runs a package's or a script's shell entry points: `wpmu --run <file> [args]`
// and `wpmu --pkg <package> [verb] [args]` (docs/design/33-cli-entry-points.md). This file is the
// manifest's optional "cli" block and the resolution of the command line against it.
package clirun

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Exit codes of a shell run.
const (
	ExitOK    = 0
	ExitError = 1 // the entry point threw, rejected, or returned a nonzero exitCode
	ExitUsage = 2 // the command line or the setup is wrong: nothing ran
)

// Command is one verb of a package.
type Command struct {
	Export  string `json:"export"`
	Summary string `json:"summary,omitempty"`
}

// Spec is the "cli" block of mudpackage.json.
type Spec struct {
	Default     string             `json:"default,omitempty"`
	Commands    map[string]Command `json:"commands,omitempty"`
	Permissions []string           `json:"permissions,omitempty"`
}

var (
	reExport  = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)
	reCommand = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
)

// ErrUsage marks a command line that does not resolve; its text is the usage to show.
var ErrUsage = errors.New("usage")

// ParseManifest reads the "cli" block of a manifest's JSON. It returns nil, nil for a manifest
// without one (such a package cannot be run from the shell), and a clear error for a bad block.
func ParseManifest(manifest []byte) (*Spec, error) {
	var m struct {
		CLI json.RawMessage `json:"cli"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, err
	}
	if len(m.CLI) == 0 || string(m.CLI) == "null" {
		return nil, nil
	}
	if err := noDuplicateCommands(m.CLI); err != nil {
		return nil, err
	}
	var s Spec
	d := json.NewDecoder(bytes.NewReader(m.CLI))
	d.DisallowUnknownFields()
	if err := d.Decode(&s); err != nil {
		return nil, fmt.Errorf("cli: %w", err)
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// noDuplicateCommands finds a verb named twice (a JSON object silently keeps the last).
func noDuplicateCommands(raw []byte) error {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return fmt.Errorf("cli: %w", err)
	}
	cmds, ok := top["commands"]
	if !ok {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(cmds))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return errors.New("cli.commands: must be an object")
	}
	seen := map[string]bool{}
	for d.More() {
		k, err := d.Token()
		if err != nil {
			return fmt.Errorf("cli.commands: %w", err)
		}
		name, _ := k.(string)
		if seen[name] {
			return fmt.Errorf("cli.commands: %q is declared twice", name)
		}
		seen[name] = true
		var skip json.RawMessage
		if err := d.Decode(&skip); err != nil {
			return fmt.Errorf("cli.commands.%s: %w", name, err)
		}
	}
	return nil
}

// Validate checks the block: export names, verbs and permission strings.
func (s *Spec) Validate() error {
	if s.Default == "" && len(s.Commands) == 0 {
		return errors.New("cli: declares neither a default nor any commands")
	}
	if s.Default != "" && !reExport.MatchString(s.Default) {
		return fmt.Errorf("cli.default: %q is not an export name", s.Default)
	}
	for name, c := range s.Commands {
		switch {
		case !reCommand.MatchString(name):
			return fmt.Errorf("cli.commands: %q is not a command name (lower case letters, digits and -)", name)
		case strings.HasPrefix(name, "-"):
			return fmt.Errorf("cli.commands: %q may not start with -", name)
		case !reExport.MatchString(c.Export):
			return fmt.Errorf("cli.commands.%s.export: %q is not an export name", name, c.Export)
		}
	}
	seen := map[string]bool{}
	for _, p := range s.Permissions {
		if err := ValidPermission(p); err != nil {
			return fmt.Errorf("cli.permissions: %w", err)
		}
		if seen[p] {
			return fmt.Errorf("cli.permissions: %q is listed twice", p)
		}
		seen[p] = true
	}
	return nil
}

// ValidPermission checks the shape of a shell grant: a name such as "fs:read", "fs:write:./out"
// or "net:example.org": no blanks, no empty parts.
func ValidPermission(p string) error {
	if p == "" || strings.ContainsAny(p, " \t\r\n") || strings.HasPrefix(p, ":") || strings.HasSuffix(p, ":") {
		return fmt.Errorf("bad permission %q", p)
	}
	return nil
}

// Resolve picks the export for the arguments after the package: a declared command takes the rest;
// else the default takes all of them; else the error is ErrUsage with the usage as its text.
// "--help" and "-h" alone (as the first argument) are usage too, without an error: help is true.
// A first argument "--" runs the default with the rest, even when the rest starts with a command name.
func (s *Spec) Resolve(pkg string, args []string) (export string, rest []string, help bool, err error) {
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		return "", nil, true, nil
	}
	if len(args) > 0 && args[0] == "--" { // forces the default: what follows is input, whatever it is called
		if s.Default == "" {
			return "", nil, false, fmt.Errorf("%w: %s has no default command; \"--\" cannot be used\n%s", ErrUsage, pkg, s.Describe())
		}
		return s.Default, args[1:], false, nil
	}
	if len(args) > 0 {
		if c, ok := s.Commands[args[0]]; ok {
			return c.Export, args[1:], false, nil
		}
	}
	if s.Default != "" {
		return s.Default, args, false, nil
	}
	if len(args) == 0 {
		return "", nil, false, fmt.Errorf("%w: wpmu --pkg %s <command> [args...]\n%s", ErrUsage, pkg, s.Describe())
	}
	return "", nil, false, fmt.Errorf("%w: %s has no command %q\n%s", ErrUsage, pkg, args[0], s.Describe())
}

// Describe lists what the block declares.
func (s *Spec) Describe() string {
	var b strings.Builder
	names := make([]string, 0, len(s.Commands))
	for n := range s.Commands {
		names = append(names, n)
	}
	sort.Strings(names)
	if len(names) > 0 {
		b.WriteString("commands:\n")
		for _, n := range names {
			fmt.Fprintf(&b, "  %-14s %s\n", n, s.Commands[n].Summary)
		}
	}
	if s.Default != "" {
		fmt.Fprintf(&b, "default: %s (runs when the first argument is not a command)\n", s.Default)
	}
	if len(s.Permissions) > 0 {
		fmt.Fprintf(&b, "permissions: %s (pass --allow <permission> for any not yet allowed)\n", strings.Join(s.Permissions, " "))
	}
	return strings.TrimRight(b.String(), "\n")
}

// Missing returns the permissions in needed that granted does not cover. "fs:read" and "fs:write"
// are covered by the same name with a folder ("fs:write:./out"); a write grant covers read.
func Missing(needed, granted []string) []string {
	var out []string
	for _, n := range needed {
		ok := false
		for _, g := range granted {
			if g == n || covers(g, n) {
				ok = true
				break
			}
		}
		if !ok {
			out = append(out, n)
		}
	}
	return out
}

func covers(g, n string) bool {
	for _, kind := range []string{"fs:read", "fs:write"} {
		if n == kind && (strings.HasPrefix(g, kind+":") || kind == "fs:read" && (g == "fs:write" || strings.HasPrefix(g, "fs:write:"))) {
			return true
		}
	}
	return false
}
