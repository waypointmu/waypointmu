// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// /help shows WaypointMU's own help (the shared topics both clients use, in the window's help
// browser): the engine asks the window to open it at the topic. TinyFugue's manual is not used; the
// only text taken from the tf-lib library is TinyFugue's original copyright notice, printed by
// /help copyright, because that library is TinyFugue's.

type helpData struct{}

// showHelp is /help run by the interpreter (a script, a key binding): the window opens its help at
// the topic ("" the home page; a name that is no topic becomes a search).
func (e *Engine) showHelp(topic string) {
	topic = strings.TrimSpace(topic)
	switch strings.ToLower(strings.TrimPrefix(topic, "/")) {
	case "copyright", "copying", "warranty":
		e.showCopyright()
		return
	}
	e.emitOnce("", "help", map[string]any{"topic": topic})
}

// showCopyright prints the tf-lib library's copyright notice (TinyFugue's, attached to that library)
// and opens the help page about licences.
func (e *Engine) showCopyright() {
	if body, ok := e.tfLibNotice(); ok {
		e.echo("The tf-lib library is TinyFugue's standard library; its notice follows.")
		e.echo("")
		for _, l := range body {
			e.echo(l)
		}
	}
	e.emitOnce("", "help", map[string]any{"topic": "copyright"})
}

// tfLibNotice reads the "copyright" entry of the tf-lib library's manual file (makehelp format:
// "&name" header lines, then the body). Nothing else of that file is used.
func (e *Engine) tfLibNotice() ([]string, bool) {
	path := e.in.Var("TFHELP")
	if path == "" && e.libDir != "" {
		path = filepath.Join(e.libDir, "tf-help")
	}
	if path == "" {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<16), 1<<20)
	var body []string
	inHeads, want, found := false, false, false
	for sc.Scan() {
		l := sc.Text()
		if strings.HasPrefix(l, "&") {
			if found && !inHeads {
				break
			}
			if !inHeads {
				want = false
			}
			inHeads = true
			if strings.EqualFold(strings.TrimSpace(l[1:]), "copyright") {
				want = true
			}
			continue
		}
		inHeads = false
		if want {
			found = true
			body = append(body, l)
		}
	}
	return body, found && len(body) > 0
}

// Help implements tf.Output.
func (e *Engine) Help(topic string) { e.showHelp(topic) }
