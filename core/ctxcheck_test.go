// SPDX-License-Identifier: GPL-3.0-or-later

//go:build ctxcheck

package core

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func mustPanic(t *testing.T, want string, f func()) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil || !strings.Contains(r.(string), want) {
			t.Fatalf("panic %v, want %q", r, want)
		}
	}()
	f()
}

func TestCtxCheckEnterRanks(t *testing.T) {
	cs, _, _ := newTestContexts(t)
	tf, w := cs.Open(KindTF, ""), cs.Open(KindWorld, "A")
	tf.Run(func() { w.Run(func() {}) }) // down the ranks: allowed
	w.Run(func() { w.Run(func() {}) })  // itself: allowed
	mustPanic(t, "world:A (rank 2) called into tf", func() { w.Run(func() { tf.Run(func() {}) }) })
}

func TestCtxCheckDoFromContext(t *testing.T) {
	cs, l, _ := newTestContexts(t)
	w := cs.Open(KindWorld, "A")
	var err error
	w.Post(func() { err = l.Do(context.Background(), func() {}) })
	l.RunUntilIdle()
	if !errors.Is(err, ErrContextWait) {
		t.Fatalf("Do from a context: %v", err)
	}
	ran := false
	l.Post(0, func() { err = l.Do(context.Background(), func() { ran = true }) })
	l.RunUntilIdle()
	if err != nil || !ran {
		t.Fatalf("Do from main: %v %v", err, ran)
	}
}

func TestCtxCheckOwned(t *testing.T) {
	cs, l, _ := newTestContexts(t)
	tf, a, b := cs.Open(KindTF, ""), cs.Open(KindWorld, "A"), cs.Open(KindWorld, "B")
	var o Owned
	o.Own(a)
	o.CheckOwner(l)                    // main
	a.Run(func() { o.CheckOwner(l) })  // owner
	tf.Run(func() { o.CheckOwner(l) }) // a lower rank calling in
	mustPanic(t, "world:B used a value owned by world:A", func() { b.Run(func() { o.CheckOwner(l) }) })
}
