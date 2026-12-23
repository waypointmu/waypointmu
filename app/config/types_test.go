package config

import "testing"

// What games are told about a screen reader: "auto" follows Accessibility mode (mirrored in ScreenReader).
func TestToldScreenReader(t *testing.T) {
	for _, c := range []struct {
		tell string
		mode bool
		want bool
	}{
		{"auto", false, false}, {"auto", true, true}, {"", true, true}, {"junk", false, false},
		{"always", false, true}, {"never", true, false},
	} {
		if got := (Settings{TellScreenReader: c.tell, ScreenReader: c.mode}).ToldScreenReader(); got != c.want {
			t.Errorf("tell %q, mode %v: %v, want %v", c.tell, c.mode, got, c.want)
		}
	}
	s := DefaultSettings()
	if s.TellScreenReader != "auto" {
		t.Errorf("default %q, want auto", s.TellScreenReader)
	}
	s.TellScreenReader = "bogus"
	s.migrate()
	if s.TellScreenReader != "auto" {
		t.Errorf("a bad value migrates to %q, want auto", s.TellScreenReader)
	}
}

// Output colours: the game's own colours are the standard palette unless the player chose otherwise; an unknown value is the
// default, and the old minimum-contrast default (3, which blended game colours toward white) is cleared once.
func TestOutputColoursDefaultsAndMigration(t *testing.T) {
	d := DefaultSettings()
	if d.OutputColours != OutputColourGame || d.MinContrast != 0 {
		t.Fatalf("defaults %q, min contrast %v", d.OutputColours, d.MinContrast)
	}
	s := Settings{OutputColours: "bogus", MinContrast: 3}
	s.migrate()
	if s.OutputColours != OutputColourGame || s.MinContrast != 0 || !s.OutputColoursDefaulted {
		t.Fatalf("migrated %+v", s)
	}
	// a later choice of 3:1 stays
	s.MinContrast = 3
	s.migrate()
	if s.MinContrast != 3 {
		t.Fatalf("min contrast %v after a chosen 3", s.MinContrast)
	}
	for _, m := range OutputColourModes {
		x := Settings{OutputColours: m, OutputColoursDefaulted: true}
		x.migrate()
		if x.OutputColours != m {
			t.Fatalf("%q became %q", m, x.OutputColours)
		}
	}
	if ValidOutputColours("") || !ValidOutputColours("theme") {
		t.Fatal("ValidOutputColours")
	}
}
