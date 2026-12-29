// SPDX-License-Identifier: GPL-3.0-or-later

package debugroute

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/devtools"
)

type rec struct {
	mu  sync.Mutex
	got []Out
}

func (r *rec) send(o Out) { r.mu.Lock(); r.got = append(r.got, o); r.mu.Unlock() }

func (r *rec) wait(t *testing.T, id int64) Out {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		for _, o := range r.got {
			if o.Msg.ID == id && o.Msg.Method == "" {
				r.mu.Unlock()
				return o
			}
		}
		r.mu.Unlock()
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no answer to %d", id)
	return Out{}
}

type fakeRemote struct {
	mu     sync.Mutex
	sent   []debug.Message
	agreed bool
}

func (f *fakeRemote) Devtools(sq string, m debug.Message) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
	return f.agreed, nil
}
func (f *fakeRemote) HostSession(id string) (string, string, bool) {
	if id == "@h/7" {
		return "h", "Achaea", true
	}
	return "", "", false
}
func (f *fakeRemote) WindowSession(sq, name string) string {
	if sq == "h" && name == "Achaea" {
		return "@h/7"
	}
	return "@" + sq + "/" + name
}

func TestLocalTarget(t *testing.T) {
	hub := devtools.NewHub(devtools.Options{})
	srv := debug.NewServer(debug.Options{Hub: hub})
	r := New(func(name string, send func(debug.Message)) (*debug.Session, error) {
		return srv.Connect(debug.Principal{Role: debug.RoleLocal, Name: name}, send)
	}, nil)
	var got rec
	v := r.View("t", got.send)
	defer v.Close()
	v.Send("", []byte(`{"id":1,"method":"Protocol.hello"}`))
	if o := got.wait(t, 1); o.Target != "" || o.Msg.Error != nil {
		t.Fatalf("%+v", o)
	}
	v.Send("", []byte(`{"id":2,"method":"Debugger.stopScript","params":{"ctx":"tf"}}`))
	if o := got.wait(t, 2); o.Msg.Error != nil || string(o.Msg.Result) != `{"stopped":0}` {
		t.Fatalf("%+v %s", o.Msg.Error, o.Msg.Result)
	}
	v.Send("", []byte(`not json`))
	if o := got.wait(t, 0); o.Msg.Error == nil || o.Msg.Error.Code != debug.ErrBadRequest {
		t.Fatalf("%+v", o)
	}
	// no remote engines: a squatter target fails, said
	v.Send("h", []byte(`{"id":3,"method":"Context.list"}`))
	if o := got.wait(t, 3); o.Target != "h" || o.Msg.Error == nil || o.Msg.Error.Code != debug.ErrUnavailable {
		t.Fatalf("%+v", o)
	}
}

func TestRemoteIDsSessionsAndLinkLost(t *testing.T) {
	fr := &fakeRemote{agreed: true}
	r := New(nil, func() Remote { return fr })
	var a, b rec
	va, vb := r.View("a", a.send), r.View("b", b.send)
	defer va.Close()
	defer vb.Close()
	// both views use id 1: the host sees distinct ids, each view gets its own answer
	va.Send("h", []byte(`{"id":1,"method":"Runtime.evaluate","params":{"lang":"tf","session":"@h/7","code":"x"}}`))
	vb.Send("h", []byte(`{"id":1,"method":"Context.list"}`))
	deadline := time.Now().Add(5 * time.Second)
	for {
		fr.mu.Lock()
		n := len(fr.sent)
		fr.mu.Unlock()
		if n == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("not sent")
		}
		time.Sleep(2 * time.Millisecond)
	}
	fr.mu.Lock()
	sent := append([]debug.Message(nil), fr.sent...)
	fr.mu.Unlock()
	if sent[0].ID == sent[1].ID {
		t.Fatal("the host got the same id twice")
	}
	var ev *debug.Message
	for i := range sent {
		if sent[i].Method == "Runtime.evaluate" {
			ev = &sent[i]
		}
	}
	var p map[string]string
	_ = json.Unmarshal(ev.Params, &p)
	if p["session"] != "Achaea" || p["code"] != "x" {
		t.Fatalf("params %s", ev.Params)
	}
	res, _ := json.Marshal(devtools.Result{Lang: "tf", Session: "Achaea", Code: "x"})
	r.FromRemote("h", debug.Message{ID: ev.ID, Result: res})
	o := a.wait(t, 1)
	var got devtools.Result
	_ = json.Unmarshal(o.Msg.Result, &got)
	if got.Session != "@h/7" {
		t.Fatalf("result %+v", got)
	}
	// an event goes to every view that talks to the host
	r.FromRemote("h", debug.Message{Method: "Context.created", Params: json.RawMessage(`{"id":"tf"}`)})
	for _, x := range []*rec{&a, &b} {
		deadline := time.Now().Add(time.Second)
		for {
			x.mu.Lock()
			n := 0
			for _, o := range x.got {
				if o.Msg.Method == "Context.created" {
					n++
				}
			}
			x.mu.Unlock()
			if n == 1 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("event not delivered")
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	// the link drops: b's command still waiting is answered
	r.LinkLost("h")
	if o := b.wait(t, 1); o.Msg.Error == nil || o.Msg.Error.Code != debug.ErrUnavailable {
		t.Fatalf("%+v", o)
	}
}

func TestRemoteNotAgreed(t *testing.T) {
	r := New(nil, func() Remote { return &fakeRemote{} })
	var a rec
	v := r.View("a", a.send)
	defer v.Close()
	v.Send("h", []byte(`{"id":4,"method":"Context.list"}`))
	if o := a.wait(t, 4); o.Msg.Error == nil || o.Msg.Error.Code != debug.ErrForbidden || o.Msg.Error.Message != NoRemoteDebug {
		t.Fatalf("%+v", o)
	}
}
