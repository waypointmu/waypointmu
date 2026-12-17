package engine

import "testing"

// %emojitype is on by default here too, and /emojitype and /set change it, telling the window.
func TestEmojitype(t *testing.T) {
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: t.TempDir(), DataDir: t.TempDir(), NoRC: true, EmojiType: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	if !e.EmojiTypeOn() {
		t.Fatal("not on at start")
	}
	e.Head().SendLine("", "/emojitype off")
	eventually(t, r, "off", func() bool { return r.has("emojitype is off") && !e.EmojiTypeOn() })
	e.Head().SendLine("", "/set emojitype=on")
	eventually(t, r, "on again, and the window told", func() bool { return e.EmojiTypeOn() && len(r.named("emojitype")) >= 2 })
}
