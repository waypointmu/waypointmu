// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
)

// Sig is a detached signature file (<file>.sig), the same shape as CMCP 0.2's sig field.
type Sig struct {
	Alg string `json:"alg"`
	Key string `json:"key"`
	Sig string `json:"sig"`
}

// Key is a public key as the registry lists it.
type Key struct {
	ID      string `json:"id"`
	Ed25519 string `json:"ed25519"`
	Since   string `json:"since,omitempty"`
	Until   string `json:"until,omitempty"`
	Revoked bool   `json:"revoked,omitempty"`
	Role    string `json:"role,omitempty"` // keys.json only: current or next
}

// ErrSignature is returned when no listed key verifies the data.
var ErrSignature = errors.New("pkg: signature does not verify")

// Sign signs data with priv under key id and returns the .sig file contents.
func Sign(priv ed25519.PrivateKey, id string, data []byte) []byte {
	b, _ := json.Marshal(Sig{Alg: "ed25519", Key: id, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, data))})
	return append(b, '\n')
}

// Verify checks sigFile over data against keys. The signing key must be listed by id,
// not revoked; it returns the id of the key that verified.
func Verify(keys []Key, data, sigFile []byte) (string, error) {
	var s Sig
	if err := json.Unmarshal(sigFile, &s); err != nil || s.Alg != "ed25519" {
		return "", fmt.Errorf("%w: unreadable signature file", ErrSignature)
	}
	raw, err := base64.StdEncoding.DecodeString(s.Sig)
	if err != nil {
		return "", fmt.Errorf("%w: bad signature encoding", ErrSignature)
	}
	for _, k := range keys {
		if k.ID != s.Key || k.Revoked {
			continue
		}
		p, err := base64.StdEncoding.DecodeString(k.Ed25519)
		if err != nil || len(p) != ed25519.PublicKeySize {
			continue
		}
		if ed25519.Verify(ed25519.PublicKey(p), data, raw) {
			return k.ID, nil
		}
	}
	return "", fmt.Errorf("%w (key %q)", ErrSignature, s.Key)
}
