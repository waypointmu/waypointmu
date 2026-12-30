// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"bufio"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// menuGame sends a connect screen and records the first line typed at it.
func menuGame(t *testing.T, screen string) (int, chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	got := make(chan string, 4)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_, _ = c.Write([]byte(screen))
		r := bufio.NewReader(c)
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				return
			}
			got <- strings.TrimRight(l, "\r\n")
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, got
}

// The connect screens of listed games, shortened (the menus are as the games send them).
func TestCharsetMenuAnswered(t *testing.T) {
	sow := "\r\nPlease, select your charset:\r\n  0. Windows zMUD\r\n  1. Windows JMC, Telnet\r\n  2. Windows JMC (old versions or #IAC send single)\r\n  3. KOI-8R\r\nEnter Charset:"
	for _, c := range []struct {
		name, screen, setting, answer, charset string
	}{
		{"sowmud", sow, "", "3", "KOI8-R"},
		{"sowmud, world set to KOI8-R", sow, "KOI8-R", "3", "KOI8-R"},
		{"bylins", "\r\nOnline: 109\r\n\r\nUsing keytable\r\n  0) Koi-8\r\n  1) Alt\r\n  2) Windows(JMC,MMC)\r\n  3) Windows(zMUD)\r\n  4) Windows(zMUD 'z')\r\n  5) UTF-8\r\n  9) TECT...\r\nSelect one : ", "", "5", "UTF-8"},
		{"bylins, world set to KOI8-R", "Using keytable\r\n  0) Koi-8\r\n  5) UTF-8\r\nSelect one : ", "KOI8-R", "0", "KOI8-R"},
		{"c7i", "BbI6EPuTE HOMEP KOgupoBKu: \r\n1. KOI-8      2. Windows(ZMud)    3. DOS(866)        \r\n4. Translit   5. Windows(JMC)     6. ISO8859-5       \r\n7. Mac        8. Windows(ZMud6)   9. Windows(MUSH)   \r\n10. UTF8      \r\nCodepage: ", "", "10", "UTF-8"},
		{"hiervard", "\t1. KOI8-R [Unix/Linux users] \t\r\r\n\t4. Win [JMC, MMC, Win9x Telnet] \t\r\r\n\t6. Translit input, KOI8-R output\r\r\n\r\r\nPlease, select your encoding [ENTER = 4]: ", "", "1", "KOI8-R"},
		{"arda", "\n\rViberite kodirovku: 1 - CP1251(Windows)  2 - KOI8R  3 - translit 4 - DOS", "", "2", "KOI8-R"},
		{"aladon", " \r\nAvailable charset: 1) KOI8, 2) Win1251, 3) DOS/Alt/866\r\nFor JMC or Windows telnet enter '2j' for other '2' only\r\nYou select:[2] ", "", "1", "KOI8-R"},
		{"df2", "1. koi8-r 2. alt (cp866) 3. win (cp1251) 4. iso (ISO-8859-5) 5. mac 6. translit\n\rPlease, choose the codepage (non-russian players should choose translit): ", "", "1", "KOI8-R"},
		{"balderdash", "     [1] - Win1251 (+)   [2] - KOI8      [3] - Alt(CP866) \r\n\r\nSelect your codepage: [1]", "", "2", "KOI8-R"},
		{"dot without space", "Select your charset: 0.KOI-8 1.DOS 2.JMC 3.ZMUD 4.ZMUD6+ :", "", "0", "KOI8-R"},
		{"dreamland", "1) KOI8-U          4) ISO (ISO-8859-5)   7) UTF-8 \r\n2) ALT (CP866)     5) MAC\r\nPlease, select your Ukrainian or Russian codepage:", "", "7", "UTF-8"},
		{"big5 font", "Best view with 800 * 600, Fixedsys font.\r\nAre you using BIG5 font(y/N)?", "", "n", "GBK"},
		{"big5 code, bare prompt", "Welcome.\r\n\r\nAre you using BIG5 code?(Yes|No)\r\n>", "", "no", "GBK"},
		{"gb or big5", "Welcome to TLBB! Select GB or BIG5 (gb/big5)\r\nPlease input gb or big5:", "", "gb", "GBK"},
	} {
		t.Run(c.name, func(t *testing.T) {
			port, got := menuGame(t, c.screen)
			e, r := newEngine(t)
			loadCharsetRule(t, e)
			if _, err := e.Connect(WorldSpec{Name: "cs", Host: "127.0.0.1", Port: port, Charset: c.setting}); err != nil {
				t.Fatal(err)
			}
			select {
			case l := <-got:
				if l != c.answer {
					t.Fatalf("answered %q, want %q\n%s", l, c.answer, r.dump())
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("not answered\n%s", r.dump())
			}
			if r.has("Warning") {
				t.Fatalf("the rule warns\n%s", r.dump())
			}
			if in := sessionInfo(t, e, "cs"); in.Charset != c.charset {
				t.Fatalf("charset %s, want %s", in.Charset, c.charset)
			}
			select {
			case l := <-got:
				t.Fatalf("sent a second line %q", l)
			case <-time.After(400 * time.Millisecond):
			}
		})
	}
}

func TestCharsetMenuLeftAlone(t *testing.T) {
	menu := "Please, select your charset:\r\n  0. Windows zMUD\r\n  3. KOI-8R\r\nEnter Charset:"
	for _, c := range []struct{ name, screen, setting, before string }{
		{"turned off", menu, "", "/set wpmu_charset_menu=off"},
		{"another encoding chosen", menu, "latin1", ""},
		{"utf-8 chosen, no utf-8 choice", menu, "utf-8", ""},
		{"a login prompt", "Commands: 1) Create 2) UTF-8 help\r\nBy what name do you wish to be known? ", "", ""},
		{"no menu", "Welcome. This game uses the KOI8-R encoding.\r\nName: ", "", ""},
		{"offer beside a name prompt", "Input 1 for GBK, 2 for UTF8, 3 for BIG5\r\nYour name:", "", ""},
		{"the menu already passed", menu + "\r\nWelcome!\r\nName: ", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			port, got := menuGame(t, c.screen)
			e, _ := newEngine(t)
			loadCharsetRule(t, e)
			if c.before != "" {
				execOnLoop(t, e, c.before)
			}
			if _, err := e.Connect(WorldSpec{Name: "cs", Host: "127.0.0.1", Port: port, Charset: c.setting}); err != nil {
				t.Fatal(err)
			}
			select {
			case l := <-got:
				t.Fatalf("sent %q", l)
			case <-time.After(1200 * time.Millisecond):
			}
		})
	}
}

func execOnLoop(t *testing.T, e *Engine, cmd string) {
	t.Helper()
	if err := e.Do(func() { e.in.Exec(cmd) }); err != nil {
		t.Fatal(err)
	}
}

func loadCharsetRule(t *testing.T, e *Engine) {
	t.Helper()
	// the library's rule, and cairn-gtf's names for its settings (wpmu_charset_menu)
	p, _ := filepath.Abs("testdata/libs/cairn-gtf/cairn-names.tf")
	execOnLoop(t, e, "/load -q charset.tf")
	execOnLoop(t, e, "/load -q "+filepath.ToSlash(p))
}
