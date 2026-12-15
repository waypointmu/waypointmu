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

// The reference is current: every function in the golden file has a description and a
// permission, no description is left over, and docs/guide/abi/wpmu-api-reference.md is what the
// generator writes now.
func TestReferenceIsCurrent(t *testing.T) {
	out, err := Generate(read(t, goldenPath), read(t, descPath))
	if err != nil {
		t.Fatal(err)
	}
	if string(read(t, outPath)) != out {
		t.Fatal(outPath + " is out of date: run GOWORK=off go run ./tools/genabidocs from the repository root")
	}
}

func TestMissingDescriptionFails(t *testing.T) {
	g := "api 1\nsync a.b(x)\nsync c()\nglobals: x\n"
	_, err := Generate([]byte(g), []byte(`{"a.b":{"permission":"none","description":"d"}}`))
	if err == nil || !strings.Contains(err.Error(), "c") {
		t.Fatalf("want an error naming c, got %v", err)
	}
	_, err = Generate([]byte(g), []byte(`{"a.b":{"permission":"none","description":"d"},"c":{"permission":"none","description":"d"},"z":{"permission":"none","description":"d"}}`))
	if err == nil || !strings.Contains(err.Error(), "z") {
		t.Fatalf("want an error naming z, got %v", err)
	}
}
