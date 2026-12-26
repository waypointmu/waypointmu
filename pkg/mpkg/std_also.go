// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// A package's entry may name further scripts in another language (gmcpkg.Entry.Also). They are one package: the
// same id, permissions and storage, started after the entry, and stopped, restarted and renamed with it.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
)

// stdRun is one start of a package.
type stdRun struct {
	world, id string
	rec       Record
	host      *StdHost // nil: TF
	t         Target   // the Lua target of the attach that started it, if any
	also      []gmcpkg.Script
	started   []string // the languages of also that run
	pending   int      // the also scripts that have not finished starting
	err       error    // why it was stopped
}

// stdUses reports whether an entry has a script that a runtime of this kind runs.
func stdUses(e gmcpkg.Entry, js bool) bool {
	return slices.ContainsFunc(e.Langs(), func(l string) bool { return l != "tf" && (l == "js") == js })
}

// stdRuntime is the target a script of lang loads into (nil for TF), made if it is not there.
func (m *Manager) stdRuntime(world string, r gmcpkg.Installed, lang string, t Target) (Target, error) {
	switch lang {
	case "tf":
		if m.o.TF == nil {
			return nil, errors.New("this client cannot run TF packages")
		}
		return nil, nil
	case "js":
		jt := m.jsTarget(world)
		if jt == nil {
			return nil, fmt.Errorf("%s is a JavaScript package and there is no JavaScript runtime now", r.ID)
		}
		return jt, nil
	case "lua":
		if t != nil && isJSTarget(t) {
			t = nil
		}
		switch {
		case world == "":
			if m.o.Global != nil {
				t = m.o.Global()
			}
		case t == nil:
			t = m.target(world)
		}
		// a package written for Mudlet alone needs the world in Mudlet mode
		if world != "" && stdWantsMudlet(r) {
			if t = m.toMudlet(world, t); t == nil || !t.Mudlet() {
				return nil, errNoRuntime(world, KindMudlet)
			}
		}
		if t == nil {
			return nil, errNoRuntime(world, KindStd)
		}
		return t, nil
	}
	return nil, fmt.Errorf("%s: this client does not run %s", r.ID, lang)
}

// stdLoadScript loads one script of a run into target. rec is the run's record, with the entry's libraries and
// callbacks; a script of also gets its own.
func (m *Manager) stdLoadScript(run *stdRun, lang, file string, rec Record, target Target) error {
	rec.Lang, rec.Entry = lang, file
	switch lang {
	case "tf":
		return m.o.TF.LoadTF(rec.Owner(), filepath.Join(rec.Path, filepath.FromSlash(file)))
	case "js":
		rec.Std = run.host
		return target.LoadWPK(rec, nil)
	}
	if r, ok := m.stdGet(run.world, run.id); ok && stdWantsMudlet(r) {
		rec.Std = nil
	} else if run.host != nil {
		rec.Std = run.host
	}
	src, err := os.ReadFile(filepath.Join(rec.Path, filepath.FromSlash(file)))
	if err != nil {
		return err
	}
	return target.LoadWPK(rec, src)
}

// stdStartAlso starts a run's also scripts, the entry being up. One that fails stops the whole package.
func (m *Manager) stdStartAlso(run *stdRun) error {
	k := stdRunKey(run.world, run.id)
	if m.stdRuns[k] != run || len(run.started) > 0 {
		return nil // stopped meanwhile, or started already
	}
	r, ok := m.stdGet(run.world, run.id)
	if !ok {
		return nil
	}
	run.pending = len(run.also)
	up := func() {
		if run.pending--; run.pending == 0 && m.stdRuns[k] == run && run.host != nil && run.host.Channel != nil {
			run.host.Channel.Ready()
		}
	}
	for _, sc := range run.also {
		target, err := m.stdRuntime(run.world, r, sc.Lang, run.t)
		if err == nil {
			rec := run.rec
			// the entry's libraries are in the entry's language
			rec.Libs, rec.Modules, rec.Started = nil, LuaModules(rec.Path, nil), nil
			if sc.Lang == "js" {
				rec.Started = up // it loads later
			}
			rec.Failed = func(err error) { m.stdFail(run, err) }
			run.started = append(run.started, sc.Lang)
			err = m.stdLoadScript(run, sc.Lang, sc.File, rec, target)
		}
		if err != nil {
			err = fmt.Errorf("also %s: %w", sc.File, err)
			m.stdFail(run, err)
			return err
		}
		if m.stdRuns[k] != run {
			break
		}
		if sc.Lang != "js" {
			up()
		}
	}
	return run.err
}

// stdFail stops a run of a package because one of its scripts did not load.
func (m *Manager) stdFail(run *stdRun, err error) {
	k := stdRunKey(run.world, run.id)
	run.err = err
	if m.stdRuns[k] != run {
		return // not running yet (stdStart1 sees run.err), or stopped already
	}
	m.stdStop(run.world, run.id, false)
	m.stdFailed[k] = err
	m.logf(run.world, "%% package %s was stopped: %v.", run.id, err)
}

// stdForgetLua is the end of a world's Lua state: what was in it is forgotten, and a package with scripts there
// and elsewhere is stopped everywhere, to start whole again.
func (m *Manager) stdForgetLua(world string) {
	for k, lang := range m.stdLoaded {
		w, id, _ := strings.Cut(k, "\x00")
		run := m.stdRuns[k]
		if w == world && (lang == "lua" || run != nil && slices.ContainsFunc(run.also, func(s gmcpkg.Script) bool { return s.Lang == "lua" })) {
			m.stdDrop(w, id, false, true)
		}
	}
}
