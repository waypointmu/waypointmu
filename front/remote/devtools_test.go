// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/debug"
	"github.com/itsnotyoutoday/waypointmu/devtools"
)

type dtClient struct {
	mu  sync.Mutex
	got []debug.Message
}

func (c *dtClient) on(m debug.Message) {
	c.mu.Lock()
	c.got = append(c.got, m)
	c.mu.Unlock()
}

func (c *dtClient) find(f func(debug.Message) bool) (debug.Message, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range c.got {
		if f(m) {
			return m, true
		}
	}
	return debug.Message{}, false
}

func TestRemoteDevtools(t *testing.T) {
	for _, tc := range []struct {
		name, role string
		pol        debug.Policy
		ok         bool
	}{
		{"admin under admin", "admin", debug.PolicyAdmin, true},
		{"operator under admin", "operator", debug.PolicyAdmin, false},
		{"operator under operator", "operator", debug.PolicyOperator, true},
		{"viewer under operator", "viewer", debug.PolicyOperator, false},
		{"admin under off", "admin", debug.PolicyOff, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, true, nil)
			hub := devtools.NewHub(devtools.Options{})
			hub.RegisterEval("tf", func(session, code string) devtools.Result {
				return devtools.Result{Lang: "tf", Session: session, Code: code, Values: []devtools.Value{{Type: "string", Text: "ran on the host"}}}
			})
			dsrv := debug.NewServer(debug.Options{Hub: hub, Policy: func() debug.Policy { return tc.pol }})
			r.e.srv.Debug = func() *debug.Server { return dsrv }
			c := &dtClient{}
			l := r.link(t, &recorder{}, tc.role, func(lc *LinkConfig) { lc.OnDevtools = c.on })
			if err := l.Connect(ctx5(t)); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(l.Info().Features, FeatDevtools) {
				t.Fatalf("devtools not agreed: %v", l.Info().Features)
			}
			params, _ := json.Marshal(map[string]string{"lang": "tf", "session": "Evennia", "code": "/echo hi"})
			if !l.Devtools(debug.Message{ID: 1, Method: "Runtime.evaluate", Params: params}) {
				t.Fatal("Devtools refused")
			}
			var ans debug.Message
			eventually(t, "the answer", func() bool {
				var ok bool
				ans, ok = c.find(func(m debug.Message) bool { return m.ID == 1 })
				return ok
			})
			if !tc.ok {
				if ans.Error == nil || ans.Error.Code != debug.ErrForbidden {
					t.Fatalf("want forbidden, got %+v", ans)
				}
				return
			}
			if ans.Error != nil {
				t.Fatalf("error %+v", ans.Error)
			}
			var res devtools.Result
			_ = json.Unmarshal(ans.Result, &res)
			if len(res.Values) != 1 || res.Values[0].Text != "ran on the host" {
				t.Fatalf("result %s", ans.Result)
			}
			// events come back as devtools.evt
			l.Devtools(debug.Message{ID: 2, Method: "Trace.start", Params: json.RawMessage(`{"kinds":["tf.macro"]}`)})
			eventually(t, "trace started", func() bool {
				_, ok := c.find(func(m debug.Message) bool { return m.ID == 2 })
				return ok
			})
			dsrv.NotifyTrace(debug.TraceEvent{Ctx: "tf", Kind: debug.TraceTFMacro, Phase: debug.PhaseCall, Name: "heal"})
			eventually(t, "the trace event", func() bool {
				_, ok := c.find(func(m debug.Message) bool { return m.Method == "Trace.event" })
				return ok
			})
		})
	}
}

func TestDevtoolsNotServedWithoutDebugger(t *testing.T) {
	r := newRig(t, true, nil)
	l := r.link(t, &recorder{}, "admin", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(l.Info().Features, FeatDevtools) || l.Devtools(debug.Message{ID: 1, Method: "Context.list"}) {
		t.Fatal("devtools agreed by an engine without a debugger")
	}
}
