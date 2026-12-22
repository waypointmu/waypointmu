// SPDX-License-Identifier: GPL-3.0-or-later

package js

// The browser-style names (api_stdnames_prelude.go, WEBAPIS_SECURITY.md "Standard names") need
// three host primitives: random bytes, digests and the navigator facts. They are entries of the
// language-neutral table now (abi/stdnames.go: crypto.random, crypto.digest, navigator.info), bound
// by api_zz_abi.go. Everything else is pure JavaScript over the existing wpmu.* primitives.
