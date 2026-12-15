//go:build !wpmu_nojs

package js

import "testing"

// BenchmarkRealmStart is a realm with an empty package: engine + prelude (incl. the standard names).
func BenchmarkRealmStart(b *testing.B) {
	g := newRig(b, nil)
	for i := 0; i < b.N; i++ {
		g.mustLoad("w", "p"+string(rune('a'+i%26))+string(rune('a'+i/26%26))+string(rune('a'+i/676%26)), "export function start() {}")
	}
}

func TestStdPreludeSize(t *testing.T) {
	t.Logf("standard-names prelude: %d bytes of %d total", len(stdNamesPrelude), len(prelude()))
}
