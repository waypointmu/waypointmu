// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// Target is a world's JavaScript runtime as the package manager loads into it: a .wpk package
// whose lang is js gets its own realm there, started with start(gnext) (mpkg.Options.JS).
type Target struct{ rt *Runtime }

// PackageTarget is world's JavaScript runtime as a package target (the client's Options.JS).
func (rs *Runtimes) PackageTarget(world string) mpkg.Target { return Target{rt: rs.World(world)} }

// RunsJS implements mpkg.JSRunner: Attach loads this target's JavaScript packages, not the Lua ones.
func (Target) RunsJS() bool { return true }

// Mudlet implements mpkg.Target: a JavaScript runtime never runs Mudlet mode.
func (Target) Mudlet() bool { return false }

// LoadMudlet implements mpkg.Target: Mudlet packages are Lua.
func (Target) LoadMudlet(mpkg.Record, *mpkg.Archive, bool) error {
	return fmt.Errorf("a JavaScript world runtime does not run Mudlet packages")
}

// LoadWPK implements mpkg.Target: the package's realm is loaded with LoadFS from its folder, with
// the installed manifest's <subscribe> list (gnext.subscribe accepts only those), and start(api)
// runs once it has loaded (a .wpk without the standard's host gets start(gnext)). LoadFS reads and starts the package off this call, so a failure is
// reported through the Runtimes' Log (the binding's error path), not returned.
func (t Target) LoadWPK(rec mpkg.Record, _ []byte) error {
	if !strings.EqualFold(rec.Lang, "js") {
		return fmt.Errorf("%s is a %s package, not JavaScript", rec.Name, rec.Lang)
	}
	owner := perm.Principal{Kind: perm.WorldPkg, ID: rec.Name}
	if rec.Kind == mpkg.KindStd {
		owner.Hash = rec.Signer
		if owner.Hash == "" {
			owner.Hash = "sha256:" + rec.SHA256
		}
		// the client-wide context (world "") runs client extensions
		if rec.World == "" && rec.Scope == mpkg.ScopeGlobal {
			owner.Kind = perm.Extension
			owner.Official = rec.Std != nil && rec.Std.Official
		}
	}
	if t.rt.dirs == nil {
		t.rt.dirs = map[string]string{}
	}
	t.rt.dirs[rec.Name] = rec.Path
	failed := func(r *Realm, err error) {
		owed := t.rt.owed[rec.Name]
		t.rt.settled(rec.Name)
		if err != nil {
			t.rt.rs.logf("error", rec.Name, "load: %v", err)
			if rec.Failed != nil {
				rec.Failed(err)
			}
		} else if owed && r != nil {
			r.connectionEvent("connect")
		}
		if err == nil && rec.Started != nil {
			rec.Started()
		}
	}
	var std *PackageInfo
	if h := rec.Std; h != nil {
		std = &PackageInfo{Channel: h.Channel, ID: rec.Name, Version: rec.Version, World: rec.World, ClientWide: h.ClientWide, Dir: rec.Path, Screens: h.Screens, Official: h.Official, Memory: h.Memory,
			Allowed: h.Allowed, Ask: h.Ask, Breached: h.Breached, Linked: h.Linked, LastRun: h.LastRun, SetLastRun: h.SetLastRun}
		if h.Storage != nil {
			std.Storage = h.Storage
		}
	}
	if std != nil {
		if t.rt.loading == nil {
			t.rt.loading, t.rt.owed = map[string]bool{}, map[string]bool{}
		}
		t.rt.loading[rec.Name] = true
	}
	if len(rec.Libs) == 0 {
		t.rt.readThen(os.DirFS(rec.Path), rec.Entry, func(p Package, err error) {
			if t.rt.dirs[rec.Name] != rec.Path {
				return // switched off again while it was being read
			}
			if err != nil {
				failed(nil, err)
				return
			}
			p.Subscribe, p.SubscribeKnown = append([]string(nil), rec.Subscribe...), true
			p.Listen = append([]string(nil), rec.Listen...)
			p.Std = std
			t.rt.Load(owner, p, failed)
		})
		return nil
	}
	p, err := ReadPackageWithLibraries(rec.Path, rec.Entry, rec.Libs, rec.Subscribe)
	p.Listen = append([]string(nil), rec.Listen...)
	if err != nil {
		t.rt.settled(rec.Name)
		return err
	}
	p.Std = std
	t.rt.Load(owner, p, failed)
	return nil
}

var reExport = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// CallExport implements mpkg.Exporter: a function of the package's entry module.
func (t Target) CallExport(_, id, name string, args []any) (any, error) {
	r := t.rt.realms[id]
	if r == nil || t.rt.loading[id] {
		return nil, mpkg.ErrNotRunning
	}
	if !reExport.MatchString(name) {
		return nil, mpkg.ErrNoExport
	}
	b, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	out := ""
	if err := r.call(callHandler, "export "+name, func() error {
		v, err := r.vm.Call("__wpmu_export", name, string(b))
		out, _ = v.(string)
		return err
	}); err != nil {
		return nil, err
	}
	switch out {
	case "!":
		return nil, mpkg.ErrNoExport
	case "":
		return nil, nil
	}
	var res any
	return res, json.Unmarshal([]byte(out), &res)
}

// Unload implements mpkg.Target: the package's realm is closed (its timers and listeners go with it).
func (t Target) Unload(rec mpkg.Record, uninstall bool) {
	delete(t.rt.dirs, rec.Name)
	t.rt.settled(rec.Name)
	if r := t.rt.realms[rec.Name]; r != nil {
		r.end(uninstall)
		r.Close()
	}
}

// settled forgets that a package is loading.
func (rt *Runtime) settled(name string) {
	delete(rt.loading, name)
	delete(rt.owed, name)
}

// Owned implements mpkg.Target: a JavaScript realm's items are its own; the counts are not kept.
func (Target) Owned(string) map[string]int { return nil }

// ReadPackageWithLibraries reads a package folder and the libraries its entry declared into one
// set of files. It does file I/O.
func ReadPackageWithLibraries(dir, entry string, libs []gmcpkg.Library, subscribe []string) (Package, error) {
	p, err := ReadPackage(os.DirFS(dir), entry)
	if err != nil {
		return p, err
	}
	for name := range p.Files {
		if strings.HasPrefix(name, LibRoot) {
			return p, fmt.Errorf("a package may not have files under %s", LibRoot)
		}
	}
	p.Subscribe, p.SubscribeKnown = append([]string(nil), subscribe...), true
	p.Libs = map[string]string{}
	for _, l := range libs {
		if l.Lang != "js" {
			continue
		}
		lib, err := ReadPackage(os.DirFS(l.Dir), l.Module)
		if err != nil {
			return p, fmt.Errorf("the library %s: %w", l.Name, err)
		}
		for name, src := range lib.Files {
			p.Files[LibRoot+l.Name+"/"+name] = src
		}
		p.Libs[l.Name] = LibRoot + l.Name + "/" + lib.Entry
	}
	return p, nil
}

// StartCLI starts a package's shell entry point (docs/design/33-cli-entry-points): the exported
// function export is called with ctx, a JSON object {argv, cwd, env, stdin}, where stdin is the
// text already read and arrives in the function as stdin(), a promise of it. It returns once the
// call has been made; PollCLI says when what it returned has settled. mpkg.ErrNoExport: the entry
// exports no such function.
func (t Target) StartCLI(id, export string, ctx []byte) error {
	r := t.rt.realms[id]
	if r == nil || t.rt.loading[id] {
		return mpkg.ErrNotRunning
	}
	if !reExport.MatchString(export) {
		return mpkg.ErrNoExport
	}
	out := ""
	if err := r.call(callHandler, "cli "+export, func() error {
		v, err := r.vm.Call("__wpmu_cli", export, string(ctx))
		out, _ = v.(string)
		return err
	}); err != nil {
		return err
	}
	if out == "!" {
		return mpkg.ErrNoExport
	}
	return nil
}

// CLIOutcome is what a shell entry point settled to: Value is what it returned (JSON), or Err
// is why it threw or its promise was rejected.
type CLIOutcome struct {
	Value     json.RawMessage
	Err       string
	NeedStdin bool // the entry point called ctx.stdin(): FeedCLI answers it
}

// FeedCLI answers the entry point's ctx.stdin().
func (t Target) FeedCLI(id, text string) error {
	r := t.rt.realms[id]
	if r == nil {
		return mpkg.ErrNotRunning
	}
	return r.call(callHandler, "cli stdin", func() error {
		_, err := r.vm.Call("__wpmu_cli_feed", text)
		return err
	})
}

// PollCLI reports whether the entry point started by StartCLI has settled. Each call lets the
// package's pending jobs run.
func (t Target) PollCLI(id string) (CLIOutcome, bool, error) {
	r := t.rt.realms[id]
	if r == nil {
		return CLIOutcome{}, false, mpkg.ErrNotRunning
	}
	out := ""
	if err := r.call(callHandler, "cli poll", func() error {
		v, err := r.vm.Call("__wpmu_cli_poll")
		out, _ = v.(string)
		return err
	}); err != nil {
		return CLIOutcome{}, false, err
	}
	switch out {
	case "":
		return CLIOutcome{}, false, nil
	case "?":
		return CLIOutcome{NeedStdin: true}, false, nil
	}
	var res struct {
		OK bool            `json:"ok"`
		V  json.RawMessage `json:"v"`
		E  string          `json:"e"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		return CLIOutcome{}, false, err
	}
	if !res.OK {
		return CLIOutcome{Err: res.E}, true, nil
	}
	return CLIOutcome{Value: res.V}, true, nil
}
