// SPDX-License-Identifier: GPL-3.0-or-later

//go:build wpmu_nodb

package store

import (
	"errors"
	"testing"
)

func TestNoDB(t *testing.T) {
	if _, err := Open("x"); !errors.Is(err, ErrNoDB) {
		t.Fatalf("Open: %v", err)
	}
}
