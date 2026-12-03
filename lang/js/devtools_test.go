// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
)

func TestInspect(t *testing.T) {
	g := newRig(t, nil)
	var realm *Realm
	g.rs.World("w").Load(perm.Principal{Kind: perm.User, ID: "console", World: "w"}, Package{Files: map[string]string{"c.js": "export function start() {}"}, Entry: "c.js"}, func(r *Realm, err error) {
		if err != nil {
			t.Fatal(err)
		}
		realm = r
	})
	g.loop.RunUntilIdle()
	if realm == nil {
		t.Fatal("no realm")
	}
	res := realm.Inspect("40 + 2")
	if res.Error != nil || res.Values[0].Text != "42" {
		t.Fatalf("%+v", res)
	}
	res = realm.Inspect("var o = {a: [1, 'x'], m: new Map([['k', true]]), f: function named(a, b) {}}; o.self = o; o")
	v := res.Values[0]
	if res.Error != nil || v.Type != "object" || len(v.Children) != 4 {
		t.Fatalf("%+v", res)
	}
	if v.Children[0].Value.Text != "Array(2)" || v.Children[1].Value.Text != "Map(1)" || v.Children[2].Value.Text != "function named(2)" || v.Children[3].Value.Text != "[circular]" {
		t.Fatalf("%+v", v.Children)
	}
	// the helper itself is not an enumerable global
	if res := realm.Inspect("Object.keys(globalThis).indexOf('__wpmuInspect')"); res.Values[0].Text != "-1" {
		t.Fatalf("%+v", res)
	}
	res = realm.Inspect("function boom() { throw new TypeError('bad') } boom()")
	if res.Error == nil || !strings.Contains(res.Error.Message, "TypeError: bad") {
		t.Fatalf("%+v", res.Error)
	}
	if res := realm.Inspect("undefined"); res.Values[0].Text != "undefined" {
		t.Fatalf("%+v", res)
	}
}
