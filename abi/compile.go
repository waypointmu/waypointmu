// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "github.com/waypointmu/waypointmu/ui"

// wpmu.ui.compile: the component system's compiler (docs/design/41-component-system.md).
func init() {
	Register(&Entry{Path: "ui.compile", Kind: Sync, Params: []Param{{Name: "source", Type: "any",
		Doc: "The template: {components, view} or a bare node ({widget, props, layout, on, children}), or XML text."}}, Result: "object",
		PermDoc: "none",
		Doc:     "Compiles a template into a widget tree whose live parts are bindings; mount the result as any tree.",
		Detail:  "Strings hold {holes} (gmcp.Char.Vitals.hp, var, data, a component's props, an each entry). Elements if, else, each and slot; components with props and slots. The result is data only.",
		Handler: func(_ Ctx, a Args) (any, error) { return ui.Compile(a.at(0)) }})
}
