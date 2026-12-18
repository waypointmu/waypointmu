// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeUpdater stands in for the program hosting the engine.
type fakeUpdater struct {
	mu         sync.Mutex
	info       UpdateInfo
	restarted  int
	restartErr error
	checkErr   error
}

func (f *fakeUpdater) Info() UpdateInfo { f.mu.Lock(); defer f.mu.Unlock(); return f.info }
func (f *fakeUpdater) Check(context.Context) (UpdateInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.checkErr != nil {
		return f.info, f.checkErr
	}
	f.info.Latest, f.info.Available = "0.4.2", true
	return f.info, nil
}
func (f *fakeUpdater) Install(_ context.Context, progress func(string)) (UpdateInfo, error) {
	progress("Downloading 0.4.2...")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.info.Staged = "0.4.2"
	return f.info, nil
}
func (f *fakeUpdater) Restart() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restarted++
	return f.restartErr
}
func (f *fakeUpdater) SetChannel(c string) error {
	if c != "stable" && c != "prerelease" {
		return errors.New("the channel is stable or prerelease")
	}
	f.mu.Lock()
	f.info.Channel = c
	f.mu.Unlock()
	return nil
}
func (f *fakeUpdater) SetAuto(a bool) error { f.mu.Lock(); f.info.Auto = a; f.mu.Unlock(); return nil }

func newUpdateEngine(t *testing.T, u AppUpdater) (*Engine, *recorder) {
	t.Helper()
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "0.4.1", Home: t.TempDir(), NoRC: true, TFLib: os.Getenv("TFLIBDIR"), HTTP: offlineHTTP(), Updater: u})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	return e, r
}

func TestUpdateWithoutAnUpdaterSaysSo(t *testing.T) {
	e, r := newUpdateEngine(t, nil)
	e.Head().SendLine("", "/update")
	e.Head().SendLine("", "/restart")
	eventually(t, r, "both refused", func() bool {
		return strings.Count(r.dump(), "does not update itself") >= 2
	})
	if i := e.UpdateInfo(); i.Supported || i.Version != "0.4.1" {
		t.Fatalf("info %+v", i)
	}
}

func TestUpdateChecksInstallsAndSetsTheChannel(t *testing.T) {
	u := &fakeUpdater{info: UpdateInfo{Supported: true, Version: "0.4.1", Channel: "prerelease"}}
	e, r := newUpdateEngine(t, u)

	e.Head().SendLine("", "/update")
	eventually(t, r, "the update is reported", func() bool { return r.has("Update available: 0.4.1 -> 0.4.2 (prerelease channel)") })

	e.Head().SendLine("", "/update install")
	eventually(t, r, "progress and the end", func() bool {
		return r.has("Downloading 0.4.2...") && r.has("Version 0.4.2 is installed and waiting: /restart starts it.")
	})

	e.Head().SendLine("", "/update channel stable")
	eventually(t, r, "channel", func() bool { return r.has("Update channel: stable.") })
	e.Head().SendLine("", "/update channel nightly")
	eventually(t, r, "bad channel", func() bool { return r.has("the channel is stable or prerelease") })
	e.Head().SendLine("", "/update auto off")
	eventually(t, r, "auto", func() bool { return r.has("The daily look for an update is off.") })
	if i := e.UpdateInfo(); i.Channel != "stable" || i.Auto {
		t.Fatalf("info %+v", i)
	}
	e.Head().SendLine("", "/update bogus")
	eventually(t, r, "usage", func() bool { return r.has("Usage: /update") })
}

func TestUpdateCheckFailureIsShown(t *testing.T) {
	u := &fakeUpdater{info: UpdateInfo{Supported: true, Version: "0.4.1", Channel: "stable"}, checkErr: errors.New("no network")}
	e, r := newUpdateEngine(t, u)
	e.Head().SendLine("", "/update check")
	eventually(t, r, "the error", func() bool { return r.has("/update: no network.") })
}

// /restart cannot carry a connection over, so it refuses while this program holds one, says which,
// and restarts with -f.
func TestRestartRefusesWhileAGameIsOpen(t *testing.T) {
	u := &fakeUpdater{info: UpdateInfo{Supported: true, Version: "0.4.1", Channel: "stable"}}
	e, r := newUpdateEngine(t, u)

	e.Head().SendLine("", "/restart -n")
	eventually(t, r, "no games", func() bool { return r.has("would end no game connection") })
	e.Head().SendLine("", "/restart")
	eventually(t, r, "restarting with nothing open", func() bool { return r.has("Restarting...") })
	eventually(t, r, "the updater was asked", func() bool { u.mu.Lock(); defer u.mu.Unlock(); return u.restarted == 1 })

	g := newFakeGame(t)
	if _, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "connected", func() bool { return r.has("Welcome to the test game.") })

	e.Head().SendLine("", "/restart")
	eventually(t, r, "refused", func() bool {
		return r.has("would end 1 game connection(s): test_game") && r.has("/restart -f restarts anyway.")
	})
	if u.restarted != 1 {
		t.Fatalf("restarted %d times; the game should have stopped it", u.restarted)
	}
	e.Head().SendLine("", "/restart -f")
	eventually(t, r, "forced", func() bool { u.mu.Lock(); defer u.mu.Unlock(); return u.restarted == 2 })
}

func TestRestartFailureIsShownAndNothingChanges(t *testing.T) {
	u := &fakeUpdater{info: UpdateInfo{Supported: true, Version: "0.4.1", Channel: "stable"}, restartErr: errors.New("cannot start the new copy")}
	e, r := newUpdateEngine(t, u)
	e.Head().SendLine("", "/restart")
	eventually(t, r, "the reason", func() bool { return r.has("cannot start the new copy; nothing changed.") })
}
