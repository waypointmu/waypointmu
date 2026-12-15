// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	quickjs "github.com/go-quickjs/go-quickjs"
)

// The in-memory module cache of go-quickjs cannot be cleared from here, so a cold process is a real
// one: the test binary runs itself (TestCodeStoreChild) against the same cache root.
const childEnv = "WPMU_CODESTORE_CHILD_ROOT"

// TestCodeStoreChild is the child process of TestCodeStoreCrossProcess: it loads the LCARS package
// through the real Realm path with Options.Cache set, and prints the store's counters.
func TestCodeStoreChild(t *testing.T) {
	root := os.Getenv(childEnv)
	if root == "" {
		t.Skip("child of TestCodeStoreCrossProcess")
	}
	u := newUIRigWith(t, func(o *Options) { o.Cache = NewCache(root, nil) })
	u.mustLoad("fs", "ops", lcarsOps)
	s := sharedDirCodeStore(root)
	fmt.Printf("STATS hits=%d miss=%d wrote=%d\n", s.Hits.Load(), s.Miss.Load(), s.Wrote.Load())
}

type childStats struct{ hits, miss, wrote int }

func runChild(t *testing.T, root string) childStats {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCodeStoreChild$", "-test.count=1")
	cmd.Env = append(os.Environ(), childEnv+"="+root)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	var st childStats
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "STATS ") {
			fmt.Sscanf(l, "STATS hits=%d miss=%d wrote=%d", &st.hits, &st.miss, &st.wrote)
			return st
		}
	}
	t.Fatalf("no STATS in child output:\n%s", out)
	return st
}

func TestCodeStoreCrossProcess(t *testing.T) {
	if os.Getenv(childEnv) != "" {
		t.Skip("in the child")
	}
	root := t.TempDir()
	dir := filepath.Join(root, CodeStoreDir)

	cold := runChild(t, root) // empty store: compile, write
	if cold.hits != 0 || cold.wrote == 0 {
		t.Fatalf("cold process: %+v", cold)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.qjc"))
	if len(files) != cold.wrote {
		t.Fatalf("%d files for %d writes", len(files), cold.wrote)
	}

	warm := runChild(t, root) // a new process: loads from the store, writes nothing
	if warm.hits != cold.wrote || warm.wrote != 0 {
		t.Fatalf("warm process: %+v (cold %+v)", warm, cold)
	}

	// A damaged file (flipped payload byte) is read, rejected by the engine, compiled again and
	// overwritten; a truncated one and a file of another format likewise.
	for i, f := range files {
		b, _ := os.ReadFile(f)
		switch i % 3 {
		case 0:
			b[len(b)-1] ^= 0xff
		case 1:
			b = b[:len(b)/2]
		default:
			copy(b[4:6], []byte{0xff, 0xff}) // another format version
		}
		os.WriteFile(f, b, 0o600)
	}
	broken := runChild(t, root)
	if broken.wrote != len(files) {
		t.Fatalf("damaged files were not rewritten: %+v for %d files", broken, len(files))
	}
	healed := runChild(t, root)
	if healed.wrote != 0 || healed.hits != len(files) {
		t.Fatalf("after rewrite: %+v", healed)
	}
	if runtimeGOOSUnix() {
		for _, f := range files {
			if st, _ := os.Stat(f); st.Mode().Perm() != 0o600 {
				t.Fatalf("%s mode %v", f, st.Mode())
			}
		}
	}
}

func runtimeGOOSUnix() bool { return os.PathSeparator == '/' }

// recStore records the engine's traffic.
type recStore struct {
	mu   sync.Mutex
	m    map[string][]byte
	gets []string
	puts []string
}

func (r *recStore) Get(k string) ([]byte, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gets = append(r.gets, k)
	b, ok := r.m[k]
	return b, ok
}

func (r *recStore) Put(k string, d []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m == nil {
		r.m = map[string][]byte{}
	}
	r.puts = append(r.puts, k)
	r.m[k] = bytes.Clone(d)
}

// A store hit must be for exactly this name, source and node-quirks setting: the key covers all
// three, so another one is another entry.
func TestCodeStoreKeyCoversNameSourceQuirks(t *testing.T) {
	st := &recStore{}
	quickjs.SetCodeStore(st)
	t.Cleanup(func() { quickjs.SetCodeStore(nil) })
	src := "export const answer = 40 + 2; // " + t.Name()
	for _, name := range []string{"<a>", "<b>"} {
		rt := quickjs.New()
		if _, err := rt.EvalModule(name, src); err != nil {
			t.Fatal(err)
		}
		rt.Close()
	}
	rt := quickjs.New(quickjs.WithNodeQuirks())
	if _, err := rt.EvalModule("<a>", src); err != nil {
		t.Fatal(err)
	}
	rt.Close()
	rt = quickjs.New()
	if _, err := rt.EvalModule("<a>", src+" // edited"); err != nil {
		t.Fatal(err)
	}
	rt.Close()
	if len(st.puts) != 4 {
		t.Fatalf("puts %v", st.puts)
	}
	seen := map[string]bool{}
	for _, k := range st.puts {
		seen[k] = true
	}
	if len(seen) != 4 {
		t.Fatalf("keys collide: %v", st.puts)
	}
	if st.puts[0] != quickjs.CodeStoreKey("<a>", src, false) || st.puts[2] != quickjs.CodeStoreKey("<a>", src, true) {
		t.Fatalf("keys are not CodeStoreKey's: %v", st.puts)
	}
}

// An engine-neutral CodeStore in Options reaches the engine, and an Options.Cache derives the
// directory store in its root (the other engine kinds keep the bytecode Cache).
func TestOptionsInstallCodeStore(t *testing.T) {
	st := &recStore{}
	g := newRig(t, func(o *Options) { o.CodeStore = st })
	t.Cleanup(func() { quickjs.SetCodeStore(nil) })
	g.mustLoad("w", "p"+t.Name(), "export function start() {} // "+t.Name())
	if len(st.gets) == 0 || len(st.puts) == 0 {
		t.Fatalf("explicit store unused: gets %v puts %v", st.gets, st.puts)
	}

	root := t.TempDir()
	newRig(t, func(o *Options) { o.Cache = NewCache(root, nil) })
	if s := sharedDirCodeStore(root); s == nil || s.Dir() != filepath.Join(root, CodeStoreDir) {
		t.Fatal("no directory store for Options.Cache")
	}
}
