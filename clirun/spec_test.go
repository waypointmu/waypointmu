// SPDX-License-Identifier: GPL-3.0-or-later

package clirun

import (
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func parse(t *testing.T, cli string) (*Spec, error) {
	t.Helper()
	return ParseManifest([]byte(`{"id":"dev/a/b","cli":` + cli + `}`))
}

func TestParseManifest(t *testing.T) {
	if s, err := ParseManifest([]byte(`{"id":"dev/a/b"}`)); s != nil || err != nil {
		t.Fatalf("no cli block: %v %v", s, err)
	}
	s, err := parse(t, `{"default":"main","commands":{"build":{"export":"cliBuild","summary":"x"}},"permissions":["fs:read","fs:write:./out"]}`)
	if err != nil || s.Default != "main" || s.Commands["build"].Export != "cliBuild" || len(s.Permissions) != 2 {
		t.Fatalf("%+v %v", s, err)
	}
	for in, want := range map[string]string{
		`{}`:                                  "neither",
		`{"default":"1x"}`:                    "not an export name",
		`{"commands":{"b":{"export":"a b"}}}`: "not an export name",
		`{"commands":{"B!":{"export":"x"}}}`:  "not a command name",
		`{"commands":{"b":{"export":"x"},"b":{"export":"y"}}}`:   "declared twice",
		`{"default":"main","permissions":["fs:read","fs:read"]}`: "listed twice",
		`{"default":"main","permissions":["fs write"]}`:          "bad permission",
		`{"default":"main","bogus":1}`:                           "unknown field",
	} {
		if _, err := parse(t, in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", in, err, want)
		}
	}
}

func TestResolveOrder(t *testing.T) {
	s := &Spec{Default: "main", Commands: map[string]Command{"build": {Export: "cliBuild"}}}
	cases := []struct {
		args   []string
		export string
		rest   []string
	}{
		{[]string{"build", "a", "b"}, "cliBuild", []string{"a", "b"}}, // a declared command takes the rest
		{[]string{"a", "build"}, "main", []string{"a", "build"}},      // not first: the default takes all
		{nil, "main", nil},
		{[]string{"other"}, "main", []string{"other"}},
	}
	for _, c := range cases {
		export, rest, help, err := s.Resolve("p", c.args)
		if err != nil || help || export != c.export || !slices.Equal(rest, c.rest) {
			t.Errorf("%v: %q %v %v %v", c.args, export, rest, help, err)
		}
	}
	if _, _, help, _ := s.Resolve("p", []string{"--help"}); !help {
		t.Error("--help is not help")
	}
	// without a default: usage, and the error carries the commands
	n := &Spec{Commands: map[string]Command{"build": {Export: "x", Summary: "builds it"}}}
	for _, args := range [][]string{nil, {"nope"}} {
		_, _, _, err := n.Resolve("p", args)
		if !errors.Is(err, ErrUsage) || !strings.Contains(err.Error(), "builds it") {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestMissingAndAllows(t *testing.T) {
	if m := Missing([]string{"fs:read", "fs:write"}, []string{"fs:write:./out"}); !slices.Equal(m, nil) {
		t.Errorf("write covers read and write: %v", m)
	}
	if m := Missing([]string{"fs:write", "net:x"}, []string{"fs:read:."}); !slices.Equal(m, []string{"fs:write", "net:x"}) {
		t.Errorf("%v", m)
	}
	a, rest, err := Allows([]string{"--allow", "fs:read", "--allow=fs:write:./o", "pkg", "--allow", "x"})
	if err != nil || !slices.Equal(a, []string{"fs:read", "fs:write:./o"}) || !slices.Equal(rest, []string{"pkg", "--allow", "x"}) {
		t.Errorf("%v %v %v", a, rest, err)
	}
	if _, _, err := Allows([]string{"--allow"}); err == nil {
		t.Error("--allow without a value")
	}
}

func TestFilesRoot(t *testing.T) {
	root, write, ok, err := FilesRoot("/w", []string{"fs:write:./out", "fs:read:out"})
	if err != nil || !ok || !write || root != "/w/out" {
		t.Errorf("%q %v %v %v", root, write, ok, err)
	}
	if _, _, ok, _ := FilesRoot("/w", []string{"net:x"}); ok {
		t.Error("no fs grant is no root")
	}
	if _, _, _, err := FilesRoot("/w", []string{"fs:read:a", "fs:read:b"}); err == nil {
		t.Error("two folders")
	}
	// a grant without a folder (what the client remembers means its own storage) is not the cwd
	for _, g := range []string{"fs:read", "fs:write"} {
		if _, _, ok, err := FilesRoot("/w", []string{g}); ok || err == nil || !strings.Contains(err.Error(), "needs a folder") {
			t.Errorf("%s: %v %v", g, ok, err)
		}
	}
}

func TestResolveDoubleDash(t *testing.T) {
	s := &Spec{Default: "main", Commands: map[string]Command{"build": {Export: "cliBuild"}}}
	export, rest, _, err := s.Resolve("p", []string{"--", "build", "x"})
	if err != nil || export != "main" || !slices.Equal(rest, []string{"build", "x"}) {
		t.Errorf("%q %v %v", export, rest, err)
	}
	if _, _, _, err := (&Spec{Commands: s.Commands}).Resolve("p", []string{"--", "x"}); !errors.Is(err, ErrUsage) {
		t.Errorf("no default: %v", err)
	}
}

func TestParseOptions(t *testing.T) {
	o, rest, err := ParseOptions([]string{"--allow", "fs:read:.", "--env=FOO", "--encoding", "latin1", "--help", "f.js", "--allow", "x"})
	if err != nil || !o.Help || !o.Latin1 || !slices.Equal(o.Allow, []string{"fs:read:."}) || !slices.Equal(o.EnvNames, []string{"FOO"}) ||
		!slices.Equal(rest, []string{"f.js", "--allow", "x"}) {
		t.Errorf("%+v %v %v", o, rest, err)
	}
	if _, rest, _ := ParseOptions([]string{"--", "--help"}); !slices.Equal(rest, []string{"--help"}) {
		t.Errorf("-- %v", rest)
	}
	for _, bad := range [][]string{{"--encoding", "ebcdic"}, {"--env", "A=B"}, {"--allow"}} {
		if _, _, err := ParseOptions(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestFilterEnviron(t *testing.T) {
	m := FilterEnviron([]string{"PATH=/p", "LC_ALL=C", "SECRET=x", "FOO=1", "HOME=/h"}, []string{"FOO"})
	if len(m) != 4 || m["SECRET"] != "" || m["FOO"] != "1" || m["LC_ALL"] != "C" {
		t.Errorf("%v", m)
	}
}

func TestEncoding(t *testing.T) {
	in, err := toScript("a\xe9\xff", true)
	if err != nil || in != "a\u00e9\u00ff" {
		t.Errorf("%q %v", in, err)
	}
	if b, err := fromScript(in, true); err != nil || string(b) != "a\xe9\xff" {
		t.Errorf("%q %v", b, err)
	}
	if _, err := fromScript("\u0100", true); err == nil {
		t.Error("U+0100 as a byte")
	}
	if _, err := toScript("\xe9", false); err == nil {
		t.Error("invalid UTF-8 accepted")
	}
}

func TestIsFolderPath(t *testing.T) {
	for a, want := range map[string]bool{"./p": true, "../p": true, ".": true, "/a/p": true, "c/waypointmu/umpp": false, "p": false} {
		if isFolderPath(a) != want {
			t.Errorf("%q", a)
		}
	}
}

func TestWatchSignalsCleansUp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no self signal")
	}
	code := make(chan int, 1)
	cleaned := make(chan bool, 1)
	stop := watchSignals(func() { cleaned <- true }, func(c int) { code <- c })
	defer stop()
	p, _ := os.FindProcess(os.Getpid())
	p.Signal(os.Interrupt)
	select {
	case c := <-code:
		if c != 130 || len(cleaned) != 1 {
			t.Errorf("exit %d cleaned %d", c, len(cleaned))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no exit")
	}
}
