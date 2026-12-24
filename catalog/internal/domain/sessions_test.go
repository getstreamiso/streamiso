package domain

import "testing"

func TestMediaToken(t *testing.T) {
	secret := []byte("0123456789abcdef")
	tok := MediaToken(secret, 7, 1000)
	if got := MediaTokenUser(secret, tok, 999); got != 7 {
		t.Errorf("a fresh token gave user %d, want 7", got)
	}
	if got := MediaTokenUser(secret, tok, 1001); got != 0 {
		t.Errorf("an expired token gave user %d", got)
	}
	if got := MediaTokenUser([]byte("another secret.."), tok, 999); got != 0 {
		t.Errorf("a token of another server gave user %d", got)
	}
	for _, bad := range []string{"", "7.1000", "8.1000." + tok[len("7.1000."):], "7.2000." + tok[len("7.1000."):], tok + "x"} {
		if got := MediaTokenUser(secret, bad, 999); got != 0 {
			t.Errorf("MediaTokenUser(%q) = %d, want 0", bad, got)
		}
	}
}

func TestSessionLapsed(t *testing.T) {
	day := int64(24 * 3600)
	web := &Session{Kind: SessionWeb, Seen: 0}
	app := &Session{Kind: SessionApp, Seen: 0}
	key := &Session{Kind: SessionKey, Seen: 0}
	if web.Lapsed(89*day) || !web.Lapsed(91*day) {
		t.Error("a browser's session should last 90 days unused")
	}
	if app.Lapsed(91*day) || !app.Lapsed(366*day) {
		t.Error("an app's session should last a year unused")
	}
	if key.Lapsed(10000 * day) {
		t.Error("an API key lapsed")
	}
}

func TestCleanDeviceName(t *testing.T) {
	if got := CleanDeviceName("  Living\x00 room\nTV  "); got != "Living room TV" && got != "Living roomTV" {
		t.Errorf("CleanDeviceName = %q", got)
	}
	if got := []rune(CleanDeviceName(string(make([]rune, 0)) + "ááááááááááááááááááááááááááááááááááááááááááááááááááááááááááááááááááááááá")); len(got) != 64 {
		t.Errorf("a long name kept %d characters, want 64", len(got))
	}
}
