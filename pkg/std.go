// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

// The engine as a host of the gmcpkg standard (github.com/waypointmu/gmcpkg): the one
// configuration that the libraries (libs.go) and the package manager (pkg/mpkg) share, and
// where the library repository and the root it is trusted under are configured.

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/paths"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
)

// StdPlatformVersion is the engine's version as the standard's targets see it. It must be a
// release number: a pre-release version (0.1.0-beta9) is in no range, so nothing would fit.
const StdPlatformVersion = "0.1.0"

// ReleaseVersion is a client's version as targets are matched against it: without "v", a
// pre-release tag or build metadata (0.1.0-beta9 and v0.1.0-3-gabc1234-dirty are 0.1.0). A
// version that is no number ("dev") is StdPlatformVersion.
func ReleaseVersion(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	r, err := ParseVersion(v)
	if err != nil {
		return StdPlatformVersion
	}
	return r.String()
}

// ClientPlatform is what a WaypointMU client (desktop, terminal, web or phone) is to a package's
// targets, beside the engine it embeds: the clients share one version line.
const ClientPlatform = "waypointmu-client"

var clientRelease atomic.Value // string: this program's release as a client, "" when it is none

// SetClientVersion says this program is a WaypointMU client of version v, so that libraries
// (Libs) also resolve and load what targets ClientPlatform at that release (ReleaseVersion; a
// development build is StdPlatformVersion). Call it before the first use of Libs. "" is no client:
// only what targets the engine fits.
func SetClientVersion(v string) {
	if v != "" {
		v = ReleaseVersion(v)
	}
	clientRelease.Store(v)
}

// forClient reports whether one of targets names this client at its release.
func forClient(targets []gmcpkg.Target) bool {
	v, _ := clientRelease.Load().(string)
	return v != "" && slices.ContainsFunc(targets, func(t gmcpkg.Target) bool {
		return t.Platform == ClientPlatform && gmcpkg.InRange(v, t.Versions)
	})
}

// libConfig is StdConfig as libraries are resolved and installed: a client also takes what
// targets it (SetClientVersion), which the package manager decides by its own platform.
func libConfig(home string, roots []gmcpkg.Object) gmcpkg.Config {
	cfg := StdConfig(home, roots)
	if v, _ := clientRelease.Load().(string); v != "" {
		cfg.Layers[ClientPlatform] = v
	}
	return cfg
}

// stdMudletVersion is the Mudlet the engine's compatibility layer stands in for
// (lang/lua/mudlet.MudletVersion).
const stdMudletVersion = "5.1.2"

// DefaultRepository and DefaultRoots are what the clients are built with: the format 2 root
// (pkg/roots) and the official repository. A new root version is added as roots/2.json and listed
// after the first; TestBuiltInTrust refuses a root without a repository, and one that is not format 2.
// OfficialRepository and OfficialTrust are the project's two repositories: packages, and the trust list, which is
// read from there only when the official repository is the one in force.
const (
	OfficialRepository = "https://raw.githubusercontent.com/waypointmu/packages/main/"
	OfficialTrust      = "https://raw.githubusercontent.com/waypointmu/trust/main/"
)

//go:embed roots/1.json
var root1 []byte

var (
	DefaultRepository = OfficialRepository
	DefaultRoots      = builtInRoots(root1)
)

// builtInRoots parses embedded root files, oldest first. A bad one stops the program.
func builtInRoots(files ...[]byte) []gmcpkg.Object {
	var out []gmcpkg.Object
	for _, b := range files {
		o, err := gmcpkg.Parse(b)
		if err != nil {
			panic("pkg: the built-in root: " + err.Error())
		}
		out = append(out, o)
	}
	return out
}

// Repository is where libraries come from and the root chain that certifies it.
type Repository struct {
	Location string          // an https address or an absolute folder
	Roots    []gmcpkg.Object // oldest first
	Trust    string          // where the trust list is read from alone; "" is from the repository itself
}

// RepositoryFile is the file in the data folder that overrides the built-in repository:
//
//	{"location": "https://... or /a/folder", "roots": ["/path/to/root/1.json"], "trust": "https://... or /a/folder"}
const RepositoryFile = "repository.json"

// ConfiguredRepository is the repository in force: $WPMU_REPOSITORY, $WPMU_REPOSITORY_ROOT
// (root files, comma separated, oldest first) and $WPMU_TRUST, else <home>/repository.json, else
// the built-in one. The official repository takes OfficialTrust unless told otherwise. Whoever can set these decides what code the client trusts, as with any file under the
// data folder.
func ConfiguredRepository(home string) (Repository, error) {
	r := Repository{Location: DefaultRepository, Roots: DefaultRoots}
	var roots []string
	var file struct {
		Location string   `json:"location"`
		Roots    []string `json:"roots"`
		Trust    string   `json:"trust"`
	}
	b, err := os.ReadFile(filepath.Join(home, RepositoryFile))
	switch {
	case home == "" || errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return r, err
	default:
		if err := json.Unmarshal(b, &file); err != nil {
			return r, fmt.Errorf("%s: %w", RepositoryFile, err)
		}
	}
	if v := os.Getenv("WPMU_REPOSITORY"); v != "" {
		file.Location = v
	}
	if v := os.Getenv("WPMU_REPOSITORY_ROOT"); v != "" {
		file.Roots = strings.Split(v, ",")
	}
	if file.Location != "" {
		r.Location = file.Location
	}
	if v := os.Getenv("WPMU_TRUST"); v != "" {
		file.Trust = v
	}
	r.Trust = file.Trust
	if r.Trust == "" && strings.TrimSuffix(r.Location, "/") == strings.TrimSuffix(OfficialRepository, "/") {
		r.Trust = OfficialTrust
	}
	roots = file.Roots
	if len(roots) > 0 {
		r.Roots = nil
		for _, p := range roots {
			b, err := os.ReadFile(strings.TrimSpace(p))
			if err != nil {
				return r, fmt.Errorf("the repository's root: %w", err)
			}
			o, err := gmcpkg.Parse(b)
			if err != nil {
				return r, fmt.Errorf("the repository's root %s: %w", p, err)
			}
			r.Roots = append(r.Roots, o)
		}
	}
	return r, nil
}

// stdPermissions are the engine's own permissions (gmcpkg docs/parity.md): true means only a
// client-wide package may have it (perm/reach.go decides the same split).
func stdPermissions() map[string]bool {
	out := map[string]bool{}
	for _, n := range []string{"fetch:game-packs", "ui:world", "ui:window", "ui:focus", "ui:arrangement", "ui:widgets", "ui:theme", "input:modes", "ui:bar", "ui:bar:", "ui:slot", "ui:slot:", "ui:overlay", "ui:overlay.cover", "ui:overlay.other", "ui:overlay.other:", "ui:screen", "session:connect:", "gmcp:", "command:", "store",
		"speech:listen", "speech:speak", "clipboard:read", "clipboard:write", "call:"} {
		out[gmcpkg.EnginePlatform+"/"+n] = false
	}
	for _, n := range []string{"worlds:read", "worlds:session", "ui:worlds", "ui:client", "ui:chrome.arrange", "session:reconnect", "dialog:files", "worlds:connect", "ui:workspace", "ui:all", "keys:global", "settings:client",
		"events:global", "tf:eval", "lua:reflect"} {
		out[gmcpkg.EnginePlatform+"/"+n] = true
	}
	return out
}

// StdDir is the standard's data folder under a client's data folder.
func StdDir(home string) string { return filepath.Join(home, "gmcpkg") }

// StdConfig is the engine's configuration of the standard under the data folder home.
func StdConfig(home string, roots []gmcpkg.Object) gmcpkg.Config {
	return gmcpkg.Config{
		Dir: StdDir(home), Roots: roots, Platform: gmcpkg.EnginePlatform, Version: StdPlatformVersion,
		// TF is not a sandbox: installing one asks to run it with full access
		Languages: []string{"lua", "js", "tf"}, Contained: []string{"lua", "js"},
		// what a gnext target may ask for: the script API and the GNext parts the engine speaks
		Features: []string{gmcpkg.FeatureEntryAlso, "gmcp", "ui.bind", "fetch",
			"gnext-api-1", "GNext.Cmd", "GNext.Subscribe", "GNext.Layout", "GNext.Package",
			// linked packages (GMCP+ SPEC.3 3.2.25): gplus, mpkg/linked.go and the runtimes
			"linked"},
		// the host interfaces a library may bind to (cairn-js is built for cairn ABI 18): the one table gmcpkg
		// keeps for the platform, so the command line and this engine cannot disagree
		ABI: gmcpkg.PlatformABI(gmcpkg.EnginePlatform),
		// cairn is part of the client: a requirement it meets downloads nothing
		BuiltIn:      stdlib.Provides(),
		Capabilities: map[string]string{"protocol:gmcp-plus": "1"},
		Layers:       map[string]string{"mudlet": stdMudletVersion},
		Permissions:  stdPermissions(),
		Shared:       SharedLayers(home),
	}
}

// SharedLayers are the folders of installed packages this account reads in place (gmcpkg's shared
// layers): its own data folder, where an installer for one person puts them, then the
// administrator's and the distribution's, the last two only where root owns the index and
// nobody else can write it (what runs from there runs for every user). Each holds packages.json and pkgs/.
func SharedLayers(home string) []gmcpkg.SharedLayer {
	out := []gmcpkg.SharedLayer{{Name: paths.LayerUser, Dir: home}}
	for _, p := range paths.System().SystemShares() {
		if p.Dir == "" || p.Dir == home {
			continue
		}
		index := filepath.Join(p.Dir, gmcpkg.SharedIndexFile)
		if _, err := os.Stat(index); err != nil || paths.SafeSystemFile(index) != nil {
			continue
		}
		out = append(out, gmcpkg.SharedLayer{Name: p.Layer, Dir: p.Dir})
	}
	return out
}
