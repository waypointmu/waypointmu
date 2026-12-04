// SPDX-License-Identifier: GPL-3.0-or-later

//go:build js && wasm

package mudlet

// In a browser build there is no store (modernc.org/sqlite has no js/wasm port; 15-web.md):
// luasql.sqlite3 is not offered, so require("luasql.sqlite3") fails as it would in a Mudlet
// built without it, and Mudlet's db: reports that.

type sqlConns struct{}

func (sqlConns) closeAll() {}

func (m *Layer) installLuaSQL() {}
