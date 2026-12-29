package domain

import "testing"

// The player checks the same one (tests/ViewerTokensTests.cs in streamiso-player).
func TestStreamToken(t *testing.T) {
	want := "v1.1.1800000060.PhvK-tZBzZeh7VqjrayZoi7MPimIYaSWZM9yRI-pOqU"
	if got := StreamToken("0123456789abcdef0123456789abcdef", "1", 1_800_000_060); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
