// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The reference is current: every entry of the table has its text, the golden file and the table agree, and
// docs/guide/abi/wpmu-api-reference.md is what the generator writes now.
func TestReferenceIsCurrent(t *testing.T) {
	out, err := Generate(read(t, goldenPath))
	if err != nil {
		t.Fatal(err)
	}
	if string(read(t, outPath)) != out {
		t.Fatal(outPath + " is out of date: run GOWORK=off go run ./tools/genabidocs from the repository root")
	}
}

func TestGoldenAndTableMustAgree(t *testing.T) {
	g := string(read(t, goldenPath))
	_, err := Generate([]byte(g + "sync zz.extra(x)\n"))
	if err == nil || !strings.Contains(err.Error(), "zz.extra") {
		t.Fatalf("want an error naming zz.extra, got %v", err)
	}
	_, err = Generate([]byte("api 1\nglobals: x\n"))
	if err == nil {
		t.Fatal("an empty golden must disagree with the table")
	}
}
