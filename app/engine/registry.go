// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// registry.go: the Package Manager's Browse view: everything the signed WaypointMU registry
// (packages) offers this client, with what is installed of it. The index is read and
// checked the way an install reads it (mpkg Manager.Registry: signature chain, then checksums).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// registryWait bounds a registry look-up: an offline client answers in seconds, never hangs.
const registryWait = 30 * time.Second

// RegistryItem is one package of the registry (frontend contract: RegistryItem).
type RegistryItem struct {
	ID        string `json:"id"` // <kind>/<owner>/<package>, what an install is asked for
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Title     string `json:"title"`
	// Version is the newest release that fits this client.
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	// Kind is "library" (a library or a help document pack: code or documents other packages and the
	// client use) or "package" (a world package or a client extension: what the Package Manager runs);
	// PackageKind is the registry's own kind: library, doc, world, extension, skin...
	Kind        string   `json:"kind"`
	PackageKind string   `json:"packageKind"`
	Scope       string   `json:"scope,omitempty"` // global (client-wide) or world, for a package
	Platforms   []string `json:"platforms"`
	Widget      bool     `json:"widget,omitempty"` // it declares a widget (the Widget Manager lists it)
	Trust       string   `json:"trust,omitempty"`
	// Devices are the device classes the package's "devices" attribute names (phone, tablet, desktop, web).
	// None means every device.
	Devices []string `json:"devices,omitempty"`
	// Shipped: this app carries a copy (Restore installs it with no network).
	Shipped bool `json:"shipped,omitempty"`
	// Installed, InstalledVersion and Update: what this computer has, and whether the registry's
	// version is newer.
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installedVersion,omitempty"`
	Update           bool   `json:"update,omitempty"`
	// Managed: the app carries this package (managed.go); it is always installed, at ManagedVersion, never has
	// an update and cannot be changed. It is updated when the app is.
	Managed        bool   `json:"managed,omitempty"`
	ManagedVersion string `json:"managedVersion,omitempty"`

	// The fields below are what the Package Manager's detail view adds. Requires, Signer and
	// PublishedAt come from the signed index's releases.json (no archive is opened); Permissions
	// and Changelog only from the archive, through RegistryItemDetail; Dependents are computed
	// from the registry and the installed packages. A registry or an engine without a field omits it.
	Requires    []RegistryNeed  `json:"requires,omitempty"`
	Signer      *RegistrySigner `json:"signer,omitempty"`
	Permissions []RegistryPerm  `json:"permissions,omitempty"`
	Changelog   string          `json:"changelog,omitempty"`
	PublishedAt string          `json:"publishedAt,omitempty"`
	Dependents  []string        `json:"dependents,omitempty"`
	// Defaults is what a world package says it wants to be by default (nil: it declares nothing). The Package
	// Manager installs one that asks to be on in every world once, with no world open (mpkg.RegistryDefaultsOf).
	Defaults *mpkg.RegistryDefaults `json:"defaults,omitempty"`
}

// RegistryNeed is one requirement of a registry release. Kind is "library" or "package" of the
// item it names when the registry lists it, "capability" for a capability, else empty.
type RegistryNeed struct {
	ID       string `json:"id"`
	Range    string `json:"range,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

// RegistrySigner is the signature chain the registry verified: the key id of the repository that
// lists the package (RegistryItemDetail: of the package author), its name, and whether the
// configured root certifies it.
type RegistrySigner struct {
	KeyID     string `json:"keyId"`
	Name      string `json:"name,omitempty"`
	Certified bool   `json:"certified"`
}

// RegistryPerm is a permission a package declares, with the reason it gives.
type RegistryPerm struct {
	Name   string `json:"name"`
	Reason string `json:"reason,omitempty"`
}

// RegistryListing is the registry as the Browse view shows it.
type RegistryListing struct {
	Items    []RegistryItem `json:"items"`
	Warnings []string       `json:"warnings,omitempty"`
}

// registryKind sorts the registry's kinds into the two the Browse view shows.
func registryKind(k string) string {
	if k == "library" || k == "doc" {
		return "library"
	}
	return "package"
}

// RegistryPackages lists every package of the registry that fits this client, marked with what is
// installed and what could be updated. It waits for the network (30 s at most): call it off the
// loop. An unreachable registry or an index that does not verify is an error naming it plainly.
func (e *Engine) RegistryPackages() (RegistryListing, error) {
	ctx, cancel := context.WithTimeout(context.Background(), registryWait)
	defer cancel()
	return e.registryPackages(ctx)
}

func (e *Engine) registryPackages(ctx context.Context) (RegistryListing, error) {
	out := RegistryListing{Items: []RegistryItem{}}
	var m *mpkg.Manager
	if err := e.Do(func() { m = e.pkgManager() }); err != nil {
		return out, err
	}
	warmed := make(chan error, 1)
	go func() { warmed <- m.WarmRegistry(ctx) }() // the details are read while the listing is
	list, warn, err := m.Registry(ctx)
	if err != nil {
		<-warmed
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return out, errors.New("the package registry did not answer in time; check the connection and try again")
		}
		return out, fmt.Errorf("cannot read the package registry: %w", err)
	}
	<-warmed
	have := map[string]LibItem{}
	_ = e.Do(func() {
		for _, it := range e.Library(nil) {
			if !it.Restorable {
				have[strings.ToLower(it.ID)] = it
			}
		}
	})
	shipped := map[string]bool{}
	for _, sp := range pkg.ReadShipped() {
		shipped[strings.ToLower(sp.ID)] = true
	}
	for _, l := range list {
		it := registryItem(l)
		id := strings.ToLower(it.ID)
		it.Shipped = shipped[id]
		if it.Defaults != nil {
			it.Defaults.Heard = it.Shipped // only what the app carries has its defaults heard (DeclaredDefaults)
		}
		// a library installed by the boot is listed by its bare name
		x, ok := have[id]
		if !ok && strings.HasPrefix(id, pkg.LibNamespace) {
			x, ok = have[strings.TrimPrefix(id, pkg.LibNamespace)]
		}
		if ok {
			it.Installed, it.InstalledVersion = true, x.Version
			it.Update = x.Version != "" && newer(it.Version, x.Version)
		}
		// the app's own: what it carries is what is installed, and the registry's newer release is not an
		// update of it (the next app has it)
		if v, managed := e.managedOf(it.ID); managed {
			it.Managed, it.ManagedVersion, it.Update = true, v, false
			it.Installed = true
			it.InstalledVersion = nzs(v, it.InstalledVersion)
		}
		out.Items = append(out.Items, it)
	}
	e.addRegistryDetails(ctx, m, &out)
	slices.SortStableFunc(out.Items, func(a, b RegistryItem) int {
		if a.Kind != b.Kind {
			return strings.Compare(b.Kind, a.Kind) // packages first
		}
		return strings.Compare(a.ID, b.ID)
	})
	out.Warnings = warn
	return out, nil
}

func registryItem(l gmcpkg.Listing) RegistryItem {
	ns := perm.Namespace(l.ID)
	name := strings.TrimPrefix(l.ID, ns+"/")
	if name == "" {
		ns, name = "", l.ID
	}
	it := RegistryItem{ID: l.ID, Namespace: ns, Name: name, Title: l.Title, Version: l.Latest, Description: l.Description,
		Kind: registryKind(l.Kind), PackageKind: l.Kind, Trust: l.Trust, Platforms: []string{}}
	if it.Title == "" {
		it.Title = name
	}
	if s, ok := l.Scope.(string); ok {
		it.Scope = s
	}
	for _, t := range l.Targets {
		if !slices.Contains(it.Platforms, t.Platform) {
			it.Platforms = append(it.Platforms, t.Platform)
		}
	}
	_, it.Widget = widgetDeclared(l.Attributes)
	if list, ok := l.Attributes["devices"].([]any); ok {
		for _, v := range list {
			if d, ok := v.(string); ok {
				it.Devices = append(it.Devices, d)
			}
		}
	}
	it.Defaults = mpkg.RegistryDefaultsOf(l.ID, l.Attributes, strings.HasPrefix(l.ID, "c/waypointmu/"))
	return it
}

// addRegistryDetails fills Requires, Signer, PublishedAt and Dependents from the registry's
// releases.json and the installed packages. A registry that cannot give them leaves the listing as
// it was, with a warning.
func (e *Engine) addRegistryDetails(ctx context.Context, m *mpkg.Manager, out *RegistryListing) {
	var ids []string
	for _, it := range out.Items {
		ids = append(ids, it.ID)
	}
	extras, err := m.RegistryExtras(ctx, ids)
	if err != nil {
		out.Warnings = append(out.Warnings, "package details are not available: "+err.Error())
	}
	kinds := map[string]string{}
	for _, it := range out.Items {
		kinds[strings.ToLower(it.ID)] = it.Kind
	}
	// who needs whom: the registry's newest releases, then what is installed
	needers := map[string]map[string]bool{}
	note := func(need, by string) {
		k := strings.ToLower(need)
		if needers[k] == nil {
			needers[k] = map[string]bool{}
		}
		needers[k][by] = true
	}
	for i := range out.Items {
		it := &out.Items[i]
		x, ok := extras[it.ID][it.Version]
		if !ok {
			continue
		}
		it.PublishedAt = x.Published
		if x.RepoKeyID != "" {
			it.Signer = &RegistrySigner{KeyID: x.RepoKeyID, Name: x.RepoName, Certified: x.Certified}
		}
		it.Requires = registryNeeds(x.Requires, kinds)
		for _, n := range it.Requires {
			if n.Kind != "capability" && !n.Optional {
				note(n.ID, it.ID)
			}
		}
	}
	_ = e.Do(func() {
		for by, ns := range m.InstalledRequires() {
			for _, n := range ns {
				if !n.Optional {
					note(n.ID, by)
				}
			}
		}
	})
	for i := range out.Items {
		it := &out.Items[i]
		for by := range needers[strings.ToLower(it.ID)] {
			if !strings.EqualFold(by, it.ID) {
				it.Dependents = append(it.Dependents, by)
			}
		}
		slices.Sort(it.Dependents)
	}
}

func registryNeeds(in []mpkg.RegistryNeed, kinds map[string]string) []RegistryNeed {
	var out []RegistryNeed
	for _, n := range in {
		r := RegistryNeed{ID: n.ID, Range: n.Range, Optional: n.Optional}
		if r.ID == "" {
			r.ID, r.Kind = n.Capability, "capability"
		} else {
			r.Kind = kinds[strings.ToLower(n.ID)]
		}
		if r.ID != "" {
			out = append(out, r)
		}
	}
	return out
}

// errNoRegistryItem answers a detail request for an id the registry does not list.
var errNoRegistryItem = errors.New("the package registry does not list that package")

// RegistryItemDetail is what the detail view needs of one package and only the archive holds:
// its declared permissions and its changelog (CHANGELOG.md in the package, if it ships one), with
// the archive's own requirements and the key that signed it. The archive is fetched with the same
// signature checks an install makes, at most 8 MiB, once (the answer is kept for a few minutes).
// Call it off the loop. Only the fields it knows are set (id, version, requires, signer,
// permissions, changelog): the client merges them into the item RegistryPackages gave.
func (e *Engine) RegistryItemDetail(id string) (RegistryItem, error) {
	ctx, cancel := context.WithTimeout(context.Background(), registryWait)
	defer cancel()
	id = strings.TrimSpace(id)
	if id == "" {
		return RegistryItem{}, errNoRegistryItem
	}
	var m *mpkg.Manager
	if err := e.Do(func() { m = e.pkgManager() }); err != nil {
		return RegistryItem{}, err
	}
	d, err := m.RegistryArchiveDetail(ctx, id)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return RegistryItem{}, errors.New("the package registry did not answer in time; check the connection and try again")
		}
		if errors.Is(err, mpkg.ErrNotListed) {
			return RegistryItem{}, errNoRegistryItem
		}
		return RegistryItem{}, fmt.Errorf("cannot read %s from the package registry: %w", id, err)
	}
	ns := perm.Namespace(id)
	name := strings.TrimPrefix(id, ns+"/")
	it := RegistryItem{ID: id, Namespace: ns, Name: name, Version: d.Version, Changelog: d.Changelog}
	for _, p := range d.Permissions {
		it.Permissions = append(it.Permissions, RegistryPerm{Name: p.Name, Reason: p.Reason})
	}
	it.Requires = registryNeeds(d.Requires, nil)
	if d.AuthorKeyID != "" {
		it.Signer = &RegistrySigner{KeyID: d.AuthorKeyID, Certified: d.Trust == "sole" || d.Trust == string(gmcpkg.Approved)}
	}
	return it, nil
}

// PkgNeed is one requirement of an installed package.
type PkgNeed struct {
	ID       string `json:"id"`
	Range    string `json:"range,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

type installedNeedsMap struct {
	req  map[string][]PkgNeed
	deps map[string][]string
}

// installedNeeds reads what the installed standard packages require, and so who depends on whom.
// Call it on the loop.
func installedNeeds(m *mpkg.Manager) installedNeedsMap {
	n := installedNeedsMap{req: map[string][]PkgNeed{}, deps: map[string][]string{}}
	for by, ns := range m.InstalledRequires() {
		for _, x := range ns {
			n.req[strings.ToLower(by)] = append(n.req[strings.ToLower(by)], PkgNeed{ID: x.ID, Range: x.Range, Optional: x.Optional})
			if !x.Optional && !strings.EqualFold(x.ID, by) && !slices.Contains(n.deps[strings.ToLower(x.ID)], by) {
				n.deps[strings.ToLower(x.ID)] = append(n.deps[strings.ToLower(x.ID)], by)
			}
		}
	}
	for k := range n.deps {
		slices.Sort(n.deps[k])
	}
	for k := range n.req {
		slices.SortFunc(n.req[k], func(a, b PkgNeed) int { return strings.Compare(a.ID, b.ID) })
	}
	return n
}

func (n installedNeedsMap) of(id string) ([]PkgNeed, []string) {
	k := strings.ToLower(id)
	if _, ok := n.req[k]; !ok && len(n.deps[k]) == 0 {
		// a library installed by the boot is listed by its bare name
		k = pkg.LibNamespace + strings.TrimPrefix(k, pkg.LibNamespace)
	}
	return n.req[k], n.deps[k]
}
