// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "github.com/waypointmu/waypointmu/net/route"

// Address reads a pasted address (route.Address).
func Address(s string) (Endpoint, bool, error) {
	e, ok, err := route.Address(s)
	return Endpoint{Kind: e.Kind, Host: e.Host, Port: e.Port, URL: e.URL}, ok, err
}

// fromAddress rewrites a world whose host is a pasted address into host, port and the way to connect.
func (w *World) fromAddress() error {
	e, ok, err := Address(w.Host)
	if !ok {
		return err
	}
	w.Host, w.Port, w.TLS = e.Host, e.Port, e.Kind == "tls"
	w.Endpoints = []Endpoint{}
	w.Connect = e.Kind
	if e.URL != "" {
		w.Connect, w.Endpoints = "auto", []Endpoint{{Kind: e.Kind, URL: e.URL}}
	}
	return nil
}
