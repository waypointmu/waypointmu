// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs && !wpmu_qjs_modernc && !(quickjs_jit && !js)

package js

import quickjs "github.com/go-quickjs/go-quickjs"

// engineOptions are the go-quickjs options every runtime gets beyond the memory limit.
func engineOptions() []quickjs.Option { return nil }
