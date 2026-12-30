// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import "github.com/waypointmu/waypointmu/tfe"

// AttrCtx is the interpreter's attribute context, built from %hiliteattr, %error_attr,
// %warning_attr and %info_attr. Front ends map the resulting attributes onto their own cells.
func AttrCtx(in *tfe.Interp) tfe.AttrCtx {
	get := func(name string) tfe.Attr {
		if v := in.Var(name); v != "" {
			if a, err := in.ParseAttrs(v); err == nil {
				return a
			}
		}
		return 0
	}
	return tfe.AttrCtx{Hilite: get("hiliteattr"), Error: get("error_attr"), Warning: get("warning_attr"), Info: get("info_attr")}
}
