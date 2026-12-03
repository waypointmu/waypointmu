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

// ClaimSession is Claim for one session only: a world's extension claims its own session's
// messages, so the same namespace can be claimed once per session. A session claim covers the
// package before a global one does; overlap is refused only within the same session.
func (s *State) ClaimSession(session, prefix string, h func(Message)) (release func(), err error) {
	if !validName(prefix) || h == nil {
		return nil, ErrBadName
	}
	x := s.sess(session)
	for p := range x.claims {
		if Covers(p, prefix) || Covers(prefix, p) {
			return nil, ErrClaimed
		}
	}
	if x.claims == nil {
		x.claims = map[string]func(Message){}
	}
	x.claims[prefix] = h
	return func() {
		if y := s.sessions[session]; y != nil {
			delete(y.claims, prefix)
		}
	}, nil
}

func (s *State) claimFor(session, pkg string) func(Message) {
	if x := s.sessions[session]; x != nil {
		for p, h := range x.claims {
			if Covers(p, pkg) {
				return h
			}
		}
	}
	for p, h := range s.claims {
		if Covers(p, pkg) {
			return h
		}
	}
	return nil
}
