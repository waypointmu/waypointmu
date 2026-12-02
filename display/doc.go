// SPDX-License-Identifier: GPL-3.0-or-later

// Package display is what a head can show: the capability record behind wpmu.display(),
// wpmu.supports() and the display event (docs/design/04-widget-display-standard.md, sections 5, 7, 10).
//
//   - Caps is the record; ResolveTerminal builds it for a terminal from the three detection layers
//     (Env hints, a ProbeResult, the user's Overrides, which always win); GUICaps and HeadlessCaps
//     for the other front ends. Caps.Supports answers every supports() name with full, degraded or none.
//   - Prober runs layer 2 without owning the terminal: Start writes one query batch ending in DA1,
//     the input reader passes every read through Feed, which consumes the replies (and unsolicited
//     theme reports) and returns user input unchanged and in order, holding a split sequence until it
//     completes; Poll ends a probe after the cap (1 s) as partial. ShouldReprobe throttles re-probes
//     on resize and focus-in to one per 2 s.
//   - Quantizer maps RGB to 256 or 16 colours in OKLab: To256 is the exact nearest (cached, bounded),
//     Fast256 one read of a 32,768-entry table for bulk work such as dithering; To16 keeps hue (chroma
//     above 0.08 never maps to black, white or grey); Pair applies the contrast guard.
//
// Nothing here touches a terminal, the clock directly (core.Clock) or the network.
package display
