package lua

import (
	"errors"
	"sync"
	"testing"
)

// The watchdog goroutine trips a budget while the loop polls it: no data race, the first reason wins,
// and Done is closed exactly once.
func TestBudgetTripRacesLoopRead(t *testing.T) {
	for range 200 {
		b := newBudget(Options{})
		first := errors.New("watchdog")
		var wg sync.WaitGroup
		wg.Add(3)
		go func() { defer wg.Done(); b.trip(first) }()
		go func() { defer wg.Done(); b.trip(ErrBudget); b.stop() }()
		go func() {
			defer wg.Done()
			for range 100 {
				_ = b.tripped()
				_ = b.Err()
			}
		}()
		wg.Wait()
		<-b.Done()
		if err := b.tripped(); err != first && err != ErrBudget {
			t.Fatalf("tripped() = %v", err)
		}
	}
}
