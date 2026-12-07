// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// The prelude gives scripts the native expression function list as wpmu.ui._raw.expr.functions (a plain
// list, read by cairn), and it is the list ui.ExprFunctions reports.
func TestPreludeExposesExprFunctions(t *testing.T) {
	p := prelude()
	if !strings.Contains(p, `put("ui._raw.expr"`) {
		t.Fatal("prelude does not define ui._raw.expr")
	}
	for _, f := range []string{"fmt", "si", "has", "coalesce"} {
		found := false
		for _, g := range ui.ExprFunctions() {
			found = found || g == f
		}
		if !found || !strings.Contains(p, `"`+f+`"`) {
			t.Errorf("function %s is not exposed", f)
		}
	}
}
