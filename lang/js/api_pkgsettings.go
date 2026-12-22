// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"

	"github.com/waypointmu/waypointmu/abi"
)

// wpmu.pkg.settings (docs/design/25-package-scope-activation.md 5.1, 6.2; phase H): the package's
// own settings, as its manifest declares them and the user sets them (/package settings, the
// Settings section).
//
//	wpmu.pkg.settings()                  // -> {key: value, ...}, defaults filled in
//	wpmu.pkg.settings.get(key)           // -> the value
//	wpmu.pkg.settings.set(key, value)    // -> the value stored (checked against the schema; throws when refused)
//	wpmu.pkg.settings.reset(key?)        // back to the default (no key: every one)
//	wpmu.pkg.settings.schema()           // -> [{key, type, default, label, help, choices, min, max, secret, perWorld}]
//	wpmu.pkg.settings.on((key, value) => ...)  // -> handle; after each change, by the user or the package
//	wpmu.pkg.settings.off(handle)
//
// Where they come from is Options.PkgSettings; without it every call throws "package settings
// are not available in this client".
// PkgSettings is a package's own settings as the client gives them (pkg/mpkg's
// *PackageSettings implements it).
type PkgSettings = abi.PkgSettings

var errNoPkgSettings = errors.New("package settings are not available in this client")

func (r *Realm) pkgSettings() (PkgSettings, error) {
	o := r.rt.rs.o
	if o.PkgSettings == nil {
		return nil, errNoPkgSettings
	}
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	ps, ok := o.PkgSettings(r.rt.world, p)
	if !ok || ps == nil {
		return nil, errors.New(r.id + " is not in the package library")
	}
	return ps, nil
}
