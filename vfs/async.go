// SPDX-License-Identifier: GPL-3.0-or-later

package vfs

import (
	"context"
	"io/fs"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// Async runs an FS's calls on core's store workers and posts each result back to the loop,
// so a script's file call never blocks the loop. done always runs on the loop.
type Async struct {
	Loop *core.Loop
	Src  core.Source
	FS   FS
}

func run[T any](a Async, work func() (T, error), done func(T, error)) {
	core.AsyncKind(a.Loop, core.KindStore, a.Src, func(context.Context) (T, error) { return work() }, done)
}

func (a Async) ReadFile(name string, done func([]byte, error)) {
	run(a, func() ([]byte, error) { return a.FS.ReadFile(name) }, done)
}

func (a Async) WriteFile(name string, b []byte, done func(error)) {
	run(a, func() (struct{}, error) { return struct{}{}, a.FS.WriteFile(name, b) }, func(_ struct{}, err error) { done(err) })
}

func (a Async) Append(name string, b []byte, done func(error)) {
	run(a, func() (struct{}, error) { return struct{}{}, a.FS.Append(name, b) }, func(_ struct{}, err error) { done(err) })
}

func (a Async) Remove(name string, done func(error)) {
	run(a, func() (struct{}, error) { return struct{}{}, a.FS.Remove(name) }, func(_ struct{}, err error) { done(err) })
}

func (a Async) Rename(old, newName string, done func(error)) {
	run(a, func() (struct{}, error) { return struct{}{}, a.FS.Rename(old, newName) }, func(_ struct{}, err error) { done(err) })
}

func (a Async) Mkdir(name string, done func(error)) {
	run(a, func() (struct{}, error) { return struct{}{}, a.FS.Mkdir(name) }, func(_ struct{}, err error) { done(err) })
}

func (a Async) ReadDir(name string, done func([]fs.DirEntry, error)) {
	run(a, func() ([]fs.DirEntry, error) { return a.FS.ReadDir(name) }, done)
}

func (a Async) Stat(name string, done func(fs.FileInfo, error)) {
	run(a, func() (fs.FileInfo, error) { return a.FS.Stat(name) }, done)
}
