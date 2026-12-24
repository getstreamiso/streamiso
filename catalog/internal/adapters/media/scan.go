// Package media reads the libraries' folders: DVD and Blu-ray images (.iso) in the video libraries, audio CD
// images (.cue + .bin) in the music libraries. It implements ports.MediaScanner.
package media

import (
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"streamiso/internal/compat"
	"streamiso/internal/domain"
	"strings"
	"sync"
)

// Scanner reads the folders of the libraries that Libraries gives, at each scan.
type Scanner struct {
	Libraries func() []domain.Library

	warnMu sync.Mutex
	warned map[string]bool // cue sheets already reported as unusable

	cacheMu sync.Mutex
	cache   map[string]isoHeader // what the last scan read inside each image, by path
}

func New(libraries func() []domain.Library) *Scanner {
	return &Scanner{Libraries: libraries, warned: map[string]bool{}}
}

func sha1Hex(data []byte) string {
	sum := sha1.Sum(data)
	return hex.EncodeToString(sum[:])
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// readPVD reads the ISO 9660 primary volume descriptor (sector 16, 2048 bytes); nil if not an ISO.
func readPVD(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data := make([]byte, 2048)
	n, err := f.ReadAt(data, 0x8000)
	if n != 2048 || (err != nil && n != 2048) || string(data[1:6]) != "CD001" {
		return nil
	}
	return data
}

// udfVolume tells whether an image is a Blu-ray and reads its UDF primary volume descriptor.
//
// A Blu-ray image holds only UDF 2.x, announced by an "NSR03" descriptor in the volume recognition
// sequence (from sector 16); a DVD holds ISO 9660 plus UDF 1.x ("NSR02"). The primary volume descriptor
// (tag 1) is found through the anchor at sector 256; its 512 bytes carry the volume name and recording
// time, so they also fingerprint the disc. pvd is nil if it cannot be read.
func udfVolume(path string) (bluray bool, pvd []byte) {
	f, err := os.Open(path)
	if err != nil {
		return false, nil
	}
	defer f.Close()
	sector := make([]byte, 2048)
	read := func(n int64) bool {
		got, _ := f.ReadAt(sector, n*2048)
		return got == 2048
	}
	for n := int64(16); n < 32 && read(n); n++ {
		id := string(sector[1:6])
		if id == "NSR03" {
			bluray = true
		}
		if sector[0] == 0 && id == "\x00\x00\x00\x00\x00" {
			break // end of the sequence
		}
	}
	if !bluray || !read(256) || binary.LittleEndian.Uint16(sector[0:2]) != 2 {
		return bluray, nil
	}
	length := binary.LittleEndian.Uint32(sector[16:20])
	start := int64(binary.LittleEndian.Uint32(sector[20:24]))
	for n := start; n < start+int64(length/2048) && n < start+64 && read(n); n++ {
		switch binary.LittleEndian.Uint16(sector[0:2]) {
		case 1: // primary volume descriptor
			return true, append([]byte{}, sector[:512]...)
		case 8: // terminating descriptor
			return true, nil
		}
	}
	return true, nil
}

// udfLabel is the volume name of a UDF primary volume descriptor (a 32-byte dstring at offset 24: a
// compression byte, 8 for one byte per character or 16 for UCS-2, then the characters; the last byte is the
// length used).
func udfLabel(pvd []byte) string {
	if len(pvd) < 56 {
		return ""
	}
	d := pvd[24:56]
	n := int(d[31])
	if n < 1 || n > 31 {
		return ""
	}
	var b strings.Builder
	switch d[0] {
	case 8:
		for _, c := range d[1:n] {
			if c >= 0x20 && c < 0x80 {
				b.WriteByte(c)
			}
		}
	case 16:
		for i := 1; i+1 < n; i += 2 {
			if r := rune(d[i])<<8 | rune(d[i+1]); r >= 0x20 {
				b.WriteRune(r)
			}
		}
	}
	return compat.Strip(b.String())
}

// withSuffix is Path.with_suffix: the path with its last suffix replaced.
func withSuffix(p, ext string) string {
	dir, name := filepath.Split(p)
	return dir + compat.Stem(name) + ext
}

func findUserCover(media string, inDir int) string {
	for _, ext := range imageExts {
		if c := withSuffix(media, ext); isFile(c) {
			return c
		}
		if c := withSuffix(media, ".cover"+ext); isFile(c) {
			return c
		}
	}
	if inDir == 1 { // a folder cover only makes sense when the folder has a single disc
		for _, name := range folderCoverNames {
			for _, ext := range imageExts {
				if c := filepath.Join(filepath.Dir(media), name+ext); isFile(c) {
					return c
				}
			}
		}
	}
	return ""
}

// walkFiles lists the files under root with the given suffix (any letter case), sorted as Python
// sorts paths: component by component.
func walkFiles(root, suffix string) []string {
	if !isDir(root) {
		return nil
	}
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == root || d.IsDir() {
			return nil
		}
		if strings.ToLower(filepath.Ext(d.Name())) == suffix && compat.Stem(d.Name()) != d.Name() && isFile(p) {
			out = append(out, p)
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool { return lessPath(out[i], out[j]) })
	return out
}

func lessPath(a, b string) bool {
	pa := strings.Split(filepath.ToSlash(a), "/")
	pb := strings.Split(filepath.ToSlash(b), "/")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return len(pa) < len(pb)
}

func relPosix(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(r)
}

func resolvePath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r, nil
	}
	return abs, nil
}

// scanCue turns one audio CD image (BIN/CUE) into a disc entry, or nil if the sheet is unusable.
func (s *Scanner) scanCue(root, p string, perDir map[string]int) *domain.Disc {
	fail := func(err error) *domain.Disc {
		var mtime int64
		if st, e := os.Stat(p); e == nil {
			mtime = st.ModTime().Unix()
		}
		key := p + "\x00" + strconv.FormatInt(mtime, 10)
		s.warnMu.Lock()
		defer s.warnMu.Unlock()
		if !s.warned[key] {
			s.warned[key] = true
			log.Printf("WARNING: Skipping %s: %v", p, err)
		}
		return nil
	}
	st, err := os.Stat(p)
	if err != nil {
		return fail(err)
	}
	info, err := parseCue(p)
	if err != nil {
		return fail(err)
	}
	binPath, err := resolvePath(info.Bin)
	if err != nil {
		return fail(err)
	}
	cdRoot, err := resolvePath(root)
	if err != nil {
		return fail(err)
	}
	if rel, err := filepath.Rel(cdRoot, binPath); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fail(cueErr("'%s' is not in the subpath of '%s'", binPath, cdRoot)) // the image must live inside the library's folder
	}
	bst, err := os.Stat(binPath)
	if err != nil {
		return fail(err)
	}
	rel := relPosix(root, p)
	title, year := domain.CleanTitle(compat.Stem(rel))
	if info.Album != "" {
		title = info.Album
	}
	if info.Year != "" {
		year = info.Year
	}
	spans := domain.TrackSpans(info.Tracks, info.Duration)
	state := "file:" + binPath
	if info.Raw {
		state = "cd-" + info.ByteOrder + ":" + binPath
	}
	var genres []string
	if info.Genre != "" {
		genres = []string{info.Genre}
	}
	return &domain.Disc{
		ID:         discID(p),
		FP:         sha1Hex(append([]byte(info.Text), []byte(strconv.FormatInt(bst.Size(), 10))...))[:16],
		Kind:       "cd",
		Path:       p,
		State:      state,
		Rel:        rel,
		Title:      title,
		Artist:     info.Artist,
		Year:       year,
		Size:       bst.Size(),
		Added:      st.ModTime().Unix(),
		Raw:        info.Raw,
		Duration:   info.Duration,
		Tracks:     spans,
		GenresAuto: genres,
		UserCover:  findUserCover(p, perDir[filepath.Dir(p)]),
	}
}

// discID is a disc's ID: from its path, which no other disc has, in whichever library it is.
func discID(p string) string { return sha1Hex([]byte(filepath.ToSlash(p)))[:12] }

// isoHeader is what a scan reads inside an image: its volume label, its volume descriptor (the source of its
// fingerprint, nil if there is none) and whether it is a Blu-ray. It is kept for the next scans until the
// file's size or modification time changes, so a rescan reads no image twice.
type isoHeader struct {
	size, mtime int64 // the file's, when it was read
	label       string
	pvd         []byte
	bluray      bool
}

// readISOHeader opens the image p and reads its header. size and mtime are the file's.
func readISOHeader(p string, size, mtime int64) isoHeader {
	h := isoHeader{size: size, mtime: mtime}
	h.pvd = readPVD(p)
	if h.pvd != nil {
		var b strings.Builder
		for _, c := range h.pvd[40:72] {
			if c < 0x80 {
				b.WriteByte(c)
			}
		}
		h.label = compat.Strip(b.String())
	}
	if bluray, udf := udfVolume(p); bluray {
		h.bluray = true
		if udf != nil {
			h.pvd = udf
			if l := udfLabel(udf); l != "" {
				h.label = l
			}
		}
	}
	return h
}

// header is the header of the image p: from the last scan if the file has not changed since, else read now. It
// is also put in next, the cache of the scan running.
func (s *Scanner) header(p string, next map[string]isoHeader) (h isoHeader, size, added int64) {
	if st, err := os.Stat(p); err == nil {
		size, added = st.Size(), st.ModTime().UnixNano()
	}
	s.cacheMu.Lock()
	h, ok := s.cache[p]
	s.cacheMu.Unlock()
	if !ok || h.size != size || h.mtime != added || size == 0 {
		h = readISOHeader(p, size, added)
	}
	next[p] = h
	return h, size, added / int64(1e9)
}

// scanISO turns one DVD or Blu-ray image into a disc entry. next collects the headers read (see header).
func (s *Scanner) scanISO(root, p string, perDir map[string]int, next map[string]isoHeader) *domain.Disc {
	rel := relPosix(root, p)
	id := discID(p)
	h, size, added := s.header(p, next)
	format, state, label, pvd := "", p, h.label, h.pvd
	if h.bluray {
		format, state = "bluray", "bluray:"+p
	}
	// Fingerprint: the volume descriptor (label, creation date, volume size...) plus the file
	// size. Survives renaming/moving the ISO.
	var fpSrc []byte
	if pvd != nil {
		fpSrc = append(append([]byte{}, pvd...), strconv.FormatInt(size, 10)...)
	} else {
		fpSrc = []byte(rel + strconv.FormatInt(size, 10))
	}
	title, year := domain.CleanTitle(compat.Stem(p))
	if domain.IsGeneric(title) {
		// generic file name: try the folder name (if it holds a single ISO), then the volume label
		parent := filepath.Dir(p)
		if perDir[parent] == 1 && filepath.Clean(parent) != filepath.Clean(root) {
			ft, fy := domain.CleanTitle(filepath.Base(parent))
			if ft != "" && !domain.IsGeneric(ft) {
				title = ft
				if fy != "" {
					year = fy
				}
			}
		}
		if domain.IsGeneric(title) {
			lt, ly := domain.CleanTitle(label)
			if lt != "" && !domain.IsGeneric(lt) {
				title = lt
				if year == "" {
					year = ly
				}
			} else if title == "" {
				title = compat.Stem(p)
			}
		}
	}
	return &domain.Disc{
		ID:        id,
		FP:        sha1Hex(fpSrc)[:16],
		Kind:      "dvd",
		Format:    format,
		Path:      p,
		State:     state,
		Rel:       rel,
		Title:     title,
		Year:      year,
		Label:     label,
		Size:      size,
		Added:     added,
		UserCover: findUserCover(p, perDir[filepath.Dir(p)]),
	}
}

// librariesOf are the names of the libraries of the disc's kind with a folder that holds it.
func librariesOf(libraries []domain.Library, d *domain.Disc) []string {
	kind := domain.LibraryVideo
	if d.Kind == "cd" {
		kind = domain.LibraryMusic
	}
	p := filepath.ToSlash(d.Path)
	out := []string{}
	for _, l := range libraries {
		if l.Kind != kind {
			continue
		}
		for _, f := range l.Folders {
			if domain.InFolder(filepath.ToSlash(filepath.Clean(f)), p) {
				out = append(out, l.Name)
				break
			}
		}
	}
	return out
}

// found is a file a scan found, and the library folder it was found in.
type found struct{ root, path string }

// walk lists the files with the given suffix in the folders, each file once: a folder inside another, or named
// by two libraries, adds nothing.
func walk(folders []string, suffix string, seen map[string]bool) []found {
	var out []found
	for _, root := range folders {
		for _, p := range walkFiles(root, suffix) {
			if !seen[p] {
				seen[p] = true
				out = append(out, found{root, p})
			}
		}
	}
	return out
}

// Scan reads the video libraries' folders for ISOs and the music libraries' for cue sheets.
func (s *Scanner) Scan() *domain.Catalog {
	set := domain.Settings{}
	if s.Libraries != nil {
		set.Libraries = s.Libraries()
	}
	seen := map[string]bool{}
	isos := walk(set.Folders(domain.LibraryVideo), ".iso", seen)
	cues := walk(set.Folders(domain.LibraryMusic), ".cue", seen)
	perDir := map[string]int{}
	for _, f := range append(append([]found{}, isos...), cues...) {
		perDir[filepath.Dir(f.path)]++
	}
	cat := domain.NewCatalog()
	for _, f := range cues {
		if d := s.scanCue(f.root, f.path, perDir); d != nil {
			cat.Put(d)
		}
	}
	next := map[string]isoHeader{}
	for _, f := range isos {
		cat.Put(s.scanISO(f.root, f.path, perDir, next))
	}
	for _, d := range cat.Values() {
		d.Libraries = librariesOf(set.Libraries, d)
	}
	s.cacheMu.Lock()
	s.cache = next // images that are gone leave the cache
	s.cacheMu.Unlock()
	return cat
}

var (
	imageExts        = []string{".jpg", ".jpeg", ".png", ".webp"}
	folderCoverNames = []string{"cover", "folder", "poster", "front"}
)
