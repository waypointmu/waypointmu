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
	return `{"format":1,"id":"waypointmu/tf-lib","kind":"library","version":"` + version + `","title":"TF library",` + libTarget + `,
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

// The built-in root is a good chain and reserves the waypointmu/ names; a configured root
// replaces it, so a test repository can still be used.
func TestBuiltInRoot(t *testing.T) {
	if len(DefaultRoots) != 1 {
		t.Fatal(len(DefaultRoots))
	}
	if _, err := gmcpkg.VerifyChain(DefaultRoots[0]); err != nil {
		t.Fatal(err)
	}
	// the production root "gmcp" reserves the names we hold: ours, the tools', and the platforms' (waypointmu/* must be one)
	if got := fmt.Sprint(DefaultRoots[0]["reserved_namespaces"]); !strings.Contains(got, "waypointmu/*") {
		t.Fatal(got)
	}
	t.Setenv("WPMU_REPOSITORY", "")
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	r, err := ConfiguredRepository(t.TempDir())
	if err != nil || r.Location != DefaultRepository || r.Location == "" || len(r.Roots) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	test := stdtest.New(t)
	t.Setenv("WPMU_REPOSITORY_ROOT", test.RootFile)
	r, err = ConfiguredRepository(t.TempDir())
	if err != nil || len(r.Roots) != 1 || fmt.Sprint(r.Roots[0]["keys"]) == fmt.Sprint(DefaultRoots[0]["keys"]) {
		t.Fatalf("override: %v %+v", err, r)
	}
	// a repository certified by another root is not accepted under the built-in one
	m, f := tfLib("5.0.8")
	test.Add(m, f)
	l := &Libs{Home: t.TempDir(), Repo: &Repository{Location: test.Dir, Roots: DefaultRoots}}
	if _, err := l.Resolve(context.Background(), []Need{{ID: "tf-lib", Range: "*"}}); err == nil {
		t.Fatal("a test repository was accepted under the real root")
	}
}

// A host version with a pre-release tag is in no range, so the engine must not report one.
func TestPlatformVersionIsARelease(t *testing.T) {
	v, err := ParseVersion(StdPlatformVersion)
	if err != nil || strings.Contains(StdPlatformVersion, "-") {
		t.Fatalf("%q %v %v", StdPlatformVersion, v, err)
	}
}

func TestReleaseVersion(t *testing.T) {
	for in, want := range map[string]string{"0.1.0-beta9": "0.1.0", "v1.4.2-3-gabc-dirty": "1.4.2", "2.0.0+build": "2.0.0",
		"dev": StdPlatformVersion, "": StdPlatformVersion} {
		if got := ReleaseVersion(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Loading from a folder counts only in developer mode.
func TestOverridesNeedDeveloperMode(t *testing.T) {
	home := t.TempDir()
	bundled := t.TempDir()
	if err := os.MkdirAll(filepath.Join(bundled, "tf-lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(DeveloperEnv, "")
	t.Setenv("WPMU_SCRIPTLIBS", bundled)
	l := &Libs{Home: home, Bundled: []string{bundled}}
	if _, ok := l.Find(Need{ID: "tf-lib", Range: "*"}); ok || Override(home, "WPMU_SCRIPTLIBS") != "" {
		t.Fatal("a folder was used in a normal run")
	}
	if n := OverrideNotes(home); len(n) == 0 || !strings.Contains(n[len(n)-1], "ignored") {
		t.Fatal(n)
	}
	t.Setenv(DeveloperEnv, "1")
	if _, ok := l.Find(Need{ID: "tf-lib", Range: "*"}); !ok || Override(home, "WPMU_SCRIPTLIBS") != bundled {
		t.Fatal("developer mode does not use the folder")
	}
	if n := strings.Join(OverrideNotes(home), "\n"); !strings.Contains(n, "DEVELOPER: $WPMU_SCRIPTLIBS") {
		t.Fatal(n)
	}
}

// With $WPMU_STAGING set to a rehearsal folder (repo/ and test-keys/root-1.json), every
// library the clients need is installed from it, as a first start would.
func TestStagingRepository(t *testing.T) {
	dir := os.Getenv("WPMU_STAGING")
	if dir == "" {
		t.Skip("set WPMU_STAGING to the rehearsal folder")
	}
	t.Setenv("WPMU_REPOSITORY", filepath.Join(dir, "repo"))
	t.Setenv("WPMU_REPOSITORY_ROOT", filepath.Join(dir, "test-keys", "root-1.json"))
	l := &Libs{Home: t.TempDir()}
	ctx := context.Background()
	needs := []Need{{ID: "tf-lib", Range: "^5.0.8"}, {ID: "cairn-tf", Range: "^0.1.3"}, {ID: "help", Range: ">=0.2.0"},
		{ID: "mudlet-lua", Range: "^5.1.2"}}
	for _, n := range needs {
		miss, err := l.Resolve(ctx, []Need{n})
		if err != nil {
			t.Fatalf("%s: %v", n.ID, err)
		}
		for _, m := range miss {
			if _, err := l.Install(ctx, m); err != nil {
				t.Fatalf("%s: %v", n.ID, err)
			}
		}
		f, ok := l.Find(n)
		if !ok {
			t.Fatalf("%s is not found after installing it", n.ID)
		}
		t.Logf("%s %s in %s", f.ID, f.Version, f.Dir)
	}
	// nothing is left to ask about at the next start
	if miss, err := l.Resolve(ctx, needs); err != nil || len(miss) != 0 {
		t.Fatalf("a second start: %v %d", err, len(miss))
	}
	if probs, err := l.Check(); err != nil || len(probs) != 0 {
		t.Fatalf("check: %v %v", err, probs)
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
