package media

// The commands of a DVD's menus and program chains, read to see what opens each title: a title that none opens, or
// only hidden buttons, may be an easter egg (see domain.DVDLayout.Egg). The commands are those of the virtual
// machine of the DVD-Video specification, 8 bytes each; only its jumps to a title matter here.

import (
	"fmt"
	"io"

	"streamiso/internal/domain"
)

// jump is the title a command opens: a title of the disc (JumpTT), or of the command's own title set by its number
// there (JumpVTS_TT, JumpVTS_PTT).
type jump struct{ global, local int }

func commandJump(c []byte) (jump, bool) {
	// the jump commands: type 1 (the top 3 bits), with the jump bit set; their kind in the low 4 bits of byte 1
	if len(c) < 8 || c[0]>>5 != 1 || c[0]&0x10 == 0 {
		return jump{}, false
	}
	n := int(c[5] & 0x7f)
	switch c[1] & 0x0f {
	case 2:
		return jump{global: n}, n > 0
	case 3, 5:
		return jump{local: n}, n > 0
	}
	return jump{}, false
}

// pgcCommands are the commands of the program chain at offset at: before it, after it and in its cells.
func pgcCommands(b []byte, at int) [][]byte {
	off := u16(b, at+0xE4)
	if off == 0 {
		return nil
	}
	t := at + off
	n := u16(b, t) + u16(b, t+2) + u16(b, t+4)
	var out [][]byte
	for i := 0; i < n && i < 1024; i++ {
		c := t + 8 + i*8
		if c+8 > len(b) {
			break
		}
		out = append(out, b[c:c+8])
	}
	return out
}

// chainsOf are the offsets of the program chains of the table (PGCIT) at offset at.
func chainsOf(b []byte, at int) []int {
	if at <= 0 || at >= len(b) {
		return nil
	}
	var out []int
	for i, n := 0, u16(b, at); i < n && i < 1000; i++ {
		e := at + 8 + i*8 + 4
		if e+4 > len(b) {
			break
		}
		out = append(out, at+u32(b, e))
	}
	return out
}

// menuChains are the program chains of every language's menus, of the menu table (PGCI_UT) at offset at.
func menuChains(b []byte, at int) []int {
	if at <= 0 || at >= len(b) {
		return nil
	}
	var out []int
	for i, units := 0, u16(b, at); i < units && i < 100; i++ {
		out = append(out, chainsOf(b, at+u32(b, at+8+i*8+4))...)
	}
	return out
}

// ifoCommands are the commands of an IFO file's program chains: the video manager's first-play chain and menus, or a
// title set's titles and menus.
func ifoCommands(b []byte, vmg bool) [][]byte {
	var chains []int
	if vmg {
		if fp := u32(b, 0x84); fp > 0 {
			chains = append(chains, fp)
		}
		chains = append(chains, menuChains(b, u32(b, 0xC8)*sectorSize)...)
	} else {
		chains = append(chains, chainsOf(b, u32(b, 0xCC)*sectorSize)...)
		chains = append(chains, menuChains(b, u32(b, 0xD0)*sectorSize)...)
	}
	var out [][]byte
	for _, c := range chains {
		if c > 0 && c < len(b) {
			out = append(out, pgcCommands(b, c)...)
		}
	}
	return out
}

// menuButton is the command of a menu's button, and whether the button looks hidden.
type menuButton struct {
	cmd    []byte
	hidden bool
}

// tinyButton is the area, in pixels, under which a button counts as hidden (about 24 by 24).
const tinyButton = 600

// menuButtons reads the buttons of a menu file (VIDEO_TS.VOB, VTS_nn_0.VOB): the highlight of each navigation pack,
// once per different set of buttons. ok is false when the file has none (or could not be read).
func menuButtons(f io.ReaderAt, e isoFile) (out []menuButton, ok bool) {
	const chunk = 512 * sectorSize
	size := int64(e.size)
	if size > 512<<20 {
		size = 512 << 20
	}
	seen := map[string]bool{}
	buf := make([]byte, chunk)
	for off := int64(0); off < size; off += chunk {
		n, err := f.ReadAt(buf[:min(chunk, size-off)], int64(e.lba)*sectorSize+off)
		if n == 0 && err != nil {
			break
		}
		for s := 0; s+sectorSize <= n; s += sectorSize {
			sec := buf[s : s+sectorSize]
			// a navigation pack: the pack header, the system header, then the PCI packet (private stream 2, sub 0)
			if sec[0] != 0 || sec[1] != 0 || sec[2] != 1 || sec[3] != 0xBA ||
				sec[0x26] != 0 || sec[0x27] != 0 || sec[0x28] != 1 || sec[0x29] != 0xBF || sec[0x2C] != 0 {
				continue
			}
			pci := sec[0x2D:]
			hli := pci[0x60:]
			if u16(hli, 0)&3 == 0 { // no highlight
				continue
			}
			count := int(hli[17])
			if count == 0 || count > 36 {
				continue
			}
			key := string(hli[14 : 0x2E+count*18]) // not its times: the same buttons in every pack of a menu
			if seen[key] {
				continue
			}
			seen[key] = true
			ok = true
			out = append(out, readButtons(hli[0x2E:], count, int(hli[20]))...)
		}
	}
	return out, ok
}

// readButtons reads count buttons (18 bytes each: where it is, which button each arrow goes to, its command).
// first is the button the menu starts on (0: the first).
func readButtons(b []byte, count, first int) []menuButton {
	reached := map[int]bool{}
	areas := make([]int, count)
	for i := 0; i < count; i++ {
		bt := b[i*18:]
		x0 := int(bt[0]&0x3f)<<4 | int(bt[1]>>4)
		x1 := int(bt[1]&0x03)<<8 | int(bt[2])
		y0 := int(bt[3]&0x3f)<<4 | int(bt[4]>>4)
		y1 := int(bt[4]&0x03)<<8 | int(bt[5])
		areas[i] = max(0, x1-x0) * max(0, y1-y0)
		for _, to := range bt[6:10] {
			if k := int(to & 0x3f); k != i+1 {
				reached[k] = true
			}
		}
	}
	if first < 1 || first > count {
		first = 1
	}
	out := make([]menuButton, count)
	for i := range out {
		out[i] = menuButton{cmd: b[i*18+10 : i*18+18],
			hidden: (!reached[i+1] && i+1 != first) || areas[i] < tinyButton}
	}
	return out
}

// vobName is the file of a title set's menus.
func vobName(set int) string { return fmt.Sprintf("VTS_%02d_0.VOB", set) }

// readRefs records what opens each title of layout: the commands of the video manager and of each title set
// (vtsIFO, by set), and the buttons of their menus. local gives a title's number on the disc from its title set
// and its number there.
func readRefs(f io.ReaderAt, files []isoFile, layout *domain.DVDLayout, vmg []byte, vtsIFO map[int][]byte, local map[[2]int]int) {
	ref := func(c []byte, set int, r domain.TitleRef) {
		j, ok := commandJump(c)
		if !ok {
			return
		}
		n := j.global
		if j.local > 0 {
			n = local[[2]int{set, j.local}]
		}
		if t := layout.Title(int64(n)); t != nil {
			t.Refs = append(t.Refs, r)
		}
	}
	buttons := func(name string, set int) {
		e, ok := findFile(files, name)
		if !ok {
			return
		}
		list, ok := menuButtons(f, e)
		if ok {
			layout.MenusRead = true
		}
		for _, b := range list {
			ref(b.cmd, set, domain.TitleRef{Button: true, Hidden: b.hidden})
		}
	}
	for _, c := range ifoCommands(vmg, true) {
		ref(c, 0, domain.TitleRef{})
	}
	buttons("VIDEO_TS.VOB", 0)
	for set, b := range vtsIFO {
		for _, c := range ifoCommands(b, false) {
			ref(c, set, domain.TitleRef{})
		}
		buttons(vobName(set), set)
	}
}
