// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "testing"

func TestParseConstraint(t *testing.T) {
	cases := []struct {
		in   any
		want string
		bad  bool
	}{
		{in: 120.0, want: "120px"},
		{in: 7, want: "7px"},
		{in: -20.0, want: "-20px"},
		{in: "120", want: "120px"},
		{in: "120px", want: "120px"},
		{in: "30%", want: "30%"},
		{in: "3c", want: "3c"},
		{in: "50%-10px", want: "50%-10px"},
		{in: "25% + 1c", want: "25%+1c"},
		{in: "-20%", want: "80%"}, // Geyser: a negative percentage is the equivalent positive
		{in: "-20%+5px", want: "80%+5px"},
		{in: "-2c", want: "-2c"},
		{in: "2fr", want: "2fr"},
		{in: "auto", want: "auto"},
		{in: "", want: ""},
		{in: nil, want: ""},
		{in: "12q", bad: true},
		{in: true, bad: true},
	}
	for _, c := range cases {
		got, err := NormConstraint(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("%v: want an error, got %q", c.in, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%v: got %q, %v; want %q", c.in, got, err, c.want)
		}
		if got != "" {
			if _, err := ParseLength(got); err != nil {
				t.Errorf("%v: %q does not parse back: %v", c.in, got, err)
			}
		}
	}
}

func TestConstraintResolve(t *testing.T) {
	l, _ := ParseConstraint("50%-10px")
	if v := l.Resolve(400, 8); v != 190 {
		t.Fatalf("50%%-10px of 400: %v", v)
	}
	l, _ = ParseConstraint("2c+3")
	if v := l.Resolve(0, 8); v != 19 {
		t.Fatalf("2c+3 at 8 px cells: %v", v)
	}
}

// A far-edge width or height ends that far before the parent's far edge, wherever x is.
func TestSolveFarEdgeSize(t *testing.T) {
	root := &Node{ID: "r", Widget: "layer", Layout: Layout{Dir: "abs"}, Children: []*Node{
		{ID: "a", Widget: "label", Layout: Layout{X: "80px", Y: "-48px", W: "-80px", H: "32px"}},
	}}
	res, err := Solve(root, 100, 30, Nominal, "gui")
	if err != nil {
		t.Fatal(err)
	}
	b := res["a"]
	if b.PX != 80 || b.PW != 800-80-80 || b.PY != 480-48 || b.PH != 32 {
		t.Fatalf("far-edge width: %+v", b)
	}
}
