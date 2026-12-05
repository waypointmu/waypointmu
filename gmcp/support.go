// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"errors"
	"fmt"
	"slices"
)

// GNext.Support.Report (GMCP+ package spec 3.3.11): a client that cannot draw or run something a
// package uses says so, so the server may pick other variants. The client sends it after the
// install-time check and again when the set of unsupported items changes; the server must not
// disconnect on it.

// SupportReportPkg is the GMCP message the report goes out as.
const SupportReportPkg = "GNext.Support.Report"

// SupportKinds are the item kinds a report may name (spec 3.3.11).
var SupportKinds = []string{"widget", "frame", "event", "library", "package", "feature"}

// SupportReasons are the reasons a report may give (spec 3.3.11).
var SupportReasons = []string{"unsupported_widget", "unsupported_frame_type", "unsupported_content",
	"missing_library", "missing_feature", "abi_mismatch", "not_implemented", "denied"}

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
