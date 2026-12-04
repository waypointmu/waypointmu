// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// pkglib.go: the library operations of ext.head pkg (docs/design/25 5.3, phase D). The rendering
// client decides (it shows the adoption notice and the client-level prompt and says so with
// Approved); the engine carries the request out. Roles are checked before a request reaches here
// (PkgRole, handlePkg).

import (
	"errors"
	"fmt"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
)

// globalOn activates a library entry client-wide; a package that may run client-wide but has not
// been approved for it needs approved (the display showed the client-level prompt, 25 7.2).
func globalOn(m *mpkg.Manager, id string, approved bool) error {
	e, ok := m.Library().Entry(id)
	if !ok {
		return fmt.Errorf("no package %q in the engine's library", id)
	}
	if (e.Kind == mpkg.KindMudlet || e.Kind == mpkg.KindWPK) && (e.Scope != mpkg.ScopeGlobal || e.GlobalApproved.IsZero()) {
		if !approved {
			return fmt.Errorf("running %s client-wide needs the client-level approval: ask the user, then send approved", e.ID)
		}
		if err := m.SetScope(e.ID, mpkg.ScopeGlobal, true); err != nil {
			return err
		}
	}
	return m.ActivateGlobal(e.ID)
}

// serveLibrary runs the library operations. world is "" for a request that names no session.
func (h *PkgHost) serveLibrary(c *PkgCall, m *mpkg.Manager, world string) {
	q := c.Req
	res := PkgRes{World: world}
	reply := func(msg string, err error) {
		res.Msg = msg
		if err != nil {
			res.Err = err.Error()
		}
		c.reply(res)
	}
	worldDone := func(msg string, err error) {
		reply(msg, err)
		h.Changed(world)
	}
	libDone := func(msg string, err error) {
		reply(msg, err)
		h.LibraryChanged()
		if world != "" {
			h.Changed(world)
		}
	}
	if q.Op != PkgLibrary && strings.TrimSpace(q.Name) == "" && q.Op != PkgGrants {
		reply("", errors.New(q.Op+": which package?"))
		return
	}
	switch q.Op {
	case PkgLibrary:
		res.Library = []PkgLibItem{}
		for _, it := range m.LibraryItems() {
			li := PkgLibItem{LibraryItem: it}
			if world != "" {
				li.Here, li.HereWhy = m.ActivationState(world, it.ID)
				li.Notice = m.AdoptionNotice(world, it.ID)
			}
			res.Library = append(res.Library, li)
		}
		c.reply(res)
	case PkgActivate:
		if q.Global {
			err := globalOn(m, q.Name, q.Approved)
			libDone(okMsg(err, "% "+q.Name+" is active client-wide on the engine."), err)
			return
		}
		m.Activate(world, q.Name, mpkg.ActivateOptions{Version: q.Version}, func(msg string, err error) {
			worldDone(msg, err)
			h.LibraryChanged() // where it is active changed
		})
	case PkgDeactivate:
		if q.Global {
			if _, ok := m.Activations().Get("", q.Name); !ok {
				reply("", fmt.Errorf("%s is not active client-wide", q.Name))
				return
			}
			err := m.DeactivateGlobal(q.Name)
			libDone(okMsg(err, "% "+q.Name+" is no longer active client-wide on the engine."), err)
			return
		}
		msg, err := m.Deactivate(world, q.Name)
		worldDone(msg, err)
	case PkgExclude:
		if q.Global {
			err := m.SetGlobalExcluded(q.Name, world, !q.Include)
			libDone(okMsg(err, fmt.Sprintf("%% %s's client-wide activation %s %s.", q.Name, map[bool]string{true: "includes", false: "excludes"}[q.Include], world)), err)
			return
		}
		reply("", errors.New("exclude: give global (a world leaves a package's auto-add rule with autoadd and exclude)"))
	case PkgOrder:
		if q.Pos < 1 {
			reply("", errors.New("order: pos is 1 or more"))
			return
		}
		err := m.Order(world, q.Name, q.Pos)
		worldDone(okMsg(err, fmt.Sprintf("%% %s is number %d in %s's order.", q.Name, q.Pos, world)), err)
	case PkgSuspend:
		libDone(m.Suspend(q.Name, "user"))
	case PkgResume:
		libDone(m.Resume(q.Name))
	case PkgNeeds:
		h.needs(c, m, world, &res, reply, libDone, worldDone)
	case PkgGrants:
		if q.Name == "" {
			var all []string
			for _, r := range m.List(world) {
				for _, g := range r.Grants {
					all = append(all, r.Name+" "+g)
				}
			}
			res.Grants = all
			if res.Grants == nil {
				res.Grants = []string{}
			}
			c.reply(res)
			return
		}
		g, err := m.GrantsOf(world, q.Name)
		res.Grants = g
		if res.Grants == nil {
			res.Grants = []string{}
		}
		reply("", err)
	case PkgRevoke:
		if q.Capability == "" {
			reply("", errors.New("revoke which capability?"))
			return
		}
		worldDone(m.Revoke(world, q.Name, q.Capability))
	case PkgSettings:
		reply("", mpkg.ErrNoSettings)
	case PkgScope:
		if q.Scope == "" {
			e, ok := m.Library().Entry(q.Name)
			if !ok {
				reply("", fmt.Errorf("no package %q in the engine's library", q.Name))
				return
			}
			res.Scope = e.Scope
			c.reply(res)
			return
		}
		err := m.SetScope(q.Name, q.Scope, q.Approved)
		if err == nil {
			res.Scope = q.Scope
		}
		libDone(okMsg(err, fmt.Sprintf("%% %s runs with %s scope.", q.Name, q.Scope)), err)
	case PkgAutoAdd:
		h.autoAdd(c, m, world, &res, reply, libDone)
	}
}

func okMsg(err error, msg string) string {
	if err != nil {
		return ""
	}
	return msg
}

func (h *PkgHost) needs(c *PkgCall, m *mpkg.Manager, world string, res *PkgRes, reply, libDone, worldDone func(string, error)) {
	q := c.Req
	e, ok := m.Library().Entry(q.Name)
	if !ok {
		reply("", fmt.Errorf("no package %q in the engine's library", q.Name))
		return
	}
	var rec *mpkg.Record
	if world != "" {
		if r, ok := m.Get(world, e.ID); ok {
			rec = &r
		}
	}
	write := len(q.Needs) > 0 || q.Reset
	if !write {
		res.Needs = e.Needs
		if !q.Global && rec != nil && len(rec.Needs) > 0 {
			res.Needs = rec.Needs
		}
		reply("", nil)
		return
	}
	var n []byte
	if !q.Reset {
		if _, err := mpkg.ParseNeeds(q.Needs); err != nil {
			reply("", fmt.Errorf("needs: %w", err))
			return
		}
		n = q.Needs
	}
	if q.Global {
		err := m.SetNeeds(e.ID, n)
		res.Needs = n
		libDone(okMsg(err, fmt.Sprintf("%% %s's needs in every world: %s.", e.ID, mpkg.NeedsText(n))), err)
		return
	}
	if rec == nil {
		reply("", fmt.Errorf("no package %q in %s", e.ID, world))
		return
	}
	err := m.SetWorldNeeds(world, e.ID, n)
	res.Needs = n
	worldDone(okMsg(err, fmt.Sprintf("%% %s's needs in %s: %s.", e.ID, world, mpkg.NeedsText(n))), err)
}

func (h *PkgHost) autoAdd(c *PkgCall, m *mpkg.Manager, world string, res *PkgRes, reply, libDone func(string, error)) {
	q := c.Req
	e, ok := m.Library().Entry(q.Name)
	if !ok {
		reply("", fmt.Errorf("no package %q in the engine's library", q.Name))
		return
	}
	switch {
	case q.Exclude != nil:
		if err := m.Library().SetAutoAddExcluded(e.ID, world, *q.Exclude); err != nil {
			reply("", err)
			return
		}
		msg := fmt.Sprintf("%% %s %s %s's auto-add rule.", world, map[bool]string{true: "is excluded from", false: "is included again in"}[*q.Exclude], e.ID)
		if !*q.Exclude {
			m.GameTypeSettled(world, m.GameType(world))
		}
		e2, _ := m.Library().Entry(e.ID)
		res.Rule = e2.AutoAdd
		libDone(msg, nil)
	case q.SetRule:
		if err := m.Library().SetAutoAdd(e.ID, q.Rule); err != nil {
			reply("", err)
			return
		}
		e2, _ := m.Library().Entry(e.ID)
		res.Rule = e2.AutoAdd
		msg := fmt.Sprintf("%% %s's auto-add rule: %s.", e.ID, mpkg.RuleText(e2.AutoAdd))
		if q.Rule.On() {
			var added []string
			for _, w := range m.WorldNames() {
				if n := m.GameTypeSettled(w, m.GameType(w)); len(n) > 0 {
					added = append(added, w)
				}
			}
			if len(added) > 0 {
				msg += " Added to " + strings.Join(added, ", ") + "."
			}
		}
		libDone(msg, nil)
	default:
		res.Rule = e.AutoAdd
		reply("", nil)
	}
}
