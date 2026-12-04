// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// addFileWatch / removeFileWatch (QFileSystemWatcher): a path in the sandbox (the Mudlet file area
// and the paths io.open may read) is looked at every fileWatchEvery on the engine's timers; when
// what it holds changes (a file's size, time or contents; a folder's list of names),
// sysPathChanged is raised with the path as the script gave it. Paths outside the sandbox are
// refused as io.open refuses them.

const fileWatchEvery = 250 * time.Millisecond

type fileWatch struct {
	stamp  string
	cancel func()
}

// pathStamp is what is compared between looks: "" for a path that is not there.
func (m *Layer) pathStamp(path string) (string, error) {
	f, rel, err := m.resolve(path)
	if err != nil {
		return "", err
	}
	st, err := f.Stat(rel)
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		ents, err := f.ReadDir(rel)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for _, e := range ents {
			b.WriteString(e.Name() + "\x00")
		}
		return "dir:" + b.String(), nil
	}
	stamp := fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano())
	if st.Size() <= 1<<16 {
		if b, err := f.ReadFile(rel); err == nil {
			stamp += fmt.Sprintf(":%x", sha256.Sum256(b))
		}
	}
	return stamp, nil
}

func (m *Layer) installFileWatch() {
	m.fn("addFileWatch", func(L *glua.LState) int {
		path := strArg(L, "addFileWatch", 1, "path")
		stamp, err := m.pathStamp(path)
		if err != nil {
			if err == errOutside {
				return warn(L, false, "%s", errText(path, err))
			}
			return warn(L, false, "path '%s' does not exist", path)
		}
		if m.fwatches == nil {
			m.fwatches = map[string]*fileWatch{}
		}
		if _, ok := m.fwatches[path]; ok {
			L.Push(glua.LFalse) // QFileSystemWatcher::addPath: already watched
			return 1
		}
		w := &fileWatch{stamp: stamp}
		m.fwatches[path] = w
		m.armWatch(path, w)
		return pushTrue(L)
	})
	m.fn("removeFileWatch", func(L *glua.LState) int {
		path := strArg(L, "removeFileWatch", 1, "path")
		w, ok := m.fwatches[path]
		if !ok {
			L.Push(glua.LFalse)
			return 1
		}
		if w.cancel != nil {
			w.cancel()
		}
		delete(m.fwatches, path)
		return pushTrue(L)
	})
}

func (m *Layer) armWatch(path string, w *fileWatch) {
	gen, world := m.gen, m.world()
	w.cancel = m.r.Host().Schedule(fileWatchEvery, func() {
		if m.gen != gen || m.fwatches[path] != w {
			return
		}
		stamp, _ := m.pathStamp(path)
		changed := stamp != w.stamp
		w.stamp = stamp
		m.armWatch(path, w)
		if changed {
			m.raise(world, "sysPathChanged", glua.LString(path))
		}
	})
}

// stopWatches ends every watch (the layer closing).
func (m *Layer) stopWatches() {
	for _, w := range m.fwatches {
		if w.cancel != nil {
			w.cancel()
		}
	}
	m.fwatches = nil
}
