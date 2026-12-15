package mpkg

import "testing"

func TestDataRemovedHook(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	var got []string
	m.o.DataRemoved = func(world, name string) { got = append(got, world+"/"+name) }
	src := writePack(t, "pack", "1")
	install(t, m, "W", src)
	install(t, m, "V", src)
	done, _, gotErr := finish(t)
	m.Uninstall("W", "pack", done)
	if *gotErr != nil || len(got) != 1 || got[0] != "W/pack" {
		t.Fatalf("here only: %v %v", got, *gotErr)
	}
	m.UninstallEverywhere("pack", true, done) // data kept: no call
	if len(got) != 1 {
		t.Fatalf("kept data was reported: %v", got)
	}
	install(t, m, "V", src)
	m.UninstallEverywhere("pack", false, done)
	if len(got) != 2 || got[1] != "V/pack" {
		t.Fatalf("everywhere: %v", got)
	}
}
