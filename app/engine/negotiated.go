// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import "errors"

// Negotiated is what a session has settled with its game that the telnet option states do not
// say: the effective charset and whether the text decoder is in MXP or Pueblo mode.
type Negotiated struct {
	Charset string `json:"charset"`
	UTF8    bool   `json:"utf8"`
	MXP     bool   `json:"mxp"`
	Pueblo  bool   `json:"pueblo"`
}

// Negotiated reads a session's state; safe from any goroutine (it runs on the engine loop).
func (e *Engine) Negotiated(world string) (Negotiated, error) {
	var n Negotiated
	err := errors.New("no session " + world)
	if derr := e.Do(func() {
		s := e.sessions[world]
		if s == nil {
			return
		}
		err = nil
		in := s.info()
		n = Negotiated{Charset: in.Charset, UTF8: in.UTF8}
		if s.dec != nil {
			n.MXP, n.Pueblo = s.dec.MXP(), s.dec.Pueblo()
		}
	}); derr != nil {
		return Negotiated{}, derr
	}
	return n, err
}
