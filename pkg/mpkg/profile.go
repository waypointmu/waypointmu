// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"io/fs"
	"os"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
)

// readProfile reads only a package's GMCP+ file (gmcp.json, or gmcp.xml) from its folder. What it
// declares is all the package manager asks of it, and reading the layouts it names as well takes
// a good part of a second for a large package in a browser.
func readProfile(files, name string) (*gmcpplus.GMCP, error) {
	root, err := os.OpenRoot(files)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if name == "" {
		name = gmcpplus.JSONFile
	}
	stem := strings.TrimSuffix(strings.TrimSuffix(name, ".xml"), ".json")
	set, _, err := gmcpplus.Read(onlyFiles{root.FS(), stem + ".json", stem + ".xml"}, name)
	if err != nil {
		return nil, err
	}
	return set.GMCP, nil
}

// onlyFiles is an FS in which nothing but two files exists.
type onlyFiles struct {
	fsys fs.FS
	a, b string
}

func (o onlyFiles) Open(name string) (fs.File, error) {
	if name != o.a && name != o.b {
		return nil, fs.ErrNotExist
	}
	return o.fsys.Open(name)
}
