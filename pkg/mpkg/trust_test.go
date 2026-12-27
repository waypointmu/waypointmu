// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

const trustTestWidget = `{"format":1,"id":"dev/acme/widget","kind":"world","version":"1.0.0","title":"Widget","scope":"world",
	"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
	"entries":[{"lang":"lua","file":"main.lua","priority":1}]}`

func trustPlan(t *testing.T, m *Manager, file string) (gmcpkg.Change, *gmcpkg.Pending) {
	t.Helper()
	g, err := m.Std()
	if err != nil {
		t.Fatal(err)
	}
	p, err := g.PrepareFiles(context.Background(), gmcpkg.FileRequest{Paths: []string{file}, NoActivate: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Plan.Changes) != 1 {
		t.Fatalf("%+v", p.Plan)
	}
	return p.Plan.Changes[0], p
}

// An approved author's package raises no trust question and still asks to run; with the list
// expired the approval does not count; revoked it is refused; an unlisted one is asked about.
func TestTrustListDecidesTheQuestion(t *testing.T) {
	old := pkg.DefaultRoots
	pkg.DefaultRoots = nil // the test builds its own root and ends with none configured
	t.Cleanup(func() { pkg.DefaultRoots = old })
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	repo := stdtest.New(t)
	repo.Add(`{"format":1,"id":"c/waypointmu/nothing","kind":"world","version":"1.0.0","title":"N","scope":"world",
		"targets":[{"platform":"waypointmu-engine","versions":"*"}]}`, map[string]string{"a.txt": "a"})
	approved := repo.AuthorFile("dev/acme/*", "widget.mudcpk", trustTestWidget, map[string]string{"main.lua": "x = 1\n"})
	repo.PublishTrust(time.Now())

	dir := repo.DataDir()
	now := time.Now()
	m := NewManager(Options{DataDir: dir, Now: func() time.Time { return now }})
	if warn, err := m.RefreshTrust(context.Background()); err != nil {
		t.Fatal(err, warn)
	}
	v, err := m.Trust()
	if err != nil || !v.List.Present || v.List.Sequence != 1 || v.List.Expired || v.List.Problem != "" || len(v.Roots) != 1 || v.Roots[0].From != RootFromFile {
		t.Fatalf("%v %+v", err, v)
	}
	c, _ := trustPlan(t, m, approved)
	if c.Trust != gmcpkg.Approved || !c.NeedsRun || c.CanTrustFile {
		t.Fatalf("approved: %+v", c)
	}
	unlisted := stdtest.File(t, mustKey(t), "other.mudcpk", trustTestWidget, map[string]string{"main.lua": "x = 2\n"})
	if c, _ = trustPlan(t, m, unlisted); c.Trust != gmcpkg.DataOnly || !c.CanTrustFile {
		t.Fatalf("unlisted: %+v", c)
	}

	// offline, with the repository gone, the accepted list still serves
	if err := os.Rename(repo.Dir, repo.Dir+".away"); err != nil {
		t.Fatal(err)
	}
	if c, _ = trustPlan(t, m, approved); c.Trust != gmcpkg.Approved {
		t.Fatalf("offline: %+v", c)
	}
	now = now.Add(gmcpkg.DefaultListLife + time.Hour)
	if v, err = m.Trust(); err != nil || !v.List.Expired || !m.trustListExpired() {
		t.Fatalf("expired: %v %+v", err, v.List)
	}
	if c, _ = trustPlan(t, m, approved); c.Trust != gmcpkg.DataOnly {
		t.Fatalf("expired approval: %+v", c)
	}
	now = time.Now()
	if err := os.Rename(repo.Dir+".away", repo.Dir); err != nil {
		t.Fatal(err)
	}

	repo.RevokeAuthor()
	repo.PublishTrust(time.Now())
	if warn, err := m.RefreshTrust(context.Background()); err != nil {
		t.Fatal(err, warn)
	}
	if v, err = m.Trust(); err != nil || v.List.Sequence != 2 || len(v.Revoked) != 1 {
		t.Fatalf("%v %+v", err, v)
	}
	g, _ := m.Std()
	p, err := g.PrepareFiles(context.Background(), gmcpkg.FileRequest{Paths: []string{approved}, NoActivate: true})
	if err == nil && p.Plan.Installable() {
		t.Fatalf("a revoked author's package can be installed: %+v", p.Plan)
	}

	if err := m.AcceptName("nobody", "key"); err == nil {
		t.Fatal("a name that has not moved was accepted")
	}
	if len(v.Remembered) != 1 || !v.Remembered[0].Current {
		t.Fatalf("remembered: %+v", v.Remembered)
	}
	if err := m.ForgetRoot(v.Remembered[0].ID); err != nil {
		t.Fatal(err)
	}
	if v, err = m.Trust(); err != nil || len(v.Remembered) != 0 || v.List.Present {
		t.Fatalf("root forgotten: %v %+v", err, v)
	}

	if err := m.ForgetRepository(pkg.LibSource); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveConfiguredRoot(v.Roots[0].KeyID); err != nil {
		t.Fatal(err)
	}
	if v, err = m.Trust(); err != nil || len(v.Roots) != 0 || len(v.Repositories) != 0 {
		t.Fatalf("forgotten: %v %+v", err, v)
	}
	if _, err := os.Stat(filepath.Join(dir, pkg.RepositoryFile)); err != nil {
		t.Fatal(err)
	}
}

func TestForgetGame(t *testing.T) {
	m := NewManager(Options{DataDir: t.TempDir()})
	g, err := m.Std()
	if err != nil {
		t.Fatal(err)
	}
	keys, err := m.gameKeys()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.TrustGame("mud.example:4201", true); err != nil {
		t.Fatal(err)
	}
	if err := keys.SetPin("mud.example:4201", "abc"); err != nil {
		t.Fatal(err)
	}
	v, err := m.Trust()
	if err != nil || len(v.Games) != 1 || !v.Games[0].Trusted || v.Games[0].OriginKey != "abc" {
		t.Fatalf("%v %+v", err, v.Games)
	}
	if err := m.ForgetGame("mud.example:4201"); err != nil {
		t.Fatal(err)
	}
	if v, err = m.Trust(); err != nil || len(v.Games) != 0 || keys.Pin("mud.example:4201") != "" {
		t.Fatalf("%v %+v", err, v.Games)
	}
}

func mustKey(t *testing.T) gmcpkg.Key {
	t.Helper()
	k, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	return k
}
