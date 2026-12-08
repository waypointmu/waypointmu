# ADR-0005: CMCP is removed from the engine and the clients

- Status: accepted, 2026-12-08
- Deciders: the owner ("remove CMCP-0.2 as a package any of our clients download and install on default.. remove internal clients recognition of CMCP we should be fully ontop GMCP+ now")
- Supersedes: ADR-0002, and `docs/STRUCTURE.md`'s `cmcp` package, the `cmcp-0.2` entry and rule 8

## Context

GMCP+ (`GNext.*`) replaces CMCP (the `Cobra.*` protocol).

## Decision

The engine has no `cmcp` package, no CMCP widgets, expression dialect or script calls (`wpmu.cmcp.*`), and no dependency on the CMCP Go SDK. The clients do not declare `Cobra`, read `Cobra.*` messages or draw CMCP screens, and do not list, offer, download or bundle `cmcp-0.2`. The package stays in the package repository; it does not run on this engine.

`js.Runtime.LoadExtension` had no other caller and went with it.

What GMCP+ or other code used moved to a neutral home: JSON merge patch (`gmcp/gnext/internal/mergepatch`) and the generic script calls `gmcp.claim`, `crypto.sha256` and `encoding.base64ToText` (`lang/js`).

## Consequences

Design documents written for CMCP (`docs/design/09-cmcp-0.3.md` and the CMCP parts of others) are history. 09 still describes the JavaScript engine's compile cache and package storage.
