// SPDX-License-Identifier: GPL-3.0-or-later

package clirun

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/headless"
	"github.com/waypointmu/waypointmu/vfs"
)

// Timeout is how long a shell entry point may run.
const Timeout = 30 * time.Minute

// Env is what a shell run is given.
type Env struct {
	Home     string    // the data folder (~/.wpmu): installed packages are read from it, storage kept in it
	Cwd      string    // "" is the process's
	Environ  []string  // "K=V"; nil is os.Environ
	Stdin    io.Reader // nil: no input
	StdinTTY bool      // a terminal is not read: ctx.stdin() is ""
	Stdout   io.Writer
	Stderr   io.Writer
}

// Options are the options in front of the file or package.
type Options struct {
	Allow    []string // --allow <permission>
	EnvNames []string // --env <NAME>: variables passed on besides the usual ones
	Latin1   bool     // --encoding latin1: bytes are exact, each as U+0000 to U+00FF
	Help     bool     // --help or -h
}

// ParseOptions reads the options that come before the file or package, up to the first thing that
// is not one. A "--" ends them (and is dropped), so that a file named like an option can follow.
func ParseOptions(args []string) (o Options, rest []string, err error) {
	for len(args) > 0 {
		a := args[0]
		name, val, has := strings.Cut(a, "=")
		take := func() (string, error) {
			if has {
				args = args[1:]
				return val, nil
			}
			if len(args) < 2 {
				return "", fmt.Errorf("%s needs a value", name)
			}
			v := args[1]
			args = args[2:]
			return v, nil
		}
		switch {
		case a == "--":
			return o, args[1:], nil
		case a == "--help" || a == "-h":
			o.Help = true
			args = args[1:]
		case name == "--allow":
			v, err := take()
			if err != nil {
				return o, nil, err
			}
			if err := ValidPermission(v); err != nil {
				return o, nil, fmt.Errorf("--allow: %w", err)
			}
			o.Allow = append(o.Allow, v)
		case name == "--env":
			v, err := take()
			if err != nil {
				return o, nil, err
			}
			if v == "" || strings.ContainsAny(v, "= \t") {
				return o, nil, fmt.Errorf("--env: %q is not a variable name", v)
			}
			o.EnvNames = append(o.EnvNames, v)
		case name == "--encoding":
			v, err := take()
			if err != nil {
				return o, nil, err
			}
			switch strings.ToLower(v) {
			case "latin1", "latin-1", "iso-8859-1":
				o.Latin1 = true
			case "utf8", "utf-8":
				o.Latin1 = false
			default:
				return o, nil, fmt.Errorf("--encoding: %q is not utf8 or latin1", v)
			}
		default:
			return o, args, nil
		}
	}
	return o, args, nil
}

// Allows splits the leading --allow options from the rest of the command line (ParseOptions
// without the other options).
func Allows(args []string) (allow, rest []string, err error) {
	o, rest, err := ParseOptions(args)
	return o.Allow, rest, err
}

// FilesRoot works out the one real folder wpmu.fs reaches from the shell grants: fs:read:<dir> and
// fs:write:<dir> (a folder relative to cwd). ok is false when there is no fs grant. A grant without
// a folder, or two different folders, is an error: a run has one folder and it is named.
func FilesRoot(cwd string, granted []string) (root string, write, ok bool, err error) {
	for _, g := range granted {
		var dir string
		switch {
		case g == "fs:read" || g == "fs:write":
			return "", false, false, fmt.Errorf("%s needs a folder: --allow %s:<folder> (\".\" is the current folder)", g, g)
		case strings.HasPrefix(g, "fs:read:"):
			dir = strings.TrimPrefix(g, "fs:read:")
		case strings.HasPrefix(g, "fs:write:"):
			dir = strings.TrimPrefix(g, "fs:write:")
		default:
			continue
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, dir)
		}
		dir = filepath.Clean(dir)
		if ok && dir != root {
			return "", false, false, fmt.Errorf("fs grants name two folders (%s and %s): a run has one", root, dir)
		}
		root, ok = dir, true
		write = write || strings.HasPrefix(g, "fs:write")
	}
	return root, write, ok, nil
}

// usualEnv are the variables a script sees without asking (--env NAME adds more).
var usualEnv = []string{"PATH", "HOME", "LANG", "TERM", "TMPDIR", "PWD", "USER", "USERPROFILE", "USERNAME", "TEMP", "TMP"}

// FilterEnviron keeps PATH, HOME, LANG, LC_*, TERM, TMPDIR, PWD, USER (and the Windows
// equivalents) and the names asked for.
func FilterEnviron(kv, extra []string) map[string]string {
	m := map[string]string{}
	for _, s := range kv {
		k, v, ok := strings.Cut(s, "=")
		if ok && k != "" && (slices.Contains(usualEnv, k) || strings.HasPrefix(k, "LC_") || slices.Contains(extra, k)) {
			m[k] = v
		}
	}
	return m
}

// toScript turns bytes (an argument, a variable, standard input) into the text a script sees: as
// UTF-8, which must be valid, or with latin1 byte for byte.
func toScript(s string, latin1 bool) (string, error) {
	if latin1 {
		r := make([]rune, len(s))
		for i := 0; i < len(s); i++ {
			r[i] = rune(s[i])
		}
		return string(r), nil
	}
	if !utf8.ValidString(s) {
		return "", errors.New("it is not valid UTF-8 (--encoding latin1 passes bytes unchanged)")
	}
	return s, nil
}

// fromScript is the reverse for what the script wrote.
func fromScript(s string, latin1 bool) ([]byte, error) {
	if !latin1 {
		return []byte(s), nil
	}
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xFF {
			return nil, fmt.Errorf("the output has the character U+%04X, which --encoding latin1 cannot write as one byte", r)
		}
		b = append(b, byte(r))
	}
	return b, nil
}

// settings are what a run is started with.
type settings struct {
	e       Env
	o       Options
	spec    headless.Spec
	granted []string // --allow and what the manifest names: where the files are
	argv    []string
	export  string
	defRead bool // a script with no fs grant reads the current folder
}

func (e *Env) fill() {
	if e.Cwd == "" {
		e.Cwd, _ = os.Getwd()
	}
	if e.Environ == nil {
		e.Environ = os.Environ()
	}
	if e.Stdout == nil {
		e.Stdout = io.Discard
	}
	if e.Stderr == nil {
		e.Stderr = io.Discard
	}
}

func (e Env) fail(code int, format string, a ...any) int {
	fmt.Fprintf(e.Stderr, "wpmu: "+format+"\n", a...)
	return code
}

// execute loads the package or script and runs its export; the exit code is the process's.
func (s settings) execute() int {
	e := s.e
	storage := filepath.Join(e.Home, "cli-data")
	root, write, hasFS, err := FilesRoot(e.Cwd, s.granted)
	if err != nil {
		return e.fail(ExitUsage, "%v", err)
	}
	if !hasFS && s.defRead {
		root, hasFS = e.Cwd, true
	}
	opts := headless.Options{
		Emit:        gui.EmitFunc(func(string, any) {}),
		World:       "cli",
		DataDir:     e.Home,
		StorageDir:  storage,
		StorageBusy: time.Minute,
		Limits: func(string) core.ScriptLimits {
			d := core.Duration(Timeout)
			return core.ScriptLimits{Deadline: d, SoftDeadline: d, LoadDeadline: d, AliasDeadline: d, LuaMaxInstructions: 1 << 50}
		},
		Report: func(r headless.Report) {
			switch r.Kind {
			case headless.ReportLog, headless.ReportEcho:
				fmt.Fprintln(e.Stderr, r.Text)
			case headless.ReportSend, headless.ReportGMCP:
				fmt.Fprintf(e.Stderr, "wpmu: %s tried to send to a game, which a shell run has none of: %s\n", r.Package, r.Text)
			}
		},
	}
	if err := os.MkdirAll(storage, 0o700); err != nil {
		return e.fail(ExitError, "%v", err)
	}
	if hasFS {
		if write {
			_ = os.MkdirAll(root, 0o755)
		}
		d, err := vfs.NewDir(root, vfs.Options{ReadOnly: !write, MaxRead: 256 << 20, MaxFile: 256 << 20})
		if err != nil {
			return e.fail(ExitUsage, "the folder %s cannot be opened: %v", root, err)
		}
		opts.Files = d
	}
	// what the script is given, bytes in the encoding asked for
	in := headless.CLIInput{Argv: []string{}, Env: map[string]string{}}
	if in.Cwd, err = toScript(e.Cwd, s.o.Latin1); err != nil {
		return e.fail(ExitUsage, "the current folder: %v", err)
	}
	for _, a := range s.argv {
		t, err := toScript(a, s.o.Latin1)
		if err != nil {
			return e.fail(ExitUsage, "the argument %q: %v", a, err)
		}
		in.Argv = append(in.Argv, t)
	}
	for k, v := range FilterEnviron(e.Environ, s.o.EnvNames) {
		if t, err := toScript(v, s.o.Latin1); err == nil { // a variable that is not text is left out
			in.Env[k] = t
		}
	}
	in.Stdin = func() (string, error) {
		if e.Stdin == nil || e.StdinTTY {
			return "", nil
		}
		b, err := io.ReadAll(e.Stdin)
		if err != nil {
			return "", err
		}
		t, err := toScript(string(b), s.o.Latin1)
		if err != nil {
			return "", fmt.Errorf("standard input: %w", err)
		}
		return t, nil
	}
	h, err := headless.New(opts)
	if err != nil {
		return e.fail(ExitError, "%v", err)
	}
	defer h.Close()
	if _, err := h.Load(s.spec); err != nil {
		return e.fail(ExitUsage, "%v", err)
	}
	res, err := h.RunCLI(s.export, in, Timeout)
	var bad *headless.ResultError
	switch {
	case errors.Is(err, headless.ErrNoCLIExport):
		return e.fail(ExitUsage, "%s does not export %s", s.packageName(), s.export)
	case err != nil && !errors.As(err, &bad):
		return e.fail(ExitError, "%v", err)
	}
	// the output is written even when the exit code was not usable
	out, oerr := fromScript(res.Stdout, s.o.Latin1)
	errb, eerr := fromScript(res.Stderr, s.o.Latin1)
	if oerr == nil {
		e.Stdout.Write(out)
	}
	if eerr == nil {
		e.Stderr.Write(errb)
	}
	if bad != nil {
		return e.fail(ExitError, "%v", bad)
	}
	if err := errors.Join(oerr, eerr); err != nil {
		return e.fail(ExitError, "%v", err)
	}
	return res.ExitCode
}

// watchSignals makes SIGINT and SIGTERM end the run the way a shell expects (130, 143) after
// cleanup. stop undoes it.
func watchSignals(cleanup func(), exit func(int)) (stop func()) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-c:
			if cleanup != nil {
				cleanup()
			}
			if sig == os.Interrupt {
				exit(130)
			} else {
				exit(143)
			}
		case <-done:
		}
	}()
	return func() { signal.Stop(c); close(done) }
}

// RunUsage is the text of `wpmu --run --help`.
const RunUsage = `usage: wpmu --run [options] [--] <file> [args...]
  Runs the script <file> (.js or .lua) without the client and exits. Its exported function main
  receives {argv, cwd, env, stdin()} and returns {exitCode, stdout, stderr}; every argument after
  <file> is argv. Options go before <file>:
    --allow <perm>     a permission, repeatable: fs:read:<folder>, fs:write:<folder>. A script has
                       no manifest: it may read the current folder and nothing else without these.
    --env <NAME>       also pass the variable NAME (PATH, HOME, LANG, LC_*, TERM, TMPDIR, PWD, USER
                       are passed without asking), repeatable
    --encoding latin1  stdin, stdout, stderr, arguments and variables as bytes, one per character
                       U+0000 to U+00FF, in both directions (default utf8, which must be valid)
  "<file> --help" says what the script is; "<file> -- --help" gives --help to the script.
  Exit codes: 0 ok, 1 the script failed, 2 usage or setup.`

// PkgUsage is the text of `wpmu --pkg --help`.
const PkgUsage = `usage: wpmu --pkg [options] [--] <package> [command | --] [args...]
  Runs a package's shell entry point without the client and exits. <package> is the id of an
  installed package, or a folder written as an absolute path or starting with ./ or ../ (a bare
  name is always an id). If the first argument is a command the package declares in the "cli"
  block of its manifest it runs with the rest; else the package's default runs with all of them;
  "--" first runs the default with the rest even if that starts with a command name.
  "wpmu --pkg <package> --help" lists the commands. Options (before <package>) are --allow <perm>
  (a permission the package asks for and the player has not allowed: fs:read:<folder>,
  fs:write:<folder>), --env <NAME>, --encoding latin1: see wpmu --run --help.
  Exit codes: 0 ok, 1 failed, 2 usage or setup.`

// RunFile is `wpmu --run`: args are what follows --run.
func RunFile(e Env, args []string) int {
	e.fill()
	o, rest, err := ParseOptions(args)
	if err != nil {
		return e.fail(ExitUsage, "%v", err)
	}
	if o.Help && len(rest) == 0 {
		fmt.Fprintln(e.Stdout, RunUsage)
		return ExitOK
	}
	if len(rest) == 0 {
		fmt.Fprintln(e.Stderr, RunUsage)
		return ExitUsage
	}
	file, argv := rest[0], rest[1:]
	if !filepath.IsAbs(file) {
		file = filepath.Join(e.Cwd, file)
	}
	st, err := os.Stat(file)
	if err != nil || st.IsDir() {
		return e.fail(ExitUsage, "%s is not a file", rest[0])
	}
	var lang string
	switch ext := strings.ToLower(filepath.Ext(file)); ext {
	case ".js", ".mjs":
		lang = "js"
	case ".lua":
		lang = "lua"
	case ".tf", ".tfrc":
		return e.fail(ExitUsage, "%s: TinyFugue scripts have no entry point to run from the shell yet (use wpmu -f<file>)", rest[0])
	default:
		return e.fail(ExitUsage, "%s: cannot tell the language from %q (.js, .lua)", rest[0], ext)
	}
	if o.Help || len(argv) > 0 && argv[0] == "--help" {
		fmt.Fprintf(e.Stdout, "%s: a %s script with the entry point main (argv, cwd, env, stdin() -> {exitCode, stdout, stderr})\n", rest[0], lang)
		return ExitOK
	}
	if len(argv) > 0 && argv[0] == "--" {
		argv = argv[1:]
	}
	base := filepath.Base(file)
	stage, err := stageScript(file, lang)
	if err != nil {
		return e.fail(ExitError, "%v", err)
	}
	cleanup := func() { os.RemoveAll(stage) }
	defer cleanup()
	defer watchSignals(cleanup, os.Exit)()
	// storage is the script's own: by where it is, not by what it is called
	sum := sha256.Sum256([]byte(file))
	m := &gmcpkg.Manifest{Format: 1, ID: "run/" + hex.EncodeToString(sum[:6]) + "-" + strings.TrimSuffix(base, filepath.Ext(base)),
		Kind: "script", Version: "0.0.0", Title: base, Entries: []gmcpkg.Entry{{Lang: lang, File: base}}}
	granted := slices.Clone(o.Allow)
	if granted == nil {
		granted = []string{}
	}
	return settings{e: e, o: o, spec: headless.Spec{Dir: stage, Manifest: m, Lang: lang, Allow: granted}, granted: granted,
		argv: argv, export: "main", defRead: true}.execute()
}

// isFolderPath says an argument names a folder rather than an installed package: an absolute path,
// "." or "..", or one that starts with ./ or ../ (or the backslash forms).
func isFolderPath(a string) bool {
	return filepath.IsAbs(a) || a == "." || a == ".." || strings.HasPrefix(a, "./") || strings.HasPrefix(a, "../") ||
		strings.HasPrefix(a, `.\`) || strings.HasPrefix(a, `..\`)
}

// RunPackage is `wpmu --pkg`: args are what follows --pkg.
func RunPackage(e Env, args []string) int {
	e.fill()
	o, rest, err := ParseOptions(args)
	if err != nil {
		return e.fail(ExitUsage, "%v", err)
	}
	if len(rest) == 0 {
		if o.Help {
			fmt.Fprintln(e.Stdout, PkgUsage)
			return ExitOK
		}
		fmt.Fprintln(e.Stderr, PkgUsage)
		return ExitUsage
	}
	name, after := rest[0], rest[1:]
	if o.Help {
		after = []string{"--help"}
	}
	var spec headless.Spec
	var manifestDir string
	var remembered []string
	if isFolderPath(name) {
		dir := name
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(e.Cwd, dir)
		}
		if _, err := os.Stat(filepath.Join(dir, headless.ManifestName)); err != nil {
			return e.fail(ExitUsage, "%s has no %s", name, headless.ManifestName)
		}
		spec.Dir, manifestDir = dir, dir
	} else {
		// an installed package: a throwaway host reads where it is and what it was allowed
		h, herr := headless.New(headless.Options{Emit: gui.EmitFunc(func(string, any) {}), World: "cli", DataDir: e.Home})
		if herr != nil {
			return e.fail(ExitError, "%v", herr)
		}
		d, r, ierr := h.Installed(name)
		h.Close()
		if ierr != nil {
			hint := ""
			if _, err := os.Stat(filepath.Join(e.Cwd, name, headless.ManifestName)); err == nil {
				hint = "; to run the folder " + name + ", write ./" + name
			}
			return e.fail(ExitUsage, "%s is not an installed package (%v)%s", name, ierr, hint)
		}
		spec.ID, manifestDir, remembered = name, d, r
	}
	raw, err := os.ReadFile(filepath.Join(manifestDir, headless.ManifestName))
	if err != nil {
		return e.fail(ExitUsage, "%s: %v", name, err)
	}
	cli, err := ParseManifest(raw)
	if err != nil {
		return e.fail(ExitUsage, "%s: %v", name, err)
	}
	if cli == nil {
		return e.fail(ExitUsage, "%s has no \"cli\" block in its manifest: it has no shell entry points", name)
	}
	export, argv, help, err := cli.Resolve(name, after)
	switch {
	case help:
		fmt.Fprintf(e.Stdout, "wpmu --pkg %s\n%s\n", name, cli.Describe())
		return ExitOK
	case err != nil:
		fmt.Fprintln(e.Stderr, strings.Replace(err.Error(), ErrUsage.Error()+": ", "", 1))
		return ExitUsage
	}
	// what the client remembered about files means the package's own storage there, not the
	// player's folders: only --allow names a folder
	var keep []string
	for _, r := range remembered {
		if !strings.HasPrefix(r, "fs:") {
			keep = append(keep, r)
		}
	}
	granted := slices.Concat(keep, o.Allow)
	if missing := Missing(cli.Permissions, granted); len(missing) > 0 {
		var b strings.Builder
		for _, m := range missing {
			if m == "fs:read" || m == "fs:write" {
				m += ":<folder>"
			}
			b.WriteString(" --allow " + m)
		}
		return e.fail(ExitUsage, "%s needs permission not yet allowed; run again with:%s", name, b.String())
	}
	if granted == nil {
		granted = []string{}
	}
	spec.Allow = granted
	// the folders the files are in: --allow, and folders the manifest names
	files := slices.Clone(o.Allow)
	for _, p := range cli.Permissions {
		if strings.HasPrefix(p, "fs:read:") || strings.HasPrefix(p, "fs:write:") {
			files = append(files, p)
		}
	}
	defer watchSignals(nil, os.Exit)()
	return settings{e: e, o: o, spec: spec, granted: files, argv: argv, export: export}.execute()
}

// Limits of what a script's folder may hold to be staged.
const (
	maxStageFiles = 256
	maxStageBytes = 16 << 20
)

// stageScript copies the script and the files of its language beside it (what it may import) into a
// folder of their own: a package is read as a whole folder, and a script's folder is the player's.
// A folder with more than maxStageFiles such files or maxStageBytes of them is refused, as the
// script would be copied anew on every run. Imports from sub-folders are not available.
func stageScript(file, lang string) (string, error) {
	dir := filepath.Dir(file)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var names []string
	var total int64
	for _, en := range ents {
		ext := strings.ToLower(filepath.Ext(en.Name()))
		if en.IsDir() || !(lang == "js" && (ext == ".js" || ext == ".mjs") || lang == "lua" && ext == ".lua") {
			continue
		}
		if info, err := en.Info(); err == nil {
			total += info.Size()
		}
		names = append(names, en.Name())
	}
	if len(names) > maxStageFiles || total > maxStageBytes {
		return "", fmt.Errorf("%s holds %d script files (%d bytes), too many to copy for each run (at most %d files, %d bytes): put the script in a folder of its own, or make it a package and use --pkg",
			dir, len(names), total, maxStageFiles, maxStageBytes)
	}
	stage, err := os.MkdirTemp("", "wpmu-run-")
	if err != nil {
		return "", err
	}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err == nil {
			err = os.WriteFile(filepath.Join(stage, n), b, 0o600)
		}
		if err != nil && n == filepath.Base(file) {
			os.RemoveAll(stage)
			return "", err
		}
	}
	return stage, nil
}

func (s settings) packageName() string {
	if s.spec.ID != "" {
		return s.spec.ID
	}
	if s.spec.Manifest != nil {
		return s.spec.Manifest.Title
	}
	return s.spec.Dir
}
