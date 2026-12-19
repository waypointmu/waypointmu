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
