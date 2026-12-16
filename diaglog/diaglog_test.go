// SPDX-License-Identifier: GPL-3.0-or-later

package diaglog

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/gtfparser"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newLog(t *testing.T, mut func(*Config)) (*Log, *clock) {
	t.Helper()
	c := &clock{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.Local)}
	cfg := Config{Dir: Dir(t.TempDir()), Front: "tui", Level: Normal, Version: "v9", Now: c.now, Pid: 42}
	if mut != nil {
		mut(&cfg)
	}
	l := Open(cfg)
	t.Cleanup(l.Close)
	return l, c
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRedactSecrets(t *testing.T) {
	secrets := map[string]string{
		`connect alice hunter2`:                                           "hunter2",
		`sent: CONNECT "Bob Smith" cobalt-fern-52`:                        "cobalt-fern-52",
		`create alice ember-tide-91`:                                      "ember-tide-91",
		`co alice s3cret`:                                                 "s3cret",
		`error in trigger: "ch alice pw4567"`:                             "pw4567",
		`@password old1234=new5678`:                                       "new5678",
		`@newpassword zebra-99`:                                           "zebra-99",
		`@pcreate Guest=topsecret`:                                        "topsecret",
		`Char.Login {"name":"alice","password":"p@ss w0rd"}`:              "w0rd",
		`gmcp Char.Login.Credentials {"account":"a","pw":"zz123"}`:        "zz123",
		`{"name":"x","password":"s3cr3t!","host":"h"}`:                    "s3cr3t!",
		`token=abc123def`:                                                 "abc123def",
		`api_key: KEY-998877`:                                             "KEY-998877",
		`Authorization: Bearer abcdef123456secret`:                        "abcdef123456secret",
		`/addworld -Tdiku Foo alice mypw2 example.org 4201`:               "mypw2",
		`/world Foo alice mypw3`:                                          "mypw3",
		`dial https://user:topsecret@example.org/x`:                       "topsecret",
		`my password is hunter22`:                                         "hunter22",
		`/pair K7Q9-ZZ41`:                                                 "K7Q9-ZZ41",
		`/relay pair K7Q9-ZZ41`:                                                 "K7Q9-ZZ41",
		`key eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9abcdefghij0123456789xyz`: "eyJhbGciOiJIUzI1NiIsInR5cCI6",
	}
	for in, secret := range secrets {
		out, n := Redact(in)
		if strings.Contains(out, secret) || n == 0 {
			t.Errorf("not redacted (%d): %q -> %q", n, in, out)
		}
	}
	keep := []string{
		"connected to example.org 4201 (tls)",
		"disconnected: connection reset by peer",
		"library tf-lib 5.0.8 installed from https://example.org/libs/tf-lib.zip",
		"pack sha256 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08 fetched",
		"loaded /Users/me/.wpmu/addons/foo.lua",
		"script error: attempt to index a nil value (field 'gauge')",
	}
	for _, in := range keep {
		if out, n := Redact(in); out != in || n != 0 {
			t.Errorf("harmless line changed: %q -> %q", in, out)
		}
	}
}

func TestWriteFormatLevelsAndFile(t *testing.T) {
	l, c := newLog(t, nil)
	l.Infof("conn", "Nexus", "connected to %s %d", "example.org", 4201)
	l.Debugf("conn", "Nexus", "IAC WILL GMCP") // not at normal
	l.Write(Error, "script", "Nexus", "attempt to call a nil value\nsecond line", []string{"at foo.lua:12", "", "at bar.lua:3"})
	p := filepath.Join(l.Folder(), "tui-20261203.log")
	if l.Path() != p {
		t.Fatalf("path %q, want %q", l.Path(), p)
	}
	s := read(t, p)
	stamp := c.now().Format("2006-01-02 15:04:05.000 -07:00")
	for _, want := range []string{
		stamp + " #42 INFO  run     tui v9 started (",
		"diagnostics level normal\n",
		stamp + " #42 INFO  conn    Nexus: connected to example.org 4201\n",
		stamp + " #42 ERROR script  Nexus: attempt to call a nil value | second line\n    at foo.lua:12\n    at bar.lua:3\n",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "IAC WILL") {
		t.Error("a debug entry was written at normal")
	}
	st, _ := os.Stat(p)
	if st.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", st.Mode().Perm())
	}
	dst, _ := os.Stat(l.Folder())
	if dst.Mode().Perm() != 0o700 {
		t.Errorf("folder mode %v", dst.Mode().Perm())
	}

	l.SetLevel(Errors)
	l.Infof("conn", "", "dropped")
	l.Warnf("lib", "", "kept warning")
	l.SetLevel(Verbose)
	l.Debugf("gmcp", "", "kept debug")
	l.SetLevel(Off)
	l.Errorf("x", "", "not at off")
	s = read(t, p)
	if strings.Contains(s, "dropped") || !strings.Contains(s, "kept warning") || !strings.Contains(s, "kept debug") || strings.Contains(s, "not at off") {
		t.Errorf("levels:\n%s", s)
	}
	if !strings.Contains(s, "level errors -> verbose") {
		t.Errorf("level change not recorded:\n%s", s)
	}
}

func TestNothingOnDiskUntilAnEntry(t *testing.T) {
	l, _ := newLog(t, nil)
	l.Debugf("x", "", "below the level")
	if _, err := os.Stat(l.Folder()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder made before any entry: %v", err)
	}
	var nilLog *Log
	nilLog.Errorf("x", "", "nothing")
	nilLog.Write(Crash, "x", "", "nothing", nil)
	if nilLog.Keeps(Crash) || nilLog.Status().Level != "off" {
		t.Fatal("nil log")
	}
}

func TestSecretsNeverReachTheDisk(t *testing.T) {
	l, _ := newLog(t, func(c *Config) { c.Level = Verbose })
	l.AddSecret("correct-horse")
	l.AddSecret("pw") // too short to replace everywhere
	l.Errorf("script", "Nexus", "trigger failed on line %q", "you said correct-horse to the guard")
	l.Write(Error, "script", "Nexus", "error", []string{"at login.tf:3 (connect bob battery-staple)"})
	l.Infof("conn", "", "sending connect alice hunter2")
	s := read(t, l.Path())
	for _, secret := range []string{"correct-horse", "battery-staple", "hunter2"} {
		if strings.Contains(s, secret) {
			t.Errorf("%q on disk:\n%s", secret, s)
		}
	}
	if l.Redactions() < 3 {
		t.Errorf("redactions %d", l.Redactions())
	}
	if !strings.Contains(s, "upwards") && strings.Contains(s, Hidden+"ards") {
		t.Error("short secret replaced")
	}
}

func TestDayChangeAndRetentionByDays(t *testing.T) {
	l, c := newLog(t, func(cfg *Config) { cfg.MaxDays = 3 })
	dir := l.Folder()
	_ = os.MkdirAll(dir, 0o700)
	// files from earlier days, of both fronts, and a file that is not a log
	for _, n := range []string{"tui-20261120.log", "gui-20261125.log", "tui-20261201.log", "gui-20261202.log", "notes.txt"} {
		_ = os.WriteFile(filepath.Join(dir, n), []byte("x\n"), 0o600)
	}
	l.Infof("run", "", "today")
	c.add(24 * time.Hour)
	l.Infof("run", "", "tomorrow")
	var names []string
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		names = append(names, e.Name())
	}
	got := strings.Join(names, " ")
	want := "gui-20261202.log notes.txt tui-20261201.log tui-20261203.log tui-20261204.log"
	if got != want {
		t.Fatalf("files %q, want %q", got, want)
	}
	if !strings.Contains(read(t, filepath.Join(dir, "tui-20261204.log")), "tomorrow") {
		t.Fatal("the next day's entry is not in the next day's file")
	}
}

func TestBudgetAndParts(t *testing.T) {
	l, c := newLog(t, func(cfg *Config) { cfg.MaxBytes = 400 << 10 }) // parts of 100 KB
	dir := l.Folder()
	_ = os.MkdirAll(dir, 0o700)
	old := strings.Repeat("y", 150<<10)
	for _, n := range []string{"gui-20261128.log", "tui-20261129.log", "gui-20261130.log"} {
		_ = os.WriteFile(filepath.Join(dir, n), []byte(old), 0o600)
	}
	msg := strings.Repeat("z", 1000)
	for i := 0; i < 260; i++ { // about 260 KB today: three parts
		l.Infof("x", "", "%04d %s", i, msg)
		c.add(time.Millisecond)
	}
	st := l.Status()
	if st.Total > l.cfg.MaxBytes+l.partBytes() {
		t.Fatalf("over budget: %d", st.Total)
	}
	var parts []string
	for _, f := range st.Files {
		if f.Day == "20261203" {
			parts = append(parts, f.Name)
		}
	}
	if strings.Join(parts, " ") != "tui-20261203.log tui-20261203-2.log tui-20261203-3.log" {
		t.Fatalf("parts %v", parts)
	}
	if _, err := os.Stat(filepath.Join(dir, "gui-20261128.log")); err == nil {
		t.Fatal("the oldest file was kept over the budget")
	}
	lines, _ := l.Tail(3)
	if len(lines) != 3 || !strings.Contains(lines[2], "0259 ") {
		t.Fatalf("tail across parts: %v", lines)
	}
}

func TestSinceTailErrorsAndReport(t *testing.T) {
	l, c := newLog(t, nil)
	l.Errorf("script", "", "old error")
	c.add(30 * time.Hour)
	l.Infof("conn", "W", "connected to h 1")
	l.Write(Error, "script", "W", "new error", []string{"at a.lua:1"})
	// a line written by hand (or an older build) with a secret in it is cleaned on the way out
	f, _ := os.OpenFile(l.Path(), os.O_APPEND|os.O_WRONLY, 0)
	fmt.Fprintf(f, "%s #1 INFO  old     connect bob sekrit99\n", c.now().Format("2006-01-02 15:04:05.000 -07:00"))
	f.Close()
	txt := l.ReportText()
	if strings.Contains(txt, "old error") || !strings.Contains(txt, "new error\n    at a.lua:1\n") || strings.Contains(txt, "sekrit99") {
		t.Fatalf("report:\n%s", txt)
	}
	if !strings.HasPrefix(txt, "# WaypointMU diagnostics log (tui), the last 24 hours") {
		t.Fatalf("header: %q", txt[:60])
	}
	errs := l.Errors(5)
	if len(errs) != 2 || !strings.Contains(errs[1], "new error") {
		t.Fatalf("errors %v", errs)
	}
	cut, _ := l.Since(48*time.Hour, 80)
	if len(cut) > 80 || !strings.Contains(cut, "sekrit") && !strings.Contains(cut, Hidden) {
		t.Fatalf("cut %q", cut)
	}
}

func TestClearOnlyThisFront(t *testing.T) {
	l, _ := newLog(t, nil)
	l.Infof("x", "", "before")
	other := filepath.Join(l.Folder(), "gui-20261203.log")
	_ = os.WriteFile(other, []byte("gui\n"), 0o600)
	if err := l.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("the other client's log was removed")
	}
	s := read(t, l.Path())
	if strings.Contains(s, "before") || !strings.Contains(s, "the log was cleared") || !strings.Contains(s, " started (") {
		t.Fatalf("after clear:\n%s", s)
	}
}

func TestRecoverRecordsAndRepanics(t *testing.T) {
	l, _ := newLog(t, nil)
	func() {
		defer func() {
			if v := recover(); v != "boom" {
				t.Fatalf("recovered %v", v)
			}
		}()
		defer l.Recover("loop")
		panic("boom")
	}()
	s := read(t, l.Path())
	if !strings.Contains(s, "CRASH loop    panic: boom") || !strings.Contains(s, "    goroutine ") {
		t.Fatalf("crash entry:\n%s", s)
	}
}

func TestBindFollowsVariables(t *testing.T) {
	l, _ := newLog(t, nil)
	in := gtfparser.New(nil)
	var warns []string
	Bind(in, l, func(s string) { warns = append(warns, s) })
	set := func(n, v string) {
		in.SetVar(n, v)
		in.PollVars()
	}
	set(StateVar, "errors")
	if l.Level() != Errors {
		t.Fatalf("wpstate: %s", l.Level())
	}
	set(Var, "verbose")
	if l.Level() != Verbose {
		t.Fatalf("diaglog: %s", l.Level())
	}
	set(Var, "loud")
	if l.Level() != Verbose || len(warns) != 1 {
		t.Fatalf("invalid: %s %v", l.Level(), warns)
	}
	set(Var, "")
	if l.Level() != Errors {
		t.Fatalf("unset falls back to wpstate: %s", l.Level())
	}
	set(StateVar, "")
	if l.Level() != Normal {
		t.Fatalf("falls back to the start level: %s", l.Level())
	}
}

func TestRecordedLevel(t *testing.T) {
	dir := t.TempDir()
	if lv := StartLevel(dir, "gui", ""); lv != Normal {
		t.Fatalf("default %s", lv)
	}
	if err := RecordLevel(dir, "gui", Verbose); err != nil {
		t.Fatal(err)
	}
	if lv := StartLevel(dir, "gui", ""); lv != Verbose {
		t.Fatalf("recorded %s", lv)
	}
	if lv := StartLevel(dir, "tui", ""); lv != Normal {
		t.Fatalf("the other front %s", lv)
	}
	if lv := StartLevel(dir, "gui", "off"); lv != Off {
		t.Fatalf("env %s", lv)
	}
}

func TestCommand(t *testing.T) {
	l, _ := newLog(t, nil)
	l.Errorf("script", "", "an error")
	var out []string
	var recorded Level = -1
	h := Host{Echo: func(s string) { out = append(out, s) }, SetLevel: func(lv Level) error { recorded = lv; return nil }}
	run := func(a string) string {
		out = nil
		Command(l, a, h)
		return strings.Join(out, "\n")
	}
	if s := run(""); !strings.Contains(s, "level normal") || !strings.Contains(s, "tui-20261203.log") || !strings.Contains(s, "(being written)") {
		t.Errorf("status:\n%s", s)
	}
	if s := run("tail 1"); !strings.Contains(s, "ERROR script  an error") {
		t.Errorf("tail:\n%s", s)
	}
	if s := run("open"); !strings.Contains(s, l.Folder()) {
		t.Errorf("open without a file manager:\n%s", s)
	}
	if run("level verbose"); recorded != Verbose || l.Level() != Verbose {
		t.Errorf("level: %v %v", recorded, l.Level())
	}
	if s := run("level loud"); !strings.Contains(s, "off, errors, normal or verbose") {
		t.Errorf("bad level:\n%s", s)
	}
	if s := run("clear"); !strings.Contains(s, "deleted") {
		t.Errorf("clear:\n%s", s)
	}
	if s := run("bogus"); !strings.Contains(s, "usage") {
		t.Errorf("usage:\n%s", s)
	}
}

func TestSlogHandler(t *testing.T) {
	l, _ := newLog(t, nil)
	lg := slog.New(Handler(nil, l, "app"))
	lg.Warn("save window state", "err", "disk full")
	lg.Debug("noise")
	lg.With("token", "abcd1234").Error("boom")
	s := read(t, l.Path())
	if !strings.Contains(s, "WARN  app     save window state err=disk full") || strings.Contains(s, "noise") || strings.Contains(s, "abcd1234") {
		t.Fatalf("slog:\n%s", s)
	}
}

func TestConcurrentWriters(t *testing.T) {
	l, _ := newLog(t, nil)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				l.Infof("x", "", "g%d i%d", g, i)
			}
		}(g)
	}
	wg.Wait()
	lines, _ := l.Tail(5000)
	if len(lines) != 1601 { // the run line and 1600 entries
		t.Fatalf("%d lines", len(lines))
	}
}
