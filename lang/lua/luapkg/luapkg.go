// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package luapkg loads the package manager's Lua packages into a plain Lua runtime: what a front
// end without Mudlet mode (the web client) needs, and what the Mudlet layer uses for a world that
// is not in Mudlet mode.
package luapkg

import (
	"errors"
	"fmt"

	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// Target is rt as the package manager's target.
func Target(rt *lua.Runtime) mpkg.Target { return target{rt} }

type target struct{ rt *lua.Runtime }

func (target) Mudlet() bool { return false }
func (target) LoadMudlet(mpkg.Record, *mpkg.Archive, bool) error {
	return errors.New("this world does not run Mudlet mode")
}
func (t target) LoadWPK(rec mpkg.Record, src []byte) error {
	if rec.Lang != "lua" {
		return fmt.Errorf("%s is a %s package; only Lua world packages run from /package so far", rec.Name, rec.Lang)
	}
	if rec.Std != nil {
		return LoadStd(t.rt, rec, src)
	}
	t.rt.SetModules(rec.Owner(), rec.Modules)
	t.rt.SetListen(rec.Owner(), rec.Listen)
	if err := t.rt.LoadPackage(rec.Owner(), string(src), rec.Subscribe); err != nil {
		return err
	}
	// start(gnext) (3.3.12) runs in the record's world: gnext:subscribe is called there, and it is
	// refused unless the manifest's <subscribe> list (rec.Subscribe) names the package.
	return t.rt.StartPackage(rec.Owner(), rec.World)
}

// CallExport implements mpkg.Exporter.
func (t target) CallExport(world, id, name string, args []any) (any, error) {
	return CallExport(t.rt, world, id, name, args)
}

// CallExport calls a package's export in rt.
func CallExport(rt *lua.Runtime, world, id, name string, args []any) (any, error) {
	v, err := rt.CallExport("pkg:"+id, world, name, args)
	if errors.Is(err, lua.ErrNoExport) {
		return nil, mpkg.ErrNoExport
	}
	return v, err
}

// ExportNames implements mpkg.LinkedExporter.
func (t target) ExportNames(_, id string) ([]string, error) { return ExportNames(t.rt, id) }

// CallLinkedExport implements mpkg.LinkedExporter.
func (t target) CallLinkedExport(world, id, name string, args []any) (any, error) {
	return CallLinked(t.rt, world, id, name, args)
}

// ExportNames lists a package's exports in rt.
func ExportNames(rt *lua.Runtime, id string) ([]string, error) {
	names, err := rt.ExportNames("pkg:" + id)
	if errors.Is(err, lua.ErrClosed) {
		return nil, mpkg.ErrNotRunning
	}
	return names, err
}

// CallLinked calls a linked package's export in rt.
func CallLinked(rt *lua.Runtime, world, id, name string, args []any) (any, error) {
	v, err := rt.CallLinked("pkg:"+id, world, name, args)
	if errors.Is(err, lua.ErrNoExport) {
		return nil, mpkg.ErrNoExport
	}
	return v, err
}

func (t target) Unload(rec mpkg.Record, uninstall bool) {
	t.rt.EndPackage(rec.Owner(), uninstall)
	t.rt.Unload(rec.Owner())
}
func (target) Owned(string) map[string]int { return nil }

// LoadStd runs a package of the standard with its core API (lua.Runtime.LoadStd).
func LoadStd(rt *lua.Runtime, rec mpkg.Record, src []byte) error {
	h := rec.Std
	return rt.LoadStd(lua.PackageInfo{ID: rec.Name, Version: rec.Version, World: rec.World, ClientWide: h.ClientWide,
		Dir: rec.Path, Entry: rec.Entry, Memory: h.Memory, Allowed: h.Allowed, Ask: h.Ask, Storage: h.Storage, Subscribe: rec.Subscribe, Listen: rec.Listen,
		Modules: rec.Modules, Linked: h.Linked, Libraries: mpkg.LuaModules("", rec.Libs),
		LastRun: h.LastRun, SetLastRun: h.SetLastRun, Channel: h.Channel}, string(src))
}
