// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"errors"
	"fmt"
	"slices"
	"time"
)

// GNext.Support.Report (GMCP+ package spec 3.3.11): a client that cannot draw or run something a
// package uses says so, so the server may pick other variants. The client sends it after the
// install-time check and again when the set of unsupported items changes; the server must not
// disconnect on it.

// SupportReportPkg is the GMCP message the report goes out as.
const SupportReportPkg = "GNext.Support.Report"

// SupportKinds are the item kinds a report may name (spec 3.3.11).
var SupportKinds = []string{"widget", "frame", "event", "library", "package", "feature"}

// ScriptErrorReason is the reason a callback's error is reported under: Appendix D of the protocol
// spec lists it for GNext.Support.Report (section 3.3.12 gives the callback rules).
const ScriptErrorReason = "script_error"

// ScriptErrorEvery is the least time between two script_error reports for one callback.
const ScriptErrorEvery = time.Minute

// scriptErrSweep is the map size above which ScriptError drops the entries whose window has passed.
const scriptErrSweep = 256

// SupportReasons are the reasons a report may give (spec 3.3.11, Appendix D of the protocol spec).
var SupportReasons = []string{"unsupported_widget", "unsupported_frame_type", "unsupported_content",
	"missing_library", "missing_feature", "abi_mismatch", "not_implemented", "denied", ScriptErrorReason,
	"missing_dependency", "missing_function", "unknown_easing", "unsupported_property", "transition_cycle",
	"limit_exceeded", "unsupported_animation", "missing_theme", "callback_disabled", "publish_loop"}

// SupportItem is one unsupported item: its kind, name and reason, and the language of a library.
type SupportItem struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Lang   string `json:"lang,omitempty"`
}

// ErrBadSupportItem is returned (wrapped) for an item the spec does not allow.
var ErrBadSupportItem = errors.New("gmcp: bad support item")

// SupportReport sends GNext.Support.Report on a session with the items given. pkg is the package
// the items belong to ("" for the client as a whole, which the report then omits). Items are
// checked against the spec first; an empty list sends nothing.
func (s *State) SupportReport(session, pkg string, items []SupportItem) error {
	if len(items) == 0 {
		return nil
	}
	for _, it := range items {
		if !slices.Contains(SupportKinds, it.Kind) {
			return fmt.Errorf("%w: kind %q", ErrBadSupportItem, it.Kind)
		}
		if !slices.Contains(SupportReasons, it.Reason) {
			return fmt.Errorf("%w: reason %q", ErrBadSupportItem, it.Reason)
		}
		if it.Name == "" {
			return fmt.Errorf("%w: %s without a name", ErrBadSupportItem, it.Kind)
		}
		if it.Lang != "" && it.Kind != "library" {
			return fmt.Errorf("%w: lang is for libraries", ErrBadSupportItem)
		}
	}
	payload := map[string]any{"items": items}
	if pkg != "" {
		payload["package"] = pkg
	}
	return s.Send(session, SupportReportPkg, payload)
}

// ScriptError reports that a callback of package pkg raised an error: GNext.Support.Report with one
// item {kind: "package", name: pkg, reason: script_error}, sent on session. callback is the caller's
// key for the callback, so each callback of a package is limited on its own: at most one report per
// session, package and callback every ScriptErrorEvery, so a callback that keeps failing cannot flood
// the server. It reports whether a report was sent. A window still open sends nothing and reports
// false; a session that is not enabled gives ErrNotEnabled and the window stays open, so the next
// error tries again.
func (s *State) ScriptError(session, pkg, callback string, now time.Time) (bool, error) {
	key := session + "\x00" + pkg + "\x00" + callback
	if last, ok := s.scriptErrAt[key]; ok && now.Sub(last) < ScriptErrorEvery {
		return false, nil
	}
	items := []SupportItem{{Kind: "package", Name: pkg, Reason: ScriptErrorReason}}
	if err := s.SupportReport(session, pkg, items); err != nil {
		return false, err
	}
	if s.scriptErrAt == nil {
		s.scriptErrAt = map[string]time.Time{}
	}
	if len(s.scriptErrAt) >= scriptErrSweep {
		for k, t := range s.scriptErrAt {
			if now.Sub(t) >= ScriptErrorEvery {
				delete(s.scriptErrAt, k)
			}
		}
	}
	s.scriptErrAt[key] = now
	return true, nil
}
