// SPDX-License-Identifier: GPL-3.0-or-later

package core

// APIVersion is the version of the script-facing Client API (wpmu.* in Lua and JS). Bump it in
// the same change as any change to the shape of that API: lang/js's API-shape golden test fails
// otherwise. It is part of the bytecode cache fingerprint (docs/design/09-cmcp-0.3.md, "Compile
// and cache"), so cached bytecode never outlives the API it was compiled against.
const APIVersion = 27 // 27: wpmu.crypto.random, wpmu.crypto.digest, wpmu.navigator.info (browser-style names); 26: wpmu.screen.register takes menu {path, label, accelerator}
