# tflib: the TinyFugue standard library

`tf/` is the unmodified TinyFugue library (`lib/tf/*.tf` and `tf-help`), Copyright (C) 1993-2007 Ken Keys and contributors, under the GNU GPL version 2 or later; see `TF-NOTICE.md`. Do not edit these files; update them from a TinyFugue source tree.

It is the one shared copy for WaypointMU clients. It came from gtf's `gtflib/tf` (now wpmu), which was byte-identical to squatClient's `internal/stdlib/tflib/tf`. wpmu serves it from here; squatClient keeps its own copy until it retires.

Use `FS` to read it, `Extract(dir)` or `CacheDir(app)` to put it on disk for the interpreter, and `Version()` for a content hash.
