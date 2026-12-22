// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import "testing"

func TestStdNamesLua(t *testing.T) {
	r, h := newRT(t, Options{Front: "gui"})
	for code, want := range map[string]string{
		`wpmu.log(wpmu.crypto.sha256("abc"))`:                                                "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		`wpmu.log(tostring((wpmu.crypto.sha256({base64 = {"YWI", "Yw=="}}))))`:               "nil",
		`wpmu.log(wpmu.crypto.sha256({base64 = {"YWJj"}}))`:                                  "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		`wpmu.log(wpmu.crypto.digest("SHA-1", "YWJj"))`:                                      "qZk+NkcGgWq6PiVxeFDCbJzQ2J0=",
		`wpmu.log(tostring((wpmu.encoding.base64ToText({"aGk", "IQ=="}))))`:                  "nil",
		`wpmu.log(wpmu.encoding.base64ToText({"aGk=", "IQ=="}))`:                             "hi!",
		`wpmu.log(#wpmu.crypto.random(6))`:                                                   "8",
		`wpmu.log(tostring(wpmu.perm.has("ui:slot")))`:                                       "true",
		`wpmu.log(wpmu.navigator.info().front)`:                                              "gui",
		`wpmu.log.warn("careful") wpmu.log("plain") wpmu.log("x", "error") wpmu.log("done")`: "done",
	} {
		if got := luaGot(t, r, h, code); got != want {
			t.Errorf("%s: got %q want %q", code, got, want)
		}
	}
	if len(h.errorsLogged()) != 1 {
		t.Errorf("errors logged %v", h.errorsLogged())
	}
}
