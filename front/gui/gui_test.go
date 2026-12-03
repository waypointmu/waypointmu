// SPDX-License-Identifier: GPL-3.0-or-later

package gui

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

type emitted struct {
	name string
	data any
}

type recorder struct {
	mu  sync.Mutex
	evs []emitted
}

func (r *recorder) Emit(name string, data any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// what the window receives: the JSON form (Wails marshals event data)
	b, err := json.Marshal(data)
	if err != nil {
		panic(name + ": " + err.Error())
	}
	var v any
	_ = json.Unmarshal(b, &v)
	r.evs = append(r.evs, emitted{name, v})
}

func (r *recorder) all() []emitted {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]emitted(nil), r.evs...)
}

func (r *recorder) named(n string) []any {
	var out []any
	for _, e := range r.all() {
		if e.name == n {
			out = append(out, e.data)
		}
	}
	return out
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func newLoop(t *testing.T) (*core.Loop, func(func())) {
	l := core.NewLoop(core.LoopOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = l.Run(ctx); close(done) }()
	t.Cleanup(func() { _ = l.Close(); cancel(); <-done })
	return l, func(f func()) {
		if err := l.Do(context.Background(), f); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLineWireForm(t *testing.T) {
	l := line.Line{Seq: 7, Session: "w", Time: time.UnixMilli(1234), Spans: []line.Span{
		{Text: "red ", Fg: line.IndexColor(1), Attr: line.Bold},
		{Text: "rgb", Fg: line.RGBColor(0x102030), Bg: line.IndexColor(200), Attr: line.Underline | line.Italic},
		{Text: " link", Link: &line.Link{Kind: line.LinkSend, Action: "look", Hint: "Look"}},
		{Text: " url", Link: &line.Link{Kind: line.LinkURL, URL: "https://example.org"}},
	}}
	w := LineFrom(l, "")
	if w.Kind != KindGame || w.Ts != 1234 || w.Text() != "red rgb link url" {
		t.Fatalf("line %+v", w)
	}
	b, _ := json.Marshal(w)
	want := `{"session":"w","seq":7,"ts":1234,"kind":"game","spans":[{"s":"red ","fg":1,"b":true},{"s":"rgb","fg":"#102030","bg":200,"i":true,"u":true},{"s":" link","link":"look","linkKind":"send","hint":"Look"},{"s":" url","link":"https://example.org","linkKind":"url"}]}`
	if string(b) != want {
		t.Fatalf("json\n got %s\nwant %s", b, want)
	}
	if LineFrom(line.Line{Origin: line.Local}, "").Kind != KindEcho || LineFrom(line.Line{Origin: line.Script}, "").Kind != KindSystem {
		t.Fatal("origin kinds")
	}
}

// The head on a real hub: the snapshot and output reach the window as events, updates follow the
// head's copy, an update out of sequence asks for a resync instead of being shown, and input from
// the window reaches the loop as head.Input.
func TestHeadOnHub(t *testing.T) {
	l, on := newLoop(t)
	rec := &recorder{}
	var hub *head.Hub
	var trees *ui.Trees
	var inputs []head.Input
	var inMu sync.Mutex
	resync := make(chan string, 4)
	on(func() {
		trees = ui.NewTrees(ui.Options{})
		hub = head.NewHub(l, 1, head.Options{
			Snapshot: func(head.Info) []head.Message {
				return []head.Message{{Class: head.Model, Payload: trees.Snapshot("")}}
			},
			OnInput: func(_ head.Info, in head.Input) { inMu.Lock(); inputs = append(inputs, in); inMu.Unlock() },
		})
		trees.Subscribe(func(u ui.Update) { hub.Post(head.Message{Class: head.Entry, Session: "w", Payload: u}) })
	})
	h := NewHead(Options{Emit: rec, Input: hub.Input, OnResync: func(tree string) { resync <- tree }})
	on(func() {
		if err := hub.Attach(h, head.Info{Role: head.Local}); err != nil {
			t.Fatal(err)
		}
	})
	eventually(t, "attach snapshot", func() bool { return len(rec.named(EvSnapshot)) == 1 })

	var tree string
	on(func() {
		var err error
		tree, err = trees.Mount("pkg:t", "w", ui.Surface{Kind: "panel"}, &ui.Node{ID: "root", Widget: "col", Children: []*ui.Node{
			{ID: "hp", Widget: "label", Props: map[string]ui.Value{"text": "100"}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		hub.Post(head.Message{Class: head.Entry, Session: "w", Seq: 1, Payload: line.Line{Seq: 1, Session: "w", Spans: []line.Span{{Text: "hello"}}}})
		hub.Post(head.Message{Class: head.Entry, Session: "w", Seq: 2, Payload: Line{Seq: 2, Session: "w", Kind: KindEcho, Spans: []Span{{S: "look"}}}})
		hub.Post(head.Message{Class: head.State, Session: "w", Key: "session:w", Payload: Event{Name: "session", Data: map[string]any{"id": "w", "state": "connected"}}})
		if err := trees.Apply(tree, []ui.Patch{{Op: ui.OpSetProp, Node: "hp", Prop: "text", Value: "90"}}); err != nil {
			t.Fatal(err)
		}
	})
	eventually(t, "lines, session, update", func() bool {
		return len(rec.named(EvUpdate)) == 2 && len(rec.named("session")) == 1 && countLines(rec) == 2
	})
	snap, _ := h.Model()
	ts, ok := snap.Tree(tree)
	if !ok || ts.Seq != 2 || ts.Root.Children[0].Props["text"] != "90" {
		t.Fatalf("head copy %+v", ts)
	}

	// an update the head did not see the predecessor of: not emitted, resync asked for
	before := len(rec.named(EvUpdate))
	on(func() {
		hub.Post(head.Message{Class: head.Entry, Session: "w", Payload: ui.Update{Tree: tree, Seq: 9, Patches: []ui.Patch{{Op: ui.OpSetProp, Tree: tree, Node: "hp", Prop: "text", Value: "1"}}}})
	})
	select {
	case got := <-resync:
		if got != tree {
			t.Fatalf("resync %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no resync")
	}
	if n := len(rec.named(EvUpdate)); n != before {
		t.Fatalf("out-of-sequence update was emitted (%d -> %d)", before, n)
	}

	// input from the window
	h.SendLine("w", "say hi")
	h.Key("w", "^[[A")
	h.Activate("w", Activation{Tree: tree, Node: "hp", Event: "click"})
	h.Resize("w", 100, 40, false)
	h.Focus("w")
	h.Command("", Command{Name: "connect", Args: map[string]any{"world": "w"}})
	eventually(t, "inputs", func() bool { inMu.Lock(); defer inMu.Unlock(); return len(inputs) == 6 })
	inMu.Lock()
	got := append([]head.Input(nil), inputs...)
	inMu.Unlock()
	if got[0].Kind != head.Line || got[0].Text != "say hi" || got[0].Head != "gui" || got[0].Session != "w" {
		t.Fatalf("line input %+v", got[0])
	}
	if got[1].Kind != head.Key || got[1].Key != "^[[A" {
		t.Fatalf("key %+v", got[1])
	}
	if a, ok := got[2].Data.(Activation); got[2].Kind != head.Click || !ok || a.Node != "hp" {
		t.Fatalf("click %+v", got[2])
	}
	if got[3].Kind != head.Resize || got[3].Caps == nil || got[3].Caps.Cols != 100 || got[3].Caps.Rows != 40 {
		t.Fatalf("resize %+v", got[3])
	}
	if c, ok := got[5].Data.(Command); got[5].Kind != head.WorkspaceCmd || !ok || c.Name != "connect" {
		t.Fatalf("command %+v", got[5])
	}

	// closed: Deliver fails, so the hub drops the head
	on(func() { hub.Detach("gui", "window closed") })
	if c, why := h.Closed(); !c || why != "window closed" {
		t.Fatalf("closed %v %q", c, why)
	}
	if err := h.Deliver([]head.Message{{Payload: Line{}}}); err != ErrClosed {
		t.Fatalf("deliver after close: %v", err)
	}
}

func countLines(r *recorder) int {
	n := 0
	for _, b := range r.named(EvLines) {
		n += len(b.([]any))
	}
	return n
}

// One delivered batch of lines is one event, in order, with lines around other payloads split so
// the order the window sees is the order of the batch.
func TestBatchOrder(t *testing.T) {
	rec := &recorder{}
	h := NewHead(Options{Emit: rec})
	err := h.Deliver([]head.Message{
		{Payload: Line{Seq: 1, Spans: []Span{{S: "a"}}}},
		{Payload: line.Line{Seq: 2, Spans: []line.Span{{Text: "b"}}}},
		{Payload: Event{Name: "bell", Data: map[string]string{"session": "w"}}},
		{Payload: Lines{{Seq: 3}, {Seq: 4}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	evs := rec.all()
	if len(evs) != 3 || evs[0].name != EvLines || evs[1].name != "bell" || evs[2].name != EvLines {
		t.Fatalf("events %+v", evs)
	}
	if len(evs[0].data.([]any)) != 2 || len(evs[2].data.([]any)) != 2 {
		t.Fatalf("batches %+v", evs)
	}
}

// The window manager's arrangement for the GUI head marshals and names each window's tree.
func TestLayoutFromWM(t *testing.T) {
	trees := ui.NewTrees(ui.Options{})
	m, err := wm.New(wm.Options{Trees: trees, Session: "w", Events: func(wm.Event) {}})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 120, H: 40, Supports: func(string) bool { return true }})
	win, err := m.OpenWindow("pkg:t", wm.WindowSpec{ID: "stats", Title: "Stats", Surface: wm.Dock, Dock: "right", Size: wm.Size{W: "30c"}},
		&ui.Node{ID: "root", Widget: "label", Props: map[string]ui.Value{"text": "hp"}})
	if err != nil {
		t.Fatal(err)
	}
	l, err := LayoutFromWM(m, "w", "gui")
	if err != nil {
		t.Fatal(err)
	}
	if l.Session != "w" || l.Head.ID != "gui" || l.Titles[win.Spec.ID] != "Stats" || l.Trees[win.Spec.ID] != win.Tree {
		t.Fatalf("layout %+v", l)
	}
	rec := &recorder{}
	h := NewHead(Options{Emit: rec})
	if err := h.Deliver([]head.Message{{Payload: l}}); err != nil {
		t.Fatal(err)
	}
	if ls := rec.named(EvLayout); len(ls) != 1 {
		t.Fatalf("layout events %+v", rec.all())
	}
	if _, ls := h.Model(); len(ls) != 1 || ls[0].Session != "w" {
		t.Fatalf("model layouts %+v", ls)
	}
}
