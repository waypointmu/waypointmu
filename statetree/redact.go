// SPDX-License-Identifier: GPL-3.0-or-later

// Package statetree is the app-state tree: a registry of providers, each answering for a path
// (worlds/<name>/widgets, client/settings ...) with a JSON value, redacted by name pattern. The
// remote-control server, the inspector realms and wpmu.state read the same tree, so a subsystem
// that registers a provider becomes inspectable everywhere at once.
package statetree

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Hidden replaces a value whose name says it is a secret.
const Hidden = "[redacted]"

// secretName matches the names of values that hold a secret. It errs on the side of hiding.
var secretName = regexp.MustCompile(`(?i)(token|passw|passphrase|secret|credential|cookie|bearer|auth|(api|private|access|signing|session|encryption|license)[-_.]?key|(^|[._-])key$)`)

// SecretName says whether a variable, field or setting called name holds a secret.
func SecretName(name string) bool { return secretName.MatchString(name) }

// Redact returns v as plain JSON data (maps, slices, scalars) with every value whose map key
// SecretName hides. Strings are cut to maxText bytes (0: not cut).
func Redact(v any, maxText int) any {
	b, err := json.Marshal(v)
	if err != nil {
		return "(not representable: " + err.Error() + ")"
	}
	var plain any
	if json.Unmarshal(b, &plain) != nil {
		return nil
	}
	return redact(plain, maxText)
}

func redact(v any, maxText int) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if SecretName(k) {
				if e != nil && e != "" {
					x[k] = Hidden
				}
				continue
			}
			x[k] = redact(e, maxText)
		}
		return x
	case []any:
		for i, e := range x {
			x[i] = redact(e, maxText)
		}
		return x
	case string:
		if maxText > 0 && len(x) > maxText {
			return strings.ToValidUTF8(x[:maxText], "") + "…"
		}
	}
	return v
}
