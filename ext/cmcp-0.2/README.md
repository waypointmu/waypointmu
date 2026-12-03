# cmcp-0.2

The built-in client extension that interprets CMCP 0.2 JSON (definitions, layout packs, merge-patched data) and builds widget trees through the public `wpmu.*` API. It is the client's first QuickJS module.

Per ruling R6 it is a script library, never compiled into a binary: the TypeScript source and its esbuild bundle live in [waypointmu-libs/cmcp-0.2](https://github.com/itsnotyoutoday/waypointmu-libs/tree/main/cmcp-0.2) (`make cmcp-0.2`), are installed next to the binary, and are started per world with `js.Runtime.LoadExtension("cmcp-0.2", ...)`. lang/js/testdata/libs/cmcp-0.2 holds a pinned build for the tests (conformance/v2 and a whole session). See docs/design/09-cmcp-0.3.md (part 7).
