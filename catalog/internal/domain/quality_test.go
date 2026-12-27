package domain

import "testing"

func TestQuality(t *testing.T) {
	if w, h := FitHeight(1920, 1080, 720); w != 1280 || h != 720 {
		t.Errorf("1080 to 720: %dx%d", w, h)
	}
	if w, h := FitHeight(720, 576, 720); w != 720 || h != 576 {
		t.Errorf("a DVD under the limit: %dx%d", w, h)
	}
	if w, h := FitHeight(1024, 576, 360); w != 640 || h != 360 {
		t.Errorf("576 to 360: %dx%d", w, h)
	}
	u := &User{Quality: Quality720}
	if q := EffectiveQuality(u, &Session{}); q != Quality720 {
		t.Errorf("the user's: %q", q)
	}
	if q := EffectiveQuality(u, &Session{Quality: Quality360}); q != Quality360 {
		t.Errorf("the device's: %q", q)
	}
	if CheckQuality("4k") == nil || CheckQuality("") != nil {
		t.Error("the choices")
	}
}
