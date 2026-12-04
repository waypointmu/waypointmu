// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"fmt"
	"strings"
	"testing"
)

func where(cs *Contexts) string {
	if c := cs.Current(); c != nil {
		return c.ID()
	}
	return "main"
}

// An inline pipeline: TF, then the world on a hit, then commit, each line before the next, and
// every stage in its own context.
func TestLineSequencerInline(t *testing.T) {
	cs, _, _ := newTestContexts(t)
	tf := cs.Open(KindTF, "")
	var log []string
	seq := NewLineSequencer(LineStages{
		PreMatch: func(j *LineJob) bool { return strings.Contains(j.Line.(string), "hit") },
		TF: func(j *LineJob, done func(any)) {
			log = append(log, fmt.Sprintf("tf %s %d in %s", j.World, j.Seq, where(cs)))
			done("gag=" + fmt.Sprint(strings.Contains(j.Line.(string), "gag")))
		},
		World: func(j *LineJob, done func(any)) {
			log = append(log, fmt.Sprintf("world %s %d in %s tf=%v", j.World, j.Seq, where(cs), j.TF))
			done("final")
		},
		Commit: func(j *LineJob) {
			if cs.Current() != nil {
				t.Errorf("commit inside %s", where(cs))
			}
			log = append(log, fmt.Sprintf("commit %s %d %v %v", j.World, j.Seq, j.TF, j.Final))
		},
	}, LineSequencerOptions{
		Contexts: cs,
		TF:       func() *Context { return tf },
		World: func(w string) *Context {
			c, _ := cs.World(w)
			return c
		},
	})
	cs.Open(KindWorld, "A")
	seq.Push("A", "plain", nil)
	seq.Push("A", "a hit, gag", nil)
	seq.Push("B", "hit without a context", nil)
	want := []string{
		"tf A 1 in tf", "commit A 1 gag=false <nil>",
		"tf A 2 in tf", "world A 2 in world:A tf=gag=true", "commit A 2 gag=true final",
		"tf B 1 in tf", "world B 1 in main tf=gag=false", // B has no context: its stage runs on main
		"commit B 1 gag=false final",
	}
	if strings.Join(log, "\n") != strings.Join(want, "\n") {
		t.Fatalf("log:\n%s\nwant:\n%s", strings.Join(log, "\n"), strings.Join(want, "\n"))
	}
	if st := seq.Stats("A"); st.Lines != 2 || st.Hits != 1 {
		t.Fatalf("stats %+v", st)
	}
}

// Asynchronous answers (as contexts on their own goroutines will give): a world's next line is not
// handed to TF before the previous line is committed; another world's lines go on meanwhile.
func TestLineSequencerOrderAsync(t *testing.T) {
	var pendingTF []func()
	var log []string
	seq := NewLineSequencer(LineStages{
		TF: func(j *LineJob, done func(any)) {
			log = append(log, fmt.Sprintf("tf %s%d", j.World, j.Seq))
			pendingTF = append(pendingTF, func() { done(nil) })
		},
		World: func(j *LineJob, done func(any)) { done(nil) },
		Commit: func(j *LineJob) {
			log = append(log, fmt.Sprintf("commit %s%d", j.World, j.Seq))
		},
	}, LineSequencerOptions{})
	seq.Push("A", "1", nil)
	seq.Push("A", "2", nil)
	seq.Push("B", "1", nil)
	if seq.Pending("A") != 2 || len(pendingTF) != 2 {
		t.Fatalf("pending A %d, tf calls %d (%v)", seq.Pending("A"), len(pendingTF), log)
	}
	pendingTF[0]() // A1 answered: committed, then A2 goes to TF
	pendingTF[1]() // B1
	pendingTF[2]() // A2
	want := "tf A1,tf B1,commit A1,tf A2,commit B1,commit A2"
	if strings.Join(log, ",") != want {
		t.Fatalf("log %s\nwant %s", strings.Join(log, ","), want)
	}
	pendingTF[2]() // a second answer is ignored
	if seq.Pending("A") != 0 || seq.Stats("A").Lines != 2 {
		t.Fatalf("after: %d %+v", seq.Pending("A"), seq.Stats("A"))
	}
}

// A long burst of inline lines must not grow the stack (answers before return loop, not recurse).
func TestLineSequencerInlineBurst(t *testing.T) {
	n := 0
	seq := NewLineSequencer(LineStages{
		TF:     func(j *LineJob, done func(any)) { done(nil) },
		Commit: func(j *LineJob) { n++ },
	}, LineSequencerOptions{})
	for range 100000 {
		seq.Push("A", "x", nil)
	}
	if n != 100000 {
		t.Fatal(n)
	}
}
