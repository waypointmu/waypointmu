// SPDX-License-Identifier: GPL-3.0-or-later
// @waypointmu/api — sleep.d.ts: wpmu.sleep, waiting without holding the engine (lang/js api.go;
// docs/design/16-standard-library.md, "Waiting"; APIVersion 12). Lua's equivalents suspend the
// script's coroutine instead: Mudlet's wait(ms), wpmu.sleep(ms). TinyFugue needs none: /repeat
// and timers already run later without blocking.

/**
 * wpmu.sleep(ms): a promise a loop timer resolves after ms milliseconds (negative or NaN: 0; at
 * most a day). `await wpmu.sleep(500)` pauses only the async function that awaits it: every world,
 * script, input and display goes on meanwhile. It rejects at once when the package already has
 * script_max_waits_package sleeps pending, or the world script_max_waits. A package that stops
 * (disabled, unloaded, world closed) drops its pending sleeps: they never settle.
 */
export declare function sleep(ms: number): Promise<void>;
