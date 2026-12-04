// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
)

// Triggers created while a line is being processed (TriggerUnit::registerTrigger,
// processDataStream, stopSameLineCreationLoop). A temp trigger made by a script during a trigger
// pass is offered the line being processed too, after every trigger that existed when the pass
// began (and a pass that encloses a nested one offers it in turn). Each such trigger joins the
// creation lineage of the trigger whose script made it, one generation further down; one made by
// any other script starts a lineage at generation one. A lineage past maxSameLineGenerations is a
// trigger re-creating itself on its own line, which would never finish: its triggers are removed
// and the game window says so (once per reportInterval).

const (
	maxSameLineGenerations       = 1000  // TriggerUnit::scmMaxSameLineGenerations
	maxSameLineCreationsPerLine  = 20000 // TriggerUnit::scmMaxSameLineCreationsPerLine
	sameLineReportIntervalSecond = 10
)

// sameLines is the layer's state for them (in trigState).
type sameLines struct {
	added      []*trig        // temp triggers created while a trigger pass ran (nil: removed)
	starters   map[int]string // lineage -> the trigger whose script started it ("" for none)
	lastChain  int
	curChain   int // the lineage and generation of the trigger whose script runs
	curGen     int
	lastReport float64 // runtime clock seconds of the last report; < 0 never
	reported   bool
}

// addedWhileProcessing records t, made by a script during a trigger pass.
func (m *Layer) addedWhileProcessing(t *trig) {
	s := &m.ts.same
	chain := s.curChain
	if chain == 0 {
		s.lastChain++
		chain = s.lastChain
		if s.starters == nil {
			s.starters = map[int]string{}
		}
		s.starters[chain] = m.curTrig
	}
	t.chain, t.gen = chain, s.curGen+1
	s.added = append(s.added, t)
}

// inLineage runs a trigger's code with its lineage current, so what its script creates joins it.
func (m *Layer) inLineage(t *trig, run func()) {
	s := &m.ts.same
	pc, pg := s.curChain, s.curGen
	s.curChain, s.curGen = t.chain, t.gen
	defer func() { s.curChain, s.curGen = pc, pg }()
	run()
}

// offerAdded offers the triggers created since index first of this pass the line, in creation
// order (the list grows as their scripts create more).
func (m *Layer) offerAdded(first int, match func(t *trig)) {
	s := &m.ts.same
	for i := first; i < len(s.added); i++ {
		if i-first >= maxSameLineCreationsPerLine {
			m.r.Logf(lua.LogWarn, "mudlet", "stopping: more than %d triggers were created while processing one line, so the rest are not being offered it", maxSameLineCreationsPerLine)
			break
		}
		t := s.added[i]
		if t == nil || t.removed || !t.enabled {
			continue
		}
		if t.gen > maxSameLineGenerations {
			m.stopSameLineLoop(t.chain)
			continue
		}
		match(t)
	}
}

// endSameLines forgets the lineages once the outermost trigger pass is over.
func (m *Layer) endSameLines() {
	s := &m.ts.same
	for _, t := range s.added {
		if t != nil {
			t.chain, t.gen = 0, 0
		}
	}
	s.added, s.starters = nil, nil
}

// stopSameLineLoop removes every trigger of a runaway lineage and reports it.
func (m *Layer) stopSameLineLoop(chain int) {
	s := &m.ts.same
	killed := 0
	for _, t := range s.added {
		if t == nil || t.chain != chain || t.removed {
			continue
		}
		t.enabled, t.removed = false, true
		killed++
	}
	name := s.starters[chain]
	m.r.Logf(lua.LogWarn, "mudlet", "trigger processing aborting: one lineage of triggers created while processing a line reached %d generations - probably a trigger that re-creates itself; triggers removed: %d, lineage started by: %s",
		maxSameLineGenerations, killed, name)
	now := m.r.Now()
	if s.reported && now-s.lastReport < sameLineReportIntervalSecond {
		return
	}
	s.reported, s.lastReport = true, now
	created := fmt.Sprintf("%d trigger(s) created while processing this line have been stopped: temporary ones removed, permanent ones switched off until the profile is reloaded.", killed)
	who := "a trigger"
	if name != "" {
		who = "trigger '" + name + "'"
	}
	msg := fmt.Sprintf("[ ERROR ] - Trigger processing stopped to prevent a freeze: %s (or another trigger it creates) keeps creating new triggers that match the line being "+
		"processed, so that line never finishes. %s Create the trigger once, outside its own script, or give it a pattern that does not match the line it is created on.", who, created)
	m.echoMain("\n" + strings.TrimSpace(msg) + "\n")
}
