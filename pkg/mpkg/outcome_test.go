package mpkg

import "testing"

// ADR 0015: running, refused and failed are the client's; stored is only ever a server's.
func TestStoredIsAServerOutcomeOnly(t *testing.T) {
	for _, s := range []string{OfferRunning, OfferRefused, OfferFailed} {
		if !ClientOutcome(s) || ServerOutcome(s) {
			t.Errorf("%s", s)
		}
	}
	if ClientOutcome(OfferStored) || !ServerOutcome(OfferStored) || OfferStored != "stored" {
		t.Error("stored is the server's")
	}
	if ClientOutcome("") || ServerOutcome("running") || ClientOutcome("stored ") {
		t.Error("other states")
	}
}
