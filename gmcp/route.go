// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import "strings"

// Covers reports whether namespace prefix covers package pkg on dot boundaries: "Cobra" covers
// "Cobra" and "Cobra.Screen" but not "CobraX". It is the matching rule for claims and for the
// gmcp:<package> permission.
func Covers(prefix, pkg string) bool {
	return pkg == prefix || strings.HasPrefix(pkg, prefix+".")
}

// Claim routes every message whose package is covered by prefix to h, after the tree is updated and
// before the gmcp.<Level> events are raised (the message still lands in the tree and still raises its
// events). Claims cannot overlap: claiming "Cobra" while "Cobra.Screen" is claimed, or the reverse,
// fails with ErrClaimed. The returned func releases the claim.
func (s *State) Claim(prefix string, h func(Message)) (release func(), err error) {
	if !validName(prefix) || h == nil {
		return nil, ErrBadName
	}
	for p := range s.claims {
		if Covers(p, prefix) || Covers(prefix, p) {
			return nil, ErrClaimed
		}
	}
	s.claims[prefix] = h
	return func() { delete(s.claims, prefix) }, nil
}

func (s *State) claimFor(pkg string) func(Message) {
	for p, h := range s.claims {
		if Covers(p, pkg) {
			return h
		}
	}
	return nil
}
