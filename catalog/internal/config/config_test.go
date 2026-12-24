package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlayerPasswords(t *testing.T) {
	c := Config{PlayerInfoDir: t.TempDir()}
	if v, a := c.PlayerPasswords(); v != "" || a != "" {
		t.Fatalf("before the player starts: %q %q, want none", v, a)
	}
	// as the player writes it (player/src/Settings.cs, Secrets)
	data := `{"viewer":"0123456789abcdef","admin":"fedcba9876543210"}`
	if err := os.WriteFile(filepath.Join(c.PlayerInfoDir, "secrets.json"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, a := c.PlayerPasswords(); v != "0123456789abcdef" || a != "fedcba9876543210" {
		t.Errorf("got %q %q", v, a)
	}
}
