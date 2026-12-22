// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import "github.com/waypointmu/waypointmu/head"

// InputHost is the optional part of the Host behind wpmu.input: the world's input line in the
// front end (head.InputLine). A host without it (headless) gives scripts a wpmu.input whose calls
// answer nil and "no input line in this client".
type InputHost interface {
	InputLine() head.InputLine
}

// InputLine is the host's input line, nil when it has none (the Mudlet layer's command-line
// functions use it for the main command line).
func (r *Runtime) InputLine() head.InputLine {
	if ih, ok := r.host.(InputHost); ok {
		return ih.InputLine()
	}
	return nil
}
