// SPDX-License-Identifier: GPL-3.0-or-later

package store

import (
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// KV behaves the same in both builds.
func TestKV(t *testing.T) {
	dir := t.TempDir()
	kv, err := OpenKV(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := kv.Get("missing"); ok || err != nil {
		t.Fatalf("missing key: ok=%v err=%v", ok, err)
	}
	for _, k := range []string{"b:2", "a:1", "b:1", "c"} {
		if err := kv.Set(k, []byte("v-"+k)); err != nil {
			t.Fatal(err)
		}
	}
	kv.Set("a:1", []byte("again"))
	if v, ok, _ := kv.Get("a:1"); !ok || string(v) != "again" {
		t.Fatalf("overwrite: %q %v", v, ok)
	}
	keys, _ := kv.Keys("b:")
	if strings.Join(keys, ",") != "b:1,b:2" {
		t.Fatalf("keys %v", keys)
	}
	kv.Delete("c")
	if _, ok, _ := kv.Get("c"); ok {
		t.Fatal("deleted key still there")
	}
	kv.Set("empty", nil)
	if v, ok, _ := kv.Get("empty"); !ok || v == nil || len(v) != 0 {
		t.Fatalf("empty value: %v %v", v, ok)
	}
	kv.Close()
	kv2, err := OpenKV(dir) // persists across opens
	if err != nil {
		t.Fatal(err)
	}
	defer kv2.Close()
	if v, ok, _ := kv2.Get("b:2"); !ok || string(v) != "v-b:2" {
		t.Fatalf("after reopen: %q %v", v, ok)
	}
}

func TestAsyncKV(t *testing.T) {
	kv, err := OpenKV(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer kv.Close()
	l := core.NewLoop(core.LoopOptions{Clock: core.NewFakeClock(time.Unix(0, 0)), Workers: core.InlineWorkers})
	a := Async{Loop: l, Src: 1}
	var got string
	var onLoop bool
	a.Set(kv, "k", []byte("v"), func(err error) {
		if err != nil {
			t.Error(err)
		}
		a.Get(kv, "k", func(v []byte, ok bool, err error) { got, onLoop = string(v), l.OnLoop() })
	})
	l.RunUntilIdle()
	l.Close()
	if got != "v" || !onLoop {
		t.Fatalf("got %q onLoop=%v", got, onLoop)
	}
}
