// SPDX-License-Identifier: GPL-3.0-or-later

// Package boot is TF as the boot layer of both WaypointMU clients (ruling R6a; docs/design/08,
// "Startup: TF is the boot layer"). The client hands it the interpreter and a Host; boot reads
// the ledger into %wpstate_*, loads the entry point of cairn-gtf (cairn-gtf.gtfx or .tf) and
// gives TF the commands it orchestrates start-up with: /lib (library checks, consent, installs,
// update checks; the work is pkg.Libs, off the engine loop), /wpask (a yes/no question in the
// front end's way), /wpstate (the ledger), /wpmu_boot (the client's own boot steps) and /ext
// activate-enabled. Whatever the entry point does, the startup files and activation run once
// nothing started at boot is pending.
package boot

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/diaglog"
	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/tfe"
)

// Boot steps a client implements (Host.Step). "tflib" is the fixed order's own load of the engine's
// stdlib.tf (with no cairn-gtf); the others are /wpmu_boot's.
const (
	StepTFLib    = "tflib"
	StepWorlds   = "worlds"
	StepStartup  = "startup"
	StepActivate = "activate"
	StepRestore  = "restore"
	StepDone     = "done"
)

// Hook events (gtfparser v0.0.16).
const (
	HookBootDone   = "GTF_BOOT_DONE"
	HookWorldReady = "WORLD_READY"
)

// Question is one yes/no question for the person.
type Question struct {
	ID      int      `json:"id"`
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	Details []string `json:"details,omitempty"`
	Default bool     `json:"default"` // the answer Enter gives
}

// Host is what a client provides.
type Host interface {
	// Echo shows a line in the output (the console).
	Echo(line string)
	// Ask asks q in the front end's way and calls answer once, on the engine loop.
	Ask(q Question, answer func(yes bool))
	// Background runs work off the engine loop, then done on it.
	Background(work func(ctx context.Context), done func())
	// Locate finds a library this client could use now (any override, a bundled copy or
	// ~/.wpmu/libs in range): its folder and version ("" when unknown).
	Locate(id string) (dir, version string, ok bool)
	// Installed is told about a library just installed; boot is true while start-up runs (the
	// boot loads the engine's library itself; afterwards a client uses it at once or at the next start).
	Installed(f pkg.Found, boot bool)
	// Step runs one of the client's boot steps (StepTFLib, StepWorlds, StepStartup, StepActivate,
	// StepRestore); boot fires the GTF_BOOT_DONE hook itself after StepDone.
	Step(name string)
}

// Source finds and installs libraries (pkg.Libs; tests fake it).
type Source interface {
	Resolve(ctx context.Context, needs []pkg.Need) ([]pkg.Missing, error)
	Install(ctx context.Context, m pkg.Missing) (pkg.Found, error)
	Newest(ctx context.Context, needs []pkg.Need) ([]pkg.Missing, error)
}

// Legacy are the files the ledger replaces, migrated once when it does not exist yet.
type Legacy struct {
	Declined        string // libs.declined: every need declined
	UpgradeDeclined string // libs.upgrade-declined (wpmu): "<id> <range>" lines
	UpdateState     string // update-state.json (wpmu): becomes <front>.update
}

// Config configures a Boot.
type Config struct {
	Front       string // "tui" or "gui"
	Needs       []pkg.Need
	Source      Source
	Ledger      *ledger.Ledger
	Interactive bool // a person can answer questions (false: headless, no terminal)
	Mode        Mode
	Host        Host
	Legacy      Legacy
	Now         func() time.Time // the clock (default core.RealClock); a client passes its loop clock's Now
	CheckEvery  time.Duration    // the library update check (default 24h)
	Timeout     time.Duration    // registry requests at start (default 15s)
	Diag        *diaglog.Log     // the diagnostics log: the start mode, start-up errors, library installs (nil: none)
	// CairnSearch gives the folders cairn-gtf's files are looked for in, for the installed copy in
	// dir: a person's own override files first, then dir itself (nil: just dir).
	CairnSearch func(dir string) []string
}

// Boot runs a client's start-up.
type Boot struct {
	cfg  Config
	in   *tfe.Interp
	h    Host
	led  *ledger.Ledger
	mode Mode

	started  bool
	entry    string                    // the entry point loaded ("" the fixed order)
	pending  int                       // questions and downloads started during boot
	steps    map[string]bool           // /wpmu_boot steps that ran
	offers   map[string][]func(string) // on-demand offers in flight, by library id (ondemand.go)
	told     map[string]bool           // on-demand libraries already reported this session
	finished bool                      // StepDone ran
	nextQ    int
	vars     map[string]string // wpstate_ variables as last read from the ledger
	polled   time.Time
	readonly map[string]string
}

// New registers boot's commands and functions in the interpreter, migrates the old decision
// files when the ledger does not exist yet, and reads the ledger into %wpstate_* (step 1).
func New(in *tfe.Interp, cfg Config) *Boot {
	if cfg.Now == nil {
		cfg.Now = core.RealClock{}.Now
	}
	if cfg.CheckEvery == 0 {
		cfg.CheckEvery = 24 * time.Hour
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 15 * time.Second
	}
	b := &Boot{cfg: cfg, in: in, h: cfg.Host, led: cfg.Ledger, mode: cfg.Mode, steps: map[string]bool{}, offers: map[string][]func(string){}, told: map[string]bool{}, vars: map[string]string{}, readonly: map[string]string{}}
	_ = in.EnableHookEvents(HookBootDone, HookWorldReady)
	b.migrate()
	b.register()
	b.loadVars()
	return b
}

// Mode is the start mode (safe after an unusable --stdlib).
func (b *Boot) Mode() Mode { return b.mode }

// Finished reports whether start-up has finished (GTF_BOOT_DONE fired, or safe mode's steps ran).
func (b *Boot) Finished() bool { return b.finished }

// Cairn reports whether an entry point (cairn-gtf or --stdlib) runs this start-up.
func (b *Boot) Cairn() bool { return b.entry != "" }

// StepRan reports whether a /wpmu_boot step has run.
func (b *Boot) StepRan(name string) bool { return b.steps[name] }

// Start runs start-up on the engine loop: the mode's banner, then the entry point found in
// cairnDir (or --stdlib), or the fixed order. It returns when the entry point has returned;
// questions and downloads it started finish later, and the remaining steps run then.
func (b *Boot) Start(cairnDir string) {
	if b.started {
		return
	}
	b.started = true
	entry, dir, err := Entry(b.mode, cairnDir)
	if err != nil {
		b.h.Echo("% " + err.Error() + "; starting in safe mode instead.")
		b.cfg.Diag.Errorf("boot", "", "%v; starting in safe mode instead", err)
		b.mode = Mode{Safe: true, Stdlib: b.mode.Stdlib}
	}
	b.cfg.Diag.Infof("boot", "", "start mode %s, entry point %q", b.mode.String(), entry)
	b.setReadOnly("wpmu_bootmode", b.mode.String())
	b.setReadOnly("wpmu_stdlib", b.cfg.Mode.Stdlib)
	for _, l := range b.mode.Banner() {
		b.h.Echo(l)
	}
	if b.mode.Safe {
		b.step(StepWorlds)
		b.finished = true
		return
	}
	if b.mode.NoStdlib {
		entry = ""
	}
	if entry != "" {
		b.entry = entry
		b.in.SetVar("wpmu_cairn", filepath.ToSlash(dir))
		search := []string{dir}
		if b.cfg.CairnSearch != nil && dir == cairnDir {
			search = b.cfg.CairnSearch(dir)
		}
		b.in.AddLibDirs(search...) // after the engine's library: %TFLIBDIR stays its folder
		if err := b.loadQuiet(entry); err != nil {
			b.h.Echo(fmt.Sprintf("%% cairn-gtf: %s: %v; started without it (wpmu --safe, /lib status).", entry, err))
			b.cfg.Diag.Errorf("boot", "", "cairn-gtf: %s: %v; started without it", entry, err)
		}
	} else {
		b.step(StepTFLib)
	}
	b.settle()
}

// loadQuiet loads a file without the "Loading commands from" line (LoadFile fires no LOAD hook).
func (b *Boot) loadQuiet(path string) error { return b.in.LoadFile(path) }

// settle runs the steps the entry point has not run once nothing started at boot is pending.
func (b *Boot) settle() {
	if !b.started || b.finished || b.pending > 0 {
		return
	}
	var missed []string
	for _, s := range []string{StepWorlds, StepStartup, StepActivate, StepRestore, StepDone} {
		if !b.steps[s] {
			missed = append(missed, s)
		}
	}
	if len(missed) == 0 {
		return
	}
	if b.entry != "" {
		b.h.Echo("% The standard library did not finish start-up; running " + strings.Join(missed, ", ") + ".")
		b.cfg.Diag.Warnf("boot", "", "the standard library did not finish start-up; running %s", strings.Join(missed, ", "))
	}
	for _, s := range missed {
		b.step(s)
	}
}

// step runs a boot step once.
func (b *Boot) step(name string) {
	if b.steps[name] || b.finished {
		return
	}
	b.steps[name] = true
	switch name {
	case StepActivate, StepRestore:
		if b.mode.NoExt {
			return
		}
	case StepStartup:
		// the client knows -f and --no-rc (its startup files); it still runs the step
	case StepDone:
		for _, s := range []string{StepWorlds, StepStartup, StepActivate, StepRestore} {
			b.step(s) // done means everything before it ran
		}
		b.finished = true
		b.h.Step(StepDone)
		b.in.FireHookArgs(HookBootDone)
		return
	}
	b.h.Step(name)
	if name == StepTFLib {
		b.in.InstallLibraryFallbacks() // what the library, loaded or not, has not defined
	}
}

// begin and end bracket a question or download started during boot.
func (b *Boot) begin() {
	if !b.finished {
		b.pending++
	}
}

func (b *Boot) end(boot bool, macro, args string) {
	if boot {
		b.pending--
	}
	b.callback(macro, args)
	if boot {
		b.settle()
	}
}

func (b *Boot) callback(macro, args string) {
	if macro == "" {
		return
	}
	b.in.Exec(strings.TrimSpace("/" + macro + " " + args))
}

// ---- variables ----

// setReadOnly sets a variable a /set cannot change (as %wpmu_front).
func (b *Boot) setReadOnly(name, value string) {
	first := len(b.readonly) == 0
	b.readonly[name] = value
	b.in.SetVar(name, value)
	b.in.WatchVar(name)
	b.in.PollVars()
	if first {
		b.in.OnVarChange(func(n, _, now string) {
			want, ok := b.readonly[n]
			if !ok || now == want {
				return
			}
			b.in.SetVar(n, want)
			if b.in.Warn != nil {
				b.in.Warn(n + " is read-only (" + want + ")")
			}
		})
	}
}

// loadVars sets %wpstate_* from the ledger: every variable on the first call; afterwards only
// those whose recorded value changed (a session /set of an unchanged one stays).
func (b *Boot) loadVars() {
	now := map[string]string{}
	for _, v := range b.led.Vars(b.cfg.Front) {
		now[v.Name] = v.Value
	}
	for n, v := range now {
		if old, ok := b.vars[n]; !ok || old != v {
			b.in.SetVar(n, v)
		}
	}
	for n := range b.vars {
		if _, ok := now[n]; !ok {
			b.in.Exec("/unset " + n)
		}
	}
	b.vars = now
}

// Poll reads the ledger again when another program changed it (at most once a second).
func (b *Boot) Poll() {
	if t := b.cfg.Now(); t.Sub(b.polled) >= time.Second {
		b.polled = t
		b.refresh()
	}
}

func (b *Boot) refresh() {
	if b.led.Changed() {
		b.loadVars()
	}
}

// libVar is a library's variable name for a field ("" the decision itself).
func libVar(id, field string) string {
	n := ledger.VarPrefix + "lib_" + ledger.VarKey(id)
	if field != "" {
		n += "_" + field
	}
	return n
}

// ---- libraries ----

func (b *Boot) need(id string) (pkg.Need, bool) {
	for _, n := range b.cfg.Needs {
		if n.ID == id {
			return n, true
		}
	}
	return pkg.Need{}, false
}

// state is a library's state for this client: ok, missing, outdated (installed in a version
// outside the range), or unknown (not one it needs).
func (b *Boot) state(id string) string {
	n, ok := b.need(id)
	if !ok {
		return "unknown"
	}
	if _, _, ok := b.h.Locate(id); ok {
		return "ok"
	}
	if _, ok := b.outdated(n); ok {
		return "outdated"
	}
	return "missing"
}

// outdated is the locked version of a library the need's range does not allow.
func (b *Boot) outdated(n pkg.Need) (string, bool) {
	l, ok := b.cfg.Source.(interface {
		Lock() (pkg.LockFile, error)
	})
	if !ok {
		return "", false
	}
	lf, err := l.Lock()
	if err != nil {
		return "", false
	}
	e, ok := lf.Libs[n.ID]
	if !ok {
		return "", false
	}
	r, rerr := pkg.ParseRange(n.Range)
	v, verr := pkg.ParseVersion(e.Version)
	if rerr != nil || verr != nil {
		return e.Version, true
	}
	return e.Version, !r.Allows(v)
}

// decision is a library's decision as the variables say (a session /set counts).
func (b *Boot) decision(id string) string {
	switch v := b.in.Var(libVar(id, "decision")); v {
	case ledger.Installed, ledger.Declined:
		return v
	}
	return ledger.Ask
}

// declined reports whether the person said no to this library (for an outdated one: for this range).
func (b *Boot) declined(n pkg.Need) bool {
	if b.decision(n.ID) != ledger.Declined {
		return false
	}
	r := b.in.Var(libVar(n.ID, "declinedrange"))
	if b.state(n.ID) == "outdated" && r != "" && r != n.Range {
		return false // said no for another range: ask for this one
	}
	return true
}

// missing are the start needs (not pkg.Need.OnDemand) not usable now and not declined: what
// lib_missing() and /lib offer missing name. An on-demand library is offered by the feature that
// needs it, when it does (Offer, ondemand.go), never at start.
func (b *Boot) missing() []pkg.Need {
	var out []pkg.Need
	for _, n := range pkg.StartNeeds(b.cfg.Needs) {
		if s := b.state(n.ID); s != "ok" && !b.declined(n) {
			out = append(out, n)
		}
	}
	return out
}

func (b *Boot) autoUpdate(id string) string {
	for _, v := range []string{b.in.Var(libVar(id, "autoupdate")), b.in.Var(ledger.VarPrefix + "libdefaults_autoupdate")} {
		switch v {
		case ledger.UpdateAsk, ledger.UpdateOn, ledger.UpdateOff:
			return v
		}
	}
	return ledger.UpdateAsk
}

func (b *Boot) checkDue() bool {
	last := atoi64(b.in.Var(ledger.VarPrefix + "libcheck"))
	return b.cfg.Now().Unix()-last >= int64(b.cfg.CheckEvery/time.Second)
}

// setLib records a library field in the ledger and its variable.
func (b *Boot) setLib(id string, fn func(*ledger.Lib)) {
	if err := b.led.SetLib(id, fn); err != nil {
		b.h.Echo("% " + err.Error())
	}
	b.led.Changed()
	b.loadVars()
}

func (b *Boot) needsFor(args []string) ([]pkg.Need, []string) {
	if len(args) == 0 || (len(args) == 1 && args[0] == "missing") {
		return b.missing(), nil
	}
	var out []pkg.Need
	var bad []string
	for _, a := range args {
		if n, ok := b.need(a); ok {
			out = append(out, n)
		} else {
			bad = append(bad, a)
		}
	}
	return out, bad
}

func ids(needs []pkg.Need) string {
	var p []string
	for _, n := range needs {
		p = append(p, n.ID)
	}
	return strings.Join(p, " ")
}

// Describe is how a library to download is shown: a notice, not a licence agreement.
func Describe(m pkg.Missing) []string {
	return []string{
		fmt.Sprintf("%s %s  %s  licence: %s", m.Need.ID, m.Release.Version, HumanSize(m.Release.Size), m.Release.Licence),
		"    from " + m.Release.URL,
	}
}

// HumanSize is a size in bytes, KiB or MiB.
func HumanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// offer resolves the needs, describes them, asks once and installs on yes.
func (b *Boot) offer(needs []pkg.Need, macro string) {
	if len(needs) == 0 {
		b.callback(macro, "none")
		return
	}
	if !b.cfg.Interactive {
		b.h.Echo("% Not installed: " + ids(needs) + ". Nothing can be asked here; `wpmu --fetch-libs --yes` installs them.")
		b.callback(macro, "skipped "+ids(needs))
		return
	}
	boot := !b.finished
	b.begin()
	var miss []pkg.Missing
	var err error
	b.h.Background(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, b.cfg.Timeout)
		defer cancel()
		miss, err = b.cfg.Source.Resolve(ctx, needs)
	}, func() {
		if err != nil {
			b.h.Echo("% Cannot reach the library repository (" + err.Error() + "); /lib offer missing asks again.")
			b.cfg.Diag.Warnf("lib", "", "cannot reach the library repository: %v", err)
			b.end(boot, macro, "offline "+ids(needs))
			return
		}
		if len(miss) == 0 {
			b.end(boot, macro, "none")
			return
		}
		var details []string
		updates := true
		for _, m := range miss {
			details = append(details, Describe(m)...)
			if n, ok := b.need(m.Need.ID); ok {
				if have, old := b.outdated(n); old {
					details = append(details, "    an update of the "+have+" you have")
				} else {
					updates = false
				}
			}
			b.setLib(m.Need.ID, func(l *ledger.Lib) { l.LastOffered = b.cfg.Now().Unix() })
		}
		details = append(details, "Each is checked against the repository's signatures before it is installed under pkgs in your WaypointMU folder.")
		var names []string
		for _, m := range miss {
			names = append(names, m.Need.ID)
		}
		got := strings.Join(names, " ")
		title, text := "Libraries", "WaypointMU needs these libraries, which are not part of the program. Download them now?"
		if updates {
			title, text = "Library update", "There is a newer release of "+strings.ReplaceAll(got, " ", ", ")+", which this version needs. Update now?"
		}
		b.ask(Question{Title: title, Text: text, Details: details, Default: true}, func(yes bool) {
			if !yes {
				for _, m := range miss {
					rng := ""
					if b.state(m.Need.ID) == "outdated" {
						rng = m.Need.Range
					}
					b.setLib(m.Need.ID, func(l *ledger.Lib) { l.Decision, l.DeclinedRange = ledger.Declined, rng })
				}
				them := "them"
				if len(miss) == 1 {
					them = "it"
				}
				b.h.Echo("% Not downloaded; `/lib install " + got + "` fetches " + them + " later.")
				b.end(boot, macro, "declined "+got)
				return
			}
			b.install(miss, func(result string) { b.end(boot, macro, result+" "+got) })
		})
	})
}

// install downloads and installs resolved libraries in the background; done gets "installed"
// or "failed".
func (b *Boot) install(miss []pkg.Missing, done func(result string)) {
	boot := !b.finished
	type res struct {
		f   pkg.Found
		m   pkg.Missing
		err error
	}
	var out []res
	b.h.Background(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		for _, m := range miss {
			f, err := b.cfg.Source.Install(ctx, m)
			out = append(out, res{f, m, err})
		}
	}, func() {
		result := "installed"
		for _, r := range out {
			if r.err != nil {
				result = "failed"
				b.h.Echo(fmt.Sprintf("%% %s: %v", r.m.Need.ID, r.err))
				b.cfg.Diag.Errorf("lib", "", "installing %s %s failed: %v", r.m.Need.ID, r.m.Release.Version, r.err)
				continue
			}
			b.cfg.Diag.Infof("lib", "", "installed %s %s in %s", r.f.ID, r.f.Version, r.f.Dir)
			b.setLib(r.f.ID, func(l *ledger.Lib) {
				l.Decision, l.DeclinedRange, l.Latest = ledger.Installed, "", r.f.Version
			})
			b.h.Echo(fmt.Sprintf("%% Installed %s %s (%s) in %s.", r.f.ID, r.f.Version, r.m.Release.Licence, r.f.Dir))
			b.h.Installed(r.f, boot)
		}
		done(result)
	})
}

// ask asks a question; without a person, the default is taken at once and nothing is asked.
func (b *Boot) ask(q Question, answer func(bool)) {
	if !b.cfg.Interactive {
		answer(q.Default)
		return
	}
	b.nextQ++
	q.ID = b.nextQ
	b.h.Ask(q, answer)
}

// installed is a library's installed version (Locate's, else the lock's).
func (b *Boot) installed(id string) string {
	if _, v, ok := b.h.Locate(id); ok && v != "" {
		return v
	}
	if l, ok := b.cfg.Source.(interface {
		Lock() (pkg.LockFile, error)
	}); ok {
		if lf, err := l.Lock(); err == nil {
			return lf.Libs[id].Version
		}
	}
	return ""
}

// updates are the ids whose recorded newest release is newer than the installed one and not skipped.
func (b *Boot) updates(only []string) []string {
	var out []string
	for _, n := range b.cfg.Needs {
		if len(only) > 0 && !contains(only, n.ID) {
			continue
		}
		latest := b.in.Var(libVar(n.ID, "latest"))
		if latest == "" || latest == b.in.Var(libVar(n.ID, "skip")) {
			continue
		}
		if newer(latest, b.installed(n.ID)) && b.state(n.ID) == "ok" {
			out = append(out, n.ID)
		}
	}
	return out
}

// check asks the registry for newer releases within range (at most once a CheckEvery unless
// force); offline it is silent. The macro gets the ids with an update.
func (b *Boot) check(force bool, macro string) {
	if !force && !b.checkDue() {
		b.callback(macro, strings.Join(b.updates(nil), " "))
		return
	}
	var have []pkg.Need
	for _, n := range b.cfg.Needs {
		if b.state(n.ID) == "ok" {
			have = append(have, n)
		}
	}
	var got []pkg.Missing
	var err error
	b.h.Background(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, b.cfg.Timeout)
		defer cancel()
		got, err = b.cfg.Source.Newest(ctx, have)
	}, func() {
		if err != nil {
			if force {
				b.h.Echo("% Cannot reach the library repository: " + err.Error())
			}
			b.cfg.Diag.Warnf("lib", "", "the library update check failed: %v", err)
			b.callback(macro, strings.Join(b.updates(nil), " "))
			return
		}
		now := b.cfg.Now().Unix()
		for _, m := range got {
			v := m.Release.Version
			b.setLib(m.Need.ID, func(l *ledger.Lib) { l.LastCheck, l.Latest = now, v })
		}
		if err := b.led.Set(ledger.Shared, []string{"libCheck"}, now); err != nil {
			b.h.Echo("% " + err.Error())
		}
		b.led.Changed()
		b.loadVars()
		up := b.updates(nil)
		if force {
			if len(up) == 0 {
				b.h.Echo("% Every library is the newest release this client works with.")
			} else {
				b.h.Echo("% Updates: " + strings.Join(b.describeUpdates(up), ", ") + ". /lib update installs them.")
			}
		}
		b.callback(macro, strings.Join(up, " "))
	})
}

func (b *Boot) describeUpdates(up []string) []string {
	var out []string
	for _, id := range up {
		out = append(out, fmt.Sprintf("%s %s -> %s", id, b.installed(id), b.in.Var(libVar(id, "latest"))))
	}
	return out
}

// update installs the newer releases of the ids (all with one when none given); askFirst asks,
// and a no skips that version.
func (b *Boot) update(askFirst bool, only []string, macro string) {
	var have []pkg.Need
	for _, n := range b.cfg.Needs {
		if (len(only) == 0 || contains(only, n.ID)) && b.state(n.ID) == "ok" {
			have = append(have, n)
		}
	}
	var got []pkg.Missing
	var err error
	b.h.Background(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, b.cfg.Timeout)
		defer cancel()
		got, err = b.cfg.Source.Newest(ctx, have)
	}, func() {
		if err != nil {
			b.h.Echo("% Cannot reach the library repository: " + err.Error())
			b.cfg.Diag.Warnf("lib", "", "the library update failed: %v", err)
			b.callback(macro, "offline")
			return
		}
		var up []pkg.Missing
		for _, m := range got {
			if newer(m.Release.Version, b.installed(m.Need.ID)) && !(askFirst && m.Release.Version == b.in.Var(libVar(m.Need.ID, "skip"))) {
				up = append(up, m)
			}
		}
		if len(up) == 0 {
			if !askFirst {
				b.h.Echo("% Every library is the newest release this client works with.")
			}
			b.callback(macro, "none")
			return
		}
		run := func() {
			b.install(up, func(result string) {
				if result == "installed" {
					b.h.Echo(b.updatedNote(up))
				}
				b.callback(macro, result)
			})
		}
		if !askFirst {
			run()
			return
		}
		var details []string
		for _, m := range up {
			details = append(details, fmt.Sprintf("%s %s -> %s  %s  licence: %s", m.Need.ID, b.installed(m.Need.ID), m.Release.Version, HumanSize(m.Release.Size), m.Release.Licence))
		}
		b.ask(Question{Title: "Library updates", Text: "Newer releases of these libraries are available. Install them now?", Details: details, Default: true}, func(yes bool) {
			if yes {
				run()
				return
			}
			for _, m := range up {
				v := m.Release.Version
				b.setLib(m.Need.ID, func(l *ledger.Lib) { l.Skip = v })
			}
			b.h.Echo("% Not updated; `/lib update` installs them later.")
			b.callback(macro, "declined")
		})
	})
}

// updatedNote says when updated libraries take effect. A host with UsedNow names those it reads
// again at once.
func (b *Boot) updatedNote(up []pkg.Missing) string {
	live, ok := b.h.(interface{ UsedNow(id string) bool })
	for _, m := range up {
		if !ok || !live.UsedNow(m.Need.ID) {
			return "% The new versions are used from the next start."
		}
	}
	return "% The new versions are in use now."
}

// ---- small helpers ----

func newer(a, b string) bool {
	va, err := pkg.ParseVersion(a)
	if err != nil {
		return false
	}
	vb, err := pkg.ParseVersion(b)
	if err != nil {
		return false // an unknown installed version (a development or bundled copy) is never "older"
	}
	return va.Compare(vb) > 0
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func atoi64(s string) int64 {
	var n int64
	for _, c := range strings.TrimSpace(s) {
		if c < '0' || c > '9' {
			return n
		}
		n = n*10 + int64(c-'0')
	}
	return n
}
