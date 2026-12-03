// SPDX-License-Identifier: GPL-3.0-or-later

// Package js is the QuickJS binding (docs/design/03-go-client-api.md, 09-cmcp-0.3.md part 4):
// one runtime per world with one realm per package, the wpmu.* API, ES modules from source only,
// and the bytecode cache. It is loop-owned. A wpmu_nojs build keeps the package but runs no
// JavaScript: New returns ErrUnavailable.
package js
