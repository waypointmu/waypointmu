// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"html"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// startLogging and appendLog (TConsoleModel::toggleLogging, TBuffer::appendLog): the main
// console's lines, as they are shown, appended to a file in the Mudlet file area's log folder
// (getConfig("logDirectory"), /profile/log), plain text or, with logInHTML, an HTML document. The
// file is written through the world's vfs folder (vfs.FS.Append), so it stays in the sandbox.

type logState struct {
	on   bool
	html bool
	file string // the Mudlet path, /profile/log/<name>
	rel  string // the path in the Mudlet home folder
}

const logFolder = "log"

func (m *Layer) installLogging() {
	m.fn("startLogging", func(L *glua.LState) int {
		on := boolArg(L, "startLogging", 1, "turn logging on/off")
		lg := &m.logging
		if lg.on == on {
			L.Push(glua.LNil)
			if lg.on {
				L.Push(glua.LString("Main console output is already being logged to file: " + lg.file))
				L.Push(glua.LString(lg.file))
				L.Push(glua.LNumber(-1))
			} else {
				L.Push(glua.LString("Main console output was already not being logged to a file."))
				L.Push(glua.LNil)
				L.Push(glua.LNumber(-2))
			}
			return 4
		}
		if on {
			if err := m.startLog(); err != nil {
				L.Push(glua.LNil)
				L.Push(glua.LString("Main console output could not be logged to file: " + err.Error()))
				return 2
			}
			L.Push(glua.LTrue)
			L.Push(glua.LString("Main console output has started to be logged to file: " + lg.file))
			L.Push(glua.LString(lg.file))
			L.Push(glua.LNumber(1))
			return 4
		}
		file := lg.file
		m.stopLog()
		L.Push(glua.LTrue)
		L.Push(glua.LString("Main console output has stopped being logged to file: " + file))
		L.Push(glua.LString(file))
		L.Push(glua.LNumber(0))
		return 4
	})
	m.fn("appendLog", func(L *glua.LState) int {
		text := strArg(L, "appendLog", 1, "text to append to logfile")
		if m.logging.on {
			if m.logging.html {
				text = html.EscapeString(text)
			}
			m.logWrite(text)
		}
		return 0
	})
}

func (m *Layer) startLog() error {
	if m.opts.Home == nil {
		return fmt.Errorf("this world has no Mudlet file area")
	}
	_ = m.opts.Home.Mkdir(logFolder)
	now := m.r.Clock().Now()
	asHTML := cfgBoolOf(m.cfgValue("logInHTML"))
	ext := ".txt"
	if asHTML {
		ext = ".html"
	}
	name := now.Format("2006-01-02#15-04-05") + ext
	rel := logFolder + "/" + name
	head := ""
	if asHTML {
		head = "<!DOCTYPE HTML PUBLIC \"-//W3C//DTD HTML 4.01//EN\" \"http://www.w3.org/TR/html4/strict.dtd\">\n" +
			"<html>\n <head>\n  <meta http-equiv=\"Content-Type\" content=\"text/html; charset=utf-8\">\n" +
			"  <title>" + html.EscapeString(m.opts.Profile) + " - " + now.Format("Mon Jan 2 15:04:05 2006") + "</title>\n" +
			"  <style type='text/css'>\n   <!-- body { font-family: '" + m.ws.mainFont + "'; font-size: 100%; line-height: 1.125em; white-space: nowrap; color:rgb(255,255,255); background-color:rgb(0,0,0);}\n" +
			"   span { white-space: pre-wrap; } -->\n  </style>\n </head>\n <body><div>\n"
	}
	if err := m.opts.Home.WriteFile(rel, []byte(head)); err != nil {
		return err
	}
	m.logging = logState{on: true, html: asHTML, file: HomeDir + "/" + rel, rel: rel}
	return nil
}

func (m *Layer) stopLog() {
	if !m.logging.on {
		return
	}
	if m.logging.html {
		m.logWrite("</div></body>\n</html>\n")
	}
	file := m.logging.file
	m.logging = logState{file: file}
}

func (m *Layer) logWrite(s string) {
	if m.opts.Home != nil {
		_ = m.opts.Home.Append(m.logging.rel, []byte(s))
	}
}

// logLine writes one shown line of the main console to the log.
func (m *Layer) logLine(cells []cell) {
	if !m.logging.on {
		return
	}
	if !m.logging.html {
		var b strings.Builder
		for _, c := range cells {
			b.WriteRune(c.r)
		}
		m.logWrite(b.String() + "\n")
		return
	}
	var b strings.Builder
	for _, sp := range spansOf(cells) {
		fg, bg := rgbOf(sp.Fg, defaultFg), rgbOf(sp.Bg, defaultBg)
		if sp.Rev {
			fg, bg = bg, fg
		}
		style := fmt.Sprintf("color: rgb(%d,%d,%d); background: rgb(%d,%d,%d);", fg[0], fg[1], fg[2], bg[0], bg[1], bg[2])
		if sp.B {
			style += " font-weight: bold;"
		}
		if sp.I {
			style += " font-style: italic;"
		}
		var deco []string
		if sp.U {
			deco = append(deco, "underline")
		}
		if sp.St {
			deco = append(deco, "line-through")
		}
		if len(deco) > 0 {
			style += " text-decoration: " + strings.Join(deco, " ") + ";"
		}
		b.WriteString("<span style='" + style + "'>" + html.EscapeString(sp.S) + "</span>")
	}
	m.logWrite(b.String() + "<br>\n")
}
