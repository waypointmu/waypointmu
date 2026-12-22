// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"
)

func needs(id, ver string) string {
	return `,"requires":[{"id":"` + id + `","version":"` + ver + `"}]`
}

// A shipped package that sorts before its newer shipped dependency still installs: the set goes in
// dependency order.
func TestInstallShippedSetOrder(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	const lib, chat = "waypointmu/layout-core", "waypointmu/waypoint-chat"
	m.o.Std.Shipped = []string{lib, chat}
	arc := func(id, v, extra string) []byte {
		man, files := worldPkg(id, v, extra)
		return repo.Archive(man, files)
	}
	done, _ := ok(t)
	m.InstallShipped(arc(lib, "0.1.3", ""), done) // what an earlier start installed

	set := [][]byte{arc(chat, "0.2.9", needs(lib, "^0.1.4")), arc(lib, "0.1.4", "")}
	var failed []string
	var said []string
	called := false
	m.InstallShippedSet(set, func(id, msg string, err error) {
		if err != nil {
			t.Errorf("%s: %v", id, err)
		}
		said = append(said, id)
	}, func(f []string) { failed, called = f, true })
	if !called || len(failed) != 0 {
		t.Fatalf("done %v failed %v", called, failed)
	}
	if r, ok := m.stdGet("", lib); !ok || r.Version != "0.1.4" {
		t.Fatalf("library %+v", r)
	}
	if r, ok := m.stdGet("", chat); !ok || r.Version != "0.2.9" {
		t.Fatalf("chat %+v", r)
	}
	if len(said) != 2 || said[0] != lib {
		t.Fatalf("order %v", said)
	}
}

func TestOrderShippedCycleAndMissing(t *testing.T) {
	_, _, _, repo := stdSetup(t)
	arc := func(id, v, extra string) []byte {
		man, files := worldPkg(id, v, extra)
		return repo.Archive(man, files)
	}
	a := arc("waypointmu/a", "1.0.0", needs("waypointmu/b", "*"))
	b := arc("waypointmu/b", "1.0.0", needs("waypointmu/a", "*"))
	c := arc("waypointmu/c", "1.0.0", needs("waypointmu/nowhere", "*"))
	if got := OrderShipped([][]byte{a, b, c}); len(got) != 3 { // returns, does not hang
		t.Fatalf("got %d", len(got))
	}
}

// A requirement nothing meets is still reported, once, after the others went in.
func TestInstallShippedSetMissingReported(t *testing.T) {
	m, _, _, repo := stdSetup(t)
	m.o.Std.Shipped = []string{"waypointmu/c", "waypointmu/d"}
	arc := func(id, v, extra string) []byte {
		man, files := worldPkg(id, v, extra)
		return repo.Archive(man, files)
	}
	var errs []string
	var failed []string
	m.InstallShippedSet([][]byte{arc("waypointmu/c", "1.0.0", needs("waypointmu/nowhere", "^1")), arc("waypointmu/d", "1.0.0", "")},
		func(id, msg string, err error) {
			if err != nil {
				errs = append(errs, id)
			}
		}, func(f []string) { failed = f })
	if len(errs) != 1 || errs[0] != "waypointmu/c" || len(failed) != 1 {
		t.Fatalf("errs %v failed %v", errs, failed)
	}
	if _, ok := m.stdGet("", "waypointmu/d"); !ok {
		t.Fatal("the independent package was not installed")
	}
}
