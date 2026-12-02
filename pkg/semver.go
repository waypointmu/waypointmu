// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is a semantic version major.minor.patch with an optional -prerelease.
type Version struct {
	Major, Minor, Patch int
	Pre                 string
}

// ParseVersion reads "1.2.3" or "1.2.3-rc1" (a leading v is allowed).
func ParseVersion(s string) (Version, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	core, pre, _ := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("pkg: version %q is not major.minor.patch", s)
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 {
			return Version{}, fmt.Errorf("pkg: version %q is not major.minor.patch", s)
		}
		n[i] = v
	}
	return Version{n[0], n[1], n[2], pre}, nil
}

func (v Version) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

// Compare returns -1, 0 or 1. A prerelease sorts before its release.
func (v Version) Compare(o Version) int {
	for _, d := range []int{v.Major - o.Major, v.Minor - o.Minor, v.Patch - o.Patch} {
		if d != 0 {
			if d < 0 {
				return -1
			}
			return 1
		}
	}
	switch {
	case v.Pre == o.Pre:
		return 0
	case v.Pre == "":
		return 1
	case o.Pre == "":
		return -1
	case v.Pre < o.Pre:
		return -1
	}
	return 1
}

// Range is a version constraint: "^1.2.3" (same major; 0.x: same minor), "~1.2.3" (same
// minor), "=1.2.3" or "1.2.3" (exactly), ">=1.2.3", "*" or "" (any).
type Range struct {
	op string
	v  Version
}

// ParseRange reads a constraint.
func ParseRange(s string) (Range, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "*" {
		return Range{op: "*"}, nil
	}
	op := "="
	for _, p := range []string{">=", "^", "~", "="} {
		if strings.HasPrefix(s, p) {
			op, s = p, s[len(p):]
			break
		}
	}
	v, err := ParseVersion(s)
	if err != nil {
		return Range{}, err
	}
	return Range{op: op, v: v}, nil
}

// Allows reports whether v satisfies the range. Prereleases only match an exact pin.
func (r Range) Allows(v Version) bool {
	if v.Pre != "" && !(r.op == "=" && r.v.Compare(v) == 0) {
		return false
	}
	switch r.op {
	case "*":
		return true
	case "=":
		return v.Compare(r.v) == 0
	case ">=":
		return v.Compare(r.v) >= 0
	case "~":
		return v.Major == r.v.Major && v.Minor == r.v.Minor && v.Compare(r.v) >= 0
	case "^":
		if v.Compare(r.v) < 0 || v.Major != r.v.Major {
			return false
		}
		if r.v.Major == 0 {
			return v.Minor == r.v.Minor
		}
		return true
	}
	return false
}

func (r Range) String() string {
	if r.op == "*" {
		return "*"
	}
	return r.op + r.v.String()
}
