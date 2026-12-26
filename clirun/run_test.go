// SPDX-License-Identifier: GPL-3.0-or-later

package clirun

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func runScript(t *testing.T, src, stdin string, args ...string) (code int, out, errOut string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "s.js"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	env := Env{Home: t.TempDir(), Cwd: dir, Environ: []string{"K=v", "LC_X=1"}, Stdin: strings.NewReader(stdin), Stdout: &o, Stderr: &e}
	code = RunFile(env, append([]string{"s.js"}, args...))
	return code, o.String(), e.String()
}

// runIn runs script src in dir with options before it.
func runIn(t *testing.T, home, dir, src string, stdin io.Reader, environ []string, opts ...string) (int, string, string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "s.js"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var o, e bytes.Buffer
	code := RunFile(Env{Home: home, Cwd: dir, Environ: environ, Stdin: stdin, Stdout: &o, Stderr: &e}, append(opts, "s.js"))
	return code, o.String(), e.String()
}

func TestRunFileCtxAndExitCodes(t *testing.T) {
	code, out, _ := runScript(t, `export async function main(ctx) {
  return { exitCode: 4, stdout: JSON.stringify([ctx.argv, ctx.cwd === "" , ctx.env.LC_X, await ctx.stdin()]) , stderr: "e"};
}`, "in", "a", "b")
	if code != 4 || out != `[["a","b"],false,"1","in"]` {
		t.Fatalf("%d %q", code, out)
	}
	if code, out, _ := runScript(t, `export function main() {}`, ""); code != ExitOK || out != "" {
		t.Errorf("returning nothing: %d %q", code, out)
	}
	if code, _, e := runScript(t, `export function main() { throw new Error("boom") }`, ""); code != ExitError || !strings.Contains(e, "boom") {
		t.Errorf("throw: %d %q", code, e)
	}
	if code, _, e := runScript(t, `export async function main() { throw new Error("late") }`, ""); code != ExitError || !strings.Contains(e, "late") {
		t.Errorf("reject: %d %q", code, e)
	}
	if code, _, e := runScript(t, `export function main() { return 5 }`, ""); code != ExitError || !strings.Contains(e, "not {exitCode") {
		t.Errorf("bad result: %d %q", code, e)
	}
	if code, _, e := runScript(t, `export function other() {}`, ""); code != ExitUsage || !strings.Contains(e, "does not export main") {
		t.Errorf("no main: %d %q", code, e)
	}
	if code, _, _ := runScript(t, `export function main(){}`, "", "--help"); code != ExitOK {
		t.Errorf("--help: %d", code)
	}
}

func TestRunPackage(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mudpackage.json", `{"format":1,"id":"dev/t/p","kind":"world","version":"1.0.0","title":"P",
	 "entries":[{"lang":"js","file":"main.js","priority":1}],
	 "cli":{"default":"dflt","commands":{"verb":{"export":"cliVerb","summary":"s"},"gone":{"export":"missing"}},"permissions":["fs:write"]}}`)
	write("main.js", `export function dflt(c){ return {stdout:"default "+c.argv.join(",")} }
export function cliVerb(c){ return {stdout:"verb "+c.argv.join(",")} }`)
	run := func(args ...string) (int, string, string) {
		var o, e bytes.Buffer
		return RunPackage(Env{Home: t.TempDir(), Cwd: dir, Stdout: &o, Stderr: &e}, args), o.String(), e.String()
	}
	if code, _, e := run(dir, "verb", "x"); code != ExitUsage || !strings.Contains(e, "--allow fs:write") {
		t.Errorf("a grant that is missing is named: %d %q", code, e)
	}
	if code, out, _ := run("--allow", "fs:write:./o", dir, "verb", "x", "y"); code != 0 || out != "verb x,y" {
		t.Errorf("verb: %d %q", code, out)
	}
	if code, out, _ := run("--allow", "fs:write:./o", dir, "other", "y"); code != 0 || out != "default other,y" {
		t.Errorf("default: %d %q", code, out)
	}
	if code, _, e := run("--allow", "fs:write:./o", dir, "gone"); code != ExitUsage || !strings.Contains(e, "does not export missing") {
		t.Errorf("unknown export: %d %q", code, e)
	}
	if code, out, _ := run(dir, "--help"); code != 0 || !strings.Contains(out, "verb") {
		t.Errorf("help: %d %q", code, out)
	}
	// a package without a cli block
	write("mudpackage.json", `{"format":1,"id":"dev/t/p","kind":"world","version":"1.0.0","title":"P","entries":[{"lang":"js","file":"main.js","priority":1}]}`)
	if code, _, e := run(dir); code != ExitUsage || !strings.Contains(e, "no \"cli\" block") {
		t.Errorf("no cli: %d %q", code, e)
	}
}

func TestExitCodeNormalizedAndOutputKept(t *testing.T) {
	code, out, e := runScript(t, `export function main() { return { exitCode: NaN, stdout: "kept" } }`, "")
	if code != ExitError || out != "kept" || !strings.Contains(e, "exitCode") {
		t.Errorf("NaN: %d %q %q", code, out, e)
	}
	if code, out, _ := runScript(t, `export function main() { return { exitCode: 256, stdout: "x" } }`, ""); code != 255 || out != "x" {
		t.Errorf("256: %d %q", code, out)
	}
	if code, _, e := runScript(t, `export function main() { return { exitCode: 1 + "x" } }`, ""); code != ExitError || strings.Contains(e, "1x") {
		t.Errorf("string: %d %q", code, e)
	}
}

func TestResultThatCannotBeJSONFinishes(t *testing.T) {
	done := make(chan int, 1)
	go func() {
		code, _, e := runScript(t, `export function main() { const a = {}; a.a = a; return a }`, "")
		if !strings.Contains(e, "JSON") {
			t.Errorf("%q", e)
		}
		done <- code
	}()
	select {
	case code := <-done:
		if code != ExitError {
			t.Errorf("exit %d", code)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("a result that cannot be JSON hung")
	}
	if code, _, _ := runScript(t, `export function main() { return { stdout: 1n } }`, ""); code != ExitError {
		t.Errorf("BigInt: %d", code)
	}
}

type spy struct {
	r    io.Reader
	read bool
}

func (s *spy) Read(p []byte) (int, error) { s.read = true; return s.r.Read(p) }

func TestStdinIsReadOnlyWhenAsked(t *testing.T) {
	in := &spy{r: strings.NewReader("x")}
	if code, _, _ := runIn(t, t.TempDir(), t.TempDir(), `export function main() { return {} }`, in, nil); code != 0 || in.read {
		t.Errorf("not asked for, yet read: %d %v", code, in.read)
	}
	in = &spy{r: strings.NewReader("x")}
	if _, out, _ := runIn(t, t.TempDir(), t.TempDir(), `export async function main(c) { return { stdout: await c.stdin() } }`, in, nil); out != "x" || !in.read {
		t.Errorf("asked for: %q %v", out, in.read)
	}
}

func TestLatin1BytesExact(t *testing.T) {
	src := `export async function main(c) { return { stdout: (await c.stdin()) + c.argv[0] } }`
	_, out, e := runIn(t, t.TempDir(), t.TempDir(), src, strings.NewReader("a\xe9\xff\x80"), nil, "--encoding", "latin1")
	if out != "a\xe9\xff\x80" && !strings.HasPrefix(out, "a\xe9\xff\x80") {
		t.Errorf("latin1: %q %q", out, e)
	}
	code, _, e := runIn(t, t.TempDir(), t.TempDir(), src, strings.NewReader("a\xe9"), nil)
	if code != ExitError || !strings.Contains(e, "UTF-8") {
		t.Errorf("utf8 default: %d %q", code, e)
	}
	code, _, e = runIn(t, t.TempDir(), t.TempDir(), `export function main() { return { stdout: "\u0100" } }`, nil, nil, "--encoding", "latin1")
	if code != ExitError || !strings.Contains(e, "U+0100") {
		t.Errorf("wide character: %d %q", code, e)
	}
}

func TestEnvironmentAllowList(t *testing.T) {
	src := `export function main(c) { return { stdout: Object.keys(c.env).sort().join(",") } }`
	environ := []string{"PATH=/p", "SECRET=1", "FOO=2", "LC_ALL=C"}
	if _, out, _ := runIn(t, t.TempDir(), t.TempDir(), src, nil, environ); out != "LC_ALL,PATH" {
		t.Errorf("default %q", out)
	}
	if _, out, _ := runIn(t, t.TempDir(), t.TempDir(), src, nil, environ, "--env", "FOO"); out != "FOO,LC_ALL,PATH" {
		t.Errorf("--env %q", out)
	}
}

func TestScriptsOfOneNameHaveOwnStorage(t *testing.T) {
	home := t.TempDir()
	set := `export async function main() { await wpmu.store.kv.set("k", "mine"); }`
	get := `export async function main() { return { stdout: String(await wpmu.store.kv.get("k")) } }`
	d1, d2 := t.TempDir(), t.TempDir()
	if code, _, e := runIn(t, home, d1, set, nil, nil); code != 0 {
		t.Fatal(e)
	}
	if _, out, _ := runIn(t, home, d2, get, nil, nil); out == "mine" {
		t.Error("two scripts called s.js share a store")
	}
	if _, out, _ := runIn(t, home, d1, get, nil, nil); out != "mine" {
		t.Errorf("the same script lost its store: %q", out)
	}
}

func TestOptionsBeforeFileAndHelp(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "s.js"), []byte(`export function main(c) { return { stdout: c.argv.join("|") } }`), 0o644)
	run := func(args ...string) (int, string) {
		var o bytes.Buffer
		return RunFile(Env{Home: t.TempDir(), Cwd: dir, Stdout: &o, Stderr: io.Discard}, args), o.String()
	}
	if code, out := run("--", "s.js", "a", "x"); code != 0 || out != "a|x" {
		t.Errorf("-- s.js: %d %q", code, out)
	}
	if code, out := run("--allow", "fs:read:.", "--help"); code != 0 || !strings.Contains(out, "usage") {
		t.Errorf("--help after --allow: %d %q", code, out)
	}
	if code, out := run("s.js", "--", "--help"); code != 0 || out != "--help" {
		t.Errorf("s.js -- --help: %d %q", code, out)
	}
}

func TestBareFsGrantAndFolderNames(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "mudpackage.json"), []byte(`{"format":1,"id":"dev/t/p","kind":"world","version":"1","title":"P",
	 "entries":[{"lang":"js","file":"main.js","priority":1}],"cli":{"default":"d","permissions":["fs:read"]}}`), 0o644)
	os.WriteFile(filepath.Join(dir, "main.js"), []byte(`export function d() { return {} }`), 0o644)
	var e bytes.Buffer
	env := Env{Home: t.TempDir(), Cwd: filepath.Dir(dir), Stdout: io.Discard, Stderr: &e}
	// a bare fs:read is not enough, and the message says how to name a folder
	if code := RunPackage(env, []string{dir}); code != ExitUsage || !strings.Contains(e.String(), "fs:read:<folder>") {
		t.Errorf("%d %q", code, e.String())
	}
	e.Reset()
	if code := RunPackage(env, []string{"--allow", "fs:read", dir}); code != ExitUsage || !strings.Contains(e.String(), "needs a folder") {
		t.Errorf("bare --allow: %d %q", code, e.String())
	}
	// a bare name is an id, never a folder; the message points at ./name
	e.Reset()
	env.Cwd = filepath.Dir(dir)
	if code := RunPackage(env, []string{filepath.Base(dir)}); code != ExitUsage || !strings.Contains(e.String(), "./"+filepath.Base(dir)) {
		t.Errorf("bare name: %d %q", code, e.String())
	}
}

func TestStageRefusesBigFolders(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i <= maxStageFiles; i++ {
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.js", i)), []byte("//"), 0o644)
	}
	if _, err := stageScript(filepath.Join(dir, "f0.js"), "js"); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Errorf("%v", err)
	}
}
