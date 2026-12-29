// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// boot.go: TF is the boot layer (waypointmu ruling R6a; docs/design/08, "Startup: TF is the boot
// layer"). The client finds and loads cairn-tf's entry point, stdlib.wpmu-gui.tf, which runs the
// start-up through waypointmu/lang/tf/boot's commands; the steps below are this client's part of
// it. Without cairn-tf (or with --no-stdlib) the same steps run in the fixed order, as before.

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/lang/tf/boot"
	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/pkg"
)

// bootHost is the client's side of the boot (boot.Host).
type bootHost struct{ e *Engine }

func (h bootHost) Echo(l string) { h.e.echo(l) }

// Ask and Background carry the running command's tab (output.go): /lib's results and what an
// answer does show where /lib was typed.
func (h bootHost) Ask(q boot.Question, answer func(bool)) {
	h.e.askQuestion(q, h.e.carryBool(answer))
}

func (h bootHost) Background(work func(ctx context.Context), done func()) {
	done = h.e.carry(done)
	core.Async(h.e.loop, srcNet, func(ctx context.Context) (struct{}, error) {
		work(ctx)
		return struct{}{}, nil
	}, func(struct{}, error) {
		done()
		h.e.afterTask()
	})
}

func (h bootHost) Locate(id string) (string, string, bool) {
	e := h.e
	var dir string
	var ok bool
	if id == "tf-lib" && e.libDir != "" {
		dir, ok = e.libDir, true
	} else {
		dir, ok = findLibIn(e.data, id, needFor(id))
	}
	if !ok {
		return "", "", false
	}
	ver := ""
	if lf, err := newLibs(e.data, "").Lock(); err == nil {
		if l, found := lf.Libs[id]; found && sameDir(l.Dir, dir) {
			ver = l.Version
		}
	}
	return dir, ver, true
}

func (h bootHost) Installed(f pkg.Found, during bool) {
	e := h.e
	switch f.ID {
	case "tf-lib":
		if e.libDir == "" {
			e.useTFLib(f.Dir)
			if !during { // after start-up: load it now, as /fetch_libs does
				e.loadStdlib(f.Dir)
			}
		}
	case mudletLuaID:
		if !during {
			e.mudletLuaArrived() // worlds in Mudlet mode start their Lua again with it (mudlet.go)
		}
	case boot.LibID:
		if !during {
			e.echo("% cairn-tf is installed; it runs from the next start.")
		}
	}
}

func (h bootHost) Step(name string) { h.e.bootStep(name) }

// newBoot makes the boot (its commands exist whatever the start mode).
func (e *Engine) newBoot() {
	e.boot = boot.New(e.in, boot.Config{
		Front:       "gui",
		Needs:       libNeeds, // the on-demand ones are pkg.Need.OnDemand: never offered at start
		Source:      newLibs(e.data, e.o.Version),
		Ledger:      e.ledger(),
		Interactive: true,
		Mode:        e.o.Mode,
		Host:        bootHost{e},
		Legacy:      boot.Legacy{Declined: declinedFile(e.data)},
		Now:         e.o.Now,
		Diag:        e.o.Diag,
		CairnSearch: func(dir string) []string {
			l := newLibs(e.data, e.o.Version)
			if f, ok := l.Find(pkg.Need{ID: boot.LibID, Range: "*"}); ok && f.Dir == dir {
				return l.SearchDirs(boot.LibID, f)
			}
			return []string{dir}
		},
	})
}

// ledger is the decisions file both clients share (~/.wpmu/state.json).
func (e *Engine) ledger() *ledger.Ledger {
	if e.led == nil {
		e.led = ledger.Open(e.data)
	}
	return e.led
}

// bootStep is this client's part of each boot step.
func (e *Engine) bootStep(name string) {
	mode := e.boot.Mode()
	switch name {
	case boot.StepTFLib: // the fixed order
		if e.libDir == "" {
			if e.phone() {
				return
			}
			e.echo("% The TinyFugue library (tf-lib) is not installed, so TF compatibility is limited. Help > Libraries (or /fetch_libs) downloads it to ~/.wpmu/libs, shared with wpmu.")
			return
		}
		e.loadStdlib(e.libDir)
	case boot.StepWorlds:
		e.setWorldFile()
		e.defineVer()
		if e.o.Worlds != nil {
			for _, w := range e.o.Worlds() {
				e.defineWorld(w)
			}
		}
		e.loadLoader()
	case boot.StepStartup:
		if e.boot.Cairn() && e.libDir == "" && !mode.Safe && !e.phone() {
			e.echo("% The TinyFugue library (tf-lib) is not installed, so TF compatibility is limited. /lib install tf-lib downloads it.")
		}
		e.loadSystemRC()
		for _, n := range pkg.ShadowNotes(e.libShadows, e.libFound.Version) {
			e.echo("% " + n)
		}
		if !e.o.NoRC && !mode.NoRC {
			e.loadRC()
			e.a11yLoad(false) // the announcement rules /a11y save kept
		}
	case boot.StepActivate:
		// Lua starts per world (docs/design/08); client-wide packages start here
		for _, n := range pkg.OverrideNotes(e.data) {
			e.echo(n)
		}
		e.armChoices() // what runs from here on is not the player's own start-up
		e.startClientWide()
	case boot.StepRestore:
		if e.o.VerboseStart {
			// the start is over: what the startup file defined to report it goes
			e.in.Exec("/undef ~wpmu_verbose")
			for _, p := range e.pkgManager().Installed() {
				e.echo("% Package " + p)
			}
			e.echo(fmt.Sprintf("%% Start-up finished; errors and warnings: %d.", e.bootProblems.Load()))
		}
		e.restoreReady = true
		e.emitOnce("", "boot-restore", map[string]any{})
	case boot.StepDone:
		e.bootStepped.Store(true)
		e.emitOnce("", "boot-done", map[string]any{"mode": mode.String()})
	}
}

// ClaimAutoConnect reports, once, that start-up has reached its restore step: the window then
// connects the worlds marked "connect at start". A window that reloads, or a start with --no-ext
// or --safe, gets false.
func (e *Engine) ClaimAutoConnect() bool {
	var ok bool
	_ = e.Do(func() {
		ok = e.restoreReady && !e.restoreClaimed
		e.restoreClaimed = e.restoreClaimed || ok
	})
	return ok
}

// bootProblem counts an error or warning of the start-up, and keeps what it said.
func (e *Engine) bootProblem(text string) {
	if e.bootFinished.Load() {
		return
	}
	e.bootProblems.Add(1)
	e.bootMu.Lock()
	defer e.bootMu.Unlock()
	if text != "" && len(e.bootLines) < maxBootLines {
		e.bootLines = append(e.bootLines, text)
	}
}

const maxBootLines = 100

// BootLines is what the start-up's errors and warnings said, for a bug report. It may be called
// from any goroutine.
func (e *Engine) BootLines() []string {
	e.bootMu.Lock()
	defer e.bootMu.Unlock()
	return append([]string{}, e.bootLines...)
}

// bootReady is the end of start-up, on the loop. A safe start runs no steps after the worlds.
// The phone apps are told; BootStatus answers at any time.
func (e *Engine) bootReady() {
	e.bootFinished.Store(true)
	if e.phone() {
		e.emitOnce("", "boot-ready", e.BootStatus())
	}
}

// BootStatus is how the start-up went.
type BootStatus struct {
	Mode     string `json:"mode"`
	SafeMode bool   `json:"safeMode"`
	Done     bool   `json:"done"`
	Problems int    `json:"problems"` // errors and warnings of the start-up files and packages
}

// BootStatus may be called from any goroutine, and does not wait for the loop.
func (e *Engine) BootStatus() BootStatus {
	return BootStatus{Mode: e.BootMode(), SafeMode: e.safeMode(), Problems: int(e.bootProblems.Load()),
		Done: e.bootFinished.Load() && (e.bootStepped.Load() || e.safeMode())}
}

// safeMode reports whether this start loads no libraries.
func (e *Engine) safeMode() bool { return e.boot != nil && e.boot.Mode().Safe }

// BootMode is the start mode ("normal", or the modes in use).
func (e *Engine) BootMode() string {
	if e.boot == nil {
		return "normal"
	}
	return e.boot.Mode().String()
}

// ---- questions in the window (/wpask, /lib offer) ----

// AskQuestion is a question the window shows as a dialog (frontend contract: AskQuestion).
type AskQuestion = boot.Question

type askState struct {
	pending map[int]func(bool)
	asked   map[int]AskQuestion
}

func (e *Engine) askQuestion(q boot.Question, answer func(bool)) {
	a := &e.qs
	if a.pending == nil {
		a.pending, a.asked = map[int]func(bool){}, map[int]AskQuestion{}
	}
	a.pending[q.ID], a.asked[q.ID] = answer, q
	e.emitOnce("", "wp-ask", q)
}

// PendingQuestions lists the questions not answered yet (a window that reloads asks again).
func (e *Engine) PendingQuestions() []AskQuestion {
	var out []AskQuestion
	_ = e.Do(func() {
		for _, q := range e.qs.asked {
			out = append(out, q)
		}
	})
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// AnswerQuestion answers a question: yes or no (closing the dialog is no).
func (e *Engine) AnswerQuestion(id int, yes bool) error {
	var err error
	_ = e.Do(func() {
		f, ok := e.qs.pending[id]
		if !ok {
			err = errors.New("that question was already answered")
			return
		}
		delete(e.qs.pending, id)
		delete(e.qs.asked, id)
		e.emitOnce("", "wp-answered", map[string]any{"id": id})
		f(yes)
	})
	return err
}

// ---- Preferences > Scripting > Built-in libraries: the recorded decisions ----

// SetLibDecision records a library's decision: installed, declined or ask.
func (e *Engine) SetLibDecision(id, decision string) error {
	return e.libCmd(fmt.Sprintf("/lib decide %s %s", id, decision), func() bool {
		return decision == ledger.Installed || decision == ledger.Declined || decision == ledger.Ask
	})
}

// SetLibAutoUpdate records a library's update preference ("" id: the default): ask, on or off.
func (e *Engine) SetLibAutoUpdate(id, v string) error {
	return e.libCmd(fmt.Sprintf("/lib autoupdate %s %s", id, v), func() bool {
		return v == ledger.UpdateAsk || v == ledger.UpdateOn || v == ledger.UpdateOff
	})
}

func (e *Engine) libCmd(cmd string, valid func() bool) error {
	if !valid() {
		return fmt.Errorf("not a valid choice: %s", cmd)
	}
	_ = e.Do(func() { e.in.Exec(cmd) })
	return nil
}

// libDecision is a library's recorded decision and update preference, as the variables say.
func (e *Engine) libDecision(id string) (decision, autoUpdate string) {
	decision = e.in.Exec(`/test lib_decision("` + id + `")`).String()
	autoUpdate = e.in.Exec(`/test lib_autoupdate("` + id + `")`).String()
	return
}

// cairnDir is cairn-tf's folder, or "".
func (e *Engine) cairnDir() string {
	d, _ := findLibIn(e.data, boot.LibID, needFor(boot.LibID))
	return d
}
