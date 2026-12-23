// SPDX-License-Identifier: GPL-3.0-or-later

// Package histstore is the world-history store: every world's scrollback as an append-only log of
// segment files, with no database behind it (plan: ~/mush/plans/history-segment-store-20261223.md).
//
// # What it keeps
//
// A Record is one line as it was displayed: its spans (24-bit and palette colours, attributes,
// whole links, tags), its kind (game, prompt, echo, script, system), its time, whether it was
// gagged, the raw spans as the game sent them when a hilite or substitution changed them, who typed
// an echoed line, and the session. It is the same information as bufstore.Record, stored in a
// compact binary form instead of JSON. Marks name positions in a world's history (a head's unread
// line, a bookmark), and the input history is kept per world beside the output. A Record with
// Private set and an input added as secret are never written.
//
// # Layout
//
// One history folder (callers pass <data folder>/history), one subdirectory per world, named by the
// world's canonical WorldID: [A-Za-z0-9_-], 1 to 80 characters, anything else is refused (so no
// path can escape the folder).
//
//	history/LOCK                one writer per folder (flock); holds the writer's pid
//	history/FORMAT              "wphs 1"
//	history/<WorldID>/seg-000000000001.wphs.zst   sealed segment, named by its first line number
//	history/<WorldID>/seg-000000004097.wphs       the open tail, the only file appended to
//	history/<WorldID>/marks     small, rewritten whole (temporary file and rename)
//	history/<WorldID>/input     input history, append-only, trimmed by rewriting
//
// A segment is a 32-byte header (magic "WPHS", format version, base time, first line number, its
// own checksum) followed by framed records: length, type, line number, time, payload, crc32c. When
// the open tail reaches about 1 MiB it is sealed: the records are compressed whole with zstd, a
// 32-byte footer (last line, line count, last time) is added, and the raw file is removed. Opening
// a folder reads only the headers and footers of sealed segments and scans the open tail.
//
// # Durability: what "fsync" means here
//
// Writing a file only hands the data to the operating system, which keeps it in memory and puts it
// on the physical disk a little later; a power cut or an operating-system crash in that moment
// loses it. fsync is the call that forces the operating system to put the data on the physical
// disk before it returns. Doing that for every line would cap the store at the disk's sync rate
// (a few hundred lines a second on a laptop), so histstore uses group commit: Append only queues
// the line in memory and returns; a background writer writes the queue to the segment file and
// fsyncs it every 250 ms, or at once when 512 lines are waiting. A power cut or crash therefore
// loses at most the last quarter second of lines, and the file always opens again with a gapless
// prefix of what was appended: a record cut in half is found by its length and checksum and
// truncated away on the next Open. If only the program is killed (not the machine) nothing is lost
// except what was still queued in memory. Flush and Close write and fsync everything queued before
// they return. On macOS fsync does not ask the drive to empty its own cache (F_FULLFSYNC does);
// this store uses plain fsync everywhere.
//
// # Limits and what is exact
//
// SetLimits(world, maxLines, maxBytes, maxAge) bounds one world (Options.Limits is the default:
// 20 000 lines as bufstore, 100 MiB, 30 days; MaxTotalBytes bounds the folder). The newest
// maxLines lines are exactly what Tail, Range and Status show, and the in-memory ring holds exactly
// that many lines (at most Options.RingLines, 5000). The disk copy rounds to segment boundaries:
// whole oldest segments are deleted only while the rest still holds maxLines lines, so the files
// keep between maxLines and maxLines plus one segment (about 1 MiB, a few thousand lines). maxAge
// likewise acts on whole segments. Limits live in memory: the caller applies them after every Open
// (they come from the user's per-world scrollback setting).
//
// # Newer and damaged files
//
// A world whose files declare a newer format version than FormatVersion (an older build meeting
// what a newer one wrote) is skipped, never read or modified: it reads as empty, Append drops its
// lines, Clear and Purge refuse, and every one of those calls reports a *FormatError
// (errors.Is(err, ErrNewerFormat)). A damaged sealed segment is set aside as .bad (never deleted),
// reported as a Gap and by a *GapError that accompanies the good records of a Range; other
// segments and other worlds are unaffected. A torn tail is truncated.
//
// # Operations
//
// Append, Tail, Before, After, Range, LastSeq, SetMark, DeleteMark, Marks, AddInput, Inputs,
// SetLimits, Clear (the files are deleted, so the bytes are gone; numbering continues so a number
// is never reused), Purge (removes the world's directory, numbering included), Flush, Status, Err
// and Close. A Store is safe for concurrent use; different worlds never contend. Records returned
// share their span slices with the store: do not modify them.
//
// # Filesystems
//
// Open runs on the operating system's files; OpenFS runs the same implementation on any FS (the
// in-memory MemFS, and blockfs for the browser build). The package builds for GOOS=js
// GOARCH=wasm; there Open returns an error and OpenFS is used with a blockfs adapter. A second Store
// on one folder gets ErrInUse.
package histstore
