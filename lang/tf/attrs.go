// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import "github.com/itsnotyoutoday/gtfparser"

// AttrCtx is the interpreter's attribute context, built from %hiliteattr, %error_attr,
// %warning_attr and %info_attr. Front ends map the resulting attributes onto their own cells.
func AttrCtx(in *gtfparser.Interp) gtfparser.AttrCtx {
	get := func(name string) gtfparser.Attr {
		if v := in.Var(name); v != "" {
			if a, err := in.ParseAttrs(v); err == nil {
				return a
			}
		}
		return 0
	}
	return gtfparser.AttrCtx{Hilite: get("hiliteattr"), Error: get("error_attr"), Warning: get("warning_attr"), Info: get("info_attr")}
}
