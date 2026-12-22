// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package help

import (
	"fmt"
	"strconv"
	"strings"
)

// The clients, by the names since: and until: use, and the front end each is.
const (
	ClientWpmu   = "wpmu"              // the terminal client
	ClientGUI    = "waypointmu-client" // the WaypointMU Client, the desktop app
	ClientWeb    = "waypointmu-web"    // the web client
	ClientMobile = "waypointmu-mobile" // the mobile client
)

var clientFrontEnd = map[string]string{ClientWpmu: FrontEndTUI, ClientGUI: FrontEndGUI, ClientWeb: FrontEndWeb, ClientMobile: FrontEndMobile}

// Client is who the help is parsed for: a client name (ClientWpmu, ClientGUI, ClientWeb or ClientMobile) and its version. A topic is shown when it is for the
// client's front end (only:) and since <= Version < until for this client's name. An empty Version (a development build) shows every
// version's topics.
type Client struct {
	Name    string
	Version string
}

// FrontEnd is the client's front end ("" for the zero Client or an unknown name).
func (c Client) FrontEnd() string { return clientFrontEnd[c.Name] }

// Shows reports whether topic t is for this client's version (since: and until:). Other clients' entries do not matter.
func (c Client) Shows(t *Topic) bool {
	if c.Name == "" || c.Version == "" {
		return true
	}
	if _, err := versionParts(c.Version); err != nil { // a development build
		return true
	}
	if s, ok := t.Since[c.Name]; ok && CompareVersions(c.Version, s) < 0 {
		return false
	}
	if u, ok := t.Until[c.Name]; ok && CompareVersions(c.Version, u) >= 0 {
		return false
	}
	return true
}

// parseVersions reads "wpmu 0.0.3, waypointmu-client 0.5.0".
func parseVersions(v string) (map[string]string, error) {
	out := map[string]string{}
	for part := range strings.SplitSeq(v, ",") {
		f := strings.Fields(part)
		if len(f) == 0 {
			continue
		}
		if len(f) != 2 {
			return nil, fmt.Errorf("%q is not \"client version\"", strings.TrimSpace(part))
		}
		if _, ok := clientFrontEnd[f[0]]; !ok {
			return nil, fmt.Errorf("unknown client %q (%s, %s, %s or %s)", f[0], ClientWpmu, ClientGUI, ClientWeb, ClientMobile)
		}
		if _, err := versionParts(f[1]); err != nil {
			return nil, err
		}
		out[f[0]] = f[1]
	}
	return out, nil
}

// versionParts reads "0.0.3" (a leading v and a -suffix are ignored).
func versionParts(v string) ([]int, error) {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	var out []int
	for p := range strings.SplitSeq(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("version %q is not numbers with dots", v)
		}
		out = append(out, n)
	}
	return out, nil
}

// CompareVersions compares two dotted versions numerically: -1, 0 or 1. A version that does not parse counts as the newest.
func CompareVersions(a, b string) int {
	pa, ea := versionParts(a)
	pb, eb := versionParts(b)
	switch {
	case ea != nil && eb != nil:
		return 0
	case ea != nil:
		return 1
	case eb != nil:
		return -1
	}
	for i := range max(len(pa), len(pb)) {
		x, y := 0, 0
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}
