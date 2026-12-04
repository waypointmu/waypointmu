// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// TestAndOrIntoLocal guards the compiler fix in our gopher-lua fork (v1.1.3): an and/or
// expression assigned to an existing local stores the operand that ends it (Glu relies on it).
func TestAndOrIntoLocal(t *testing.T) {
	L := glua.NewState()
	defer L.Close()
	err := L.DoString(`
		local function f() return nil end
		local function yes() return "yes" end
		local x = "old"
		x = f() and 1
		assert(x == nil, "x = f() and 1")
		x = "kept"
		x = (yes() or f()) and x
		assert(x == "kept", "x = (yes() or f()) and x")
		local t = { v = false }
		x = "old"
		x = t.v and 1
		assert(x == false, "x = t.v and 1")
	`)
	if err != nil {
		t.Fatal(err)
	}
}
