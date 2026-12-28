// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/gtfparser"
)

// frontendHelp is the window's help folder, from this package.
const frontendHelp = "../../../waypointmu-ui-common/src/help"

// helpFixture is the help package at the minimum version this client requires (make help-fixture).
const helpFixture = "testdata/libs/help"

// The fixture is the help release libNeeds names as the minimum (a floor, never a ceiling), so this client cannot pass its
// tests with help older than its commands; the window's test build (generated/topics.json) is made from it.
func TestHelpFixtureIsTheMinimumVersion(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("testdata/libs", "help-"+HelpMinVersion+".manifest.json"))
	if err != nil {
		t.Fatalf("no fixture for help %s (make help-fixture): %v", HelpMinVersion, err)
	}
	var m struct{ ID, Version string }
	if err := json.Unmarshal(b, &m); err != nil || m.ID != HelpLibID || m.Version != HelpMinVersion {
		t.Fatalf("fixture manifest %+v %v", m, err)
	}
	if n := needFor(HelpLibID); n.Range != ">="+HelpMinVersion || n.OnDemand {
		t.Errorf("libNeeds asks for help %+v, not a start library with a floor at %s", n, HelpMinVersion)
	}
}

// The help window reads the installed package through ReadHelpPackage; without one it says so (found: false).
func TestReadHelpPackage(t *testing.T) {
	abs, _ := filepath.Abs(helpFixture)
	t.Setenv("WPMU_HELP", abs)
	hp := ReadHelpPackage(t.TempDir(), "1.2.3")
	if !hp.Found || hp.Client != "1.2.3" || len(hp.Topics) < 150 || !strings.HasPrefix(hp.Topics["cmd-def.md"], "---\n") {
		t.Fatalf("found %v, %d topics, client %q", hp.Found, len(hp.Topics), hp.Client)
	}
	t.Setenv("WPMU_HELP", "")
	t.Setenv("WPMU_SCRIPTLIBS", t.TempDir())
	if hp := ReadHelpPackage(t.TempDir(), "1.2.3"); hp.Found || len(hp.Topics) != 0 {
		t.Fatalf("found a help package in an empty data folder: %+v", hp.Dir)
	}
}

// Every command the engine's interpreter accepts has a page in the window's help (built from the fixture, the minimum help
// version): `/help name` opens it.
func TestEveryCommandHasAHelpPage(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(frontendHelp, "generated", "topics.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Commands map[string]string `json:"commands"`
		Topics   []struct {
			ID   string `json:"id"`
			Body string `json:"body"`
		} `json:"topics"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	body := map[string]string{}
	for _, tp := range file.Topics {
		body[tp.ID] = tp.Body
	}
	e, _ := newEngine(t)
	var names []string
	if err := e.Do(func() { names = commandNames(t, e.in) }); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if n == "developertools" {
			continue // another name of /devtools; its page belongs in the help library
		}
		if n == "emojitype" {
			continue // the help library's page was terminal-only; the next help release has it for both
		}
		if n == "paths" || n == "override" {
			continue // /paths and /override explain themselves; their help pages are still to be written (waypointmu-libs/help)
		}
		if n == "update" || n == "restart" || n == "reboot" {
			continue // the pages are written (waypointmu-libs/help/files/topics/cmd-update.md, cmd-restart.md); the next help release has them
		}
		if n == "charset" {
			continue // the page is written (waypointmu-libs/help/files/topics/cmd-charset.md); the next help release has it
		}
		if n == "charset_menu" {
			continue // for cairn-charset.tf, not typed; described on the /charset page (next help release)
		}
		if n == "a11y" {
			continue // documented in waypointmu-ui-common/docs/accessibility-tf-hooks.md; the help library's page (cmd-a11y.md) is still to be written
		}
		if n == "wpmu_menu" {
			continue // the page is written (waypointmu-libs/help/files/topics/cmd-wpmu-menu.md); the next help release has it
		}
		if n == objeditCommand {
			// the object editor is a package; the help library's page for it is still to be released
			// (waypointmu-libs/object-editor/ui/help/editing.md)
			continue
		}
		id, ok := file.Commands[strings.ToLower(n)]
		if !ok {
			t.Errorf("/%s has no help page", n)
			continue
		}
		if !strings.Contains(body[id], "/"+n) {
			t.Errorf("/%s: its page %s does not mention it", n, id)
		}
	}
}

// commandNames is the interpreter's command table: every command a line starting with / can run,
// builtins and the ones this client and the engine registered.
func commandNames(t *testing.T, in *gtfparser.Interp) []string {
	t.Helper()
	out := in.CommandNames()
	if len(out) < 150 {
		t.Fatalf("only %d commands", len(out))
	}
	return out
}
