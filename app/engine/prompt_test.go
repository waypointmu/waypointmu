// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
)

// wpmu.dialog.prompt reaches the window as a prompt, and the package gets the answer or nothing.
func TestStdPrompt(t *testing.T) {
	for lang, src := range map[string]string{
		"js": `export function start(api) {
  wpmu.dialog.prompt({ title: "Layout", label: "Name", value: "Combat" }).then((a) => {
    wpmu.echo("first [" + a + "]");
    return wpmu.dialog.prompt({ title: "Layout" });
  }).then((b) => wpmu.echo("second [" + (b === null || b === undefined ? "cancelled" : b) + "]"));
}`,
		"lua": `function start(api)
  wpmu.dialog.prompt({ title = "Layout", label = "Name", value = "Combat" }, function(a)
    wpmu.echo("first [" .. tostring(a) .. "]")
    wpmu.dialog.prompt({ title = "Layout" }, function(b) wpmu.echo("second [" .. (b or "cancelled") .. "]") end)
  end)
end`,
	} {
		t.Run(lang, func(t *testing.T) {
			s := newScreenEngine(t, false)
			heardGame(t, s, "gm")
			installStd(t, s, "gm", "dev/me/asks", lang, "", src)
			eventually(t, s.r, "the prompt", func() bool { return len(s.e.PendingPrompts()) == 1 })
			q := s.e.PendingPrompts()[0]
			if q.Package != "dev/me/asks" || q.Title != "Layout" || q.Label != "Name" || q.Value != "Combat" {
				t.Fatalf("prompt: %+v", q)
			}
			if err := s.e.AnswerPrompt(q.ID, true, "Night"); err != nil {
				t.Fatal(err)
			}
			eventually(t, s.r, "the second prompt", func() bool {
				p := s.e.PendingPrompts()
				return len(p) == 1 && p[0].ID != q.ID && strings.Contains(s.r.dump(), "first [Night]")
			})
			if err := s.e.AnswerPrompt(s.e.PendingPrompts()[0].ID, false, ""); err != nil {
				t.Fatal(err)
			}
			eventually(t, s.r, "the cancel", func() bool { return strings.Contains(s.r.dump(), "second [cancelled]") })
		})
	}
}
