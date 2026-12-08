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
	return s.claimSession(session, prefix, &sessClaim{h: h})
}

// ClaimExact is ClaimSession for the package of that name alone, not the names below it, so that
// "Space.Power" and "Space.Power.Group" can both be claimed: data packages are subscribed by their
// exact names (GMCP+ 2.3). It fails with ErrClaimed when the name is claimed already, or covered by
// a ClaimSession prefix; a later ClaimSession of a prefix covering it fails too.
func (s *State) ClaimExact(session, pkg string, h func(Message)) (release func(), err error) {
	if !validName(pkg) || h == nil {
		return nil, ErrBadName
	}
	return s.claimSession(session, pkg, &sessClaim{h: h, exact: true})
}

func (s *State) claimSession(session, prefix string, c *sessClaim) (release func(), err error) {
	x := s.sess(session)
	for p, o := range x.claims {
		if p == prefix || !o.exact && Covers(p, prefix) || !c.exact && Covers(prefix, p) {
			return nil, ErrClaimed
		}
	}
	if x.claims == nil {
		x.claims = map[string]*sessClaim{}
	}
	x.claims[prefix] = c
	// release removes this claim only: not a later claim of the same prefix, and not one in the
	// session's next connection (the session was dropped and made again since), which belongs to
	// the extension that runs there now
	return func() {
		if x.claims[prefix] == c {
			delete(x.claims, prefix)
		}
	}, nil
}

// sessClaim is one session claim (its identity is what release checks).
type sessClaim struct {
	h     func(Message)
	exact bool
}

func (s *State) claimFor(session, pkg string) func(Message) {
	if x := s.sessions[session]; x != nil {
		for p, c := range x.claims {
			if p == pkg || !c.exact && Covers(p, pkg) {
				return c.h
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
