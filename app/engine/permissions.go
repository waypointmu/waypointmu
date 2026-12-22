// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// ---- the permission prompt (06: named, scoped, remembered, revocable) ----

// PermQuestion is the window's permission prompt (frontend contract: PermQuestion).
type PermQuestion struct {
	ID      int    `json:"id"`
	World   string `json:"world"`
	Subject string `json:"subject"` // the package or extension id
	Kind    string `json:"kind"`    // "package" or "extension"
	Signer  string `json:"signer"`  // its signer key or hash, "" = unsigned
	Cap     string `json:"cap"`
	Why     string `json:"why"`
	// Wording is what the capability lets it do, in words (perm.Wording).
	Wording string `json:"wording"`
	// EveryWorld offers "Allow in every world" (perm.AllowEveryWorld, 25 3.5 D4): a package the
	// player installed that is active in more than one world.
	EveryWorld bool `json:"everyWorld,omitempty"`
	// Warning is the plain-words warning for a package that is not the client's own asking to
	// affect something that is not its own (a shell slot, the text area, another namespace's
	// window; perm.Warning); WarnLevel is 1 for a named target and 2 for the blank, any-target form.
	Warning   string `json:"warning,omitempty"`
	WarnLevel int    `json:"warnLevel,omitempty"`
}

type permAsks struct {
	// mu guards the maps: AnswerPermission and PendingPermissions answer the window without the loop, so a loop held by
	// something else (an extension starting, a slow grant file) never keeps the player from answering.
	mu      sync.Mutex
	next    int
	pending map[int]func(perm.Answer)
	asked   map[int]PermQuestion
}

// waiting is how many questions wait for the window.
func (pa *permAsks) waiting() int {
	pa.mu.Lock()
	defer pa.mu.Unlock()
	return len(pa.asked)
}

// jsAsker answers permission questions from JavaScript with a prompt in the window: Allow once,
// Always allow in this world, or Deny (remembered for this session so a package cannot nag).
type jsAsker struct{ e *Engine }

func (a jsAsker) Ask(q perm.Question, answer func(perm.Answer)) { a.e.askPerm(q, answer) }

func (e *Engine) askPerm(q perm.Question, answer func(perm.Answer)) {
	pa := &e.asks
	pa.mu.Lock()
	defer pa.mu.Unlock()
	if pa.pending == nil {
		pa.pending, pa.asked = map[int]func(perm.Answer){}, map[int]PermQuestion{}
	}
	pa.next++
	kind := "package"
	if q.Principal.Kind == perm.Extension {
		kind = "extension"
	}
	pq := PermQuestion{ID: pa.next, World: q.Principal.World, Subject: q.Principal.ID, Kind: kind, Signer: q.Principal.Hash, Cap: string(q.Cap), Why: q.Why,
		Wording: perm.Wording(q.Cap), EveryWorld: q.Principal.Kind == perm.WorldPkg && !q.Principal.Pushed && e.activeWorlds(q.Principal.ID) > 1}
	if lvl, w := perm.Warning(q.Principal, q.Cap); lvl != perm.WarnNone {
		pq.Warning, pq.WarnLevel = w, int(lvl)
	}
	if q.Cap == perm.SessionCapture {
		pq.Wording = captureWhy // it sends commands, quietly: say so (capture.go)
	}
	o := e.org // what the answer does reports where the asking command was typed
	pa.pending[pq.ID], pa.asked[pq.ID] = func(a perm.Answer) {
		old := e.org
		e.org = o
		defer func() { e.org = old }()
		answer(a)
	}, pq
	e.worldNote(pq.World, fmt.Sprintf("%% %s asks for %s (%s): answer in the window.", pq.Subject, pq.Cap, pq.Why))
	e.emitOnce(pq.World, "perm-ask", pq)
}

// activeWorlds is how many worlds a package is active in. On the loop.
func (e *Engine) activeWorlds(id string) int {
	pm, n := e.pkgManager(), 0
	for _, w := range e.knownWorlds(nil) {
		for _, r := range pm.List(w) {
			if strings.EqualFold(r.Name, id) {
				n++
				break
			}
		}
	}
	return n
}

// PendingPermissions lists the questions not answered yet (a window that reloads asks again).
func (e *Engine) PendingPermissions() []PermQuestion {
	e.asks.mu.Lock()
	out := make([]PermQuestion, 0, len(e.asks.asked))
	for _, q := range e.asks.asked {
		out = append(out, q)
	}
	e.asks.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// AnswerPermission answers a prompt: "once", "always", "everyworld" (remembered for every world
// where the package is active) or "deny". It takes the question off the list at once and returns;
// the answer itself (the grant, the file, what the asker does next) runs on the loop afterwards, so
// a loop that is busy never leaves the window waiting on its own prompt.
func (e *Engine) AnswerPermission(id int, answer string) error {
	var a perm.Answer
	switch answer {
	case "once":
		a = perm.AllowOnce
	case "always":
		a = perm.AllowAlways
	case "everyworld":
		a = perm.AllowEveryWorld
	case "deny":
		a = perm.DenyAnswer
	default:
		return fmt.Errorf("permission answer %q: want once, always, everyworld or deny", answer)
	}
	e.asks.mu.Lock()
	f, ok := e.asks.pending[id]
	delete(e.asks.pending, id)
	delete(e.asks.asked, id)
	e.asks.mu.Unlock()
	if !ok {
		return errors.New("that permission question was already answered")
	}
	run := func() {
		f(a)
		if a == perm.AllowAlways || a == perm.AllowEveryWorld {
			e.saveGrants()
		}
		e.emitOnce("", "perm-answered", map[string]any{"id": id})
	}
	if e.running.Load() {
		e.post(run)
	} else {
		run()
	}
	return nil
}

// GrantInfo is one remembered grant (Preferences > Security).
type GrantInfo struct {
	World   string `json:"world"`
	Subject string `json:"subject"`
	Signer  string `json:"signer"`
	Cap     string `json:"cap"`
	Since   string `json:"since"`
}

// Grants lists the remembered grants.
func (e *Engine) Grants() []GrantInfo {
	out := []GrantInfo{}
	_ = e.Do(func() {
		for _, g := range append(e.scr().pm.Remembered(), e.pkgManager().StdGrants()...) {
			out = append(out, GrantInfo{World: g.World, Subject: g.Subject, Signer: g.Key, Cap: string(g.Cap), Since: g.Since.Format("2006-01-02")})
		}
	})
	return out
}

// RevokeGrant removes a remembered grant; the package's next call needing it asks again.
func (e *Engine) RevokeGrant(g GrantInfo) error {
	var err error
	_ = e.Do(func() {
		if mpkg.IsStdID(g.Subject) {
			err = e.pkgManager().ForgetGrant(g.World, g.Subject, perm.Capability(g.Cap))
			return
		}
		p := perm.Principal{Kind: perm.WorldPkg, ID: g.Subject, World: g.World, Hash: g.Signer}
		if err = e.scr().pm.Revoke(p, perm.Capability(g.Cap)); err == nil {
			e.saveGrants()
		}
	})
	return err
}

func (e *Engine) loadGrants() []perm.Grant {
	if e.o.PermFile == "" {
		return nil
	}
	f, err := os.Open(e.o.PermFile)
	if err != nil {
		return nil
	}
	defer f.Close()
	gs, err := perm.ReadJSON(f)
	if err != nil {
		e.echo("% " + e.o.PermFile + ": " + err.Error())
		return nil
	}
	return gs
}

func (e *Engine) saveGrants() {
	if e.o.PermFile == "" || e.sc == nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(e.o.PermFile), 0o700); err != nil {
		e.echo("% permissions: " + err.Error())
		return
	}
	tmp := e.o.PermFile + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err == nil {
		err = perm.WriteJSON(f, e.sc.pm.Remembered())
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err == nil {
		err = os.Rename(tmp, e.o.PermFile)
	}
	if err != nil {
		_ = os.Remove(tmp)
		e.echo("% permissions: " + err.Error())
	}
}
