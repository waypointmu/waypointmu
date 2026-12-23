// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js

package histstore

import "errors"

// Open is not available in the browser (there are no operating-system files): use OpenFS with the
// blockfs adapter. It exists so callers compile for js/wasm unchanged.
func Open(dir string, o Options) (*Store, error) {
	return nil, errors.New("histstore: Open needs operating-system files; use OpenFS in the browser")
}
