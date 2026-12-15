// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package mud3d

import (
	"net/http/httptest"
	"testing"
)

// checkServed asks for a picture over HTTP, which a browser build does not have.
func checkServed(t *testing.T, s *Store, name string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", Prefix+name+"&w=64", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("http %d", rec.Code)
	}
}
