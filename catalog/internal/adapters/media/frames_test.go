package media

import (
	"slices"
	"testing"
)

// pack is a DVD sector with a video packet, encrypted or not.
func pack(encrypted bool) []byte {
	p := make([]byte, sectorSize)
	copy(p, []byte{0, 0, 1, 0xba})
	p[13] = 0xf8 // no padding
	copy(p[14:], []byte{0, 0, 1, 0xe0, 7, 0xec, 0x80})
	if encrypted {
		p[20] |= 0x10
	}
	return p
}

func TestScrambled(t *testing.T) {
	ok, bad := pack(false), pack(true)
	for _, c := range []struct {
		name  string
		piece []byte
		from  int64
		want  bool
	}{
		{"clear", slices.Concat(ok, ok), 0, false},
		{"a quarter encrypted", slices.Concat(ok, bad, ok, ok), 0, false},
		{"half encrypted", slices.Concat(ok, bad), 0, true},
		// the packs are where the image's sectors are, wherever the piece begins
		{"from inside a sector", slices.Concat(ok, bad)[100:], 100, true},
		{"no packs", make([]byte, 3*sectorSize), 0, false},
		{"nothing", nil, 0, false},
	} {
		if got := scrambled(c.piece, c.from); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
