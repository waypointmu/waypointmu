// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import "testing"

func TestTrustLocation(t *testing.T) {
	t.Setenv("WPMU_REPOSITORY_ROOT", "")
	for _, c := range []struct{ repo, set, want string }{
		{OfficialRepository, "", OfficialTrust},
		{"https://example.com/repo", "", ""},
		{OfficialRepository, "/a/folder", "/a/folder"},
	} {
		t.Setenv("WPMU_REPOSITORY", c.repo)
		t.Setenv("WPMU_TRUST", c.set)
		r, err := ConfiguredRepository("")
		if err != nil || r.Trust != c.want {
			t.Fatal(c, r.Trust, err)
		}
	}
}
