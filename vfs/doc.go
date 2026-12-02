// SPDX-License-Identifier: GPL-3.0-or-later

// Package vfs is the permission-checked file layer: private folders per package, /profile per
// world, and granted folders under /granted/<name> (docs/design/03-go-client-api.md, vfs).
//
// Names are slash-separated and relative to the owner's folder; a leading "/" means the same.
// A name with a ".." element, a backslash, a NUL or a drive letter is refused with ErrEscape,
// and so is any path that a symlink would take outside the folder: every operation except
// Rename goes through os.Root, which refuses such paths in the kernel's own lookups, and Rename
// and Real check each existing component themselves. Relative symlinks that stay inside work;
// absolute symlinks are refused even when they point inside (os.Root's rule).
//
// vfs does file I/O and is not loop-owned. Scripts never call it on the loop: Lua's io and lfs
// run it on a store worker while the coroutine yields, JS gets promises (02-concurrency.md
// rule 2, decision C22). Async wraps an FS for that: each call runs on core's store pool and
// its result is posted back to the loop.
package vfs
