// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"regexp"
	"strings"
)

// CoreStamp is the engine's version as a build script knows it, `git describe --tags` of the engine's
// checkout: -ldflags "-X github.com/waypointmu/waypointmu/app/engine.CoreStamp=v0.4.18-93-g8e72d94".
var CoreStamp string

// lastRelease is the engine's latest tag, for a build of a local checkout that stamps nothing (a test
// fails when it falls behind the tags).
const lastRelease = "0.4.18"

var (
	described = regexp.MustCompile(`-\d+-g[0-9a-f]+(-dirty)?$|-dirty$`)
	pseudo    = regexp.MustCompile(`[-.]\d{14}-[0-9a-f]{12}(\+dirty)?$`)
)

// engineRelease is the version of the engine compiled in: a release's number, with "-dev" for code
// past it.
func engineRelease() string {
	return releaseOf(CoreStamp, moduleVersion("github.com/waypointmu/waypointmu"))
}

func releaseOf(stamp, module string) string {
	if v := strings.TrimPrefix(stamp, "v"); v != "" {
		if described.MatchString(v) {
			return described.ReplaceAllString(v, "") + "-dev"
		}
		return v
	}
	// a local checkout (go.work) has no version of its own, and between tags there is only a
	// pseudo-version
	if module == "" || module == "(devel)" || pseudo.MatchString(module) {
		return lastRelease + "-dev"
	}
	return strings.TrimPrefix(module, "v")
}
