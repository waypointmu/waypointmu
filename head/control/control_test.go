// SPDX-License-Identifier: GPL-3.0-or-later

package control

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/head"
)

type fakeBackend struct {
	mu     sync.Mutex
	ctl    map[string]string
	refuse bool
	calls  []string
}

func (b *fakeBackend) Controller(s string) string { b.mu.Lock(); defer b.mu.Unlock(); return b.ctl[s] }
func (b *fakeBackend) do(op, s string, h Head, to string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.refuse {
		return errors.New("catalog flag forbids it")
	}
	if b.ctl == nil {
		b.ctl = map[string]string{}
	}
	b.ctl[s] = to
	b.calls = append(b.calls, op+" "+s+" "+h.ID)
	return nil
}
func (b *fakeBackend) Request(s string, h Head, _ Reason) error { return b.do("request", s, h, h.ID) }
func (b *fakeBackend) Take(s string, h Head, _ Reason) error    { return b.do("take", s, h, h.ID) }
func (b *fakeBackend) Release(s string, h Head, _ Reason) error { return b.do("release", s, h, "") }

type rig struct {
	m   *Manager
	b   *fakeBackend
	now time.Time
	log []Change
	req []string
}

func newRig() *rig {
	r := &rig{b: &fakeBackend{}, now: time.Unix(1000, 0)}
	r.m = New(r.b)
	r.m.Now = func() time.Time { return r.now }
	r.m.Subscribe(func(c Change) { r.log = append(r.log, c) })
	r.m.OnRequest(func(s string, from Head, to string) { r.req = append(r.req, s+":"+from.ID+"->"+to) })
	return r
}

func (r *rig) add(id string, role head.Role, kind Actor, account, device string) {
	r.m.Attach(Head{ID: id, Role: role, Kind: kind, Account: account, Device: device})
}

func (r *rig) last() Change { return r.log[len(r.log)-1] }

func TestGrantAndSeq(t *testing.T) {
	r := newRig()
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	if err := r.m.Request("s", "1"); err != nil {
		t.Fatal(err)
	}
	c := r.last()
	if c.Controller != "1" || c.Previous != "" || c.Reason != ReasonAssume || c.Actor != ActorClient || c.Seq != 1 {
		t.Fatalf("%+v", c)
	}
	if r.m.Controller("s") != "1" || r.b.Controller("s") != "1" {
		t.Fatal("controller")
	}
	// asking again while holding it is a no-op
	if err := r.m.Request("s", "1"); err != nil || len(r.log) != 1 {
		t.Fatal(err, len(r.log))
	}
}

func TestContestedRequestThenGrant(t *testing.T) {
	r := newRig()
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	r.add("2", head.Operator, ActorClient, "sam", "d2")
	_ = r.m.Request("s", "1")
	if err := r.m.Request("s", "2"); !errors.Is(err, ErrHeld) {
		t.Fatalf("want held, got %v", err)
	}
	if r.m.Controller("s") != "1" || len(r.log) != 1 {
		t.Fatal("a refused request moved control")
	}
	if !slices.Equal(r.req, []string{"s:2->1"}) {
		t.Fatalf("controller not told: %v", r.req)
	}
	// a non-controller cannot grant; the controller can
	if err := r.m.Grant("s", "2", "2"); !errors.Is(err, ErrNotHeld) {
		t.Fatal(err)
	}
	if err := r.m.Grant("s", "1", "2"); err != nil {
		t.Fatal(err)
	}
	c := r.last()
	if c.Controller != "2" || c.Previous != "1" || c.Reason != ReasonHandoff || c.Seq != 2 {
		t.Fatalf("%+v", c)
	}
}

func TestTakeForce(t *testing.T) {
	r := newRig()
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	r.add("2", head.Operator, ActorClient, "rock", "d2") // the same account
	r.add("3", head.Operator, ActorClient, "sam", "d3")
	_ = r.m.Request("s", "1")
	// take without force on a held session is refused
	if err := r.m.Take("s", "2", false); !errors.Is(err, ErrHeld) {
		t.Fatal(err)
	}
	// another account cannot force
	if err := r.m.Take("s", "3", true); !errors.Is(err, ErrHeld) {
		t.Fatal(err)
	}
	// the same account can
	if err := r.m.Take("s", "2", true); err != nil {
		t.Fatal(err)
	}
	if c := r.last(); c.Controller != "2" || c.Previous != "1" || c.Reason != ReasonAssume || c.Actor != ActorClient {
		t.Fatalf("%+v", c)
	}
	// the earlier controller is told it moved to another client, the taker is not told
	if k, ok := NoticeFor(r.last(), "1"); !ok || k != NoticeMoved {
		t.Fatalf("%v %v", k, ok)
	}
	if _, ok := NoticeFor(r.last(), "2"); ok {
		t.Fatal("told of its own act")
	}
}

func TestAdminTakesControlAndReleaseReturnsToHolder(t *testing.T) {
	r := newRig()
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	r.add("9", head.Admin, ActorAdmin, "root", "d9")
	_ = r.m.Request("s", "1")
	if err := r.m.Take("s", "9", true); err != nil {
		t.Fatal(err)
	}
	c := r.last()
	if c.Controller != "9" || c.Reason != ReasonAdminControl || c.Actor != ActorAdmin {
		t.Fatalf("%+v", c)
	}
	if k, _ := NoticeFor(c, "1"); k != NoticeAssumed {
		t.Fatalf("player's notice %v", k)
	}
	if err := r.m.Release("s", "9"); err != nil {
		t.Fatal(err)
	}
	c = r.last()
	if c.Controller != "" || c.Previous != "9" || c.Reason != ReasonRelease || r.m.Controller("s") != "" {
		t.Fatalf("%+v", c)
	}
	// only the controller releases
	if err := r.m.Release("s", "1"); !errors.Is(err, ErrNotHeld) {
		t.Fatal(err)
	}
}

func TestViewerNeverLocks(t *testing.T) {
	r := newRig()
	r.add("v", head.Viewer, ActorClient, "rock", "dv")
	for _, f := range []func() error{
		func() error { return r.m.Request("s", "v") },
		func() error { return r.m.Take("s", "v", true) },
	} {
		if err := f(); !errors.Is(err, ErrForbidden) {
			t.Fatal(err)
		}
	}
	if len(r.log) != 0 || len(r.b.calls) != 0 {
		t.Fatal("a viewer reached the engine")
	}
	if r.m.CanType("s", "v") {
		t.Fatal("a viewer may type")
	}
	if st := r.m.Snapshot("v", "s")[0]; st.CanLock || st.CanType {
		t.Fatalf("%+v", st)
	}
	// an operator and an admin can
	r.add("o", head.Operator, ActorClient, "a", "do")
	r.add("a", head.Admin, ActorClient, "b", "da")
	if r.m.Request("s", "o") != nil {
		t.Fatal("operator")
	}
	_ = r.m.Release("s", "o")
	if r.m.Request("s", "a") != nil {
		t.Fatal("admin")
	}
}

func TestEngineRefusalMovesNothing(t *testing.T) {
	r := newRig()
	r.add("9", head.Admin, ActorAdmin, "root", "d9")
	r.b.refuse = true
	if err := r.m.Request("s", "9"); !errors.Is(err, ErrNotAllowed) {
		t.Fatal(err)
	}
	if len(r.log) != 0 || r.m.Controller("s") != "" {
		t.Fatal("moved")
	}
}

func TestLeaseExpiryReturnsToHolder(t *testing.T) {
	r := newRig()
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	_ = r.m.Request("s", "1")
	r.now = r.now.Add(30 * time.Second)
	if len(r.m.Sweep()) != 0 {
		t.Fatal("expired early")
	}
	r.m.Keepalive("1", "")
	r.now = r.now.Add(30 * time.Second) // 60 s since the grant, 30 s since the keepalive
	if len(r.m.Sweep()) != 0 {
		t.Fatal("a kept-alive lease expired")
	}
	r.now = r.now.Add(46 * time.Second)
	if got := r.m.Sweep(); !slices.Equal(got, []string{"s"}) {
		t.Fatal(got)
	}
	c := r.last()
	if c.Controller != "" || c.Previous != "1" || c.Reason != ReasonLeaseEnded || c.Actor != ActorRelay {
		t.Fatalf("%+v", c)
	}
	if k, _ := NoticeFor(c, "1"); k != NoticeRelayBack {
		t.Fatalf("notice %v", k)
	}
	if k, ok := NoticeFor(c, AnyClient); !ok || k != NoticeRelayBack {
		t.Fatalf("stored notice %v", k)
	}
}

func TestIdleReleaseAndTouch(t *testing.T) {
	r := newRig()
	r.m.Settings.Idle = time.Minute
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	_ = r.m.Request("s", "1")
	for range 4 { // keepalives alone do not keep an idle controller
		r.now = r.now.Add(20 * time.Second)
		r.m.Keepalive("1", "s")
	}
	if len(r.m.Sweep()) != 1 || r.last().Reason != ReasonLeaseEnded {
		t.Fatalf("%+v", r.log)
	}
	_ = r.m.Request("s", "1")
	for range 4 { // input does
		r.now = r.now.Add(20 * time.Second)
		r.m.Touch("s", "1")
	}
	if len(r.m.Sweep()) != 0 {
		t.Fatal("typing controller released")
	}
}

func TestDetachGraceAndReconnect(t *testing.T) {
	r := newRig()
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	_ = r.m.Request("s", "1")
	n := len(r.log)
	r.m.Detach("1")
	if r.m.Controller("s") != "1" || len(r.log) != n {
		t.Fatal("control returned at once; the grace period was skipped")
	}
	// back within the grace period on the same device: rebound, no change, no notice
	r.now = r.now.Add(10 * time.Second)
	if got := r.m.Attach(Head{ID: "2", Role: head.Operator, Kind: ActorClient, Account: "rock", Device: "d1"}); !slices.Equal(got, []string{"s"}) {
		t.Fatal(got)
	}
	if r.m.Controller("s") != "2" || len(r.log) != n {
		t.Fatalf("controller %q log %d", r.m.Controller("s"), len(r.log))
	}
	st := r.m.Snapshot("2", "s")[0]
	if !st.You || st.Controller != "2" {
		t.Fatalf("reconnect did not re-announce: %+v", st)
	}
	// away past the grace period: back to the holder, reason detached
	r.m.Detach("2")
	r.now = r.now.Add(31 * time.Second)
	if len(r.m.Sweep()) != 1 {
		t.Fatal("grace did not end")
	}
	if c := r.last(); c.Reason != ReasonDetached || c.Controller != "" || c.Previous != "2" {
		t.Fatalf("%+v", c)
	}
	// while a controller is in grace, another allowed head may take over
	r2 := newRig()
	r2.add("1", head.Operator, ActorClient, "rock", "d1")
	r2.add("3", head.Operator, ActorClient, "sam", "d3")
	_ = r2.m.Request("s", "1")
	r2.m.Detach("1")
	if err := r2.m.Request("s", "3"); err != nil {
		t.Fatal(err)
	}
}

func TestZeroGraceSettingNegativeIsImmediate(t *testing.T) {
	r := newRig()
	r.m.Settings.Grace = -1
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	_ = r.m.Request("s", "1")
	r.m.Detach("1")
	if r.m.Controller("s") != "" || r.last().Reason != ReasonDetached {
		t.Fatalf("%+v", r.log)
	}
}

func TestObserversMayTypeSetting(t *testing.T) {
	r := newRig()
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	r.add("2", head.Operator, ActorClient, "rock", "d2")
	r.add("v", head.Viewer, ActorClient, "rock", "dv")
	if !r.m.CanType("s", "2") {
		t.Fatal("shared input is the default with the holder in control")
	}
	_ = r.m.Request("s", "1")
	if !r.m.CanType("s", "1") || !r.m.CanType("s", "2") || r.m.CanType("s", "v") {
		t.Fatal("default: observers of role operator type, viewers never")
	}
	if err := r.m.SetObserversType("s", "2", false); !errors.Is(err, ErrNotObserver) {
		t.Fatal(err)
	}
	if err := r.m.SetObserversType("s", "1", false); err != nil {
		t.Fatal(err)
	}
	if r.m.CanType("s", "2") || !r.m.CanType("s", "1") {
		t.Fatal("setting off: only the controller types")
	}
	if r.m.Snapshot("2", "s")[0].Observers {
		t.Fatal("snapshot")
	}
	_ = r.m.Release("s", "1")
	if !r.m.CanType("s", "2") {
		t.Fatal("with the holder in control everyone allowed types again")
	}
}

func TestViewLevelAndNotices(t *testing.T) {
	r := newRig()
	r.add("9", head.Admin, ActorAdmin, "root", "d9")
	_ = r.m.SetView("s", "9", true)
	c := r.last()
	if c.Reason != ReasonAdminView || c.Level != LevelView || c.Controller != "" || c.Seq != 1 {
		t.Fatalf("%+v", c)
	}
	if k, _ := NoticeFor(c, "1"); k != NoticeForeground {
		t.Fatal(k)
	}
	_ = r.m.SetView("s", "9", true) // no change, no record
	_ = r.m.SetView("s", "9", false)
	if k, _ := NoticeFor(r.last(), AnyClient); k != NoticeBackground || len(r.log) != 2 {
		t.Fatal(k, len(r.log))
	}
	// control while viewing, then release: still viewing
	_ = r.m.SetView("s", "9", true)
	_ = r.m.Request("s", "9")
	_ = r.m.Release("s", "9")
	if c := r.last(); c.Level != LevelView {
		t.Fatalf("%+v", c)
	}
	if k, _ := NoticeFor(r.last(), "1"); k != NoticeReleased {
		t.Fatal(k)
	}
}

func TestNoticeTextsAreTheOwners(t *testing.T) {
	want := map[Kind]string{
		NoticeForeground: "Session activity has moved to Relay1 foreground.",
		NoticeAssumed:    "Relay1 has assumed control of your session.",
		NoticeReleased:   "Relay1 has released control of your session (still viewing).",
		NoticeBackground: "Session activity has moved to Relay1 background.",
		NoticeReturned:   "Session control has returned to your client.",
		NoticeMoved:      "Another client application has taken control of this session. Type /control take to take it back.",
		NoticeRelayHolds: "Relay1 (the relay) now controls this session: its scripts run there. Type /control take to take over.",
		NoticeRelayBack:  "Session control has returned to Relay1 (your client stopped answering).",
	}
	if len(want) != len(Kinds) {
		t.Fatal("a kind has no text")
	}
	for k, w := range want {
		if got := Text(k, "Relay1", false); got != w {
			t.Errorf("%s: %q", k, got)
		}
		if got := Text(k, "Relay1", true); got != "% "+w {
			t.Errorf("%s: %q", k, got)
		}
	}
	if Text("nope", "x", false) != "" {
		t.Fatal("unknown kind")
	}
}

// A client that lets go of control hands it to the relay: nobody "moved" it to another client, and a
// client that was never the holder is told nothing.
func TestClientReleaseIsRelayHolds(t *testing.T) {
	c := Change{Session: "s", Controller: "", Previous: "1", Reason: ReasonRelease, Actor: ActorClient, ActorHead: "1", Level: LevelControl}
	if k, ok := NoticeFor(c, "2"); ok {
		t.Fatalf("a client that never held control was told %v", k)
	}
	if _, ok := NoticeFor(c, "1"); ok {
		t.Fatal("told of its own act")
	}
	if k, ok := NoticeFor(c, AnyClient); !ok || k != NoticeRelayHolds {
		t.Fatalf("%v %v", k, ok)
	}
	// a displaced client is told another client took it, only the displaced one
	d := Change{Session: "s", Controller: "2", Previous: "1", Reason: ReasonAssume, Actor: ActorClient, ActorHead: "2"}
	if k, ok := NoticeFor(d, "1"); !ok || k != NoticeMoved {
		t.Fatalf("%v %v", k, ok)
	}
	if _, ok := NoticeFor(d, "3"); ok {
		t.Fatal("a bystander was told control moved")
	}
}

func TestReturnedToClient(t *testing.T) {
	// the relay hands control back to a client: that client is told it has returned
	c := Change{Session: "s", Controller: "1", Previous: "", Reason: ReasonHandoff, Actor: ActorRelay, Level: LevelBackground}
	if k, ok := NoticeFor(c, "1"); !ok || k != NoticeReturned {
		t.Fatal(k, ok)
	}
}

func TestRestartCarriesLeaseWithoutNotice(t *testing.T) {
	r := newRig()
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	_ = r.m.Request("s", "1")
	_ = r.m.SetObserversType("s", "1", false)
	carried := r.m.Export()

	r2 := newRig()
	for n, c := range carried {
		r2.m.Adopt(n, c.Controller, c.Seq, c.ObserversType)
	}
	if r2.m.Controller("s") != "1" || len(r2.log) != 0 {
		t.Fatal("a restart made a change")
	}
	r2.now = r2.now.Add(20 * time.Second) // the lease clock starts afresh: no grace, no false expiry
	if len(r2.m.Sweep()) != 0 {
		t.Fatal("expired")
	}
	r2.add("1", head.Operator, ActorClient, "rock", "d1")
	st := r2.m.Snapshot("1", "s")[0]
	if !st.You || st.Seq != 1 || st.Observers {
		t.Fatalf("%+v", st)
	}
}

func TestSubscribersAreCalledWithoutTheLock(t *testing.T) {
	r := newRig()
	r.add("1", head.Operator, ActorClient, "rock", "d1")
	r.m.Subscribe(func(c Change) { _ = r.m.Controller(c.Session) }) // would deadlock if the lock were held
	done := make(chan struct{})
	go func() { _ = r.m.Request("s", "1"); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("deadlock")
	}
}
