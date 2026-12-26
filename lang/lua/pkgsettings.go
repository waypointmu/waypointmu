// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"

	"github.com/waypointmu/waypointmu/abi"
)

// wpmu.pkg.settings (docs/design/25-package-scope-activation.md 5.1, 6.2; phase H): a package's
// own settings, as its manifest declares them and the user sets them (/package settings, the
// Settings section). Only a package has them; a script that is not one gets nil and a reason.
//
//	values        = wpmu.pkg.settings()               -- {key = value, ...}, defaults filled in
//	value [, err] = wpmu.pkg.settings.get(key)
//	value [, err] = wpmu.pkg.settings.set(key, value)  -- checked against the schema; the value stored
//	ok [, err]    = wpmu.pkg.settings.reset([key])     -- back to the default (no key: every one)
//	list          = wpmu.pkg.settings.schema()         -- {{key, type, default, label, help, choices, min, max, secret, perWorld}, ...}
//	id            = wpmu.pkg.settings.on(function(key, value) ... end)  -- after each change, by the user or itself
//	ok            = wpmu.pkg.settings.off(id)
//
// Values are booleans, numbers and strings (a colour is "#rrggbb"). A secret is the package's to
// read; it is never shown to the user in lists.

// PkgSettings is a package's own settings as the host gives them (abi/pkg.go).
type PkgSettings = abi.PkgSettings

// PkgSettingsHost is the optional part of the Host (or of an Extension, such as the Mudlet
// layer) behind wpmu.pkg.settings. owner is the package's runtime owner, "pkg:<id>".
type PkgSettingsHost interface {
	PkgSettings(world, owner string) (PkgSettings, bool)
}

// PackageManagerOpener is the optional part of the Host that opens the Package Manager on a package's
// page (the link of wpmu.pkg.settings.open's form); FormDialogs shows form dialogs (wpmu.dialog.form).
type PackageManagerOpener interface {
	OpenPackageManager(id string) error
}

// FormDialogs is the optional part of the Host that shows form dialogs.
type FormDialogs interface {
	Forms() abi.FormHost
}

// ThemeDialogs is the optional part of the Host that keeps package themes (wpmu.theme).
type ThemeDialogs interface {
	Themes() abi.ThemeHost
}

func (r *Runtime) optionalHost(f func(any) bool) {
	if f(r.host) {
		return
	}
	for _, e := range r.exts {
		if f(e) {
			return
		}
	}
}

func (r *Runtime) pkgSettingsHost() PkgSettingsHost {
	if h, ok := r.host.(PkgSettingsHost); ok {
		return h
	}
	for _, e := range r.exts {
		if h, ok := e.(PkgSettingsHost); ok {
			return h
		}
	}
	return nil
}

// pkgOwner is the package a call acts for: the script's own environment when it is a package's,
// else the owner of the running call (a package running in a shared environment, as Mudlet-mode
// packages do); "" when it is no package.
func (r *Runtime) pkgOwner(so *scriptEnv) string {
	if strings.HasPrefix(so.name, "pkg:") {
		return so.name
	}
	if strings.HasPrefix(r.cur.owner, "pkg:") {
		return r.cur.owner
	}
	return ""
}
