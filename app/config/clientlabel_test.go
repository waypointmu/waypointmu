package config

import "testing"

// The name a player gives this device is empty by default, kept as typed (cleaned) and never made up.
func TestClientLabelIsOnlyWhatThePlayerTyped(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Settings().ClientLabel; got != "" {
		t.Fatalf("default label %q", got)
	}
	st := s.Settings()
	st.ClientLabel = "  Home\n Mac "
	if err := s.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	if got := s.Settings().ClientLabel; got != "Home Mac" {
		t.Fatalf("label %q", got)
	}
}
