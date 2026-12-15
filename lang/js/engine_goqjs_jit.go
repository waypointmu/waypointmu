// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs && !wpmu_qjs_modernc && quickjs_jit && !js

package js

import quickjs "github.com/go-quickjs/go-quickjs"

// engineOptions with -tags quickjs_jit turns on go-quickjs's experimental JIT (not on js/wasm). It is
// OFF in the default build: measure with and without before enabling it for a release.
func engineOptions() []quickjs.Option { return []quickjs.Option{quickjs.WithJIT()} }
