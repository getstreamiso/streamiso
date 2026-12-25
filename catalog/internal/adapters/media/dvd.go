package media

// Reading a DVD image's menus and titles: the ISO 9660 file system finds VIDEO_TS, and its IFO files list the
// titles with their chapters, which menus each part of the disc has, and the picture, sound and subtitles of each
// title set (see domain.DVDLayout). Only the IFO files are read, a few KB each.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"

	"streamiso/internal/domain"
)

const sectorSize = 2048

// DVDReader reads the menus of DVD images, once per image (it implements ports.DVDMenus).
type DVDReader struct {
	// MenuLanguage is the player's menu language (the DVD menu language setting, such as "pt"). A disc may hold
	// its menus once per language; like the player, the reader takes that language's, else the first.
	MenuLanguage func() string

	mu    sync.Mutex
	cache map[string]*domain.DVDLayout
}

func (r *DVDReader) Layout(path string) (*domain.DVDLayout, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	lang := r.MenuLanguage()
	key := fmt.Sprintf("%s|%d|%d|%s", path, st.Size(), st.ModTime().UnixNano(), lang)
	r.mu.Lock()
	defer r.mu.Unlock()
	if l, ok := r.cache[key]; ok {
		return l, nil
	}
	l, err := ReadDVDLayout(path, lang)
	if err != nil {
		return nil, err
	}
	if r.cache == nil {
		r.cache = map[string]*domain.DVDLayout{}
	}
	r.cache[key] = l
	return l, nil
}

type isoFile struct {
	name      string // upper case, without the ";1" version
	lba, size uint32
	dir       bool
}

// isoDir lists an ISO 9660 directory. Its records never cross a sector: a zero length means the next sector.
func isoDir(f io.ReaderAt, lba, size uint32) ([]isoFile, error) {
	if size > 1<<20 {
		return nil, errors.New("directory too big")
	}
	data := make([]byte, size)
	if _, err := f.ReadAt(data, int64(lba)*sectorSize); err != nil && err != io.EOF {
		return nil, err
	}
	var out []isoFile
	for pos := 0; pos < len(data); {
		n := int(data[pos])
		if n == 0 {
			pos = (pos/sectorSize + 1) * sectorSize
			continue
		}
		if n < 34 || pos+n > len(data) {
			break
		}
		rec := data[pos : pos+n]
		nameLen := int(rec[32])
		if 33+nameLen <= n {
			name := strings.ToUpper(string(rec[33 : 33+nameLen]))
			if i := strings.IndexByte(name, ';'); i >= 0 {
				name = name[:i]
			}
			out = append(out, isoFile{name: strings.TrimSuffix(name, "."), lba: binary.LittleEndian.Uint32(rec[2:]),
				size: binary.LittleEndian.Uint32(rec[10:]), dir: rec[25]&2 != 0})
		}
		pos += n
	}
	return out, nil
}

func findFile(files []isoFile, name string) (isoFile, bool) {
	for _, e := range files {
		if e.name == name {
			return e, true
		}
	}
	return isoFile{}, false
}

func readISOFile(f io.ReaderAt, e isoFile) ([]byte, error) {
	if e.size > 16<<20 {
		return nil, errors.New("IFO file too big")
	}
	data := make([]byte, e.size)
	_, err := f.ReadAt(data, int64(e.lba)*sectorSize)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return data, nil
}

// ReadDVDLayout reads the menus and titles of the DVD image at path. Images with no ISO 9660 file system
// (UDF only, which few tools write) give an error.
func ReadDVDLayout(path, menuLanguage string) (*domain.DVDLayout, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	pvd := make([]byte, sectorSize)
	if _, err := f.ReadAt(pvd, 16*sectorSize); err != nil {
		return nil, err
	}
	if pvd[0] != 1 || string(pvd[1:6]) != "CD001" {
		return nil, errors.New("no ISO 9660 file system")
	}
	root, err := isoDir(f, binary.LittleEndian.Uint32(pvd[156+2:]), binary.LittleEndian.Uint32(pvd[156+10:]))
	if err != nil {
		return nil, err
	}
	vts, ok := findFile(root, "VIDEO_TS")
	if !ok || !vts.dir {
		return nil, errors.New("no VIDEO_TS folder")
	}
	files, err := isoDir(f, vts.lba, vts.size)
	if err != nil {
		return nil, err
	}
	vmgFile, ok := findFile(files, "VIDEO_TS.IFO")
	if !ok {
		return nil, errors.New("no VIDEO_TS.IFO")
	}
	vmg, err := readISOFile(f, vmgFile)
	if err != nil {
		return nil, err
	}
	layout, sets, inSet, err := parseVMG(vmg, menuLanguage)
	if err != nil {
		return nil, err
	}
	timings := map[int]map[int]vtsTitle{}
	videoAt := map[int]int64{} // where each title set's video (VTS_nn_1.VOB on) starts in the image, in sectors
	vtsIFO := map[int][]byte{}
	for _, n := range sets {
		e, ok := findFile(files, fmt.Sprintf("VTS_%02d_0.IFO", n))
		if !ok {
			continue
		}
		data, err := readISOFile(f, e)
		if err != nil {
			continue
		}
		if v, err := parseVTS(data, menuLanguage); err == nil {
			vtsIFO[n] = data
			videoAt[n] = int64(e.lba) + int64(u32(data, 0xC4))
			layout.SetMenus[n] = v.menus
			for _, l := range v.menuLangs {
				if !slices.Contains(layout.MenuLanguages, l) {
					layout.MenuLanguages = append(layout.MenuLanguages, l)
				}
			}
			layout.Sets[n] = v.set
			timings[n] = v.titles
		}
	}
	local := map[[2]int]int{} // a title's number on the disc, by its title set and its number there
	for i := range layout.Titles {
		t := &layout.Titles[i]
		local[[2]int{t.Set, inSet[i]}] = t.N
		if tt, ok := timings[t.Set][inSet[i]]; ok {
			t.Duration, t.Chapters = tt.duration, tt.chapters
			for _, s := range tt.spans {
				var span [2]int64
				if s[1] > 0 {
					span = [2]int64{(videoAt[t.Set] + s[0]) * sectorSize, (videoAt[t.Set]+s[1]+1)*sectorSize - 1}
				}
				t.Spans = append(t.Spans, span)
			}
		}
	}
	readRefs(f, files, layout, vmg, vtsIFO, local)
	return layout, nil
}

func u16(b []byte, at int) int {
	if at < 0 || at+2 > len(b) {
		return 0
	}
	return int(binary.BigEndian.Uint16(b[at:]))
}

func u32(b []byte, at int) int {
	if at < 0 || at+4 > len(b) {
		return 0
	}
	return int(binary.BigEndian.Uint32(b[at:]))
}

// The menu types of a PGC's entry id (its low bits, with 0x80 set on a menu's entry PGC).
var menuTypes = map[byte]string{2: domain.MenuTitle, 3: domain.MenuRoot, 4: domain.MenuSubtitles, 5: domain.MenuAudio,
	6: domain.MenuAngle, 7: domain.MenuChapters}

// menusOf reads a menu PGCI unit table (PGCI_UT) at offset at: the menus of the language unit the player
// uses, which is menuLanguage's, else the first (as libdvdnav does).
func menusOf(b []byte, at int, menuLanguage string) map[string]bool {
	out := map[string]bool{}
	if at <= 0 || at >= len(b) {
		return out
	}
	units := u16(b, at)
	if units == 0 || units > 100 {
		return out
	}
	unit := at + 8
	for i := 0; i < units; i++ {
		e := at + 8 + i*8
		if e+2 <= len(b) && menuLanguage != "" && strings.EqualFold(string(b[e:e+2]), menuLanguage) {
			unit = e
			break
		}
	}
	pgcit := at + u32(b, unit+4)
	n := u16(b, pgcit)
	for i := 0; i < n && i < 1000; i++ {
		e := pgcit + 8 + i*8
		if e >= len(b) {
			break
		}
		if id := b[e]; id&0x80 != 0 {
			if t, ok := menuTypes[id&0x0f]; ok {
				out[t] = true
			}
		}
	}
	return out
}

// menuLanguages are the languages of a menu PGCI unit table's units (codes such as "pt"), added to into in
// order, once each.
func menuLanguages(b []byte, at int, into []string) []string {
	if at <= 0 || at >= len(b) {
		return into
	}
	units := u16(b, at)
	for i := 0; i < units && i < 100; i++ {
		if l := lang(b, at+8+i*8); l != "" && !slices.Contains(into, l) {
			into = append(into, l)
		}
	}
	return into
}

// parseVMG reads VIDEO_TS.IFO: whether the disc has a Title menu, and the titles (their title set, angles and
// number within the set, inSet, by which the set's IFO gives their chapters).
func parseVMG(b []byte, menuLanguage string) (l *domain.DVDLayout, sets, inSet []int, err error) {
	if len(b) < 0x100 || string(b[:12]) != "DVDVIDEO-VMG" {
		return nil, nil, nil, errors.New("VIDEO_TS.IFO is not a video manager")
	}
	l = &domain.DVDLayout{SetMenus: map[int]map[string]bool{}, Sets: map[int]domain.DVDSet{}}
	l.TitleMenu = menusOf(b, u32(b, 0xC8)*sectorSize, menuLanguage)[domain.MenuTitle]
	l.MenuLanguages = menuLanguages(b, u32(b, 0xC8)*sectorSize, nil)
	srpt := u32(b, 0xC4) * sectorSize
	seen := map[int]bool{}
	for i, n := 0, u16(b, srpt); i < n && i < 99; i++ {
		e := srpt + 8 + i*12
		if e+12 > len(b) {
			break
		}
		set := int(b[e+6])
		l.TitleSets = append(l.TitleSets, set)
		angles := int(b[e+1])
		if angles < 1 {
			angles = 1
		}
		l.Titles = append(l.Titles, domain.DVDTitle{N: i + 1, Set: set, Angles: angles, Chapters: []float64{}})
		inSet = append(inSet, int(b[e+7]))
		if !seen[set] {
			seen[set] = true
			sets = append(sets, set)
		}
	}
	return l, sets, inSet, nil
}

// vtsTitle is the timing of one title of a title set: its length, and where each chapter starts.
type vtsTitle struct {
	duration float64
	chapters []float64
	spans    [][2]int64 // each chapter's first and last sector, from the start of the title set's video
}

type vtsInfo struct {
	menus     map[string]bool
	menuLangs []string // the languages its menus are in
	set       domain.DVDSet
	titles    map[int]vtsTitle // by the title's number within the set
}

// parseVTS reads a title set's VTS_nn_0.IFO: which menus of its own it has, its picture, sound and subtitles, and
// the chapters of its titles.
func parseVTS(b []byte, menuLanguage string) (*vtsInfo, error) {
	if len(b) < 0x300 || string(b[:12]) != "DVDVIDEO-VTS" {
		return nil, errors.New("not a title set")
	}
	menus := menusOf(b, u32(b, 0xD0)*sectorSize, menuLanguage)
	delete(menus, domain.MenuTitle) // only the video manager's Title menu is the disc's
	return &vtsInfo{menus: menus, menuLangs: menuLanguages(b, u32(b, 0xD0)*sectorSize, nil), set: vtsAttributes(b), titles: vtsTitles(b)}, nil
}

var audioCodecs = map[byte]string{0: "AC-3", 2: "MPEG-1", 3: "MPEG-2", 4: "LPCM", 6: "DTS"}

// lang is the ISO 639-1 code at b[at:at+2], "" when it is not two letters.
func lang(b []byte, at int) string {
	if at+2 > len(b) {
		return ""
	}
	s := strings.ToLower(string(b[at : at+2]))
	if s[0] < 'a' || s[0] > 'z' || s[1] < 'a' || s[1] > 'z' {
		return ""
	}
	return s
}

// vtsAttributes reads a title set's video attributes (0x200), its sound tracks (0x202) and subtitles (0x254).
func vtsAttributes(b []byte) domain.DVDSet {
	v0, v1 := b[0x200], b[0x201]
	video := domain.DVDVideo{Codec: "MPEG-2", Standard: "NTSC", Aspect: "4:3"}
	if (v0>>6)&3 == 0 {
		video.Codec = "MPEG-1"
	}
	if (v0>>4)&3 == 1 {
		video.Standard = "PAL"
	}
	if (v0>>2)&3 == 3 {
		video.Aspect = "16:9"
	}
	height := 480
	if video.Standard == "PAL" {
		height = 576
	}
	switch (v1 >> 3) & 7 {
	case 0:
		video.Width, video.Height = 720, height
	case 1:
		video.Width, video.Height = 704, height
	case 2:
		video.Width, video.Height = 352, height
	default:
		video.Width, video.Height = 352, height/2
	}
	set := domain.DVDSet{Video: video, Audio: []domain.DVDAudio{}, Subtitles: []domain.DVDSubtitle{}}
	for i, n := 0, u16(b, 0x202); i < n && i < 8; i++ {
		at := 0x204 + i*8
		a := domain.DVDAudio{Codec: audioCodecs[b[at]>>5], Channels: int(b[at+1]&7) + 1}
		if a.Codec == "" {
			a.Codec = "?"
		}
		if (b[at]>>2)&3 == 1 {
			a.Lang = lang(b, at+2)
		}
		switch b[at+5] {
		case 2:
			a.Kind = "visually_impaired"
		case 3, 4:
			a.Kind = "commentary"
		}
		set.Audio = append(set.Audio, a)
	}
	for i, n := 0, u16(b, 0x254); i < n && i < 32; i++ {
		at := 0x256 + i*6
		if at+6 > len(b) {
			break
		}
		s := domain.DVDSubtitle{}
		if b[at]&3 == 1 {
			s.Lang = lang(b, at+2)
		}
		switch b[at+5] {
		case 2, 6:
			s.Kind = "large"
		case 3, 7:
			s.Kind = "children"
		case 5:
			s.Kind = "captions"
		case 9:
			s.Kind = "forced"
		case 13, 14, 15:
			s.Kind = "commentary"
		}
		set.Subtitles = append(set.Subtitles, s)
	}
	return set
}

func bcd(x byte) float64 { return float64(x>>4)*10 + float64(x&0x0f) }

// dvdTime reads a playback time (BCD hours, minutes, seconds, frames; the frame rate in the top bits).
func dvdTime(b []byte, at int) float64 {
	if at < 0 || at+4 > len(b) {
		return 0
	}
	fps := 30.0
	if b[at+3]>>6 == 1 {
		fps = 25
	}
	return bcd(b[at])*3600 + bcd(b[at+1])*60 + bcd(b[at+2]) + bcd(b[at+3]&0x3f)/fps
}

// pgc is what one program chain says: its length, the first cell of each program, and each cell's length.
type pgc struct {
	duration float64
	entry    []int // the first cell of program n+1, from 1
	cells    []float64
	sectors  [][2]int64 // each cell's first and last sector
}

func readPGC(b []byte, at int) pgc {
	p := pgc{duration: dvdTime(b, at+4)}
	if at+0xEA > len(b) {
		return p
	}
	programs, cells := int(b[at+2]), int(b[at+3])
	pm, cp := at+u16(b, at+0xE6), at+u16(b, at+0xE8)
	for i := 0; i < programs && pm+i < len(b); i++ {
		p.entry = append(p.entry, int(b[pm+i]))
	}
	for i := 0; i < cells; i++ {
		p.cells = append(p.cells, dvdTime(b, cp+i*24+4))
		p.sectors = append(p.sectors, [2]int64{int64(u32(b, cp+i*24+8)), int64(u32(b, cp+i*24+20))})
	}
	return p
}

// programSectors are the first and last sector of program prog (from 1) of a chain: from its first cell to the
// cell before the next program's.
func programSectors(c pgc, prog int) [2]int64 {
	if prog < 1 || prog > len(c.entry) {
		return [2]int64{}
	}
	first, last := c.entry[prog-1], len(c.sectors)
	if prog < len(c.entry) {
		last = c.entry[prog] - 1
	}
	if first < 1 || first > len(c.sectors) || last < first || last > len(c.sectors) {
		return [2]int64{}
	}
	return [2]int64{c.sectors[first-1][0], c.sectors[last-1][1]}
}

// vtsTitles reads where the chapters of each title of a title set start: its part-of-title table (VTS_PTT_SRPT)
// gives each chapter's program chain and program, and the chains (VTS_PGCIT) the length of their cells.
func vtsTitles(b []byte) map[int]vtsTitle {
	out := map[int]vtsTitle{}
	ptt, pgcit := u32(b, 0xC8)*sectorSize, u32(b, 0xCC)*sectorSize
	if ptt == 0 || pgcit == 0 || ptt >= len(b) || pgcit >= len(b) {
		return out
	}
	chains := map[int]pgc{}
	chain := func(n int) pgc {
		if c, ok := chains[n]; ok {
			return c
		}
		var c pgc
		if n >= 1 && n <= u16(b, pgcit) {
			c = readPGC(b, pgcit+u32(b, pgcit+8+(n-1)*8+4))
		}
		chains[n] = c
		return c
	}
	titles := u16(b, ptt)
	end := ptt + u32(b, ptt+4) + 1
	for t := 1; t <= titles && t <= 99; t++ {
		from := ptt + u32(b, ptt+8+(t-1)*4)
		to := end
		if t < titles {
			to = ptt + u32(b, ptt+8+t*4)
		}
		var tt vtsTitle
		var order []int // the title's chains, in the order it plays them
		base := map[int]float64{}
		for e := from; e+4 <= to && e+4 <= len(b) && len(tt.chapters) < 999; e += 4 {
			n, prog := u16(b, e), u16(b, e+2)
			c := chain(n)
			if _, seen := base[n]; !seen {
				base[n] = tt.duration
				tt.duration += c.duration
				order = append(order, n)
			}
			start := base[n]
			if prog >= 1 && prog <= len(c.entry) {
				for i := 0; i < c.entry[prog-1]-1 && i < len(c.cells); i++ {
					start += c.cells[i]
				}
			}
			tt.chapters = append(tt.chapters, start)
			tt.spans = append(tt.spans, programSectors(c, prog))
		}
		if len(order) > 0 {
			out[t] = tt
		}
	}
	return out
}
