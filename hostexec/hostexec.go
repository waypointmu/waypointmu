// SPDX-License-Identifier: GPL-3.0-or-later

// Package hostexec runs the external programs wpmu.exec lets the client's own extensions start
// (lang/js api_exec.go, docs/design/28): the player's list of allowed programs and the bounded,
// shell-free, environment-scrubbed run. It is not loop-owned: it blocks, so lang/js calls it from
// a worker.
package hostexec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Limits of wpmu.exec.
const (
	DefaultTimeout = 30 * time.Second
	MaxTimeout     = 120 * time.Second
	MaxOutput      = 1 << 20 // per stream; more is dropped and truncated is true
	MaxStdin       = 1 << 20
	MaxArgs        = 64
	MaxArgBytes    = 8 << 10
	MaxPath        = 1024
	MaxListed      = 64
	MaxRunning     = 2
)

// List is the player's list of programs a package may run (wpmu.exec). Calls may come from
// any goroutine.
type List interface {
	// Allowed reports whether path (absolute, cleaned) is on the list.
	Allowed(path string) bool
	List() []string
	// Add puts path on the list; remember writes it to disk, else it lasts for this session.
	Add(path string, remember bool) error
	Remove(path string) error
}

// FileList is an List kept in a JSON file in the data folder.
type FileList struct {
	File string

	mu      sync.Mutex
	loaded  bool
	saved   map[string]bool
	session map[string]bool
}

type execListFile struct {
	Programs []string `json:"programs"`
}

// NewFileList keeps the list in file.
func NewFileList(file string) *FileList { return &FileList{File: file} }

func (l *FileList) load() {
	if l.loaded {
		return
	}
	l.loaded = true
	l.saved, l.session = map[string]bool{}, map[string]bool{}
	b, err := os.ReadFile(l.File)
	if err != nil {
		return
	}
	var f execListFile
	if json.Unmarshal(b, &f) != nil {
		return // unreadable: nothing is allowed, and the next Add rewrites it
	}
	for _, p := range f.Programs {
		if ValidPath(p) == nil && filepath.Clean(p) == p {
			l.saved[p] = true
		}
	}
}

func (l *FileList) Allowed(path string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	return l.saved[path] || l.session[path]
}

func (l *FileList) List() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	out := []string{}
	for p := range l.saved {
		out = append(out, p)
	}
	for p := range l.session {
		if !l.saved[p] {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func (l *FileList) Add(path string, remember bool) error {
	if err := ValidPath(path); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	if len(l.saved)+len(l.session) >= MaxListed && !l.saved[path] && !l.session[path] {
		return errors.New("the list of programs is full")
	}
	if !remember {
		l.session[path] = true
		return nil
	}
	l.saved[path] = true
	return l.write()
}

func (l *FileList) Remove(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.load()
	delete(l.session, path)
	if !l.saved[path] {
		return nil
	}
	delete(l.saved, path)
	return l.write()
}

func (l *FileList) write() error {
	var f execListFile
	f.Programs = []string{}
	for p := range l.saved {
		f.Programs = append(f.Programs, p)
	}
	sort.Strings(f.Programs)
	b, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.File), 0o700); err != nil {
		return err
	}
	tmp := l.File + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.File)
}

// ValidPath refuses anything but a plain absolute path.
func ValidPath(p string) error {
	switch {
	case p == "" || len(p) > MaxPath:
		return errors.New("exec: a program path of 1 to 1024 characters expected")
	case strings.ContainsFunc(p, unicode.IsControl):
		return errors.New("exec: the path has control characters")
	case !filepath.IsAbs(p):
		return fmt.Errorf("exec: %q is not an absolute path", p)
	case filepath.Clean(p) != p:
		return fmt.Errorf("exec: %q is not a clean path (no .., no double slashes)", p)
	}
	if runtime.GOOS == "windows" {
		switch strings.ToLower(filepath.Ext(p)) {
		case ".bat", ".cmd":
			return errors.New("exec: batch files are run through a shell, which is never used")
		}
	}
	return nil
}

// Env is all a program is given: no variable of the client's, so no secret, token or
// credential reaches it.
func Env() []string {
	if runtime.GOOS == "windows" {
		env := []string{}
		for _, k := range []string{"SystemRoot", "windir", "PATHEXT"} {
			if v := os.Getenv(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
		return append(env, "PATH="+os.Getenv("SystemRoot")+`\System32`)
	}
	return []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "LC_ALL=C.UTF-8"}
}

// capped keeps the first max bytes written to it and counts the rest as truncation.
type capped struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room < len(p) {
		c.truncated = true
		if room > 0 {
			c.buf.Write(p[:room])
		}
		return len(p), nil // keep reading so the program is not blocked on a full pipe
	}
	return c.buf.Write(p)
}

// Run runs one program as itself and reports how it ended. An exit status is a result,
// not an error; not starting is an error.
func Run(parent context.Context, program string, args []string, stdin string, timeout time.Duration) (map[string]any, error) {
	start := time.Now()
	dir, err := os.MkdirTemp("", "wpmu-exec-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	cmd.Env = Env()
	cmd.Stdin = strings.NewReader(stdin)
	out, errOut := &capped{max: MaxOutput}, &capped{max: MaxOutput}
	cmd.Stdout, cmd.Stderr = out, errOut
	cmd.WaitDelay = 2 * time.Second // a program that closed its pipes late, or a child holding them
	isolate(cmd)
	err = cmd.Run()
	res := map[string]any{"code": 0, "exitCode": 0, "stdout": out.buf.String(), "stderr": errOut.buf.String(),
		"timedOut": false, "truncated": out.truncated || errOut.truncated, "took": time.Since(start)}
	var ee *exec.ExitError
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		res["timedOut"], res["code"], res["exitCode"] = true, -1, -1
	case errors.As(err, &ee):
		res["code"], res["exitCode"] = ee.ExitCode(), ee.ExitCode()
	case errors.Is(err, io.ErrClosedPipe), err == nil:
	case err != nil && ctx.Err() == nil:
		return nil, fmt.Errorf("exec: %v", err)
	default:
		return nil, ctx.Err()
	}
	return res, nil
}
