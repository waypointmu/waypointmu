// SPDX-License-Identifier: GPL-3.0-or-later

// Package mpkg is the package manager both clients share: Mudlet's packages (.mpackage, .zip and
// .xml, read as Mudlet reads them: config.lua and the MudletPackage document) and our signed
// .wpk world packages, installed or linked per world, enabled, disabled, reloaded, updated and
// uninstalled; Mudlet's public repository as a browsable, unsigned source; a game's Client.GUI
// offer under the Automatic/Ask/Never setting; and the /package and /mudletrepo commands.
//
// The Manager is loop-owned. Downloads, unpacking and folder removal run on the loop's workers.
// It reaches a world's runtime through Target, which lang/lua/mudlet implements: items and scripts
// run there owned by "pkg:<name>", so disable and uninstall remove all of them.
package mpkg
