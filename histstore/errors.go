// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"errors"
	"fmt"
)

var (
	// ErrClosed is returned after Close.
	ErrClosed = errors.New("histstore: closed")
	// ErrInUse is Open's answer when another process (or another Store in this one) holds the
	// history folder.
	ErrInUse = errors.New("histstore: the history folder is in use by another process")
	// ErrNewerFormat is wrapped by FormatError: the world's files were written by a newer build.
	ErrNewerFormat = errors.New("histstore: history written by a newer version")
	// ErrBadKey is returned for a world id that is not [A-Za-z0-9_-]{1,80}.
	ErrBadKey = errors.New("histstore: invalid world id")
	// ErrGap is wrapped by GapError: part of the requested range is unreadable.
	ErrGap = errors.New("histstore: part of the history is unavailable")
)

// FormatError says a world (or, with World "", the whole store) holds files of a newer on-disk
// format than this build knows. The world is skipped, never read or modified: it reads as empty,
// Append drops its lines, Clear and Purge refuse. errors.Is(err, ErrNewerFormat) is true.
type FormatError struct {
	World string
	Found int // the format version found on disk
	Known int // the newest version this build reads and writes
}

func (e *FormatError) Error() string {
	w := e.World
	if w == "" {
		w = "the history folder"
	}
	return fmt.Sprintf("histstore: %s is format version %d, this build knows up to %d (left untouched)", w, e.Found, e.Known)
}

func (e *FormatError) Is(target error) bool { return target == ErrNewerFormat }

// Gap is a run of lines that could not be read (a damaged segment). Last may equal First when
// the end is not known.
type Gap struct {
	First, Last uint64
	Lines       int // lines lost when known, else 0
}

// GapError accompanies a Range result that is valid but has holes: the records returned are
// good, the gaps are what a caller may show as "N lines unavailable". errors.Is(err, ErrGap) is
// true.
type GapError struct{ Gaps []Gap }

func (e *GapError) Error() string {
	return fmt.Sprintf("histstore: %d range(s) of history unavailable", len(e.Gaps))
}

func (e *GapError) Is(target error) bool { return target == ErrGap }

// ValidKey reports whether k is an acceptable world id: [A-Za-z0-9_-], 1 to 80 characters.
func ValidKey(k string) bool {
	if len(k) < 1 || len(k) > 80 {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}
