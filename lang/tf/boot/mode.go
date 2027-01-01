// SPDX-License-Identifier: GPL-3.0-or-later

package boot

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/gtfparser2/v2/bundle"
	"github.com/waypointmu/gtfparser2/v2/lang"
)

// Mode is how a client starts: the graded start options (docs/design/08, "Errors and safe mode").
type Mode struct {
	Safe     bool   // --safe: no cairn-gtf, libraries, startup files or activation; the world list only
	NoStdlib bool   // --no-stdlib: no cairn-gtf and no library checks; the engine's library and the startup files still load
	NoRC     bool   // --no-rc: no startup files
	NoExt    bool   // --no-ext: no activation (extensions, enabled modules, session restore)
	Stdlib   string // --stdlib=<path>: another entry point (file) or standard library (folder)
}

// String is %wpmu_bootmode: "normal", or the active modes separated by spaces.
func (m Mode) String() string {
	var p []string
	for _, f := range []struct {
		on   bool
		name string
	}{{m.Safe, "safe"}, {m.NoStdlib, "no-stdlib"}, {m.NoRC, "no-rc"}, {m.NoExt, "no-ext"}} {
		if f.on {
			p = append(p, f.name)
		}
	}
	if len(p) == 0 {
		return "normal"
	}
	return strings.Join(p, " ")
}

// Flag takes one command-line argument; false when it is not a start option. "--stdlib" alone
// takes its path from next (consumed reports that it did).
func (m *Mode) Flag(arg, next string) (ok, consumed bool) {
	switch arg {
	case "--safe":
		m.Safe = true
	case "--no-stdlib":
		m.NoStdlib = true
	case "--no-rc":
		m.NoRC = true
	case "--no-ext":
		m.NoExt = true
	case "--stdlib":
		if next == "" {
			return false, false
		}
		m.Stdlib = next
		return true, true
	default:
		if v, ok := strings.CutPrefix(arg, "--stdlib="); ok {
			m.Stdlib = v
			return true, false
		}
		return false, false
	}
	return true, false
}

// FromEnv reads WPMU_BOOTMODE (words: safe, no-stdlib, no-rc, no-ext; spaces or commas) and
// WPMU_STDLIB.
func FromEnv(getenv func(string) string) Mode {
	var m Mode
	for _, w := range strings.FieldsFunc(getenv("WPMU_BOOTMODE"), func(r rune) bool { return r == ' ' || r == ',' }) {
		m.Flag("--"+strings.TrimPrefix(strings.ToLower(w), "--"), "")
	}
	m.Stdlib = getenv("WPMU_STDLIB")
	return m
}

// Over gives the flags precedence over env: the switches add up, a flag's --stdlib wins.
func (m Mode) Over(env Mode) Mode {
	out := Mode{
		Safe: m.Safe || env.Safe, NoStdlib: m.NoStdlib || env.NoStdlib,
		NoRC: m.NoRC || env.NoRC, NoExt: m.NoExt || env.NoExt, Stdlib: env.Stdlib,
	}
	if m.Stdlib != "" {
		out.Stdlib = m.Stdlib
	}
	return out
}

// Repair is the line every non-normal mode prints after its banner.
const Repair = "% To repair: /lib status, /lib install <id>, /lib decide <id> ask, /package disable <id>; then start normally."

// Banner is what a client prints at start for the mode (nothing in a normal start).
func (m Mode) Banner() []string {
	var out []string
	if m.Stdlib != "" && !m.Safe {
		out = append(out, "% Booting the standard library from "+m.Stdlib+".")
	}
	if m.String() != "normal" {
		var what string
		switch {
		case m.Safe:
			what = "no libraries, no startup files, no extensions; only the saved worlds are loaded"
		default:
			var p []string
			if m.NoStdlib {
				p = append(p, "without cairn-gtf and its library checks")
			}
			if m.NoRC {
				p = append(p, "without your startup files")
			}
			if m.NoExt {
				p = append(p, "without extensions, enabled modules or automatic connections")
			}
			what = strings.Join(p, ", ")
		}
		out = append(out, "% Started in "+m.String()+" mode: "+what+".", Repair)
	}
	return out
}

// LibID is the standard library's id in the registry and in libNeeds: cairn-gtf, which holds the
// whole of it (the engine's gtflib and WaypointMU's parts over it). No program carries TF script.
const LibID = "cairn-gtf"

// StdEntry is the file in that library's folder that loads the engine's part of it alone (gtflib's),
// which is what the fixed order loads; the folder is %TFLIBDIR.
const StdEntry = "stdlib.tf"

// entryNames are cairn-gtf's entry point, first one found: a release holds the compiled bundle and
// the sources, a waypointmu-libs checkout the sources. A bundle compiled for another instruction set
// than this engine's is passed over for the sources.
var entryNames = []string{LibID + ".gtfx", LibID + ".tf"}

// EntryFile is the entry point in a folder, when it holds one that can be read.
func EntryFile(dir string) (string, bool) {
	for _, n := range entryNames {
		p := filepath.Join(dir, n)
		if st, err := os.Stat(p); err == nil && !st.IsDir() && readable(p) == nil && runnable(p) {
			return p, true
		}
	}
	return "", false
}

// runnable says whether this engine can run p: any script, and a bundle of sources or of code of
// its own instruction set.
func runnable(p string) bool {
	if !strings.HasSuffix(p, ".gtfx") {
		return true
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	b, err := bundle.Parse(data)
	if err != nil {
		return true // not a readable bundle: loading it says why
	}
	return b.InstructionSet() == 0 || b.InstructionSet() == lang.InstructionSet
}

// Entry finds the entry point to load: --stdlib's file or folder, else cairn-gtf's. dir is the
// folder its relative loads are found in (%wpmu_cairn). With no cairn-gtf and no --stdlib, entry
// is "" (the fixed order). An error means --stdlib names something unusable: start in safe mode.
func Entry(m Mode, cairnDir string) (entry, dir string, err error) {
	if m.Stdlib != "" {
		p := m.Stdlib
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		st, err := os.Stat(p)
		if err != nil {
			return "", "", fmt.Errorf("--stdlib %s: %w", m.Stdlib, err)
		}
		if st.IsDir() {
			e, ok := EntryFile(p)
			if !ok {
				return "", "", fmt.Errorf("--stdlib %s: no %s in it", m.Stdlib, strings.Join(entryNames, " or "))
			}
			return e, p, nil
		}
		if err := readable(p); err != nil {
			return "", "", fmt.Errorf("--stdlib %s: %w", m.Stdlib, err)
		}
		return p, filepath.Dir(p), nil
	}
	if cairnDir == "" {
		return "", "", nil
	}
	if e, ok := EntryFile(cairnDir); ok {
		return e, cairnDir, nil
	}
	return "", "", nil
}

func readable(p string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	return f.Close()
}
