// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

type countingAsker struct {
	yes   bool
	asked []Consent
}

func (a *countingAsker) Confirm(c Consent, answer func(bool)) {
	a.asked = append(a.asked, c)
	answer(a.yes)
}

func unsignedFile(t *testing.T, target string) string {
	t.Helper()
	src := stdtest.Source(t, `{"format":1,"id":"dev/me/unsigned","kind":"world","version":"1.0.0","title":"U","scope":"world",
		"targets":[`+target+`],"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`,
		map[string]string{"main.lua": "function start(api) end"})
	b, err := gmcpkg.Build(src, gmcpkg.BuildOptions{})
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "u.mudcpk")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// An unsigned file installed while developer mode was off must not leave the player stuck:
// turning the mode on offers to run it, so does installing it again, and turning it off stops
// it.
func TestDeveloperModeAfterInstall(t *testing.T) {
	const engine = `{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}`
	for _, way := range []string{"switch", "reinstall"} {
		t.Run(way, func(t *testing.T) {
			f := &fakeTarget{loaded: map[string]int{}}
			a := &countingAsker{yes: true}
			m := NewManager(Options{DataDir: t.TempDir(), Asker: a, Target: func(string) Target { return f }})
			file := unsignedFile(t, engine)
			var msgs []string
			done := func(msg string, err error) {
				if err != nil {
					msg += " " + err.Error()
				}
				msgs = append(msgs, msg)
			}
			m.Install(Request{World: "w", Arg: file}, done)
			if len(m.Running("w")) != 0 {
				t.Fatal("unsigned code ran with developer mode off", msgs)
			}
			if way == "switch" {
				m.SetDeveloper("w", true, nil, done)
			} else {
				g, err := m.Std()
				if err != nil {
					t.Fatal(err)
				}
				if err := g.SetDeveloper(true); err != nil {
					t.Fatal(err)
				}
				m.Install(Request{World: "w", Arg: file}, done)
			}
			if got := m.Running("w"); len(got) != 1 {
				t.Fatal("not running with developer mode on", msgs, a.asked)
			}
			last := a.asked[len(a.asked)-1]
			if last.Warn == "" {
				t.Fatal("no warning", last)
			}
			if !m.Developer() {
				t.Fatal("state")
			}
			m.SetDeveloper("w", false, nil, done)
			if len(m.Running("w")) != 0 || m.Developer() {
				t.Fatal("still running after developer mode went off", msgs)
			}
		})
	}
	// saying no leaves it off, and the code does not run
	f := &fakeTarget{loaded: map[string]int{}}
	a := &countingAsker{yes: true}
	m := NewManager(Options{DataDir: t.TempDir(), Asker: a, Target: func(string) Target { return f }})
	m.Install(Request{World: "w", Arg: unsignedFile(t, engine)}, nil)
	a.yes = false
	m.SetDeveloper("w", true, nil, nil)
	if m.Developer() || len(m.Running("w")) != 0 {
		t.Fatal("developer mode went on without a yes")
	}
}

// A development build has no release number; it still fits what asks for the first release.
func TestDevelopmentBuildFitsHostRanges(t *testing.T) {
	for _, version := range []string{"dev", "devel-1a2b3c", ""} {
		f := &fakeTarget{loaded: map[string]int{}}
		m := NewManager(Options{DataDir: t.TempDir(), Asker: &countingAsker{yes: true}, Target: func(string) Target { return f },
			Std: StdOptions{Platform: "waypointmu-client", Version: version}})
		g, err := m.Std()
		if err != nil {
			t.Fatal(err)
		}
		if err := g.SetDeveloper(true); err != nil {
			t.Fatal(err)
		}
		var failed error
		m.Install(Request{World: "w", Arg: unsignedFile(t, `{"platform":"waypointmu-client","versions":">=0.1","sandbox":"enforced"}`)},
			func(_ string, err error) { failed = err })
		if failed != nil || len(m.Running("w")) != 1 {
			t.Fatal(version, failed, m.Running("w"))
		}
	}
}
