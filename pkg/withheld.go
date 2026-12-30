// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package pkg

import (
	"errors"
	"slices"
	"strings"
)

// ErrWithheld refuses a library this program must not carry: a phone app cannot ship or fetch
// TinyFugue's GPL library (tf-lib).
var ErrWithheld = errors.New("it is not part of this app and cannot be added")

// IsWithheld says whether id, a library's name or its package id, is one of withheld (names).
func IsWithheld(withheld []string, id string) bool {
	return slices.ContainsFunc(withheld, func(w string) bool {
		return strings.EqualFold(w, id) || strings.EqualFold(LibNamespace+w, id)
	})
}
