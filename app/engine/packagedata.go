// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// packagedata.go: a package's data in one world (waypointmu docs/design/25 1.3, 1.4, 5.1, 5.2).
// Each world a package is active in has its own data folder, <data>/packages/<world>/data/<id>/:
// for a Mudlet package the writes of the copy-on-write view its scripts see as /profile/<name>/
// (the library copy stays as installed). The Package Manager's details page and the World
// manager's Packages section open it, and "Reset this world's data" empties it (mpkg
// Manager.ResetData: the package sees its own files again and runs again if it was running).

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// PkgData is a package's data folder in a world (frontend contract: PackageData).
type PkgData struct {
	World string `json:"world"`
	ID    string `json:"id"`
	Dir   string `json:"dir"`
	Size  int64  `json:"size"`  // bytes in it now
	Files int    `json:"files"` // files in it now (a whiteout counts)
}

// packageDataDir is id's data folder in world; an error when it is not active there.
func (e *Engine) packageDataDir(world, id string) (string, error) {
	world, id = strings.TrimSpace(world), strings.TrimSpace(id)
	if world == "" || id == "" {
		return "", errors.New("which package, in which world?")
	}
	m := e.pkgManager()
	for _, r := range m.List(world) {
		if strings.EqualFold(r.Name, id) {
			if r.Data != "" {
				return r.Data, nil
			}
			return m.DataDir(world, r.Name), nil
		}
	}
	return "", fmt.Errorf("%s is not in %s", id, world)
}

// PackageData reports id's data folder in world and what it holds.
func (e *Engine) PackageData(world, id string) (PkgData, error) {
	world = e.actWorld(world)
	var dir string
	var err error
	_ = e.Do(func() { dir, err = e.packageDataDir(world, id) })
	if err != nil {
		return PkgData{}, err
	}
	d := PkgData{World: world, ID: id, Dir: dir}
	_ = filepath.WalkDir(dir, func(_ string, de fs.DirEntry, err error) error {
		if err != nil || de.IsDir() {
			return nil
		}
		if fi, err := de.Info(); err == nil {
			d.Size += fi.Size()
			d.Files++
		}
		return nil
	})
	return d, nil
}

// OpenPackageData shows id's data folder in world in the file manager (made when it is missing).
func (e *Engine) OpenPackageData(world, id string) error {
	d, err := e.PackageData(world, id)
	if err != nil {
		return err
	}
	if e.o.OpenFolder == nil {
		return errors.New("this window cannot open folders; the data is in " + d.Dir)
	}
	return e.o.OpenFolder(d.Dir)
}

// ResetPackageData is "Reset this world's data": id's data in world goes and the package runs
// again with its own files (a running package is unloaded and loaded again).
func (e *Engine) ResetPackageData(world, id string) (string, error) {
	var msg string
	var err error
	_ = e.Do(func() {
		if _, err = e.packageDataDir(world, id); err != nil {
			return
		}
		msg, err = e.pkgManager().ResetData(world, id)
	})
	if err != nil {
		return "", err
	}
	e.emitEvent("", "packages:", "packages", map[string]any{"world": world})
	if strings.TrimSpace(msg) == "" {
		msg = "% " + id + "'s data in " + world + " was reset."
	}
	return msg, nil
}
