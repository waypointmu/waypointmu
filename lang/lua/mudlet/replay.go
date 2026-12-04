// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"io/fs"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/session"
)

// loadReplay and loadRawFile (cTelnet::loadReplay): a Mudlet replay file from the Mudlet file area
// (the sandbox's /profile) played back record by record through the session's feed
// (lua.SessionHost.Feed: telnet, charset, lines, triggers), each after its recorded delay on the
// engine's timers. The format is session.CheckReplay / session.ReadReplayChunk. The file is read
// again for every record, as Mudlet reads it while it plays, so a record that went bad after the
// load ends the replay with Mudlet's notice. One replay at a time.

type replayState struct {
	path    string
	off     int
	wide    bool
	cancel  func()
	running bool
}

func (m *Layer) installReplay() {
	load := func(fn string) glua.LGFunction {
		return func(L *glua.LState) int {
			name := strArg(L, fn, 1, "replay file name")
			if name == "" {
				return warn(L, false, "a blank string is not a valid replay file name")
			}
			fail := func(msg string) int { return warn(L, false, "unable to start replay, reason: '%s'", msg) }
			data, err := m.readFile(name)
			if err != nil {
				reason := err.Error()
				if errors.Is(err, fs.ErrNotExist) {
					reason = "No such file or directory"
				}
				return fail("Cannot read file \"" + name + "\", error message was: \"" + reason + "\".")
			}
			if m.replay.running {
				return fail("Cannot perform replay, another one may already be in progress. Try again when it has finished.")
			}
			ok, wide := session.CheckReplay(data)
			if !ok {
				return fail("Cannot replay file \"" + name + "\", error message was: \"replay file seems to be corrupt\".")
			}
			m.replay = replayState{path: name, wide: wide, running: true}
			m.replayNext()
			return pushTrue(L)
		}
	}
	m.fn("loadReplay", load("loadReplay"))
	m.fn("loadRawFile", load("loadRawFile"))
}

// replayNext reads the next record and arms its delay (cTelnet::loadReplayChunk).
func (m *Layer) replayNext() {
	r := &m.replay
	data, err := m.readFile(r.path)
	if err != nil || r.off >= len(data) {
		if err != nil {
			m.replayEnd("[ WARN ]  - The replay has been aborted as the file seems to be corrupt.")
			return
		}
		m.replayEnd("") // a replay a script started ends quietly
		return
	}
	c, bad := session.ReadReplayChunk(data, r.off, r.wide)
	if bad {
		m.replayEnd("[ WARN ]  - The replay has been aborted as the file seems to be corrupt.")
		return
	}
	r.off = c.Next
	payload := append([]byte(nil), c.Data...)
	world, gen := m.world(), m.gen
	r.cancel = m.r.Host().Schedule(max(c.Delay, time.Millisecond), func() {
		if m.gen != gen || !m.replay.running {
			return
		}
		m.replay.cancel = nil
		if sh := m.sessionHost(); sh != nil && len(payload) > 0 {
			_ = sh.Feed(world, payload)
		}
		m.replayNext()
	})
}

func (m *Layer) replayEnd(msg string) {
	if m.replay.cancel != nil {
		m.replay.cancel()
	}
	m.replay = replayState{}
	if msg != "" {
		m.echoMain(msg + "\n")
	}
}
