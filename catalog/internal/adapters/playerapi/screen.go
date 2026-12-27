package playerapi

import "fmt"

// SetScreenSize sets the largest picture the player sends (it never scales a picture up); the player then
// rebuilds its encoding for the new size. Nothing is done if it already has it.
// It implements ports.Screen.
func (h *HLS) SetScreenSize(width, height int) error {
	if h.password() == "" {
		return fmt.Errorf("the player has not made its admin password yet")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	status, cur, err := h.call("GET", "/api/room/screen", nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("the player did not give the screen size (%d)", status)
	}
	if w, _ := cur["width"].(float64); int(w) == width {
		if hh, _ := cur["height"].(float64); int(hh) == height {
			return nil
		}
	}
	rate := cur["rate"]
	status, _, err = h.call("POST", "/api/room/screen", map[string]any{"width": width, "height": height, "rate": rate})
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("the player refused the size %dx%d@%v (%d)", width, height, rate, status)
	}
	return nil
}

// SetBitrateCap sets the most kbit/s the player's session sends (0: the settings' bit rates); the player starts
// its encoder again when it changes. It implements ports.Screen.
func (h *HLS) SetBitrateCap(kbps int) error {
	if h.password() == "" {
		return fmt.Errorf("the player has not made its admin password yet")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	status, _, err := h.call("POST", "/api/room/quality", map[string]any{"bitrate": kbps})
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("the player did not take the bit rate (%d; an older player has no limit)", status)
	}
	return nil
}
