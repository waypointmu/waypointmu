// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/pkg"
)

// The help package: the "help" library of waypointmu-libs, the topics both clients show. It is installed like the other
// libraries (offered at start, updated by the library check) and read at run time; nothing of it is compiled in.
const (
	HelpLibID = "help"
	// HelpMinVersion is the oldest help this client accepts (libNeeds): the first with a page for each of its commands. Raise it
	// when a command is added; testdata/libs/help is that version and the tests read it.
	HelpMinVersion = "0.2.2"
	helpProbe      = "tf-manual-topics.txt"
)

// HelpPackage is the installed help package as the help window reads it.
type HelpPackage struct {
	Found   bool              `json:"found"`
	Dir     string            `json:"dir,omitempty"`
	Version string            `json:"version,omitempty"` // the package's version, when the library store knows it
	Client  string            `json:"client"`            // this client's version (topics carry since:/until:)
	Topics  map[string]string `json:"topics,omitempty"`  // file name -> Markdown
}

// FindHelp locates the help package of a data folder: $WPMU_HELP, the development folder ($WPMU_SCRIPTLIBS/help), the
// installer's folder beside the program, else the libraries folder.
func FindHelp(data string) (string, bool) {
	if d := pkg.Override(data, "WPMU_HELP"); d != "" && fileExists(filepath.Join(d, helpProbe)) {
		return d, true
	}
	// a copy beside the program is not checked: developer mode only
	if exe, err := os.Executable(); err == nil && pkg.Developer(data) {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		for _, d := range []string{
			filepath.Join(filepath.Dir(exe), "..", "share", "waypointmu", "libs", HelpLibID), // Linux packages
			filepath.Join(filepath.Dir(exe), "..", "Resources", "libs", HelpLibID),           // the macOS app bundle
			filepath.Join(filepath.Dir(exe), "libs", HelpLibID),                              // Windows, beside the .exe
		} {
			if fileExists(filepath.Join(d, helpProbe)) {
				return d, true
			}
		}
	}
	return findLib(data, HelpLibID)
}

// ReadHelpPackage reads the help package for the help window; Found is false when it is not installed.
func ReadHelpPackage(data, clientVersion string) HelpPackage {
	hp := HelpPackage{Client: clientVersion}
	dir, ok := FindHelp(data)
	if !ok {
		return hp
	}
	ents, err := os.ReadDir(filepath.Join(dir, "topics"))
	if err != nil {
		return hp
	}
	hp.Topics = map[string]string{}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(dir, "topics", e.Name())); err == nil {
			hp.Topics[e.Name()] = string(b)
		}
	}
	if lf, err := newLibs(data, "").Lock(); err == nil {
		if l, ok := lf.Libs[HelpLibID]; ok && sameDir(l.Dir, dir) {
			hp.Version = l.Version
		}
	}
	hp.Found, hp.Dir = len(hp.Topics) > 0, dir
	return hp
}
