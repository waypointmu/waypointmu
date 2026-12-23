// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// registry.go: the Package Manager's Browse view: everything the signed WaypointMU registry
// (waypointmu-packages) offers this client, with what is installed of it. The index is read and
// checked the way an install reads it (mpkg Manager.Registry: signature chain, then checksums).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// registryWait bounds a registry look-up: an offline client answers in seconds, never hangs.
const registryWait = 30 * time.Second

// RegistryItem is one package of the registry (frontend contract: RegistryItem).
type RegistryItem struct {
	ID        string `json:"id"` // namespace/name, what an install is asked for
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
	// Shipped: this app carries a copy (Restore installs it with no network).
	Shipped bool `json:"shipped,omitempty"`
	// Installed, InstalledVersion and Update: what this computer has, and whether the registry's
	// version is newer.
	Installed        bool   `json:"installed"`
	InstalledVersion string `json:"installedVersion,omitempty"`
	Update           bool   `json:"update,omitempty"`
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
	list, warn, err := m.Registry(ctx)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return out, errors.New("the package registry did not answer in time; check the connection and try again")
		}
		return out, fmt.Errorf("cannot read the package registry: %w", err)
	}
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
		// a library installed by the boot is listed by its bare name
		x, ok := have[id]
		if !ok && strings.HasPrefix(id, pkg.LibNamespace) {
			x, ok = have[strings.TrimPrefix(id, pkg.LibNamespace)]
		}
		if ok {
			it.Installed, it.InstalledVersion = true, x.Version
			it.Update = x.Version != "" && newer(it.Version, x.Version)
		}
		out.Items = append(out.Items, it)
	}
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
	ns, name, _ := strings.Cut(l.ID, "/")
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
	return it
}
