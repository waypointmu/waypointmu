// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package paths

import (
	"fmt"
	"os"
	"syscall"
)

// trustedOwner is the user that may own a system file: root. A variable so tests can use their
// own user.
var trustedOwner = 0

// SafeSystemFile says whether a file of the administrator's may be run: owned by root and not
// writable by group or others, and the folder it is in likewise. A system file is code that runs
// for every user, so one anyone could have changed is skipped. nil means it is safe.
func SafeSystemFile(p string) error {
	for _, q := range []string{p, parentOf(p)} {
		st, err := os.Stat(q)
		if err != nil {
			return err
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if !ok {
			return fmt.Errorf("cannot tell who owns %s", q)
		}
		if int(sys.Uid) != trustedOwner {
			return fmt.Errorf("%s is not owned by root", q)
		}
		if st.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%s is writable by others", q)
		}
	}
	return nil
}
