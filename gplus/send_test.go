package gplus

import "testing"

// A send action sends its text as it is written: placeholders in it are not replaced, so a
// name the game gave can never become command syntax (SPEC.3 3.2.6).
func TestSendActionSendsLiteralText(t *testing.T) {
	_, w, h := newWorld(t, guiCaps, "", fixture())
	w.SetPlaces(aboard)
	var button *Node
	for _, n := range nodes(w.Model()) {
		if n.Local == "go" {
			button = n
		}
	}
	if button == nil {
		t.Fatal("the button is not drawn")
	}
	h.lines, h.cmds = nil, nil
	if err := w.Activate(Event{Target: button.ID, Event: "click", Key: "x;give #1=1000"}); err != nil {
		t.Fatal(err)
	}
	if len(h.lines) != 1 || h.lines[0][len(h.lines[0])-len("+where {$event.key}"):] != "+where {$event.key}" {
		t.Fatalf("lines %q", h.lines)
	}
	if len(h.cmds) != 1 {
		t.Fatalf("the cmd action of the same button: %v", h.cmds)
	}
}
