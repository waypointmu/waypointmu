// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// UpdateInfo is where the program's own updates stand, for /update and the Updates part of Settings.
type UpdateInfo struct {
	// Supported is whether this build can replace itself; Note says why not, or what went wrong last.
	Supported bool   `json:"supported"`
	Note      string `json:"note,omitempty"`
	Version   string `json:"version"` // the running version
	// Channel is "stable" (final releases) or "prerelease" (alphas and betas too).
	Channel string `json:"channel"`
	// Auto is whether the program looks for an update by itself, once a day.
	Auto      bool   `json:"auto"`
	Latest    string `json:"latest,omitempty"` // the newest release found for the channel
	Available bool   `json:"available"`        // Latest is newer than Version
	Checked   int64  `json:"checked,omitempty"`
	// Staged is a version that has been downloaded and checked and is in place: a restart runs it.
	Staged string `json:"staged,omitempty"`
	// Busy is "checking", "downloading" or "" (nothing running).
	Busy string `json:"busy,omitempty"`
}

// AppUpdater is what the program hosting the engine does to update itself (the desktop app: it
// downloads the signed release, checks it and puts it in place). The engine only asks; it never
// touches files. Every method may block on the network, so none is called on the engine's loop.
type AppUpdater interface {
	// Info reports the state without any network.
	Info() UpdateInfo
	// Check looks for a newer release.
	Check(ctx context.Context) (UpdateInfo, error)
	// Install downloads and checks the newest release and puts it in place beside the running
	// program, without starting it. progress gets one line per step.
	Install(ctx context.Context, progress func(string)) (UpdateInfo, error)
	// Restart starts the program again (running the staged release, if there is one) and ends this
	// process; it returns only on failure. Every game connection of this process ends.
	Restart() error
	SetChannel(channel string) error
	SetAuto(auto bool) error
}

// ErrNoUpdater is returned where this build cannot update itself.
var ErrNoUpdater = errors.New("this build does not update itself")

// UpdateInfo is where the program's updates stand (no network).
func (e *Engine) UpdateInfo() UpdateInfo {
	if e.o.Updater == nil {
		return UpdateInfo{Note: ErrNoUpdater.Error() + ".", Version: e.o.Version}
	}
	i := e.o.Updater.Info()
	i.Supported = i.Supported || i.Note == ""
	return i
}

// CheckForUpdate looks for a newer release.
func (e *Engine) CheckForUpdate() (UpdateInfo, error) {
	if e.o.Updater == nil {
		return e.UpdateInfo(), ErrNoUpdater
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return e.o.Updater.Check(ctx)
}

// InstallUpdate downloads, checks and stages the newest release; progress lines are echoed in the
// console.
func (e *Engine) InstallUpdate() (UpdateInfo, error) {
	if e.o.Updater == nil {
		return e.UpdateInfo(), ErrNoUpdater
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	return e.o.Updater.Install(ctx, func(s string) { e.Post(func() { e.echo("% " + s) }) })
}

// RestartApp starts the program again. It does not return when it works, and every game connection
// held by this process ends; RestartPlan says which.
func (e *Engine) RestartApp() error {
	if e.o.Updater == nil {
		return ErrNoUpdater
	}
	return e.o.Updater.Restart()
}

// SetUpdateChannel picks "stable" or "prerelease".
func (e *Engine) SetUpdateChannel(channel string) error {
	if e.o.Updater == nil {
		return ErrNoUpdater
	}
	return e.o.Updater.SetChannel(channel)
}

// SetUpdateAuto turns the daily look for an update on or off.
func (e *Engine) SetUpdateAuto(auto bool) error {
	if e.o.Updater == nil {
		return ErrNoUpdater
	}
	return e.o.Updater.SetAuto(auto)
}

// RestartPlan names the sessions a restart would end: the ones this process holds itself (a world
// held by a relay or squatter is still there when the program is back).
func (e *Engine) RestartPlan() (ends []string) {
	ss, _ := e.Sessions()
	for _, s := range ss {
		if s.State == "ended" || s.Via != "" && s.Via != "direct" {
			continue
		}
		ends = append(ends, s.Name)
	}
	return ends
}

// async runs work off the loop (it may use the network) and gives its result back on the loop.
func (e *Engine) async(work func() func()) {
	go func() {
		done := work()
		if done != nil {
			e.Post(done)
		}
	}()
}

func (e *Engine) updateNote(i UpdateInfo) string {
	switch {
	case i.Staged != "":
		return fmt.Sprintf("Version %s is installed and waiting: /restart starts it.", i.Staged)
	case i.Available && !i.Supported && i.Note != "":
		// this program cannot install it: the note says why and where to get it
		return fmt.Sprintf("Update available: %s -> %s (%s channel). %s", i.Version, i.Latest, i.Channel, i.Note)
	case i.Available:
		return fmt.Sprintf("Update available: %s -> %s (%s channel). /update install installs it.", i.Version, i.Latest, i.Channel)
	case i.Latest != "":
		return fmt.Sprintf("%s is the newest on the %s channel; this is %s.", i.Latest, i.Channel, i.Version)
	}
	return fmt.Sprintf("This is %s (%s channel).", i.Version, i.Channel)
}

const updateUsage = "% Usage: /update [check | install | status | channel stable|prerelease | auto on|off]"

// cmdUpdate is /update: look for a newer release, install it, and the two settings.
func (e *Engine) cmdUpdate(args string) {
	if e.o.Updater == nil {
		e.echo("% /update: " + ErrNoUpdater.Error() + ".")
		return
	}
	f := strings.Fields(args)
	verb := "check"
	if len(f) > 0 {
		verb = strings.ToLower(f[0])
	}
	switch {
	case verb == "status" && len(f) == 1:
		i := e.UpdateInfo()
		e.echo("% " + e.updateNote(i))
		e.echo(fmt.Sprintf("%% Channel: %s. Looks for updates by itself: %s.", i.Channel, onOff(i.Auto)))
		if i.Note != "" {
			e.echo("% " + i.Note)
		}
	case verb == "channel" && len(f) == 2:
		if err := e.SetUpdateChannel(strings.ToLower(f[1])); err != nil {
			e.echo("% /update channel: " + err.Error() + ".")
			return
		}
		e.echo("% Update channel: " + strings.ToLower(f[1]) + ".")
	case verb == "auto" && len(f) == 2 && (f[1] == "on" || f[1] == "off"):
		if err := e.SetUpdateAuto(f[1] == "on"); err != nil {
			e.echo("% /update auto: " + err.Error() + ".")
			return
		}
		e.echo("% The daily look for an update is " + f[1] + ".")
	case verb == "check" && len(f) <= 1:
		e.echo("% Looking for an update...")
		e.async(func() func() {
			i, err := e.CheckForUpdate()
			return func() {
				if err != nil {
					e.echo("% /update: " + err.Error() + ".")
					return
				}
				e.echo("% " + e.updateNote(i))
			}
		})
	case verb == "install" && len(f) == 1:
		e.async(func() func() {
			i, err := e.InstallUpdate()
			return func() {
				if err != nil {
					e.echo("% /update install: " + err.Error() + ".")
					return
				}
				e.echo("% " + e.updateNote(i))
				if i.Staged != "" {
					e.echo("% /restart ends the games this program holds itself and reconnects nothing; check /restart -n first.")
				}
			}
		})
	default:
		e.echo(updateUsage)
	}
}

// cmdRestart is /restart: start the program again. Unlike wpmu's, it cannot carry a connection over,
// so it says which would end and asks for -f when there are any. It carries no saved state either,
// so --full (wpmu's and the web client's from-scratch restart) is the same restart here.
func (e *Engine) cmdRestart(args string) {
	if e.o.Updater == nil {
		e.echo("% /restart: " + ErrNoUpdater.Error() + ".")
		return
	}
	force, plan := false, false
	for _, a := range strings.Fields(args) {
		switch a {
		case "-f":
			force = true
		case "-n":
			plan = true
		case "--full":
		default:
			e.echo("% Usage: /restart [--full] [-n | -f]   (--full: start from scratch; -n: only say which games would end; -f: restart anyway)")
			return
		}
	}
	ends := e.RestartPlan()
	if len(ends) > 0 {
		list := strings.Join(ends, ", ")
		if plan || !force {
			e.echo(fmt.Sprintf("%% /restart would end %d game connection(s): %s. The games held by a relay or squatter stay.", len(ends), list))
			if !plan {
				e.echo("% /restart -f restarts anyway.")
			}
			return
		}
	} else if plan {
		e.echo("% /restart would end no game connection.")
		return
	}
	e.echo("% Restarting...")
	e.async(func() func() {
		err := e.RestartApp()
		return func() {
			if err != nil {
				e.echo("% /restart: " + err.Error() + "; nothing changed.")
			}
		}
	})
}
