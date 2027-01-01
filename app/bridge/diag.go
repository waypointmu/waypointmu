// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/waypointmu/waypointmu/app/engine"
)

// The build stamps the engine's build sets (-ldflags -X): the parser's and the shell's commits.
var ParserStamp, ShellStamp string

// Diagnostics is what the engine knows about itself for a bug report: versions, the start-up and
// the installed packages. It holds no game text, addresses, names of worlds or settings; the
// start-up lines are program messages and are redacted by whoever shows them.
type Diagnostics struct {
	Engine    string        `json:"engine"`
	Parser    string        `json:"parser"`
	Shell     string        `json:"shell"`
	Go        string        `json:"go"`
	System    string        `json:"system"` // GOOS/GOARCH
	Uptime    int64         `json:"uptime"` // seconds since the engine started
	BootMode  string        `json:"bootMode"`
	Problems  int           `json:"problems"` // errors and warnings at start-up
	BootLines []string      `json:"bootLines"`
	HeapBytes uint64        `json:"heapBytes"`
	SysBytes  uint64        `json:"sysBytes"`
	Packages  []DiagPackage `json:"packages"`
}

// DiagPackage is one installed package.
type DiagPackage struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Kind    string `json:"kind"`
	Origin  string `json:"origin"`
	Shipped bool   `json:"shipped"`
	Enabled bool   `json:"enabled"`
}

func (b *Bridge) diagnostics() map[string]func(json.RawMessage) (any, error) {
	started := time.Now()
	e := b.svc.Engine()
	return map[string]func(json.RawMessage) (any, error){
		"diagnostics": take(func(none) (any, error) {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			boot := e.BootStatus()
			d := Diagnostics{Engine: engine.CoreStamp, Parser: ParserStamp, Shell: ShellStamp, Go: runtime.Version(),
				System: runtime.GOOS + "/" + runtime.GOARCH, Uptime: int64(time.Since(started).Seconds()),
				BootMode: boot.Mode, Problems: boot.Problems, BootLines: e.BootLines(),
				HeapBytes: m.HeapAlloc, SysBytes: m.Sys, Packages: []DiagPackage{}}
			if d.Parser == "" { // a build that stamped nothing: what the module list says
				if bi, ok := debug.ReadBuildInfo(); ok {
					for _, dep := range bi.Deps {
						if dep.Path == "github.com/waypointmu/gtfparser" || dep.Path == "github.com/waypointmu/gtfparser2/v2" {
							d.Parser = dep.Version
						}
					}
				}
			}
			for _, p := range e.AllPackages() {
				d.Packages = append(d.Packages, DiagPackage{ID: p.Name, Version: p.Version, Kind: p.Kind,
					Origin: p.Origin, Shipped: p.Info["shipped"] == "true", Enabled: p.Enabled})
			}
			return d, nil
		}),
	}
}
