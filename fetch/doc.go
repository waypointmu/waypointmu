// SPDX-License-Identifier: GPL-3.0-or-later

// Package fetch is https downloads with redirect and size caps, sha256 checks and a
// content-addressed cache (docs/design/03-go-client-api.md, fetch; 11-package-repository.md).
//
// Cache entries are DataDir/cache/<sha256>, zstd-compressed (R2: zstd for formats we define);
// a request that names the expected sha256 is served from the cache without the network.
//
// fetch does network and file I/O and is not loop-owned: Async runs each request on core's
// network workers and posts the result back to the loop. Permission checks (net:<host>,
// fetch:game-packs) are the caller's, through perm.
package fetch
