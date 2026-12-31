// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package account is the list of a player's own relays kept in their Waypoint Online account: a
// name, addresses and a certificate fingerprint, read and written with the player's own access
// token. The token goes to the account service only, never to a relay.
//
// Pairing with a listed relay is wire.PairPassphrase.
package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Relay is one listed relay. The strings are what the account holds: treat them as text from
// outside (Clean) before showing them.
type Relay struct {
	ID          string    `json:"relay"`
	Name        string    `json:"name"`
	Addresses   []string  `json:"addresses"` // wss://host:port/tfsp
	Fingerprint string    `json:"fingerprint"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// API is where the account service is.
type API struct {
	Rest string // PostgREST, e.g. https://api.waypointmu.net/rest/v1
	Key  string // the apikey some local test stacks want ("" none)
	HTTP *http.Client
}

// ErrNotOffered: the service has no relay list (it is older than this program).
var ErrNotOffered = errors.New("Waypoint Online does not offer a relay list yet")

// Error is the service refusing a call.
type Error struct {
	Status int
	Msg    string
}

func (e *Error) Error() string { return fmt.Sprintf("Waypoint Online: %s (%d)", e.Msg, e.Status) }

func (a API) call(ctx context.Context, token, name string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Rest+"/rpc/"+name, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if a.Key != "" {
		req.Header.Set("apikey", a.Key)
	}
	hc := http.Client{Timeout: 15 * time.Second}
	if a.HTTP != nil {
		hc = *a.HTTP
	}
	// a redirect would carry the token somewhere else
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("Waypoint Online cannot be reached: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusNotFound {
		return ErrNotOffered
	}
	if res.StatusCode >= 300 {
		var m struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &m)
		if m.Message == "" {
			m.Message = http.StatusText(res.StatusCode)
		}
		return &Error{Status: res.StatusCode, Msg: Clean(m.Message)}
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	return json.Unmarshal(data, out)
}

// List is the account's relays.
func (a API) List(ctx context.Context, token string) ([]Relay, error) {
	var out []Relay
	err := a.call(ctx, token, "my_account_relays", struct{}{}, &out)
	return out, err
}

// Publish adds or replaces the listing of r.ID.
func (a API) Publish(ctx context.Context, token string, r Relay) error {
	return a.call(ctx, token, "publish_account_relay", map[string]any{"p_relay": r.ID, "p_name": r.Name,
		"p_addresses": r.Addresses, "p_fingerprint": r.Fingerprint}, nil)
}

// Unpublish removes the listing of the relay with id.
func (a API) Unpublish(ctx context.Context, token, id string) error {
	return a.call(ctx, token, "unpublish_account_relay", map[string]any{"p_relay": id}, nil)
}

// Clean is s without control characters, for showing.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7f && r < 0xa0 {
			return -1
		}
		return r
	}, s)
}
