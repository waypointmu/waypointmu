// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.exec: running an external program, for the client's own client-level extensions only
// (docs/design/28-client-level-packages.md). It is the narrowest door there can be to
// "run a program on this computer":
//
//	wpmu.exec.allowed()                      -> string[]     the programs the player allowed
//	wpmu.exec.allow(path, why)               -> Promise<bool> ask the player to allow one program
//	wpmu.exec.run({path|program, args, stdin, timeoutMs})   (cwd is not honoured)
//	                         -> Promise<{exitCode (also code), stdout, stderr, timedOut, truncated}>
//
// wpmu.perm.request("exec:<path>", why) is wpmu.exec.allow; wpmu.perm.has("exec:<path>") tells.
//	wpmu.exec.remove(path)                                    take a program off the list
//
// Every call needs ALL of: the realm is an official client-level extension (the client's own,
// mpkg.Manager.Official, whose perm.Principal carries Official), its manifest declared "process"
// and the player or the client allowed it, and, for run, the program is on the player's list.
// Nothing else reaches a program: a user-installed extension, a world's package, a game's
// package all get a permission error.
//
// The list (ExecList; <data folder>/exec-allowed.json in the clients) holds absolute paths only.
// A path gets onto it when the player says yes in the client's own dialog (perm.Manager.Confirm,
// capability exec:<path>) the first time a package asks to add it; "once" lasts for this session
// only, "always" is written to the file. A program is run as itself: no shell, the arguments as
// given, a scrubbed environment (nothing of the client's, no secrets), an empty temporary folder
// as the working directory, a bounded run time and bounded output, and one log line (program,
// argument count, exit code, time; never the arguments or input, which may hold a password).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/hostexec"
	"github.com/waypointmu/waypointmu/perm"
)

// ExecList is the player's list of programs wpmu.exec may run (hostexec.List).
type ExecList = hostexec.List

// FileExecList is an ExecList kept in a JSON file in the data folder.
type FileExecList = hostexec.FileList

// NewFileExecList keeps the list in file.
func NewFileExecList(file string) *FileExecList { return hostexec.NewFileList(file) }

var execAPI = []APIEntry{
	{"exec.allowed", Sync, nil},
	{"exec.allow", Async, []string{"path", "why"}},
	{"exec.run", Async, []string{"spec"}},
	{"exec.remove", Sync, []string{"path"}},
}

var execSlots = make(chan struct{}, hostexec.MaxRunning)

// execGate is what every wpmu.exec call needs: official, client-level, "process" held, a list.
func (r *Realm) execGate() (ExecList, error) {
	if !r.clientLevel() || !r.owner.Official {
		return nil, fmt.Errorf("%w: wpmu.exec is only for the client's own client-level extensions", errPermission)
	}
	if err := r.check(perm.Process); err != nil {
		return nil, err
	}
	l := r.rt.rs.o.ExecList
	if l == nil {
		return nil, errors.New("running programs is not available in this client")
	}
	return l, nil
}

func (r *Realm) execAllow(a args, done func(any, error)) {
	l, err := r.execGate()
	if err != nil {
		done(nil, err)
		return
	}
	path := a.str(0)
	if err := hostexec.ValidPath(path); err != nil {
		done(nil, err)
		return
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		done(nil, fmt.Errorf("exec: %s is not a file", path))
		return
	}
	if l.Allowed(path) {
		done(true, nil)
		return
	}
	pm := r.rt.rs.o.Perm
	if pm == nil {
		done(false, nil) // nobody to ask: no
		return
	}
	why := a.str(1)
	if len(why) > 200 {
		why = why[:200]
	}
	pm.Confirm(r.screenPrincipal(), perm.Exec(path), why, func(ans perm.Answer) {
		if r.closed {
			done(nil, ErrClosed)
			return
		}
		switch ans {
		case perm.AllowOnce, perm.AllowAlways, perm.AllowEveryWorld:
			if err := l.Add(path, ans != perm.AllowOnce); err != nil {
				done(nil, err)
				return
			}
			r.rt.rs.logf("info", r.id, "exec: the player allowed %s", path)
			done(true, nil)
		default:
			done(false, nil)
		}
	})
}

func (r *Realm) execRun(a args, done func(any, error)) {
	l, err := r.execGate()
	if err != nil {
		done(nil, err)
		return
	}
	var spec struct {
		Program   string   `json:"program"`
		Path      string   `json:"path"` // the editor's name for it
		Args      []string `json:"args"`
		Stdin     string   `json:"stdin"`
		TimeoutMs float64  `json:"timeoutMs"`
	}
	if len(a) == 0 || json.Unmarshal(a[0], &spec) != nil {
		done(nil, errors.New("exec.run({program, args, stdin, timeoutMs})"))
		return
	}
	if spec.Program == "" {
		spec.Program = spec.Path
	}
	if err := hostexec.ValidPath(spec.Program); err != nil {
		done(nil, err)
		return
	}
	if !l.Allowed(spec.Program) {
		done(nil, fmt.Errorf("%w: %s is not a program the player allowed (wpmu.exec.allow)", errPermission, spec.Program))
		return
	}
	if len(spec.Args) > hostexec.MaxArgs || len(spec.Stdin) > hostexec.MaxStdin {
		done(nil, errors.New("exec: too many arguments or too much input"))
		return
	}
	for _, x := range spec.Args {
		if len(x) > hostexec.MaxArgBytes || strings.ContainsRune(x, 0) {
			done(nil, errors.New("exec: an argument is too long or has a NUL"))
			return
		}
	}
	timeout := hostexec.DefaultTimeout
	if spec.TimeoutMs > 0 {
		timeout = min(time.Duration(spec.TimeoutMs*float64(time.Millisecond)), hostexec.MaxTimeout)
	}
	if st, err := os.Stat(spec.Program); err != nil || !st.Mode().IsRegular() || runtime.GOOS != "windows" && st.Mode().Perm()&0o111 == 0 {
		done(nil, fmt.Errorf("exec: %s is not an executable file", spec.Program))
		return
	}
	select {
	case execSlots <- struct{}{}:
	default:
		done(nil, errors.New("exec: too many programs are running"))
		return
	}
	logf := r.rt.rs.logf
	id, prog, n := r.id, spec.Program, len(spec.Args)
	core.Async(r.rt.rs.o.Loop, r.rt.rs.o.Src, func(ctx context.Context) (map[string]any, error) {
		defer func() { <-execSlots }()
		return hostexec.Run(ctx, spec.Program, spec.Args, spec.Stdin, timeout)
	}, func(res map[string]any, err error) {
		took, _ := res["took"].(time.Duration)
		took = took.Round(time.Millisecond)
		if err != nil {
			logf("warn", id, "exec: %s (%d arguments) failed: %v", prog, n, err)
			done(nil, err)
			return
		}
		logf("info", id, "exec: %s (%d arguments) exited %v after %s", prog, n, res["code"], took)
		done(res, nil)
	})
}

func init() {
	API = append(API, execAPI...)
	syncFns["exec.allowed"] = func(r *Realm, _ args) (any, error) {
		l, err := r.execGate()
		if err != nil {
			return nil, err
		}
		return l.List(), nil
	}
	syncFns["exec.remove"] = func(r *Realm, a args) (any, error) {
		l, err := r.execGate()
		if err != nil {
			return nil, err
		}
		return nil, l.Remove(a.str(0))
	}
	asyncFns["exec.allow"] = (*Realm).execAllow
	asyncFns["exec.run"] = (*Realm).execRun
}
