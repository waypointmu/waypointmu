// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !ctxcheck

package core

// CtxCheck is true in a build with -tags ctxcheck: the context boundary's runtime checks are on
// (24 section 2.4). Production builds leave them out.
const CtxCheck = false
