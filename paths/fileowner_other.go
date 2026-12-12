// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !unix

package paths

// SafeSystemFile: on Windows the folder's access rules (ProgramData is not writable by
// ordinary users) are what protect the administrator's files; there is nothing more to check here.
func SafeSystemFile(p string) error { return nil }

// SafeSystemFileOwnedBy is SafeSystemFile on Windows: nothing to check.
func SafeSystemFileOwnedBy(p string, uid int) error { return nil }
