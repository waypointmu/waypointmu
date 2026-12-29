// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head/control"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// ctlBackend is the relay engine's side of control in the tests.
type ctlBackend struct {
	mu  sync.Mutex
	ctl map[string]string
}

func (b *ctlBackend) Controller(s string) string { b.mu.Lock(); defer b.mu.Unlock(); return b.ctl[s] }
func (b *ctlBackend) set(s, to string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctl == nil {
		b.ctl = map[string]string{}
	}
	b.ctl[s] = to
	return nil
}
func (b *ctlBackend) Request(s string, h control.Head, _ control.Reason) error { return b.set(s, h.ID) }
func (b *ctlBackend) Take(s string, h control.Head, _ control.Reason) error    { return b.set(s, h.ID) }
func (b *ctlBackend) Release(s string, _ control.Head, _ control.Reason) error { return b.set(s, "") }

// device is one paired window.
type device struct {
	s  *Service
	w  *window
	id string // the window's id of session s1
}

// ctlRig is a relay with the control lock and one session, paired by two windows (two devices of one player).
func ctlRig(t *testing.T, locks bool) (*rig, *device, *device) {
	return ctlRigLabelled(t, locks, "", "")
}

// ctlRigLabelled is ctlRig with the name each player gave their device in the settings (""= none).
func ctlRigLabelled(t *testing.T, locks bool, labelA, labelB string) (*rig, *device, *device) {
	t.Helper()
	r := newRig(t)
	r.e.addSession("s1")
	if locks {
		r.e.srv.Sessions = func() []string { return []string{"s1"} }
		r.e.srv.Locks = control.New(&ctlBackend{})
	}
	mk := func(name string) *device {
		cfg := &memConfig{}
		cfg.set.ClientLabel = map[string]string{"a": labelA, "b": labelB}[name]
		w := &window{}
		s := newService(t, cfg, w)
		_, err := s.Pair(r.host, r.port, "Home", r.code(t), "")
		if err != nil {
			t.Fatal(err)
		}
		id := Join(cfg.Squatters()[0].ID, "s1")
		eventually(t, name+" attached", func() bool { _, ok := w.session(id); return ok })
		return &device{s: s, w: w, id: id}
	}
	return r, mk("a"), mk("b")
}

func (d *device) view(t *testing.T) ControlView {
	t.Helper()
	v, err := d.s.ControlOf(d.id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func (d *device) waitWho(t *testing.T, who string) ControlView {
	t.Helper()
	var v ControlView
	eventually(t, "control is "+who, func() bool { v = d.view(t); return v.Who == who })
	return v
}

func TestControlAssumeReleaseAndWords(t *testing.T) {
	_, a, b := ctlRig(t, true)
	eventually(t, "announced", func() bool { return a.view(t).Supported && b.view(t).Supported })
	if v := a.view(t); v.Who != WhoRelay || v.Text != "" || v.Lease != LeaseNone || v.Level != LevelOperator || !v.CanTake || v.CanRelease {
		t.Fatalf("start %+v", v)
	}
	out, err := a.s.Assume(a.id)
	if err != nil || out.View.Who != WhoYou || out.View.Level != LevelController || out.View.Lease != LeaseHeld || !out.View.CanRelease || out.View.CanTake {
		t.Fatalf("assume %+v %v", out, err)
	}
	if !strings.Contains(out.Text, "You now control") {
		t.Fatalf("text %q", out.Text)
	}
	bv := b.waitWho(t, WhoClient)
	if bv.Text != " CONTROL: another client " || bv.Lease != LeaseOther || bv.Say == "" {
		t.Fatalf("observer %+v", bv)
	}
	eventually(t, "the event reached the window", func() bool {
		for _, d := range b.w.all("control") {
			if v := d.(ControlView); v.Who == WhoClient && v.Session == b.id {
				return true
			}
		}
		return false
	})
	if _, err := a.s.Release(a.id); err != nil {
		t.Fatal(err)
	}
	if v := b.waitWho(t, WhoRelay); v.Text != "" {
		t.Fatalf("after release %+v", v)
	}
	// a release by one that does not hold it is the relay's refusal, in its words
	if _, err := a.s.Release(a.id); err == nil || !strings.Contains(err.Error(), "does not hold control") {
		t.Fatalf("release again: %v", err)
	}
}

// A forced take from another client shows the owner's notice, with the relay's name and no device.
func TestControlNoticeIsASystemLineWithTheRelaysName(t *testing.T) {
	_, a, b := ctlRig(t, true)
	eventually(t, "announced", func() bool { return a.view(t).Supported && b.view(t).Supported })
	if _, err := a.s.Assume(a.id); err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.TakeControl(b.id, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a heard it moved", func() bool {
		// the taker is this desktop client: its class is named (no name was set), never a device
		return strings.Contains(a.w.text(a.id), "% WaypointMU Desktop has taken control of this session. Type /control take to take it back.")
	})
	if txt := b.w.text(b.id); strings.Contains(txt, "has taken control of this session") {
		t.Fatalf("the one who took it is told it moved: %q", txt)
	}
	// the same notice again (a stored record of the same change) is not a second line
	cA, rid, _ := a.s.connOf(a.id)
	v := a.view(t)
	rec := proto.ControlRecord{Session: rid, Reason: "assume", Actor: "client", Kind: "moved", LockSeq: v.Seq}
	if got := cA.controlRecord(rec); len(got) != 0 {
		t.Fatalf("a duplicate: %v", got)
	}
	// a record of another change is shown once, with the relay's own name
	rec = proto.ControlRecord{Session: rid, Reason: "lease_ended", Actor: "relay", Kind: "relay_returned", LockSeq: v.Seq + 5, To: ""}
	got := cA.controlRecord(rec)
	if len(got) != 1 {
		t.Fatalf("record lines %v", got)
	}
	if again := cA.controlRecord(rec); len(again) != 0 {
		t.Fatal("shown twice")
	}
	l, ok := got[0].Payload.(gui.Line)
	if want := "% Session control has returned to Home (your client stopped answering)."; !ok || l.Text() != want || l.Kind != gui.KindSystem {
		t.Fatalf("line %+v, want %q as a system line", l, want)
	}
	// this window's own act is not told back to it
	if got := cA.controlRecord(proto.ControlRecord{Session: rid, Reason: "release", Actor: "client", Kind: "moved", LockSeq: v.Seq + 9,
		From: cA.link.Info().HeadID}); len(got) != 0 {
		t.Fatalf("own release shown: %v", got)
	}
	// a replayed record of a hold some other (earlier) connection had is not for this one: a start does
	// not say control "moved" when this window never held it
	for i, k := range []string{"moved", "relay_holds"} {
		for _, from := range []string{"", "99"} {
			if got := cA.controlRecord(proto.ControlRecord{Session: rid, Reason: "release", Actor: "client", Kind: k,
				LockSeq: v.Seq + 20 + uint64(i), From: from}); len(got) != 0 {
				t.Fatalf("%s from %q shown to a window that never held control: %v", k, from, got)
			}
		}
	}
}

// Another client asking for control this window holds is a prompt; accepting hands it over.
func TestControlRequestPromptAndGrant(t *testing.T) {
	_, a, b := ctlRig(t, true)
	eventually(t, "announced", func() bool { return a.view(t).Supported && b.view(t).Supported })
	if _, err := a.s.Assume(a.id); err != nil {
		t.Fatal(err)
	}
	b.waitWho(t, WhoClient)
	out, err := b.s.Assume(b.id) // held: the holder is asked, not an error
	if err != nil || !strings.Contains(out.Text, "asked") {
		t.Fatalf("assume on a held session: %+v %v", out, err)
	}
	var req ControlRequestEvent
	eventually(t, "the prompt event", func() bool {
		for _, d := range a.w.all("control.request") {
			req = d.(ControlRequestEvent)
			return true
		}
		return false
	})
	if req.Session != a.id || req.From == "" || req.Relay != "Home" || strings.Contains(strings.ToLower(req.Text), "device") {
		t.Fatalf("prompt %+v", req)
	}
	if v := a.view(t); len(v.Pending) != 1 || v.Pending[0] != req.From {
		t.Fatalf("pending %+v", v.Pending)
	}
	// declining sends nothing: A keeps control
	if out, err := a.s.AnswerControlRequest(a.id, req.From, false); err != nil || a.view(t).Who != WhoYou || len(out.View.Pending) != 0 {
		t.Fatalf("decline %+v %v", out, err)
	}
	// ask again, accept
	if _, err := b.s.Assume(b.id); err != nil {
		t.Fatal(err)
	}
	eventually(t, "second prompt", func() bool { return len(a.w.all("control.request")) >= 2 })
	if _, err := a.s.AnswerControlRequest(a.id, req.From, true); err != nil {
		t.Fatal(err)
	}
	b.waitWho(t, WhoYou)
	a.waitWho(t, WhoClient)
	if _, err := a.s.AnswerControlRequest(a.id, req.From, true); err == nil {
		t.Fatal("answered a request that is gone")
	}
}

// Closing a tab that holds control gives it back, so the lease does not outlive the tab.
func TestControlReleasedWhenTheTabCloses(t *testing.T) {
	_, a, b := ctlRig(t, true)
	eventually(t, "announced", func() bool { return a.view(t).Supported && b.view(t).Supported })
	if _, err := a.s.Assume(a.id); err != nil {
		t.Fatal(err)
	}
	b.waitWho(t, WhoClient)
	if err := a.s.Dismiss(a.id); err != nil {
		t.Fatal(err)
	}
	b.waitWho(t, WhoRelay)
}

// A relay without the lock keeps every answer: nothing to take, nothing to show.
func TestControlOnARelayWithoutTheLock(t *testing.T) {
	_, a, _ := ctlRig(t, false)
	v := a.view(t)
	if v.Supported || v.Who != WhoRelay || v.Text != "" || v.Lease != LeaseNone {
		t.Fatalf("view %+v", v)
	}
	if _, err := a.s.Assume(a.id); err != ErrNoControl {
		t.Fatalf("assume: %v", err)
	}
	if _, err := a.s.Release(a.id); err != ErrNoControl {
		t.Fatalf("release: %v", err)
	}
	if len(a.w.all("control")) != 0 || len(a.w.all("control.request")) != 0 {
		t.Fatal("control events from a relay that has none")
	}
}

// /assume <name> and name#N find a session of any attached relay; two sessions of one name need #N.
func TestResolveSessionByNameAndNumber(t *testing.T) {
	r := newRig(t)
	r.e.addSession("s1")
	r.e.addSession("s2")
	r.e.addSession("s3")
	r.e.sessions["s1"].info.Name = "Nexus"
	r.e.sessions["s2"].info.Name = "nexus"
	r.e.sessions["s3"].info.Name = "Other"
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	_, err := s.Pair(r.host, r.port, "Home", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	q := cfg.Squatters()[0].ID
	eventually(t, "attached", func() bool {
		_, a := w.session(Join(q, "s1"))
		_, b := w.session(Join(q, "s2"))
		_, c := w.session(Join(q, "s3"))
		return a && b && c
	})
	if id, err := s.ResolveSession("other"); err != nil || id != Join(q, "s3") {
		t.Fatalf("by name: %q %v", id, err)
	}
	if _, err := s.ResolveSession("Nexus"); err == nil || !strings.Contains(err.Error(), "Nexus#1") {
		t.Fatalf("ambiguous: %v", err)
	}
	if id, err := s.ResolveSession("Nexus#2"); err != nil || id != Join(q, "s2") {
		t.Fatalf("Nexus#2: %q %v", id, err)
	}
	for _, bad := range []string{"Nexus#3", "Nexus#0", "Nexus#x", "nobody"} {
		if _, err := s.ResolveSession(bad); err == nil {
			t.Errorf("%q resolved", bad)
		}
	}
}

// The displaced window is told which client took control: the application class from what the
// taker said it is (the desktop client) and the name its player gave the device; with no name,
// only the class; a record that names nobody (an older relay) is the generic wording.
func TestControlNoticeNamesTheClientThatTookControl(t *testing.T) {
	_, a, b := ctlRigLabelled(t, true, "", "Home Mac")
	eventually(t, "announced", func() bool { return a.view(t).Supported && b.view(t).Supported })
	if _, err := a.s.Assume(a.id); err != nil {
		t.Fatal(err)
	}
	if _, err := b.s.TakeControl(b.id, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a was told who", func() bool {
		return strings.Contains(a.w.text(a.id), "% WaypointMU Desktop (Home Mac) has taken control of this session. Type /control take to take it back.")
	})
	// and back: b is told the desktop client without a name
	if _, err := a.s.TakeControl(a.id, true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "b was told the class only", func() bool {
		return strings.Contains(b.w.text(b.id), "% WaypointMU Desktop has taken control of this session.")
	})
	// a replayed record names the client the same way; one without the fields is the generic text
	cA, rid, _ := a.s.connOf(a.id)
	v := a.view(t)
	me := cA.link.Info().HeadID
	got := cA.controlRecord(proto.ControlRecord{Session: rid, Reason: "assume", Actor: "client", Kind: "moved", LockSeq: v.Seq + 30, From: me, To: "77",
		ClientKind: "web", ClientName: "Work PC"})
	if l, ok := got[0].Payload.(gui.Line); len(got) != 1 || !ok || l.Text() != "% WaypointMU Web (Work PC) has taken control of this session. Type /control take to take it back." {
		t.Fatalf("named record: %v", got)
	}
	got = cA.controlRecord(proto.ControlRecord{Session: rid, Reason: "assume", Actor: "client", Kind: "moved", LockSeq: v.Seq + 31, From: me, To: "77"})
	if l, ok := got[0].Payload.(gui.Line); len(got) != 1 || !ok || l.Text() != "% "+control.TextMoved {
		t.Fatalf("old record: %v", got)
	}
}
