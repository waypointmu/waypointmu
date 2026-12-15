// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/waypointmu/waypointmu/core"
)

// wpmu.dialog.prompt({title, label, value}) -> Promise<string | null>: asks the player for a line
// of text; null when they cancel. Any package may ask; the client says which one is asking.

func init() {
	API = append(API, APIEntry{"dialog.prompt", Async, []string{"opts"}})
	asyncFns["dialog.prompt"] = func(r *Realm, a args, done func(any, error)) {
		var p core.PromptSpec
		if len(a) > 0 && strings.TrimSpace(string(a[0])) != "null" && json.Unmarshal(a[0], &p) != nil {
			done(nil, errors.New("prompt: {title, label, value} expected, all text"))
			return
		}
		ask := r.rt.rs.o.Prompt
		if ask == nil {
			done(nil, errors.New("this client has no dialogs"))
			return
		}
		err := ask(r.rt.world, r.id, p.Clean(), func(text string, ok bool) {
			if r.closed || r.off {
				return
			}
			if !ok {
				done(nil, nil)
				return
			}
			done(text, nil)
		})
		if err != nil {
			done(nil, err)
		}
	}
}
