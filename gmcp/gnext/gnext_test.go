// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
)

// tx is the fake transport: it records every payload the client sends, in order.
type tx struct{ sent []string }

func (t *tx) SendGMCP(_ string, p []byte) error {
	t.sent = append(t.sent, string(p))
	return nil
}

// rig is a gmcp.State with an enabled session "s1" (and "s2" when used), a fake clock, and the
// client under test.
type rig struct {
	t     *testing.T
	tx    *tx
	g     *gmcp.State
	c     *Client
	clk   *core.FakeClock
	shows []string
	errs  []error
	hello []string
}

const welcomeBody = `{"edition":1,"features":{"GNext.Integrity":1},` +
	`"limits":{"max_body":16384,"max_subs":3,"max_cmd_per_s":5},` +
	`"assets":{"origin":"https://game.example","base":"/packs"}}`

func newRig(t *testing.T, o Options) *rig {
	t.Helper()
	r := &rig{t: t, tx: &tx{}}
	r.clk = core.NewFakeClock(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC))
	r.g = gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: r.tx})
	o.Clock = r.clk
	o.Show = func(_, notice string) { r.shows = append(r.shows, notice) }
	o.OnError = func(_ string, err error) { r.errs = append(r.errs, err) }
	r.c = New(r.g, o)
	r.enable("s1")
	r.hello = r.take("Core.")
	return r
}

// enable attaches a session and turns GMCP on for it, as the engine does on option negotiation.
func (r *rig) enable(session string) {
	r.t.Helper()
	if err := r.c.Attach(session); err != nil {
		r.t.Fatalf("Attach %s: %v", session, err)
	}
	if err := r.g.Enable(session); err != nil {
		r.t.Fatalf("Enable %s: %v", session, err)
	}
}

// feed delivers one GMCP payload ("Package data") on s1, as the subnegotiation would.
func (r *rig) feed(payload string) { r.feedOn("s1", payload) }

func (r *rig) feedOn(session, payload string) {
	r.t.Helper()
	if _, err := r.g.Feed(session, []byte(payload)); err != nil {
		r.t.Fatalf("Feed %q: %v", payload, err)
	}
}

// take removes and returns the sent payloads that start with prefix.
func (r *rig) take(prefix string) []string {
	var out, keep []string
	for _, s := range r.tx.sent {
		if strings.HasPrefix(s, prefix) {
			out = append(out, s)
		} else {
			keep = append(keep, s)
		}
	}
	r.tx.sent = keep
	return out
}

// one returns the single sent payload with prefix, failing the test otherwise.
func (r *rig) one(prefix string) string {
	r.t.Helper()
	got := r.take(prefix)
	if len(got) != 1 {
		r.t.Fatalf("want one sent %q, got %q", prefix, got)
	}
	return got[0]
}

func (r *rig) welcome(body string) {
	r.t.Helper()
	r.feed("GNext.Core.Welcome " + body)
	r.take("GNext.Core.Client ")
}

func (r *rig) subscribed(entries string) {
	r.feed(`GNext.Subscribed {"subs":[` + entries + `]}`)
}

func entry(pkg string) string { return `{"pkg":"` + pkg + `","source":"client","ok":true}` }

func TestHandshakeSendsCoreClientAndParsesWelcome(t *testing.T) {
	r := newRig(t, Options{})
	r.feed("GNext.Core.Welcome " + welcomeBody)

	all := `["GNext.Package.Upload","GNext.Frame","GNext.Sound"]`
	if got := r.one("GNext.Core.Client "); got != `GNext.Core.Client {"classes":["text"],"unsupported":`+all+`}` {
		t.Fatalf("Core.Client = %s", got)
	}
	w, ok := r.c.Welcome("s1")
	if !ok {
		t.Fatal("no welcome stored")
	}
	if w.Features["GNext.Integrity"] != 1 || *w.Limits.MaxSubs != 3 || *w.Limits.MaxBody != 16384 {
		t.Fatalf("welcome = %+v", w)
	}
	if got := w.Assets.BlobURL("abc123"); got != "https://game.example/packs/blob/abc123.mudcpk" {
		t.Fatalf("BlobURL = %s", got)
	}
	if len(r.errs) != 0 {
		t.Fatalf("errors: %v", r.errs)
	}
}

func TestWelcomeRejectsOtherEditions(t *testing.T) {
	r := newRig(t, Options{})
	r.feed(`GNext.Core.Welcome {"edition":2,"limits":{}}`)
	if _, ok := r.c.Welcome("s1"); ok {
		t.Fatal("edition 2 welcome was kept")
	}
	if len(r.take("GNext.Core.Client ")) != 0 || len(r.errs) != 1 {
		t.Fatalf("sent=%v errs=%v", r.tx.sent, r.errs)
	}
}

func TestCoreClientCarriesClassesWidgetsAndMaxBody(t *testing.T) {
	r := newRig(t, Options{Classes: []string{"graphical", "text"}, Widgets: []string{"gauge"}, MaxBody: 32768,
		Layout: true, Packages: true, Upload: true, Frames: true, Sound: true})
	r.feed("GNext.Core.Welcome " + welcomeBody)
	want := `GNext.Core.Client {"classes":["graphical","text"],"max_body":32768,"widgets":["gauge"]}`
	if got := r.one("GNext.Core.Client "); got != want {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestAttachAnnouncesFeaturesAndRejectsBadClass(t *testing.T) {
	r := newRig(t, Options{Layout: true, Integrity: true})
	r2 := gmcp.New(gmcp.Options{Client: "t", Version: "0", Sender: &tx{}})
	c := New(r2, Options{Classes: []string{"hologram"}})
	if err := c.Attach("s"); !errors.Is(err, ErrBadClass) {
		t.Fatalf("bad class: %v", err)
	}
	// GNext is the whole standard (ADR 0011): the parts are no entries; integrity is the one optional one
	for _, f := range []string{"GNext 1", "GNext.Integrity 1"} {
		if !slices.Contains(r.g.Supports("s1"), f) {
			t.Errorf("feature %q not announced: %v", f, r.g.Supports("s1"))
		}
	}
	for _, f := range r.g.Supports("s1") {
		if strings.HasPrefix(f, "GNext.") && f != "GNext.Integrity 1" {
			t.Errorf("part %q announced as an entry: %v", f, r.g.Supports("s1"))
		}
	}
	if len(r.hello) == 0 {
		t.Fatal("Core.Hello was not sent on Enable")
	}
}

func TestSubscribeRequiresWelcome(t *testing.T) {
	r := newRig(t, Options{})
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"}); !errors.Is(err, ErrNotWelcomed) {
		t.Fatalf("err = %v", err)
	}
}

func TestSubscribeSendsRequestAndActivatesOnReply(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	var replies [][]SubEntry
	r.c.OnSubscribed("s1", func(es []SubEntry) { replies = append(replies, es) })

	err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields", RateMS: 500, Args: json.RawMessage(`{"x":1}`)})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.one("GNext.Subscribe "); got != `GNext.Subscribe {"subs":[{"pkg":"Space.Shields","rate_ms":500,"args":{"x":1}}]}` {
		t.Fatalf("sent %s", got)
	}
	if len(r.c.Subscribed("s1")) != 0 {
		t.Fatal("active before the server replied")
	}

	// The snapshot may arrive before the reply: it is accepted while the request is pending.
	r.feed(`Space.Shields {"hp":40}`)
	if v, ok := r.c.Doc("s1", "Space.Shields"); !ok || v.(map[string]any)["hp"] != 40.0 {
		t.Fatalf("snapshot before reply not applied: %v %v", v, ok)
	}

	r.subscribed(`{"pkg":"Space.Shields","rate_ms":500,"source":"client","ok":true}`)
	if got := r.c.Subscribed("s1"); len(got) != 1 || got[0].Pkg != "Space.Shields" || got[0].RateMS != 500 {
		t.Fatalf("Subscribed = %+v", got)
	}
	if len(replies) != 1 || len(replies[0]) != 1 {
		t.Fatalf("OnSubscribed calls = %v", replies)
	}
}

func TestRejectedEntriesAreReportedAndNotHeld(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	var got []SubEntry
	r.c.OnSubscribed("s1", func(es []SubEntry) { got = es })

	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Hull"}, SubReq{Pkg: "Foo.Bar"}); err != nil {
		t.Fatal(err)
	}
	r.subscribed(`{"pkg":"Space.Hull","ok":false,"err":"not_subscribable"},` +
		`{"pkg":"Foo.Bar","ok":false,"err":"no_such_package"}`)

	if len(r.c.Subscribed("s1")) != 0 {
		t.Fatalf("rejected packages are active: %+v", r.c.Subscribed("s1"))
	}
	if len(got) != 2 || got[0].Err != "not_subscribable" || got[1].Err != "no_such_package" {
		t.Fatalf("listener entries = %+v", got)
	}
	// The claim was released: data for the rejected package is not routed, so it is not held.
	r.feed(`Space.Hull {"name":"hall"}`)
	if _, ok := r.c.Doc("s1", "Space.Hull"); ok {
		t.Fatal("data for a rejected package was held")
	}
}

func TestMaxSubsIsEnforcedLocally(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody) // max_subs 3
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"}, SubReq{Pkg: "Space.Items"}, SubReq{Pkg: "Space.Hull"}); err != nil {
		t.Fatal(err)
	}
	r.take("GNext.Subscribe ")
	err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Crew"})
	if !errors.Is(err, CodeTooManySubs) {
		t.Fatalf("err = %v, want too_many_subs", err)
	}
	if len(r.take("GNext.Subscribe ")) != 0 {
		t.Fatal("a refused request was sent")
	}
	// Re-subscribing a pending package does not count twice.
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields", RateMS: 1000}); err != nil {
		t.Fatalf("re-subscribe: %v", err)
	}
}

func TestSubscribeRefusesBadRateNameAndPlaceWithoutLayout(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields", RateMS: 50}); !errors.Is(err, ErrBadRate) {
		t.Fatalf("rate 50: %v", err)
	}
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields", RateMS: 60001}); !errors.Is(err, ErrBadRate) {
		t.Fatalf("rate 60001: %v", err)
	}
	if err := r.c.Subscribe("s1", SubReq{Pkg: "char.vitals"}); !errors.Is(err, ErrBadPackage) {
		t.Fatalf("lowercase name: %v", err)
	}
	if err := r.c.Subscribe("s1", SubReq{Pkg: PlacePkg}); !errors.Is(err, ErrNotSubscribable) {
		t.Fatalf("Player.Place is pushed, not subscribed: %v", err)
	}
	if len(r.take("GNext.Subscribe ")) != 0 {
		t.Fatal("a refused request was sent")
	}
}

func TestUnsubscribeSendsRequestAndDropsData(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))
	r.feed(`Space.Shields {"hp":40}`)

	if err := r.c.Unsubscribe("s1", "Space.Shields"); err != nil {
		t.Fatal(err)
	}
	if got := r.one("GNext.Unsubscribe "); got != `GNext.Unsubscribe {"pkgs":["Space.Shields"]}` {
		t.Fatalf("sent %s", got)
	}
	if _, ok := r.c.Doc("s1", "Space.Shields"); ok {
		t.Fatal("document kept after unsubscribe")
	}
	r.feed(`Space.Shields {"p":{"hp":1}}`) // the server must not send this; it is dropped
	if _, ok := r.c.Doc("s1", "Space.Shields"); ok {
		t.Fatal("data after unsubscribe was held")
	}
	r.subscribed("")
	if len(r.c.Subscribed("s1")) != 0 {
		t.Fatal("still active after the reply")
	}
}

func TestServerSourcedSubscriptionIsRouted(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	r.subscribed(`{"pkg":"Space.Crew","source":"server","ok":true}`)
	r.feed(`Space.Crew {"members":["a"]}`)
	if _, ok := r.c.Doc("s1", "Space.Crew"); !ok {
		t.Fatal("server-sourced package not routed")
	}
}

func TestSessionsKeepSeparateSubscriptions(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	r.enable("s2")
	r.feedOn("s2", "GNext.Core.Welcome "+welcomeBody)
	r.take("GNext.Core.Client ")

	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.subscribed(entry("Space.Shields"))
	if len(r.c.Subscribed("s2")) != 0 {
		t.Fatal("subscription leaked into the second session")
	}
	r.feedOn("s2", `Space.Shields {"hp":1}`)
	if _, ok := r.c.Doc("s2", "Space.Shields"); ok {
		t.Fatal("data reached a session that did not subscribe")
	}
}

func TestFreshSessionRestoresWantedSubscriptions(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields", RateMS: 500})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))
	r.feed(`Space.Shields {"hp":40}`)

	// A second welcome on the same session is a feature change: the subscriptions stay.
	r.feed("GNext.Core.Welcome " + welcomeBody)
	r.take("GNext.Core.Client ")
	if len(r.take("GNext.Subscribe ")) != 0 || len(r.c.Subscribed("s1")) != 1 {
		t.Fatal("a feature-change welcome disturbed the subscriptions")
	}

	// The connection drops and comes back: the session is new, and the wanted set is sent again.
	r.c.Reset("s1")
	if len(r.c.Subscribed("s1")) != 0 {
		t.Fatal("Reset kept the active set")
	}
	if _, ok := r.c.Doc("s1", "Space.Shields"); ok {
		t.Fatal("Reset kept the document")
	}
	r.feed("GNext.Core.Welcome " + welcomeBody)
	r.take("GNext.Core.Client ")
	want := `GNext.Subscribe {"subs":[{"pkg":"Space.Shields","rate_ms":500}]}`
	if got := r.one("GNext.Subscribe "); got != want {
		t.Fatalf("restore sent %s, want %s", got, want)
	}
	r.subscribed(entry("Space.Shields"))
	r.feed(`Space.Shields {"hp":41}`)
	if v, _ := r.c.Doc("s1", "Space.Shields"); v.(map[string]any)["hp"] != 41.0 {
		t.Fatalf("after restore: %v", v)
	}
}

func TestSubscribeRefusesBodyOverMaxBody(t *testing.T) {
	r := newRig(t, Options{})
	r.feed(`GNext.Core.Welcome {"edition":1,"limits":{"max_body":60}}`)
	r.take("GNext.Core.Client ")
	long := json.RawMessage(`{"filter":"` + strings.Repeat("x", 80) + `"}`)
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields", Args: long}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

func TestPlainPatchesFollowRFC7386(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))

	var seen []any
	r.c.OnData("s1", "Space.Shields", func(d any) { seen = append(seen, d) })

	r.feed(`Space.Shields {"hp":40,"maxhp":60,"a":{"b":1,"c":2},"tags":["x","y"]}`)
	r.feed(`Space.Shields {"p":{"hp":38,"a":{"b":3},"maxhp":null,"tags":["z"]}}`)

	v, ok := r.c.Doc("s1", "Space.Shields")
	if !ok {
		t.Fatal("no document")
	}
	b, _ := json.Marshal(v)
	want := `{"a":{"b":3,"c":2},"hp":38,"tags":["z"]}`
	if string(b) != want {
		t.Fatalf("doc = %s, want %s", b, want)
	}
	if len(seen) != 2 {
		t.Fatalf("data listener called %d times, want 2", len(seen))
	}
}

func TestPatchWithoutDocumentRequestsResyncRateLimited(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))

	r.feed(`Space.Shields {"p":{"hp":1}}`)
	if got := r.one("GNext.Resync "); got != `GNext.Resync {"pkg":"Space.Shields"}` {
		t.Fatalf("resync = %s", got)
	}
	// A second patch within the second is held, not sent.
	r.feed(`Space.Shields {"p":{"hp":2}}`)
	if len(r.take("GNext.Resync ")) != 0 {
		t.Fatal("second resync within one second")
	}
	r.c.Tick()
	if len(r.take("GNext.Resync ")) != 0 {
		t.Fatal("held resync sent before the window passed")
	}
	r.clk.Advance(time.Second)
	r.c.Tick()
	if len(r.take("GNext.Resync ")) != 1 {
		t.Fatal("held resync not sent after one second")
	}
	// A snapshot ends the desync.
	r.feed(`Space.Shields {"hp":5}`)
	r.feed(`Space.Shields {"p":{"hp":6}}`)
	if v, _ := r.c.Doc("s1", "Space.Shields"); v.(map[string]any)["hp"] != 6.0 {
		t.Fatalf("patch after snapshot: %v", v)
	}
}

func TestIntegrityMessageMustHaveExactlyOnePayload(t *testing.T) {
	r := newRig(t, Options{Integrity: true})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))
	r.feed(`Space.Shields {"q":4294967297,"f":{"hp":1},"p":{"hp":2}}`)
	r.feed(`Space.Shields {"q":4294967298,"t":5}`)
	r.feed(`Space.Shields {"f":{"hp":1}}`) // no counter
	if _, ok := r.c.Doc("s1", "Space.Shields"); ok {
		t.Fatal("a message with both or neither payload was applied")
	}
	if len(r.errs) != 3 {
		t.Fatalf("errs = %v", r.errs)
	}
}

func TestPlainDocumentsAreBareAndOnlyPIsAPatch(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))
	doc := func() string { v, _ := r.c.Doc("s1", "Space.Shields"); b, _ := json.Marshal(v); return string(b) }

	r.feed(`Space.Shields {"forward":100,"aft":80}`)
	if doc() != `{"aft":80,"forward":100}` {
		t.Fatalf("bare document: %s", doc())
	}
	r.feed(`Space.Shields {"p":{"aft":75}}`)
	if doc() != `{"aft":75,"forward":100}` {
		t.Fatalf("patch: %s", doc())
	}
	// "f" is not a wrapper without integrity: the object is the document, member and all
	r.feed(`Space.Shields {"f":{"hp":1}}`)
	if doc() != `{"f":{"hp":1}}` {
		t.Fatalf("f is an ordinary member: %s", doc())
	}
	// an object with more than "p" is a document, not a patch
	r.feed(`Space.Shields {"p":1,"aft":2}`)
	if doc() != `{"aft":2,"p":1}` {
		t.Fatalf("p with another member: %s", doc())
	}
	// a document may be any JSON value, "unavailable" included
	r.feed(`Space.Shields {"unavailable":"Read this from engineering."}`)
	if doc() != `{"unavailable":"Read this from engineering."}` {
		t.Fatalf("unavailable: %s", doc())
	}
	r.feed(`Space.Shields [1,2]`)
	if doc() != `[1,2]` {
		t.Fatalf("array document: %s", doc())
	}
	if len(r.errs) != 0 {
		t.Fatalf("errs = %v", r.errs)
	}
}

func TestIntegrityOnlyWhenBothSidesHaveIt(t *testing.T) {
	// the client announced it, the server did not use it: a "q" member is part of a document
	r := newRig(t, Options{Integrity: true})
	r.welcome(`{"edition":1,"limits":{}}`)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))
	r.feed(`Space.Shields {"q":4294967297,"f":{"hp":1}}`)
	if v, _ := r.c.Doc("s1", "Space.Shields"); v.(map[string]any)["q"] == nil {
		t.Fatalf("doc = %v", v)
	}
}

func TestIntegrityOrdersByCounterAndResyncsOnGap(t *testing.T) {
	r := newRig(t, Options{Integrity: true})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))

	// A patch before the snapshot asks for one, without have (no document yet).
	r.feed(`Space.Shields {"q":4294967298,"p":{"hp":0}}`)
	if got := r.one("GNext.Resync "); got != `GNext.Resync {"pkg":"Space.Shields"}` {
		t.Fatalf("resync = %s", got)
	}

	r.feed(`Space.Shields {"q":4294967297,"f":{"hp":40}}`) // epoch 1, seq 1
	r.feed(`Space.Shields {"q":4294967298,"p":{"hp":38}}`)
	r.feed(`Space.Shields {"q":4294967298,"p":{"hp":1}}`) // duplicate
	r.feed(`Space.Shields {"q":4294967297,"f":{"hp":2}}`) // old snapshot
	if v, _ := r.c.Doc("s1", "Space.Shields"); v.(map[string]any)["hp"] != 38.0 {
		t.Fatalf("after duplicate and old: %v", v)
	}

	r.clk.Advance(2 * time.Second)
	r.feed(`Space.Shields {"q":4294967301,"p":{"hp":5}}`) // seq 3 and 4 lost: a gap
	want := `GNext.Resync {"have":4294967298,"pkg":"Space.Shields"}`
	if got := r.one("GNext.Resync "); got != want {
		t.Fatalf("gap resync = %s, want %s", got, want)
	}
	r.feed(`Space.Shields {"q":4294967302,"p":{"hp":6}}`) // desynced: dropped
	if v, _ := r.c.Doc("s1", "Space.Shields"); v.(map[string]any)["hp"] != 38.0 {
		t.Fatalf("patch applied while desynced: %v", v)
	}

	// A snapshot of the next epoch clears the desync (epoch 2, seq 1).
	r.feed(`Space.Shields {"q":8589934593,"f":{"hp":99}}`)
	if v, _ := r.c.Doc("s1", "Space.Shields"); v.(map[string]any)["hp"] != 99.0 {
		t.Fatalf("epoch snapshot: %v", v)
	}
	r.feed(`Space.Shields {"q":8589934594,"p":{"hp":100}}`)
	if v, _ := r.c.Doc("s1", "Space.Shields"); v.(map[string]any)["hp"] != 100.0 {
		t.Fatalf("patch after epoch snapshot: %v", v)
	}
}

func TestIntegrityRejectsBadCounters(t *testing.T) {
	r := newRig(t, Options{Integrity: true})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))
	r.feed(`Space.Shields {"q":9007199254740992,"f":{"hp":1}}`) // 2^53
	r.feed(`Space.Shields {"q":1.5,"f":{"hp":1}}`)
	r.feed(`Space.Shields {"q":4294967296,"f":{"hp":1}}`) // seq 0
	if _, ok := r.c.Doc("s1", "Space.Shields"); ok {
		t.Fatal("a message with a bad counter was applied")
	}
	if len(r.errs) != 3 {
		t.Fatalf("errs = %v", r.errs)
	}
}

func TestMessagesReachListenersByName(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	var exact, under []string
	cancel := r.c.OnGMCP("s1", "Space.Event.Hit", func(n string, b json.RawMessage) { exact = append(exact, n+" "+string(b)) })
	r.c.OnGMCP("s1", "Space.Event.*", func(n string, b json.RawMessage) { under = append(under, n+" "+string(b)) })

	r.feed(`Space.Event.Hit {"strength":0.4}`)
	r.feed(`space.event.hit [1]`) // names match without regard to case
	r.feed(`Space.Event.Alarm`)   // its name alone: no body
	r.feed(`Space.Event {"a":1}`) // not under the prefix
	if !slices.Equal(exact, []string{`Space.Event.Hit {"strength":0.4}`, `space.event.hit [1]`}) {
		t.Fatalf("exact = %q", exact)
	}
	if len(under) != 3 || under[2] != "Space.Event.Alarm " {
		t.Fatalf("under = %q", under)
	}
	cancel()
	r.feed(`Space.Event.Hit {}`)
	if len(exact) != 2 {
		t.Fatal("cancelled listener still called")
	}
	var any []string
	r.c.OnGMCP("s1", "*", func(n string, _ json.RawMessage) { any = append(any, n) })
	for _, p := range []string{`Core.Ping`, `Char.Login.Default {}`, `GNext.Sound.Play {}`, `Space.Shields {}`} {
		r.feed(p)
	}
	if !slices.Equal(any, []string{"Space.Shields"}) {
		t.Fatalf("Core, Char.Login and GNext are never heard: %q", any)
	}
}

func TestEventNoticesAreShown(t *testing.T) {
	r := newRig(t, Options{})
	r.feed(`Space.Event.Hit {"notice":"before the welcome"}`)
	r.welcome(welcomeBody)
	r.feed(`Space.Event.Hit {"notice":"The hull is struck."}`)
	r.feed(`Space.Event.Hit {"strength":1}`)
	r.feed(`Space.Hull {"notice":"not an event"}`)
	r.feed(`GNext.Event {"type":"notice","text":"the old wrapper"}`)
	if !slices.Equal(r.shows, []string{"The hull is struck."}) || len(r.errs) != 0 {
		t.Fatalf("shown = %q, errs = %v", r.shows, r.errs)
	}
}

func TestListenedNamesAreInCoreSupports(t *testing.T) {
	r := newRig(t, Options{})
	set := func(names ...string) {
		t.Helper()
		if err := r.c.SetListen("s1", names, false); err != nil {
			t.Fatal(err)
		}
	}
	set("Space.Event.*", "Crew.Event.Hurt", "Core.Ping", "Char.Login.*", "GNext.*")
	if got := r.one("Core.Supports."); got != `Core.Supports.Add ["Crew.Event.Hurt 1","Space.Event 1"]` {
		t.Fatal(got)
	}
	set("Space.Event.*", "Space.Event") // one entry for both
	if got := r.one("Core.Supports."); got != `Core.Supports.Remove ["Crew.Event.Hurt"]` {
		t.Fatal(got)
	}
	if err := r.c.Renew("s1"); err != nil {
		t.Fatal(err)
	}
	if got := r.take("Core.Supports."); len(got) != 2 || got[0] != `Core.Supports.Remove ["GNext"]` ||
		!strings.Contains(got[1], `"GNext 1"`) || !strings.Contains(got[1], `"Space.Event 1"`) {
		t.Fatalf("greeting again = %q", got)
	}
	set()
	if got := r.one("Core.Supports."); got != `Core.Supports.Remove ["Space.Event"]` {
		t.Fatal(got)
	}
	// a name something else asks for is not withdrawn with the listener
	_ = r.g.AddSupportsAs("s1", "other", "Extra 2")
	r.take("Core.Supports.")
	set("Extra.*")
	set()
	if got := r.take("Core.Supports."); len(got) != 0 {
		t.Fatalf("sent %q", got)
	}
	// a relayed session tells its relay instead
	if err := r.c.SetListen("s1", []string{"Space.Event.*"}, true); err != nil {
		t.Fatal(err)
	}
	if got := r.one("GNext.Relay.Listen "); got != `GNext.Relay.Listen {"names":["Space.Event.*"]}` {
		t.Fatal(got)
	}
}

func TestPlacesAreDataAndReplaceWhole(t *testing.T) {
	r := newRig(t, Options{Layout: true})
	r.welcome(welcomeBody)
	if _, ok := r.c.Places("s1"); ok {
		t.Fatal("places before any Player.Place document")
	}
	// the server pushes it: nothing is subscribed (ADR 0017)
	r.feed(`Player.Place {"places":[` +
		`{"kind":"ship","id":"ss-booty-king","label":"SS Booty King","theme":"federation"},` +
		`{"kind":"console","id":"operations","ship":"ss-booty-king"}]}`)
	got, ok := r.c.Places("s1")
	if !ok || len(got) != 2 || got[0].Kind != "ship" || got[0].Theme != "federation" || got[1].Ship != "ss-booty-king" {
		t.Fatalf("places = %+v ok=%v", got, ok)
	}

	// A change replaces the whole list: the old entries are gone, not merged.
	r.feed(`Player.Place {"p":{"places":[{"kind":"room","id":"transporter"}]}}`)
	got, _ = r.c.Places("s1")
	if len(got) != 1 || got[0].ID != "transporter" {
		t.Fatalf("after patch: %+v", got)
	}

	// Empty is valid: no screens, the textport only.
	r.feed(`Player.Place {"p":{"places":[]}}`)
	got, ok = r.c.Places("s1")
	if !ok || got == nil || len(got) != 0 {
		t.Fatalf("empty places = %+v ok=%v", got, ok)
	}
}

// With integrity on, Player.Place still arrives plain: integrity wraps only what the client subscribes to.
func TestPlacesArePlainUnderIntegrity(t *testing.T) {
	r := newRig(t, Options{Layout: true, Integrity: true})
	r.welcome(`{"edition":1,"limits":{},"features":{"GNext.Integrity":1}}`)
	r.feed(`Player.Place {"places":[{"kind":"room","id":"bridge-view"}]}`)
	got, ok := r.c.Places("s1")
	if !ok || len(got) != 1 || got[0].ID != "bridge-view" {
		t.Fatalf("places = %+v ok=%v", got, ok)
	}
	r.feed(`Player.Place {"p":{"places":[]}}`)
	if got, _ = r.c.Places("s1"); len(got) != 0 {
		t.Fatalf("after patch: %+v", got)
	}
}

// The server's list of subscriptions never names Player.Place: the places keep arriving after it.
func TestPlacesSurviveSubscribed(t *testing.T) {
	r := newRig(t, Options{Layout: true})
	r.welcome(welcomeBody)
	r.feed(`Player.Place {"places":[{"kind":"room","id":"bridge-view"}]}`)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))
	if got, ok := r.c.Places("s1"); !ok || len(got) != 1 {
		t.Fatalf("places lost: %+v ok=%v", got, ok)
	}
	r.feed(`Player.Place {"places":[{"kind":"room","id":"bridge-view"},{"kind":"console","id":"tactical"}]}`)
	if got, _ := r.c.Places("s1"); len(got) != 2 {
		t.Fatalf("places after a change: %+v", got)
	}
}

// A game clears a document with an empty whole one ({"f":{}}) and may send it again later: nothing stale is kept.
func TestEmptyWholeDocumentClearsAndRefills(t *testing.T) {
	r := newRig(t, Options{Integrity: true})
	r.welcome(`{"edition":1,"limits":{},"features":{"GNext.Integrity":1}}`)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Ship.Status"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Ship.Status"))
	doc := func() map[string]any {
		v, _ := r.c.Doc("s1", "Space.Ship.Status")
		m, _ := v.(map[string]any)
		return m
	}
	r.feed(`Space.Ship.Status {"q":4294967297,"f":{"name":"Enterprise","hull":{"cur":7}}}`)
	r.feed(`Space.Ship.Status {"q":4294967298,"f":{}}`)
	if got := doc(); len(got) != 0 {
		t.Fatalf("after the clear: %v", got)
	}
	r.feed(`Space.Ship.Status {"q":4294967299,"f":{"name":"Hoard"}}`)
	if got := doc(); len(got) != 1 || got["name"] != "Hoard" {
		t.Fatalf("after the refill: %v", got)
	}
}

func TestCommandMatchesReplyByID(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)

	var replies []Reply
	var errs []error
	cb := func(rep Reply, err error) { replies = append(replies, rep); errs = append(errs, err) }

	id, err := r.c.Command("s1", "item.get", map[string]any{"item": "42"}, CmdOpts{}, cb)
	if err != nil || id != 1 {
		t.Fatalf("Command: id=%d err=%v", id, err)
	}
	if got := r.one("GNext.Cmd "); got != `GNext.Cmd {"args":{"item":"42"},"cmd":"item.get","id":1}` {
		t.Fatalf("sent %s", got)
	}
	id2, _ := r.c.Command("s1", "item.get", map[string]any{"item": "7"}, CmdOpts{}, cb)
	if id2 != 2 {
		t.Fatalf("second id = %d", id2)
	}
	r.take("GNext.Cmd ")

	r.feed(`GNext.Cmd.Reply {"id":2,"ok":false,"err":"stale_epoch","hint":"Look again."}`)
	r.feed(`GNext.Cmd.Reply {"id":99,"ok":true}`) // unknown id: ignored
	r.feed(`GNext.Cmd.Reply {"id":1,"ok":true,"result":{"n":1}}`)

	if len(replies) != 2 {
		t.Fatalf("replies = %+v", replies)
	}
	if replies[0].ID != 2 || replies[0].OK || replies[0].Err != "stale_epoch" || replies[0].Hint != "Look again." {
		t.Fatalf("first reply = %+v", replies[0])
	}
	if replies[1].ID != 1 || !replies[1].OK || string(replies[1].Result) != `{"n":1}` {
		t.Fatalf("second reply = %+v", replies[1])
	}
	for _, e := range errs {
		if e != nil {
			t.Fatalf("unexpected error %v", e)
		}
	}
}

func TestCommandLocalRefusals(t *testing.T) {
	r := newRig(t, Options{})
	if _, err := r.c.Command("s1", "item.get", nil, CmdOpts{}, func(Reply, error) {}); !errors.Is(err, ErrNotWelcomed) {
		t.Fatalf("before welcome: %v", err)
	}
	r.welcome(welcomeBody)
	// no catalogue (ADR 0014): a well formed verb is the game's to answer
	if _, err := r.c.Command("s1", "item.nope", nil, CmdOpts{}, func(Reply, error) {}); err != nil {
		t.Fatalf("verb the welcome never listed: %v", err)
	}
	r.take("GNext.Cmd ")
	if _, err := r.c.Command("s1", "Item.Get", nil, CmdOpts{}, func(Reply, error) {}); !errors.Is(err, CodeUnknownCmd) {
		t.Fatalf("bad verb form: %v", err)
	}
	if len(r.take("GNext.Cmd ")) != 0 {
		t.Fatal("a refused command was sent")
	}
}

func TestCommandTimesOutOnTick(t *testing.T) {
	r := newRig(t, Options{CmdTimeout: 3 * time.Second})
	r.welcome(welcomeBody)
	var got error
	_, _ = r.c.Command("s1", "item.get", map[string]any{"item": "1"}, CmdOpts{}, func(_ Reply, err error) { got = err })
	r.clk.Advance(2 * time.Second)
	r.c.Tick()
	if got != nil {
		t.Fatalf("timed out early: %v", got)
	}
	r.clk.Advance(time.Second)
	r.c.Tick()
	if !errors.Is(got, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", got)
	}
}

func TestResetFailsPendingCommands(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	var got error
	_, _ = r.c.Command("s1", "item.get", map[string]any{"item": "1"}, CmdOpts{}, func(_ Reply, err error) { got = err })
	r.c.Reset("s1")
	if !errors.Is(got, ErrSessionReset) {
		t.Fatalf("err = %v, want ErrSessionReset", got)
	}
}

func TestCommandCarriesLastIntegrityEpoch(t *testing.T) {
	r := newRig(t, Options{Integrity: true})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.subscribed(entry("Space.Shields"))
	r.feed(`Space.Shields {"q":8589934593,"f":{"hp":1}}`) // epoch 2

	_, _ = r.c.Command("s1", "item.get", map[string]any{"item": "1"}, CmdOpts{}, func(Reply, error) {})
	if got := r.one("GNext.Cmd "); !strings.Contains(got, `"epoch":2`) {
		t.Fatalf("command without the current epoch: %s", got)
	}
}

func TestNoCatalogueAllowsAnyVerb(t *testing.T) {
	r := newRig(t, Options{})
	r.feed(`GNext.Core.Welcome {"edition":1,"limits":{}}`)
	r.take("GNext.Core.Client ")
	if _, err := r.c.Command("s1", "item.get", nil, CmdOpts{}, func(Reply, error) {}); err != nil {
		t.Fatalf("no catalogue: %v", err)
	}
}

func TestDetachForgetsTheSession(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	_ = r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"})
	r.take("GNext.Subscribe ")
	r.c.Detach("s1")
	if _, ok := r.c.Welcome("s1"); ok {
		t.Fatal("welcome kept after Detach")
	}
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"}); !errors.Is(err, ErrNotAttached) {
		t.Fatalf("after Detach: %v", err)
	}
}

func TestCoreClientNamesOnlyTheUnsupportedParts(t *testing.T) {
	r := newRig(t, Options{Layout: true, Packages: true, Frames: true})
	r.feed("GNext.Core.Welcome " + welcomeBody)
	if got := r.one("GNext.Core.Client "); got != `GNext.Core.Client {"classes":["text"],"unsupported":["GNext.Package.Upload","GNext.Sound"]}` {
		t.Fatalf("got %s", got)
	}
	// a part switched on for the session (the terminal bell) is sent again as a change
	if err := r.c.SetPart("s1", PartSound, true); err != nil {
		t.Fatal(err)
	}
	if got := r.one("GNext.Core.Client "); got != `GNext.Core.Client {"classes":["text"],"unsupported":["GNext.Package.Upload"]}` {
		t.Fatalf("sound on: %s", got)
	}
	if err := r.c.SetPart("s1", PartSound, true); err != nil || len(r.take("GNext.Core.Client ")) != 0 {
		t.Fatalf("no change, nothing sent (err %v)", err)
	}
	if err := r.c.SetPart("s1", PartSound, false); err != nil {
		t.Fatal(err)
	}
	if got := r.one("GNext.Core.Client "); !strings.Contains(got, `"GNext.Sound"`) {
		t.Fatalf("sound off: %s", got)
	}
}

func TestServerUnsupportedPartsAreNotSentTo(t *testing.T) {
	r := newRig(t, Options{Layout: true, Packages: true, Upload: true})
	r.welcome(`{"edition":1,"limits":{},"unsupported":["GNext.Cmd","GNext.Subscribe","GNext.Package.Upload"]}`)
	if !r.c.ServerLacks("s1", PartCmd) || r.c.ServerLacks("s1", PartLayout) {
		t.Fatal("ServerLacks does not read the welcome")
	}
	if _, err := r.c.Command("s1", "item.get", nil, CmdOpts{}, func(Reply, error) {}); !errors.Is(err, ErrServerLacks) {
		t.Fatalf("command: %v", err)
	}
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"}); !errors.Is(err, ErrServerLacks) {
		t.Fatalf("subscribe: %v", err)
	}
	if err := r.c.Send("s1", "GNext.Package.Upload.Chunk", map[string]any{"id": 1}); !errors.Is(err, ErrServerLacks) {
		t.Fatalf("upload: %v", err)
	}
	if err := r.c.Send("s1", "GNext.Package.State", map[string]any{"id": "x"}); err != nil {
		t.Fatalf("a part the server has: %v", err)
	}
	if len(r.take("GNext.Cmd ")) != 0 || len(r.take("GNext.Subscribe ")) != 0 || len(r.take("GNext.Package.Upload")) != 0 {
		t.Fatal("a message of an unsupported part was sent")
	}
}

func TestOrdinaryPackagesAreAskedForWithCoreSupports(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	var seen []any
	r.c.OnData("s1", "Char.Vitals", func(d any) { seen = append(seen, d) })
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Char.Vitals"}, SubReq{Pkg: "Room.Info"}); err != nil {
		t.Fatal(err)
	}
	if got := r.take("GNext.Subscribe "); len(got) != 0 {
		t.Fatalf("an ordinary package was subscribed: %q", got)
	}
	if got := r.one("Core.Supports."); got != `Core.Supports.Add ["Char.Vitals 1","Room.Info 1"]` {
		t.Fatalf("supports = %s", got)
	}
	// no GNext.Subscribed reply is awaited: the document is the message body, whole each time
	r.feed(`Char.Vitals {"hp":40,"maxhp":60}`)
	r.feed(`char.vitals {"hp":38}`)
	v, ok := r.c.Doc("s1", "Char.Vitals")
	if b, _ := json.Marshal(v); !ok || string(b) != `{"hp":38}` || len(seen) != 2 {
		t.Fatalf("doc = %s ok=%v seen=%d", b, ok, len(seen))
	}
	// never patched: an object with p only is the document
	r.feed(`Char.Vitals {"p":{"hp":1}}`)
	if v, _ := r.c.Doc("s1", "Char.Vitals"); v.(map[string]any)["p"] == nil {
		t.Fatalf("patch applied to an ordinary package: %v", v)
	}
	if len(r.take("GNext.Resync ")) != 0 || len(r.errs) != 0 {
		t.Fatalf("resync or error for an ordinary package: %v", r.errs)
	}
	// it does not count against max_subs, and survives a new session without asking again
	r.c.Reset("s1")
	r.feed("GNext.Core.Welcome " + welcomeBody)
	if len(r.take("GNext.Subscribe ")) != 0 {
		t.Fatal("a fresh session asked for an ordinary package with GNext.Subscribe")
	}
	if err := r.c.Unsubscribe("s1", "Room.Info"); err != nil {
		t.Fatal(err)
	}
	if got := r.one("Core.Supports."); got != `Core.Supports.Remove ["Room.Info"]` {
		t.Fatalf("supports = %s", got)
	}
	if len(r.take("GNext.Unsubscribe ")) != 0 {
		t.Fatal("GNext.Unsubscribe for an ordinary package")
	}
}

func TestOrdinaryPackagesOfARelayedDisplayAreToldToTheRelay(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	if err := r.c.SetListen("s1", []string{"Space.Event.*"}, true); err != nil {
		t.Fatal(err)
	}
	r.take("GNext.Relay.Listen ")
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Char.Vitals"}); err != nil {
		t.Fatal(err)
	}
	if got := r.one("GNext.Relay.Listen "); got != `GNext.Relay.Listen {"names":["Char.Vitals","Space.Event.*"]}` {
		t.Fatalf("told the relay: %s", got)
	}
	if len(r.take("Core.Supports.")) != 0 || len(r.take("GNext.Subscribe ")) != 0 {
		t.Fatal("a relayed display sent Core.Supports or GNext.Subscribe")
	}
}

// ADR 0015: a server reports a kept upload with GNext.Package.State {state:"stored"}; the client
// reads it like any GNext message it does not answer.
func TestPackageStateStoredFromAServerIsAccepted(t *testing.T) {
	r := newRig(t, Options{Packages: true})
	r.welcome(welcomeBody)
	var got []string
	r.c.OnMessage("s1", "GNext.Package.State", func(b json.RawMessage) { got = append(got, string(b)) })
	r.feed(`GNext.Package.State {"id":"dev/me/pack","version":"1.0.0","state":"stored"}`)
	if len(got) != 1 || !strings.Contains(got[0], `"state":"stored"`) || len(r.errs) != 0 {
		t.Fatalf("got %q errs %v", got, r.errs)
	}
}

// ADR 0014: there is no catalogue. A server that still sends commands in its welcome, or a client
// that sends "text" are read as any unknown field is: ignored.
func TestOldCatalogueInAWelcomeIsIgnored(t *testing.T) {
	r := newRig(t, Options{})
	r.feed(`GNext.Core.Welcome {"edition":1,"limits":{},"commands":[{"name":"item.get","mutating":true,"text":"get {item}"}]}`)
	r.take("GNext.Core.Client ")
	if _, ok := r.c.Welcome("s1"); !ok || len(r.errs) != 0 {
		t.Fatalf("welcome kept %v, errs %v", ok, r.errs)
	}
	if _, err := r.c.Command("s1", "anything.at_all", nil, CmdOpts{}, func(Reply, error) {}); err != nil {
		t.Fatal(err)
	}
	if got := r.one("GNext.Cmd "); strings.Contains(got, `"text"`) {
		t.Fatalf("text field sent: %s", got)
	}
}

// ADR 0007: a game must not send a name under GNext.Relay.; a client that gets one ignores it.
func TestRelayNameFromAGameIsIgnored(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	var heard []string
	r.c.OnGMCP("s1", "*", func(n string, _ json.RawMessage) { heard = append(heard, n) })
	r.feed(`GNext.Relay.Listen {"names":["Char.Vitals"]}`)
	r.feed(`GNext.Relay.Other {}`)
	if len(r.tx.sent) != 0 || len(r.errs) != 0 || len(heard) != 0 {
		t.Fatalf("sent %q errs %v heard %q", r.tx.sent, r.errs, heard)
	}
	if got := r.c.Subscribed("s1"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// SPEC.2 2.4.1 (ADR 0017): timeout is in whole seconds, sent only when it is not the 30 s default; args are
// at most 4096 bytes.
func TestCommandTimeoutFieldAndArgsLimit(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	_, _ = r.c.Command("s1", "item.get", map[string]any{}, CmdOpts{}, func(Reply, error) {})
	if got := r.one("GNext.Cmd "); strings.Contains(got, "timeout") {
		t.Fatalf("the default timeout is not sent: %s", got)
	}
	_, _ = r.c.Command("s1", "item.get", map[string]any{}, CmdOpts{Timeout: 90 * time.Second}, func(Reply, error) {})
	if got := r.one("GNext.Cmd "); !strings.Contains(got, `"timeout":90`) {
		t.Fatalf("timeout missing: %s", got)
	}
	big := map[string]any{"x": strings.Repeat("a", MaxCmdArgs)}
	if _, err := r.c.Command("s1", "item.get", big, CmdOpts{}, func(Reply, error) {}); !errors.Is(err, ErrArgsTooBig) {
		t.Fatalf("big args: %v", err)
	}
}

// ADR 0017: GNext.Layout and GNext.Package are core and are never named unsupported.
func TestCorePartsAreNeverNamedUnsupported(t *testing.T) {
	r := newRig(t, Options{})
	for _, p := range r.c.Unsupported("s1") {
		if p == PartLayout || p == PartPackage {
			t.Fatalf("core part named: %v", p)
		}
	}
	_ = r.c.SetPart("s1", PartLayout, false)
	for _, p := range r.c.Unsupported("s1") {
		if p == PartLayout {
			t.Fatal("SetPart named a core part")
		}
	}
}
