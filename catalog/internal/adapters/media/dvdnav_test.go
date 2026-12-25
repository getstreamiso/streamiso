package media

import (
	"testing"
)

func TestCommandJump(t *testing.T) {
	for _, c := range []struct {
		cmd  []byte
		want jump
		ok   bool
	}{
		{[]byte{0x30, 0x02, 0, 0, 0, 0x05, 0, 0}, jump{global: 5}, true}, // JumpTT 5
		{[]byte{0x30, 0x03, 0, 0, 0, 0x02, 0, 0}, jump{local: 2}, true},  // JumpVTS_TT 2
		{[]byte{0x30, 0x05, 0, 0x03, 0, 0x01, 0, 0}, jump{local: 1}, true},
		{[]byte{0x30, 0x06, 0, 0, 0, 0x40, 0, 0}, jump{}, false}, // JumpSS: a menu
		{[]byte{0x20, 0x04, 0, 0, 0, 0x05, 0, 0}, jump{}, false}, // a link within the domain
		{[]byte{0x71, 0x00, 0, 0x0f, 0, 0x05, 0, 0}, jump{}, false},
		{[]byte{0x30, 0x02, 0, 0, 0, 0x00, 0, 0}, jump{}, false},
	} {
		got, ok := commandJump(c.cmd)
		if got != c.want || ok != c.ok {
			t.Errorf("% x: %+v %v, want %+v %v", c.cmd, got, ok, c.want, c.ok)
		}
	}
}

// button is 18 bytes: where it is, where each arrow goes, its command.
func button(x0, x1, y0, y1 int, up, down, left, right byte, cmd ...byte) []byte {
	b := []byte{byte(x0 >> 4), byte(x0&0x0f)<<4 | byte(x1>>8), byte(x1), byte(y0 >> 4), byte(y0&0x0f)<<4 | byte(y1>>8), byte(y1),
		up, down, left, right}
	return append(b, cmd...)
}

func TestReadButtons(t *testing.T) {
	jt := func(n byte) []byte { return []byte{0x30, 0x02, 0, 0, 0, n, 0, 0} }
	var b []byte
	b = append(b, button(100, 300, 100, 140, 2, 2, 1, 1, jt(1)...)...) // 1: Play; up and down go to 2
	b = append(b, button(100, 300, 200, 240, 1, 1, 3, 2, jt(2)...)...) // 2: Extras; left goes to 3
	b = append(b, button(20, 60, 400, 440, 3, 3, 3, 2, jt(3)...)...)   // 3: reached by left from 2
	b = append(b, button(600, 700, 20, 60, 4, 4, 4, 4, jt(4)...)...)   // 4: no arrow leads to it
	b = append(b, button(10, 20, 10, 20, 1, 1, 1, 1, jt(5)...)...)     // 5: tiny, though 1 is not linked to it
	got := readButtons(b, 5, 0)
	want := []bool{false, false, false, true, true}
	for i, w := range want {
		if got[i].hidden != w {
			t.Errorf("button %d hidden: %v", i+1, got[i].hidden)
		}
		if j, _ := commandJump(got[i].cmd); j.global != i+1 {
			t.Errorf("button %d opens %+v", i+1, j)
		}
	}
	// the menu starts on button 4: not hidden then
	if readButtons(b, 5, 4)[3].hidden {
		t.Error("the first button of the menu is hidden")
	}
}
