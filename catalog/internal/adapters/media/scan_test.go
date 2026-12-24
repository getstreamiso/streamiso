package media

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"streamiso/internal/domain"
)

// libraries is a scanner's source of libraries: one video library with the given folders.
func video(folders ...string) func() []domain.Library {
	return func() []domain.Library {
		return []domain.Library{{Name: "Movies", Kind: domain.LibraryVideo, Folders: folders}}
	}
}

// writeImage writes a sparse disc image whose sectors (2048 bytes) start with the given bytes.
func writeImage(t *testing.T, path string, sectors map[int64][]byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(300 * 2048); err != nil {
		t.Fatal(err)
	}
	for n, data := range sectors {
		if _, err := f.WriteAt(data, n*2048); err != nil {
			t.Fatal(err)
		}
	}
}

func descriptor(id string) []byte { return append([]byte{0}, id...) }

// dvdImage has ISO 9660 (with a volume label) and UDF 1.x, as DVD images do.
func dvdImage(label string) map[int64][]byte {
	pvd := make([]byte, 2048)
	copy(pvd, "\x01CD001")
	copy(pvd[40:72], label+"                                ")
	return map[int64][]byte{16: pvd, 17: []byte("\xffCD001"), 18: descriptor("BEA01"), 19: descriptor("NSR02"), 20: descriptor("TEA01")}
}

// blurayImage has only UDF 2.x, with an anchor at sector 256 pointing to a primary volume descriptor.
func blurayImage(label string) map[int64][]byte {
	anchor := make([]byte, 512)
	binary.LittleEndian.PutUint16(anchor[0:2], 2)
	binary.LittleEndian.PutUint32(anchor[16:20], 16*2048) // main volume descriptor sequence: length...
	binary.LittleEndian.PutUint32(anchor[20:24], 32)      // ...and first sector
	pvd := make([]byte, 512)
	binary.LittleEndian.PutUint16(pvd[0:2], 1)
	pvd[24] = 8 // one byte per character
	copy(pvd[25:], label)
	pvd[55] = byte(len(label) + 1)
	term := make([]byte, 16)
	binary.LittleEndian.PutUint16(term[0:2], 8)
	return map[int64][]byte{16: descriptor("BEA01"), 17: descriptor("NSR03"), 18: descriptor("TEA01"), 256: anchor, 32: pvd, 33: term}
}

func TestScanTellsBlurayFromDVD(t *testing.T) {
	root := t.TempDir()
	dvds, blurays := filepath.Join(root, "dvds"), filepath.Join(root, "blurays")
	writeImage(t, filepath.Join(dvds, "Movie.iso"), dvdImage("MOVIE_DVD"))
	writeImage(t, filepath.Join(blurays, "Movie.iso"), blurayImage("CLOUDY_3D"))
	writeImage(t, filepath.Join(dvds, "Mixed In.iso"), blurayImage("MIXED_BD")) // a Blu-ray among the DVDs

	discs := New(video(dvds, blurays)).Scan().Values()
	if len(discs) != 3 {
		t.Fatalf("found %d discs, want 3", len(discs))
	}
	byPath := map[string]int{}
	ids := map[string]bool{}
	for i, d := range discs {
		byPath[d.Path] = i
		ids[d.ID] = true
	}
	if len(ids) != 3 {
		t.Errorf("the same file name in both folders must give different IDs")
	}
	cases := []struct{ path, format, state, label string }{
		{filepath.Join(dvds, "Movie.iso"), "", filepath.Join(dvds, "Movie.iso"), "MOVIE_DVD"},
		{filepath.Join(blurays, "Movie.iso"), "bluray", "bluray:" + filepath.Join(blurays, "Movie.iso"), "CLOUDY_3D"},
		{filepath.Join(dvds, "Mixed In.iso"), "bluray", "bluray:" + filepath.Join(dvds, "Mixed In.iso"), "MIXED_BD"},
	}
	for _, c := range cases {
		i, ok := byPath[c.path]
		if !ok {
			t.Errorf("%s not found", c.path)
			continue
		}
		d := discs[i]
		if d.Kind != "dvd" || d.Format != c.format || d.State != c.state || d.Label != c.label {
			t.Errorf("%s: kind=%q format=%q state=%q label=%q, want dvd %q %q %q",
				c.path, d.Kind, d.Format, d.State, d.Label, c.format, c.state, c.label)
		}
	}
}

func TestScanOnceWhenFoldersAreTheSame(t *testing.T) {
	media := t.TempDir()
	writeImage(t, filepath.Join(media, "A.iso"), dvdImage("A"))
	writeImage(t, filepath.Join(media, "Sub", "B.iso"), blurayImage("B"))
	libs := func() []domain.Library {
		return []domain.Library{
			{Name: "Movies", Kind: domain.LibraryVideo, Folders: []string{media, filepath.Join(media, "Sub")}},
			{Name: "Again", Kind: domain.LibraryVideo, Folders: []string{media}},
			{Name: "Music", Kind: domain.LibraryMusic, Folders: []string{media}},
		}
	}
	if n := New(libs).Scan().Len(); n != 2 {
		t.Errorf("the same folder in several libraries: found %d discs, want 2", n)
	}
}

func TestScanTellsTheLibrariesOfADisc(t *testing.T) {
	media := t.TempDir()
	writeImage(t, filepath.Join(media, "A.iso"), dvdImage("A"))
	writeImage(t, filepath.Join(media, "Kids", "B.iso"), dvdImage("B"))
	libs := func() []domain.Library {
		return []domain.Library{
			{Name: "Movies", Kind: domain.LibraryVideo, Folders: []string{media}},
			{Name: "Kids", Kind: domain.LibraryVideo, Folders: []string{filepath.Join(media, "Kids")}},
			{Name: "Music", Kind: domain.LibraryMusic, Folders: []string{media}},
		}
	}
	got := map[string][]string{}
	for _, d := range New(libs).Scan().Values() {
		got[filepath.Base(d.Path)] = d.Libraries
	}
	want := map[string][]string{"A.iso": {"Movies"}, "B.iso": {"Movies", "Kids"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("libraries %v, want %v", got, want)
	}
}

func TestScanReadsTheLibrariesOfNow(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	writeImage(t, filepath.Join(a, "A.iso"), dvdImage("A"))
	writeImage(t, filepath.Join(b, "B.iso"), dvdImage("B"))
	folders := []string{a}
	s := New(func() []domain.Library {
		return []domain.Library{{Name: "Movies", Kind: domain.LibraryVideo, Folders: folders}}
	})
	if n := s.Scan().Len(); n != 1 {
		t.Fatalf("one folder: found %d discs, want 1", n)
	}
	folders = []string{a, b}
	if n := s.Scan().Len(); n != 2 {
		t.Fatalf("a folder added: found %d discs, want 2", n)
	}
	if n := New(nil).Scan().Len(); n != 0 {
		t.Errorf("no library: found %d discs, want 0", n)
	}
}

func TestMusicLibraryReadsCueSheetsOnly(t *testing.T) {
	music := t.TempDir()
	writeImage(t, filepath.Join(music, "Movie.iso"), dvdImage("MOVIE"))
	album := filepath.Join(music, "Album")
	if err := os.MkdirAll(album, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(album, "Album.bin"), make([]byte, 2352*75*4), 0o644); err != nil {
		t.Fatal(err)
	}
	cue := "FILE \"Album.bin\" BINARY\n  TRACK 01 AUDIO\n    INDEX 01 00:00:00\n"
	if err := os.WriteFile(filepath.Join(album, "Album.cue"), []byte(cue), 0o644); err != nil {
		t.Fatal(err)
	}
	discs := New(func() []domain.Library {
		return []domain.Library{{Name: "Music", Kind: domain.LibraryMusic, Folders: []string{music}}}
	}).Scan().Values()
	if len(discs) != 1 || discs[0].Kind != "cd" {
		t.Fatalf("found %+v, want the one CD", discs)
	}
}

func TestRescanReadsOnlyChangedImages(t *testing.T) {
	media := t.TempDir()
	p := filepath.Join(media, "A.iso")
	writeImage(t, p, dvdImage("FIRST"))
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
	s := New(video(media))
	label := func() string { return s.Scan().Values()[0].Label }
	if got := label(); got != "FIRST" {
		t.Fatalf("label = %q, want FIRST", got)
	}

	// Same size and time: the image is not opened again, so a new label inside goes unseen.
	writeImage(t, p, dvdImage("SECOND"))
	if err := os.Chtimes(p, when, when); err != nil {
		t.Fatal(err)
	}
	if got := label(); got != "FIRST" {
		t.Fatalf("unchanged file: label = %q, want the cached FIRST", got)
	}

	// A new modification time: read again.
	later := when.Add(time.Minute)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	if got := label(); got != "SECOND" {
		t.Fatalf("changed file: label = %q, want SECOND", got)
	}

	// A removed image leaves the cache.
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if n := s.Scan().Len(); n != 0 || len(s.cache) != 0 {
		t.Fatalf("after removing it: %d discs, %d cached headers, want 0 and 0", n, len(s.cache))
	}
}

func TestUDFLabelInUCS2(t *testing.T) {
	pvd := make([]byte, 512)
	pvd[24] = 16
	name := []byte{0, 'B', 0, 'D'}
	copy(pvd[25:], name)
	pvd[55] = byte(len(name) + 1)
	if got := udfLabel(pvd); got != "BD" {
		t.Errorf("udfLabel = %q, want BD", got)
	}
}
