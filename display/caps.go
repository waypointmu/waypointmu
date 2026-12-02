// SPDX-License-Identifier: GPL-3.0-or-later

package display

// Frontend is the kind of display a head is.
type Frontend string

const (
	GUI      Frontend = "gui"
	TUI      Frontend = "tui"
	Headless Frontend = "headless"
)

// Caps is what one head can show (docs/design/03-go-client-api.md, "display"). This is the part
// the head registry needs now; the widget standard (04) adds the rest of the fields as it lands.
type Caps struct {
	Frontend Frontend
	Client   struct{ Name, Version string }
	Depth    int // 16, 256 or 16777216; 0 headless
	Cols     int
	Rows     int
	UTF8     bool
	Reader   bool // a screen reader is active
}
