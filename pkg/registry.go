// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

// Registry is the waypointmu-packages manifest.json (docs/design/11).
type Registry struct {
	Schema   int     `json:"schema"`
	Updated  string  `json:"updated"`
	Packages []Entry `json:"packages"`
}

// Entry is one package or library in the registry.
type Entry struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Kind    string `json:"kind"` // extension, world-package, mpackage, library
	Lang    string `json:"lang"`
	Keys    []Key  `json:"keys"`
	Source  struct {
		Manifest string `json:"manifest"`
	} `json:"source"`
	Licence string   `json:"licence"`
	Status  string   `json:"status"`
	Yanked  []string `json:"yanked,omitempty"`
}

// Find returns the entry with id.
func (r Registry) Find(id string) (Entry, bool) {
	for _, e := range r.Packages {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// OwnerManifest is the manifest an owner hosts for one package: every release.
type OwnerManifest struct {
	ID       string    `json:"id"`
	Releases []Release `json:"releases"`
}

// Release is one version of a package.
type Release struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Licence string `json:"licence,omitempty"`
	Source  Source `json:"source,omitempty"`
	// Needs: the lowest Client API version this release works with (0 = any).
	NeedsAPI int `json:"needs_api,omitempty"`
}

// Best returns the newest release allowed by r that is not yanked and fits api.
func (m OwnerManifest) Best(r Range, yanked []string, api int) (Release, Version, bool) {
	skip := map[string]bool{}
	for _, y := range yanked {
		skip[y] = true
	}
	var best Release
	var bv Version
	found := false
	for _, rel := range m.Releases {
		v, err := ParseVersion(rel.Version)
		if err != nil || skip[rel.Version] || !r.Allows(v) || (rel.NeedsAPI > api && api > 0) {
			continue
		}
		if !found || v.Compare(bv) > 0 {
			best, bv, found = rel, v, true
		}
	}
	return best, bv, found
}
