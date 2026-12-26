// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/head/control"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// lockBackend is the engine's side of control in the tests: it records what it was told to enforce.
type lockBackend struct {
	mu    sync.Mutex
	ctl   map[string]string
	calls []string
}

func (b *lockBackend) Controller(s string) string { b.mu.Lock(); defer b.mu.Unlock(); return b.ctl[s] }
func (b *lockBackend) set(op, s string, h control.Head, to string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ctl == nil {
		b.ctl = map[string]string{}
	}
	b.ctl[s] = to
	b.calls = append(b.calls, op+" "+s+" "+h.ID)
	return nil
}
func (b *lockBackend) Request(s string, h control.Head, _ control.Reason) error {
	return b.set("request", s, h, h.ID)
}
func (b *lockBackend) Take(s string, h control.Head, _ control.Reason) error {
	return b.set("take", s, h, h.ID)
}
func (b *lockBackend) Release(s string, h control.Head, _ control.Reason) error {
	return b.set("release", s, h, "")
}

type lockRig struct {
	*rig
	m   *control.Manager
	b   *lockBackend
	clk atomic.Int64 // unix seconds
}

func newLockRig(t *testing.T) *lockRig {
	r := &lockRig{rig: newRig(t, false, nil), b: &lockBackend{}}
	r.clk.Store(1000)
	r.m = control.New(r.b)
	r.m.Now = func() time.Time { return time.Unix(r.clk.Load(), 0) }
	r.e.addSession("s1")
	r.e.srv.Sessions = func() []string { return []string{"s1"} }
	r.e.srv.Locks = r.m
	return r
}

func (r *lockRig) advance(d time.Duration) { r.clk.Add(int64(d / time.Second)) }

// lockEvents are the LockEvent messages a recorder was delivered.
func lockEvents(rc *recorder) []LockEvent {
	var out []LockEvent
	for _, m := range rc.all() {
		if ev, ok := m.Payload.(LockEvent); ok && m.Key == KeyLock {
			out = append(out, ev)
		}
	}
	return out
}

func changes(rc *recorder) []LockEvent {
	var out []LockEvent
	for _, ev := range lockEvents(rc) {
		if ev.Changed {
			out = append(out, ev)
		}
	}
	return out
}

func connect(t *testing.T, r *lockRig, role string, mod func(*LinkConfig)) (*Link, *recorder) {
	t.Helper()
	rc := &recorder{}
	l := r.link(t, rc, role, mod)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	return l, rc
}

func TestLockGrantAndFanOut(t *testing.T) {
	r := newLockRig(t)
	a, ra := connect(t, r, wire.RoleOperator, nil)
	b, rb := connect(t, r, wire.RoleOperator, nil)
	if !a.Has(FeatLock) {
		t.Fatalf("not agreed: %v", a.Info().Features)
	}
	// each head is told the state when it connects
	eventually(t, "announce", func() bool { return len(lockEvents(ra)) > 0 && len(lockEvents(rb)) > 0 })
	if ev := lockEvents(ra)[0]; ev.Changed || ev.Controller != "" || ev.You || !ev.CanLock || !ev.CanType {
		t.Fatalf("announce %+v", ev)
	}
	st, err := a.Assume(ctx5(t), "s1")
	if err != nil || !st.You || st.Controller != a.Info().HeadID || st.Seq != 1 {
		t.Fatalf("assume: %+v %v", st, err)
	}
	// both heads hear lock.changed; only the controller is "you"; the other is shown its notice
	eventually(t, "fan-out", func() bool { return len(changes(ra)) == 1 && len(changes(rb)) == 1 })
	ca, cb := changes(ra)[0], changes(rb)[0]
	if !ca.You || ca.Reason != "assume" || ca.Actor != "client" || ca.Seq != 1 || ca.Notice != "" {
		t.Fatalf("controller's event %+v", ca)
	}
	if cb.You || cb.Controller != a.Info().HeadID || cb.Notice != "" {
		t.Fatalf("observer's event %+v", cb)
	}
	if got, ok := b.Controller("s1"); !ok || got.You || got.Controller != a.Info().HeadID {
		t.Fatalf("link state %+v %v", got, ok)
	}
	// the engine enforces: the lock holder is the scripts focus (05)
	if r.m.Locked("s1") != head.ID(a.Info().HeadID) || len(r.b.calls) != 1 {
		t.Fatalf("engine side: %v", r.b.calls)
	}
}

func TestLockContestedRequestAndForceTake(t *testing.T) {
	r := newLockRig(t)
	a, ra := connect(t, r, wire.RoleOperator, nil)
	b, _ := connect(t, r, wire.RoleOperator, nil)
	if _, err := a.Assume(ctx5(t), "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Assume(ctx5(t), "s1"); !IsLocked(err) {
		t.Fatalf("contested request: %v", err)
	}
	// the controller is told someone asked
	eventually(t, "lock.requested", func() bool {
		for _, m := range ra.all() {
			if rq, ok := m.Payload.(LockRequest); ok && m.Key == KeyLockRequest && rq.From == b.Info().HeadID {
				return true
			}
		}
		return false
	})
	if _, err := b.TakeControl(ctx5(t), "s1", false); !IsLocked(err) {
		t.Fatalf("take without force: %v", err)
	}
	st, err := b.TakeControl(ctx5(t), "s1", true) // same account (a single-user relay)
	if err != nil || !st.You {
		t.Fatalf("force take: %+v %v", st, err)
	}
	// the displaced controller is told, in the owner's wording, that control moved to another client
	eventually(t, "displaced", func() bool { c := changes(ra); return len(c) == 2 })
	if ev := changes(ra)[1]; ev.Notice != control.NoticeMoved || ev.You {
		t.Fatalf("%+v", ev)
	}
	if control.Text(control.NoticeMoved, "Relay1", true) != "% Another client application has taken control of this session. Type /control take to take it back." {
		t.Fatal("text")
	}
	// release returns control to the holder, and the new controller is not told about its own act
	if _, err := b.ReleaseControl(ctx5(t), "s1"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "release", func() bool { return len(changes(ra)) == 3 })
	if ev := changes(ra)[2]; ev.Controller != "" || ev.Kind != "relay" || ev.Reason != "release" {
		t.Fatalf("%+v", ev)
	}
	// a head that is not the controller cannot release
	if _, err := a.ReleaseControl(ctx5(t), "s1"); err == nil {
		t.Fatal("release by a non-controller")
	}
}

func TestLockGrantHandoff(t *testing.T) {
	r := newLockRig(t)
	a, _ := connect(t, r, wire.RoleOperator, nil)
	b, rb := connect(t, r, wire.RoleOperator, nil)
	_, _ = a.Assume(ctx5(t), "s1")
	if _, err := a.GrantControl(ctx5(t), "s1", b.Info().HeadID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "handoff", func() bool { c := changes(rb); return len(c) == 2 && c[1].You })
	if c := changes(rb)[1]; c.Reason != "handoff" {
		t.Fatalf("%+v", c)
	}
}

func TestLockLeaseExpiryAndKeepalive(t *testing.T) {
	r := newLockRig(t)
	a, ra := connect(t, r, wire.RoleOperator, nil)
	_, _ = a.Assume(ctx5(t), "s1")
	r.advance(30 * time.Second)
	a.raw(TLockKeepalive, LockRequestMsg{}) // the heartbeat
	time.Sleep(100 * time.Millisecond)      // the engine has read it (the clock here is fake, so this is only transit)
	r.advance(30 * time.Second)
	if len(r.m.Sweep()) != 0 {
		t.Fatal("a kept-alive lease expired")
	}
	r.advance(16 * time.Second)
	if len(r.m.Sweep()) != 1 {
		t.Fatal("lease did not end")
	}
	eventually(t, "lease_ended", func() bool { return len(changes(ra)) == 2 })
	ev := changes(ra)[1]
	if ev.Reason != "lease_ended" || ev.Controller != "" || ev.Actor != "relay" || ev.Notice != control.NoticeRelayBack {
		t.Fatalf("%+v", ev)
	}
	if st, _ := a.Controller("s1"); st.You {
		t.Fatalf("link still thinks it controls: %+v", st)
	}
}

func TestLockRoleRefusal(t *testing.T) {
	r := newLockRig(t)
	v, _ := connect(t, r, wire.RoleViewer, nil)
	for _, f := range []func() error{
		func() error { _, err := v.Assume(ctx5(t), "s1"); return err },
		func() error { _, err := v.TakeControl(ctx5(t), "s1", true); return err },
	} {
		if err := f(); !isCode(err, proto.ErrForbidden) {
			t.Fatalf("viewer: %v", err)
		}
	}
	if len(r.b.calls) != 0 {
		t.Fatal("a viewer reached the engine")
	}
	// a viewer may read the state
	if st, err := v.ControlState(ctx5(t), "s1"); err != nil || st.CanLock || st.CanType {
		t.Fatalf("%+v %v", st, err)
	}
	// an unknown session is refused
	o, _ := connect(t, r, wire.RoleOperator, nil)
	if _, err := o.Assume(ctx5(t), "nope"); !isCode(err, proto.ErrNoSuchSession) {
		t.Fatalf("%v", err)
	}
	// operator and admin can
	ad, _ := connect(t, r, wire.RoleAdmin, nil)
	if _, err := o.Assume(ctx5(t), "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := o.ReleaseControl(ctx5(t), "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := ad.Assume(ctx5(t), "s1"); err != nil {
		t.Fatal(err)
	}
}

func isCode(err error, code string) bool {
	pe, ok := errors.AsType[*wire.ProtoError](err)
	return ok && pe.Code == code
}

func TestLockInputIsBlockedForObserversWhenTheSettingIsOff(t *testing.T) {
	r := newLockRig(t)
	a, _ := connect(t, r, wire.RoleOperator, nil)
	b, _ := connect(t, r, wire.RoleOperator, nil)
	_, _ = a.Assume(ctx5(t), "s1")
	// shared input is the default: the observer's key goes through
	b.Input(head.Input{Session: "s1", Kind: head.Key, Key: "^A"})
	eventually(t, "observer key", func() bool { return len(r.e.inputsCopy()) == 1 })
	if _, err := a.SetObserversType(ctx5(t), "s1", false); err != nil {
		t.Fatal(err)
	}
	// another head cannot change the setting
	if _, err := b.SetObserversType(ctx5(t), "s1", true); !isCode(err, proto.ErrForbidden) {
		t.Fatalf("%v", err)
	}
	b.Input(head.Input{Session: "s1", Kind: head.Key, Key: "^B"})
	a.Input(head.Input{Session: "s1", Kind: head.Key, Key: "^C"})
	eventually(t, "controller key", func() bool { return len(r.e.inputsCopy()) == 2 })
	time.Sleep(50 * time.Millisecond)
	in := r.e.inputsCopy()
	if len(in) != 2 || in[1].Key != "^C" {
		t.Fatalf("the observer typed past the setting: %+v", in)
	}
}

func TestLockOldPeerSeesNothing(t *testing.T) {
	r := newLockRig(t)
	old, ro := connect(t, r, wire.RoleOperator, func(c *LinkConfig) {
		c.Features = nil
		for _, f := range AllFeatures {
			if f != FeatLock {
				c.Features = append(c.Features, f)
			}
		}
	})
	if old.Has(FeatLock) {
		t.Fatal("agreed though not offered")
	}
	if _, err := old.Assume(ctx5(t), "s1"); err != ErrNoLock {
		t.Fatalf("%v", err)
	}
	n, _ := connect(t, r, wire.RoleOperator, nil)
	_, _ = n.Assume(ctx5(t), "s1")
	_, _ = n.ReleaseControl(ctx5(t), "s1")
	time.Sleep(100 * time.Millisecond)
	if ev := lockEvents(ro); len(ev) != 0 {
		t.Fatalf("an old peer saw lock traffic: %+v", ev)
	}
	// and an old peer is never blocked by the lock: its input is not subject to it
	_, _ = n.Assume(ctx5(t), "s1")
	_, _ = n.SetObserversType(ctx5(t), "s1", false)
	old.Input(head.Input{Session: "s1", Kind: head.Key, Key: "^O"})
	eventually(t, "old input", func() bool { return len(r.e.inputsCopy()) == 1 })
}

func TestLockReconnectReannouncesAndRebinds(t *testing.T) {
	r := newLockRig(t)
	a, ra := connect(t, r, wire.RoleOperator, func(c *LinkConfig) { c.AutoReconnect = true })
	_, err := a.Assume(ctx5(t), "s1")
	if err != nil {
		t.Fatal(err)
	}
	first := a.Info().HeadID
	r.cut(t, "s1") // the connection drops; the device is in its grace period
	eventually(t, "reconnected with a new head id", func() bool {
		in := a.Info()
		return in.State == StateAttached && in.HeadID != "" && in.HeadID != first
	})
	st, ok := a.Controller("s1")
	eventually(t, "re-announced", func() bool { st, ok = a.Controller("s1"); return ok && st.You })
	if st.Controller != a.Info().HeadID || r.m.Controller("s1") != a.Info().HeadID {
		t.Fatalf("not rebound: link %+v engine %q", st, r.m.Controller("s1"))
	}
	// nobody was told of a change: the same control, silently carried
	if n := len(changes(ra)); n != 1 {
		t.Fatalf("a reconnect made %d changes", n)
	}
}

func TestLockControlSourceForScripts(t *testing.T) {
	r := newLockRig(t)
	a, _ := connect(t, r, wire.RoleOperator, nil)
	b, _ := connect(t, r, wire.RoleOperator, nil)
	lab := control.Labels{Relay: "Relay1"}
	sess := func(w string) (string, bool) { return w, w == "s1" }
	src := a.ControlSource(lab, sess)
	eventually(t, "announced", func() bool { _, ok := a.Controller("s1"); return ok })
	if in, ok := src.Of("s1"); !ok || in.Controller != "Relay1" || in.Mine {
		t.Fatalf("relay controls: %+v %v", in, ok)
	}
	if _, ok := src.Of("other"); ok {
		t.Fatal("unknown world")
	}
	_, _ = a.Assume(ctx5(t), "s1")
	if in, _ := src.Of("s1"); in.Controller != "me" || !in.Mine {
		t.Fatalf("mine: %+v", in)
	}
	_, _ = b.TakeControl(ctx5(t), "s1", true)
	eventually(t, "moved", func() bool { in, _ := src.Of("s1"); return !in.Mine })
	if in, _ := src.Of("s1"); in.Controller != "client" {
		t.Fatalf("another client: %+v", in)
	}
	// the relay's own view: the holder's scripts run only while no remote head controls
	rs := r.m.RelaySource("", lab, sess)
	if in, _ := rs.Of("s1"); in.Mine || in.Controller != "client" {
		t.Fatalf("relay view: %+v", in)
	}
	_, _ = b.ReleaseControl(ctx5(t), "s1")
	if in, _ := rs.Of("s1"); !in.Mine || in.Controller != "Relay1" {
		t.Fatalf("relay view after release: %+v", in)
	}
	// an engine without the lock: this client controls everything
	old, _ := connect(t, r, wire.RoleOperator, func(c *LinkConfig) { c.Features = []string{FeatDisplay} })
	if in, ok := old.ControlSource(lab, sess).Of("s1"); !ok || !in.Mine {
		t.Fatalf("no lock: %+v", in)
	}
}

// A head carried through a restart of the engine is attached to the lock and gets its pushes
// (before, Adopt skipped Locks.Attach and lockWire: the carried head never heard lock.changed, and
// could not be granted control).
func TestAdoptedHeadTakesPartInTheLock(t *testing.T) {
	r := newLockRig(t)
	a, ra := connect(t, r, wire.RoleOperator, nil)
	eventually(t, "announce", func() bool { return len(lockEvents(ra)) > 0 })
	var p wire.Peer
	r.e.srv.mu.Lock()
	for _, h := range r.e.srv.peers {
		p = h.p
	}
	r.e.srv.mu.Unlock()
	data, ok := r.e.srv.Export(p)
	if !ok {
		t.Fatal("no head state")
	}

	// the new engine, with its own lock manager (and a lease carried in, as wpmu does)
	e2 := newEngine(t)
	b2 := &lockBackend{}
	m2 := control.New(b2)
	e2.srv.Locks = m2
	e2.addSession("s1")
	e2.srv.Sessions = func() []string { return []string{"s1"} }
	if err := e2.srv.Adopt(p, data); err != nil {
		t.Fatal(err)
	}
	id := string(HeadID(p))
	if _, ok := m2.Head(id); !ok {
		t.Fatal("the carried head is unknown to the lock manager")
	}
	// the lock is wired to the server: another head takes control, and the carried one is told
	m2.Attach(control.Head{ID: "other", Role: head.Operator, Account: DefaultAccount})
	if err := m2.Request("s1", "other"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "lock.changed pushed to the carried head", func() bool {
		for _, ev := range changes(ra) {
			if ev.Controller == "other" && !ev.You {
				return true
			}
		}
		return false
	})
	// and it can be given control (it is a known head)
	if err := m2.Grant("s1", "other", id); err != nil {
		t.Fatalf("grant to the carried head: %v", err)
	}
	eventually(t, "granted", func() bool {
		for _, ev := range changes(ra) {
			if ev.You {
				return true
			}
		}
		return false
	})
	_ = a
}

// The displaced client is told which client took control: the class from the application the
// taker said it is, and the name its player typed (hello.label), nothing else; a taker that said
// neither is the generic wording.
func TestLockTakeNamesTheTakingClient(t *testing.T) {
	r := newLockRig(t)
	a, ra := connect(t, r, wire.RoleOperator, func(c *LinkConfig) { c.ClientName = "wpmu" })
	b, _ := connect(t, r, wire.RoleOperator, func(c *LinkConfig) { c.ClientName = "WaypointMU Client"; c.Label = "Home\nMac" })
	if _, err := a.Assume(ctx5(t), "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.TakeControl(ctx5(t), "s1", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "displaced", func() bool { return len(changes(ra)) == 2 })
	ev := changes(ra)[1]
	if ev.Notice != control.NoticeMoved || ev.Client != (control.Client{Kind: "desktop", Name: "Home Mac"}) {
		t.Fatalf("%+v", ev)
	}
	if got := control.TextFor(ev.Notice, "Relay1", ev.Client, false); got != "WaypointMU Desktop (Home Mac) has taken control of this session. Type /control take to take it back." {
		t.Fatal(got)
	}
	// and back again: the terminal client with no name
	if _, err := a.TakeControl(ctx5(t), "s1", true); err != nil {
		t.Fatal(err)
	}
	eventually(t, "taken back", func() bool { return len(changes(ra)) == 3 })
	if ev := changes(ra)[2]; ev.Client != (control.Client{Kind: "terminal"}) || !ev.You {
		t.Fatalf("%+v", ev)
	}
}
