// SPDX-License-Identifier: GPL-3.0-or-later

package pkg_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	. "github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

func TestRanges(t *testing.T) {
	for _, c := range []struct {
		r, v string
		ok   bool
	}{
		{"^5.0.8", "5.0.8", true}, {"^5.0.8", "5.3.0", true}, {"^5.0.8", "6.0.0", false}, {"^5.0.8", "5.0.7", false},
		{"^0.2.0", "0.2.9", true}, {"^0.2.0", "0.3.0", false}, {"~1.2.0", "1.2.5", true}, {"~1.2.0", "1.3.0", false},
		{"=1.0.0", "1.0.0", true}, {"1.0.0", "1.0.1", false}, {">=1.0.0", "2.0.0", true}, {"*", "9.9.9", true},
		{"^1.0.0", "1.1.0-rc1", false}, {"=1.1.0-rc1", "1.1.0-rc1", true},
	} {
		r, err := ParseRange(c.r)
		if err != nil {
			t.Fatal(err)
		}
		v, _ := ParseVersion(c.v)
		if r.Allows(v) != c.ok {
			t.Errorf("%s allows %s = %v, want %v", c.r, c.v, !c.ok, c.ok)
		}
	}
}

func TestBundledFirst(t *testing.T) {
	t.Setenv(DeveloperEnv, "1")
	b := t.TempDir()
	os.MkdirAll(filepath.Join(b, "tf-lib"), 0o755)
	l := &Libs{Home: t.TempDir(), Bundled: []string{b}}
	f, ok := l.Find(Need{ID: "tf-lib", Range: "^5.0.8"})
	if !ok || !f.Bundled {
		t.Fatal("bundled copy not found")
	}
}

const libTarget = `"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"none"}]`

func tfLib(version string) (string, map[string]string) {
	return `{"format":1,"id":"c/waypointmu/tf-lib","kind":"library","version":"` + version + `","title":"TF library",` + libTarget + `,
		"provides":[{"id":"tf-lib","lang":"tf","module":"stdlib.tf","version":"` + version + `"}]}`,
		map[string]string{"stdlib.tf": "/def v = " + version + "\n"}
}

func TestLibrariesComeFromTheConfiguredRepository(t *testing.T) {
	ctx := context.Background()
	repo := stdtest.New(t)
	m, f := tfLib("5.0.8")
	repo.Add(m, f)
	home := t.TempDir()
	need := Need{ID: "tf-lib", Range: "^5.0.8"}

	built := DefaultRepository
	DefaultRepository = "" // nothing configured, and no test reaches the network
	defer func() { DefaultRepository = built }()
	l := &Libs{Home: home}
	if _, err := l.Resolve(ctx, []Need{need}); !errors.Is(err, ErrNoRepository) {
		t.Fatalf("with nothing configured: %v", err)
	}
	// a repository whose root is not trusted is refused
	l.Repo = &Repository{Location: repo.Dir}
	if _, err := l.Resolve(ctx, []Need{need}); err == nil {
		t.Fatal("a repository without a trusted root was used")
	}
	l.Repo = &Repository{Location: repo.Dir, Roots: []gmcpkg.Object{repo.Root}}
	miss, err := l.Resolve(ctx, []Need{need})
	if err != nil || len(miss) != 1 || miss[0].Release.Version != "5.0.8" || miss[0].Release.Size == 0 {
		t.Fatalf("resolve: %v %+v", err, miss)
	}
	if _, err := l.Resolve(ctx, []Need{{ID: "nothing", Range: "*"}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown library: %v", err)
	}
	got, err := l.Install(ctx, miss[0])
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(got.Dir, "stdlib.tf")); err != nil || string(b) != "/def v = 5.0.8\n" {
		t.Fatalf("installed files: %v %q", err, b)
	}
	if found, ok := l.Find(need); !ok || found.Version != "5.0.8" {
		t.Fatalf("find: %+v %v", found, ok)
	}
	if probs, err := l.Check(); err != nil || len(probs) != 0 {
		t.Fatalf("check: %v %v", err, probs)
	}

	// an update is offered and installed; the lock follows
	m, f = tfLib("5.1.0")
	repo.Add(m, f)
	newest, err := l.Newest(ctx, []Need{need})
	if err != nil || len(newest) != 1 || newest[0].Release.Version != "5.1.0" {
		t.Fatalf("newest: %v %+v", err, newest)
	}
	got, err = l.Install(ctx, newest[0])
	if err != nil || got.Version != "5.1.0" {
		t.Fatalf("update: %v %+v", err, got)
	}
	lf, _ := l.Lock()
	if lf.Libs["tf-lib"].Version != "5.1.0" {
		t.Fatalf("lock: %+v", lf.Libs)
	}
}

// The repository and its root can be set by a file in the data folder.
func TestRepositoryFile(t *testing.T) {
	repo := stdtest.New(t)
	home := t.TempDir()
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	body := `{"location":"` + filepath.ToSlash(repo.Dir) + `","roots":["` + filepath.ToSlash(repo.RootFile) + `"]}`
	if err := os.WriteFile(filepath.Join(home, RepositoryFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := ConfiguredRepository(home)
	if err != nil || r.Location == "" || len(r.Roots) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
}

// What is built in is either nothing (no new root and repository yet) or a whole, good pair; a
// configured root replaces it, so a test repository can be used.
func TestBuiltInTrust(t *testing.T) {
	if (len(DefaultRoots) == 0) != (DefaultRepository == "") {
		t.Fatalf("set the root and the repository together: %d roots, repository %q", len(DefaultRoots), DefaultRepository)
	}
	if len(DefaultRoots) > 0 {
		if _, err := gmcpkg.VerifyChain(DefaultRoots[0], DefaultRoots[1:]...); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(DefaultRoots[0]["reserved_namespaces"]); !strings.Contains(got, "c/waypointmu/*") {
			t.Fatal(got)
		}
		if !strings.HasPrefix(DefaultRepository, "https://") {
			t.Fatal(DefaultRepository)
		}
	}
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	r, err := ConfiguredRepository(t.TempDir())
	if err != nil || r.Location != DefaultRepository || len(r.Roots) != len(DefaultRoots) {
		t.Fatalf("%v %+v", err, r)
	}
	test := stdtest.New(t)
	t.Setenv("WPMU_REPOSITORY_ROOT", test.RootFile)
	r, err = ConfiguredRepository(t.TempDir())
	if err != nil || len(r.Roots) != 1 {
		t.Fatalf("override: %v %+v", err, r)
	}
	// a repository certified by another root is not accepted
	m, f := tfLib("5.0.8")
	test.Add(m, f)
	l := &Libs{Home: t.TempDir(), Repo: &Repository{Location: test.Dir, Roots: []gmcpkg.Object{stdtest.New(t).Root}}}
	if _, err := l.Resolve(context.Background(), []Need{{ID: "tf-lib", Range: "*"}}); err == nil {
		t.Fatal("a repository was accepted under another root")
	}
}

// The engine declares the host interfaces gmcpkg's platform table gives it, which is what the
// command line's -platform profile uses: cairn-js's manifest asks for cairn 18.
func TestStdConfigProvidesTheCairnABI(t *testing.T) {
	cfg := StdConfig(t.TempDir(), nil)
	if cfg.ABI["cairn"] != 18 || len(cfg.ABI) != 1 {
		t.Fatalf("ABI = %v", cfg.ABI)
	}
}
