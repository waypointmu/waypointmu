// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/line"
)

// mworld is the obviously-correct in-memory model of one world.
type mworld struct {
	lines    []Record // every line ever appended since the last clear/purge, oldest first
	next     uint64
	maxLines int
	inputs   []string
	marks    map[string]uint64
}

type model struct {
	worlds map[string]*mworld
	maxIn  int
}

func (m *model) w(id string) *mworld {
	w := m.worlds[id]
	if w == nil {
		w = &mworld{next: 1, maxLines: 300, marks: map[string]uint64{}}
		m.worlds[id] = w
	}
	return w
}

func (w *mworld) query(q Query) []Record {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	var out []Record
	for _, r := range w.lines {
		if r.Seq <= q.After || (q.Before > 0 && r.Seq >= q.Before) {
			continue
		}
		if w.next-1 >= uint64(w.maxLines) && r.Seq < w.next-uint64(w.maxLines) {
			continue
		}
		out = append(out, r)
	}
	if len(out) > limit {
		if q.Newest {
			out = out[len(out)-limit:]
		} else {
			out = out[:limit]
		}
	}
	return out
}

func randRecord(rng *rand.Rand, world string, n int) Record {
	r := Record{World: world, Kind: Kind(rng.Intn(5)), Gagged: rng.Intn(10) == 0}
	for i := rng.Intn(3); i >= 0; i-- {
		sp := line.Span{Text: fmt.Sprintf("%s #%d part %d %s", world, n, i, string(rune('a'+rng.Intn(26))))}
		switch rng.Intn(4) {
		case 0:
			sp.Fg = line.RGBColor(uint32(rng.Intn(1 << 24)))
		case 1:
			sp.Bg, sp.Attr = line.IndexColor(uint8(rng.Intn(256))), line.Attr(rng.Intn(1<<10))
		case 2:
			sp.Link = &line.Link{Kind: line.LinkURL, URL: "https://x.test/" + fmt.Sprint(n), Source: "osc8"}
			sp.Tags = []string{"t"}
		}
		r.Spans = append(r.Spans, sp)
	}
	if rng.Intn(8) == 0 {
		r.Raw = []line.Span{{Text: "raw " + fmt.Sprint(n)}}
	}
	if rng.Intn(8) == 0 {
		r.Author = "dev"
	}
	r.Session = fmt.Sprint("s", rng.Intn(3))
	r.Time = fixedBase.Add(timeStep * 0)
	return r
}

func sameRecords(a, b []Record) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Seq != y.Seq || x.Kind != y.Kind || x.Gagged != y.Gagged || x.Author != y.Author || x.Session != y.Session ||
			!x.Time.Equal(y.Time) || !reflect.DeepEqual(x.Spans, y.Spans) || !reflect.DeepEqual(x.Raw, y.Raw) {
			return false
		}
	}
	return true
}

// Random sequences of appends, queries, clears, purges, limit changes, marks, inputs, flushes and
// reopens against the model: every query answers the same, in the ring, across segments and after
// restarts.
func TestModel(t *testing.T) {
	for _, backend := range []string{"mem", "os"} {
		for seed := int64(1); seed <= map[string]int64{"mem": 6, "os": 3}[backend]; seed++ {
			t.Run(fmt.Sprintf("%s-%d", backend, seed), func(t *testing.T) {
				runModel(t, backend, seed, map[string]int{"mem": 3000, "os": 400}[backend])
			})
		}
	}
}

func runModel(t *testing.T, backend string, seed int64, steps int) {
	rng := rand.New(rand.NewSource(seed))
	o := smallOpts()
	o.MaxInputs = 8
	o.FlushEvery = 3 * 1e6 // 3 ms: the background writer runs against the test
	var mem *MemFS
	var dir string
	open := func() *Store {
		if backend == "mem" {
			if mem == nil {
				mem = NewMemFS()
			}
			s, err := OpenFS(mem, o)
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
		s, err := Open(dir, o)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if backend == "os" {
		dir = filepath.Join(t.TempDir(), "h")
	}
	s := open()
	defer func() { s.Close() }()
	m := &model{worlds: map[string]*mworld{}, maxIn: o.MaxInputs}
	ids := []string{"alpha", "w_2", "c-3"}
	reapply := func() {
		for id, w := range m.worlds {
			s.SetLimits(id, w.maxLines, 0, 0)
		}
	}
	var trace []string
	defer func() {
		if t.Failed() {
			if len(trace) > 25 {
				trace = trace[len(trace)-25:]
			}
			t.Log("last ops:", trace)
		}
	}()
	for step := 0; step < steps; step++ {
		id := ids[rng.Intn(len(ids))]
		mw := m.w(id)
		op := rng.Intn(100)
		trace = append(trace, fmt.Sprint(id, ":", op, "@", mw.next))
		switch {
		case op < 50: // append a burst
			for i := rng.Intn(25) + 1; i > 0; i-- {
				r := randRecord(rng, id, int(mw.next))
				got := s.Append(r)
				r.Seq = mw.next
				if got != mw.next {
					t.Fatalf("step %d: %s numbered %d, want %d", step, id, got, mw.next)
				}
				r.Spans, r.Raw = normSpans(r.Spans), normSpans(r.Raw)
				mw.lines = append(mw.lines, r)
				mw.next++
			}
		case op < 80: // query
			q := Query{Limit: rng.Intn(70), Newest: rng.Intn(2) == 0}
			if rng.Intn(2) == 0 {
				q.After = uint64(rng.Int63n(int64(mw.next) + 1))
			}
			if rng.Intn(2) == 0 {
				q.Before = uint64(rng.Int63n(int64(mw.next) + 3))
			}
			got, err := s.Range(id, q)
			if err != nil {
				t.Fatalf("step %d: %v", step, err)
			}
			if want := mw.query(q); !sameRecords(got, want) {
				t.Fatalf("step %d: %s %+v:\n got %v\nwant %v", step, id, q, seqsOf(got), seqsOf(want))
			}
		case op < 84:
			s.Flush()
		case op < 87: // marks and inputs
			name := fmt.Sprint("m", rng.Intn(3))
			if rng.Intn(3) == 0 {
				s.DeleteMark(id, name)
				delete(mw.marks, name)
			} else {
				v := uint64(rng.Intn(1000))
				s.SetMark(id, name, v)
				mw.marks[name] = v
			}
			txt := fmt.Sprint("cmd ", step)
			s.AddInput(id, txt, false)
			mw.inputs = append(mw.inputs, txt)
			if len(mw.inputs) > m.maxIn {
				mw.inputs = mw.inputs[len(mw.inputs)-m.maxIn:]
			}
			if mk, _ := s.Marks(id); !reflect.DeepEqual(mk, mw.marks) {
				t.Fatalf("step %d: marks %v want %v", step, mk, mw.marks)
			}
			if in, _ := s.Inputs(id, 100); !slices.Equal(in, mw.inputs) && !(len(in) == 0 && len(mw.inputs) == 0) {
				t.Fatalf("step %d: inputs %q want %q", step, in, mw.inputs)
			}
		case op < 90: // limits only ever shrink (a raised limit could resurrect lines the disk already dropped)
			if mw.maxLines > 12 {
				mw.maxLines = 12 + rng.Intn(mw.maxLines-11)
				s.SetLimits(id, mw.maxLines, 0, 0)
			}
		case op < 92:
			if err := s.Clear(id); err != nil {
				t.Fatal(err)
			}
			mw.lines, mw.inputs, mw.marks = nil, nil, map[string]uint64{}
		case op < 93:
			if err := s.Purge(id); err != nil {
				t.Fatal(err)
			}
			delete(m.worlds, id)
		default: // reopen: a clean restart (below)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s = open()
			reapply()
		}
		if got := s.LastSeq(id); got != mw.next-1 && !(op < 93 && op >= 92) {
			t.Fatalf("step %d op %d: %s LastSeq %d want %d", step, op, id, got, mw.next-1)
		}
	}
	// final: everything equal after a restart as well
	s.Close()
	s = open()
	reapply()
	for id, mw := range m.worlds {
		got, err := s.Range(id, Query{Limit: 1 << 20})
		if err != nil || !sameRecords(got, mw.query(Query{Limit: 1 << 20})) {
			t.Fatalf("final %s: %v %v", id, err, seqsOf(got))
		}
		if mk, _ := s.Marks(id); !reflect.DeepEqual(mk, mw.marks) {
			t.Fatalf("final marks %s: %v want %v", id, mk, mw.marks)
		}
	}
}

func normSpans(s []line.Span) []line.Span {
	if len(s) == 0 {
		return nil
	}
	return s
}
