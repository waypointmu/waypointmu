// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/swp/proto"

	"github.com/waypointmu/waypointmu/app/debugroute"
)

// Remote DevTools end to end: the window's debug router, the attach service's link (feature
// devtools) and a host engine with a debug server whose hub names the world by its own name.

type dtRig struct {
	r      *rig
	s      *Service
	router *debugroute.Router
	hub    *devtools.Hub
	policy atomic.Value // debug.Policy
	sq     string

	mu  sync.Mutex
	got []debugroute.Out
}

func newDtRig(t *testing.T, policy debug.Policy) *dtRig {
	d := &dtRig{r: newRig(t)}
	d.policy.Store(policy)
	d.r.e.addSession("s1")
	d.r.e.mu.Lock()
	d.r.e.sessions["s1"].info.Name = "Achaea" // the host's hub names the session by its world
	d.r.e.mu.Unlock()
	d.r.e.line("s1", "Welcome", proto.KindGame)
	d.hub = devtools.NewHub(devtools.Options{Client: "host"})
	d.hub.RegisterEval("tf", func(session, code string) devtools.Result {
		return devtools.Result{Lang: "tf", Session: session, Code: code, Values: []devtools.Value{{Type: "tf", Text: "ran in " + session}}}
	})
	d.hub.Log(devtools.LogEntry{Session: "Achaea", Text: "a host log line"})
	dsrv := debug.NewServer(debug.Options{
		Run:    func(f func()) error { return d.r.e.loop.Do(context.Background(), f) },
		Hub:    d.hub,
		Policy: func() debug.Policy { return d.policy.Load().(debug.Policy) },
	})
	d.r.e.srv.Debug = func() *debug.Server {
		if d.policy.Load().(debug.Policy) == debug.PolicyOff {
			return nil // devtools_remote off: the feature is not offered
		}
		return dsrv
	}
	w := &window{}
	d.router = debugroute.New(nil, func() debugroute.Remote { return d.s })
	d.s = New(Options{Config: &memConfig{}, Secrets: newMemory(), Emit: w.emit,
		OnDevtools: d.router.FromRemote, OnLinkDown: d.router.LinkLost})
	t.Cleanup(d.s.Close)
	pr, err := d.s.Pair(d.r.host, d.r.port, "home", d.r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	d.sq = pr.ID
	eventually(t, "attached", func() bool { return strings.Contains(w.text(Join(d.sq, "s1")), "Welcome") })
	return d
}

func (d *dtRig) view() *debugroute.View {
	return d.router.View("test", func(o debugroute.Out) {
		d.mu.Lock()
		d.got = append(d.got, o)
		d.mu.Unlock()
	})
}

// answer waits for the answer to id.
func (d *dtRig) answer(t *testing.T, id int64) debug.Message {
	t.Helper()
	var m debug.Message
	eventually(t, "the answer", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		for _, o := range d.got {
			if o.Msg.ID == id && o.Msg.Method == "" {
				if o.Target != d.sq {
					t.Errorf("answer from %q, want %q", o.Target, d.sq)
				}
				m = o.Msg
				return true
			}
		}
		return false
	})
	return m
}

func TestRemoteDevtoolsRoutesAndRenames(t *testing.T) {
	d := newDtRig(t, debug.PolicyOperator)
	v := d.view()
	defer v.Close()
	win := Join(d.sq, "s1")

	v.Send(d.sq, []byte(`{"id":1,"method":"Protocol.hello"}`))
	if m := d.answer(t, 1); m.Error != nil || !strings.Contains(string(m.Result), `"version":1`) {
		t.Fatalf("hello: %+v %s", m.Error, m.Result)
	}

	// the Console on the host: the window's id goes out as the host's name and comes back
	v.Send(d.sq, []byte(`{"id":2,"method":"Runtime.evaluate","params":{"lang":"tf","session":"`+win+`","code":"/echo hi"}}`))
	m := d.answer(t, 2)
	var res devtools.Result
	if m.Error != nil || json.Unmarshal(m.Result, &res) != nil {
		t.Fatalf("evaluate: %+v %s", m.Error, m.Result)
	}
	if res.Session != win || len(res.Values) != 1 || res.Values[0].Text != "ran in Achaea" {
		t.Fatalf("evaluate result %+v", res)
	}

	// the streams: the snapshot and later messages name the window's id
	v.Send(d.sq, []byte(`{"id":3,"method":"Stream.subscribe","params":{"session":"`+win+`"}}`))
	m = d.answer(t, 3)
	var snap devtools.Snapshot
	if m.Error != nil || json.Unmarshal(m.Result, &snap) != nil {
		t.Fatalf("subscribe: %+v %s", m.Error, m.Result)
	}
	if len(snap.Logs) != 2 || snap.Logs[0].Session != win || snap.Logs[0].Text != "a host log line" || snap.Logs[1].Result == nil || snap.Logs[1].Result.Session != win {
		t.Fatalf("snapshot logs %+v", snap.Logs)
	}
	d.hub.Log(devtools.LogEntry{Session: "Achaea", Text: "later"})
	eventually(t, "the stream message, renamed", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		for _, o := range d.got {
			if o.Msg.Method == "Stream.msg" && o.Target == d.sq {
				var dm devtools.Msg
				if json.Unmarshal(o.Msg.Params, &dm) == nil && dm.Log != nil && dm.Log.Text == "later" {
					return dm.Log.Session == win
				}
			}
		}
		return false
	})
}

func TestRemoteDevtoolsOffIsForbidden(t *testing.T) {
	d := newDtRig(t, debug.PolicyOff)
	v := d.view()
	defer v.Close()
	v.Send(d.sq, []byte(`{"id":7,"method":"Context.list"}`))
	m := d.answer(t, 7)
	if m.Error == nil || m.Error.Code != debug.ErrForbidden || m.Error.Message != debugroute.NoRemoteDebug {
		t.Fatalf("got %+v", m.Error)
	}
}

func TestRemoteDevtoolsOperatorUnderAdminPolicyIsForbidden(t *testing.T) {
	d := newDtRig(t, debug.PolicyAdmin) // the test pairs an operator head
	v := d.view()
	defer v.Close()
	v.Send(d.sq, []byte(`{"id":8,"method":"Context.list"}`))
	m := d.answer(t, 8)
	if m.Error == nil || m.Error.Code != debug.ErrForbidden || !strings.HasPrefix(m.Error.Message, debugroute.NoRemoteDebug) {
		t.Fatalf("got %+v", m.Error)
	}
}

func TestRemoteDevtoolsUnknownSquatter(t *testing.T) {
	d := newDtRig(t, debug.PolicyOperator)
	v := d.view()
	defer v.Close()
	v.Send("nosuch", []byte(`{"id":9,"method":"Context.list"}`))
	eventually(t, "the failure", func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		for _, o := range d.got {
			if o.Msg.ID == 9 {
				return o.Target == "nosuch" && o.Msg.Error != nil && o.Msg.Error.Code == debug.ErrUnavailable
			}
		}
		return false
	})
}
