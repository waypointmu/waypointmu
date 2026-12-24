// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// shipped.go: packages that come with the client. The object editor is one. The program carries
// signed .mudcpk files in a libs folder of its own, and installs those the user's data folder
// does not have (or has only an older version of), with no network and no question: they are part
// of the product, and the permissions they ask for are still asked when they first use them.
// What the user installed or updated from the package repository is never replaced, so the data
// folder (~/.wpmu, %APPDATA%) overrides the program's folder, and from then on the package updates
// from the repository like any other. A user who removes one keeps it removed until the program
// ships a newer one (mpkg.Manager.InstallShipped).
//
// Where the folder is, and how each installer fills it, is waypointmu/pkg's shipped.go. The files are
// the signed releases from waypointmu-packages (packages/<name>-<version>.mudcpk); the Makefile
// copies them in.

import (
	"context"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// isLibNeed reports whether a shipped package is one of the libraries the client keeps in its library
// folder (libs.go), rather than a package the package manager installs.
func isLibNeed(id string) bool {
	for _, n := range libNeeds {
		if id == pkg.LibNamespace+n.ID {
			return true
		}
	}
	return false
}

// seedShippedLibs installs the libraries that came with the client (tf-lib, cairn-tf, help) into the library folder when the user's has none or an older one, so a first start
// has nothing to download. It runs before the first check for missing libraries.
func (e *Engine) seedShippedLibs() {
	var archives [][]byte
	for _, sp := range pkg.ReadShipped() {
		if isLibNeed(sp.ID) {
			archives = append(archives, sp.Data)
		}
	}
	if len(archives) == 0 {
		return
	}
	archives = mpkg.OrderShipped(archives) // a library after the libraries it needs
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	l := newLibs(e.data, e.o.Version)
	if e.o.Managed != nil {
		l.Managed = func(name string) bool { return e.IsManaged(name) }
	}
	if _, err := l.InstallShipped(ctx, archives); err != nil {
		e.echo("% The libraries that came with the client could not be installed: " + err.Error())
	}
}

// installShipped offers every other shipped package to the package manager, unless the start is safe or
// without extensions. It runs once, after the loop starts. The set goes in dependency order, one
// package after the other, and a failure is reported once the rest are in (mpkg.InstallShippedSet).
func (e *Engine) installShipped() {
	var archives [][]byte
	names := map[string]string{}
	for _, sp := range pkg.ReadShipped() {
		if isLibNeed(sp.ID) {
			continue
		}
		archives = append(archives, sp.Data)
		names[sp.ID] = strings.TrimSuffix(sp.Name, ".mudcpk")
	}
	if len(archives) == 0 {
		return
	}
	_ = e.Do(func() {
		if e.boot != nil {
			if mode := e.boot.Mode(); mode.Safe || mode.NoExt {
				return
			}
		}
		e.pkgManager().ReconcileManaged(archives, func(id, msg string, err error) {
			switch {
			case err != nil:
				name := names[id]
				if name == "" {
					name = id
				}
				e.pkgOutput("", "% The package "+name+" that came with the client could not be installed: "+err.Error())
			case msg != "":
				e.pkgOutput("", msg)
			}
		}, func([]string) {
			// a shipped client-level extension (the object editor) runs client-wide from here
			e.startClientWide()
		})
	})
}

// adoptShared takes what an installer put in the shared folders (the administrator's, or the data
// folder's own) and is for this client: the object editor and any other package the person chose, read
// where it is, nothing copied. A package for another program (the terminal client's) is not this
// client's and is passed over. It runs once, after the loop starts, like installShipped.
func (e *Engine) adoptShared() {
	_ = e.Do(func() {
		if e.boot != nil {
			if mode := e.boot.Mode(); mode.Safe || mode.NoExt {
				return
			}
		}
		// a library the state has but the library index does not is completed first
		e.pkgManager().HealLibraries(func(msg string, err error) {
			switch {
			case err != nil:
				e.pkgOutput("", "% "+err.Error())
			case msg != "":
				e.pkgOutput("", msg)
			}
			e.pkgManager().AdoptShared(func(msg string, err error) {
				switch {
				case err != nil:
					e.pkgOutput("", "% "+err.Error())
				case msg != "":
					e.pkgOutput("", msg)
				}
				// a client-level extension (the object editor) runs client-wide from here
				e.startClientWide()
			})
		})
	})
}
