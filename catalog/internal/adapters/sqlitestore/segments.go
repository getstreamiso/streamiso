package sqlitestore

import (
	"encoding/binary"

	"streamiso/internal/domain"
	"streamiso/internal/ports"
)

// SegmentsVersion is the version of the search a disc's openings and credits were found with (0: never).
func (s *Store) SegmentsVersion(disc string) (int, error) {
	var v int
	err := s.db.QueryRow("SELECT version FROM segment_discs WHERE disc = ?", disc).Scan(&v)
	if err != nil {
		return 0, nil
	}
	return v, nil
}

// SaveSegments replaces what is known of a disc's openings and credits, by title, found with version.
func (s *Store) SaveSegments(disc string, version int, list map[int]domain.Segment) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec("DELETE FROM segments WHERE disc = ?", disc); err != nil {
		return err
	}
	for title, g := range list {
		if _, err := tx.Exec("INSERT INTO segments (disc, title, intro_start, intro_end, credits, next, intro_chapter) VALUES (?, ?, ?, ?, ?, ?, ?)",
			disc, title, g.IntroStart, g.IntroEnd, g.Credits, g.Next, g.IntroChapter); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("INSERT INTO segment_discs (disc, version) VALUES (?, ?) ON CONFLICT (disc) DO UPDATE SET version = excluded.version",
		disc, version); err != nil {
		return err
	}
	return tx.Commit()
}

// Segments are a disc's openings and credits, by title.
func (s *Store) Segments(disc string) (map[int]domain.Segment, error) {
	rows, err := s.db.Query("SELECT title, intro_start, intro_end, credits, next, intro_chapter FROM segments WHERE disc = ?", disc)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]domain.Segment{}
	for rows.Next() {
		var title int
		var g domain.Segment
		if err := rows.Scan(&title, &g.IntroStart, &g.IntroEnd, &g.Credits, &g.Next, &g.IntroChapter); err != nil {
			return nil, err
		}
		out[title] = g
	}
	return out, rows.Err()
}

// SavePrints keeps the sound prints of a title's start and end, to compare later episodes with.
func (s *Store) SavePrints(disc string, title int, p ports.TitlePrints) error {
	_, err := s.db.Exec(`INSERT INTO segment_prints (disc, title, intro_at, intro, credits_at, credits) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (disc, title) DO UPDATE SET intro_at = excluded.intro_at, intro = excluded.intro,
		credits_at = excluded.credits_at, credits = excluded.credits`,
		disc, title, p.IntroAt, words(p.Intro), p.CreditsAt, words(p.Credits))
	return err
}

// Prints are the prints kept of a disc's titles.
func (s *Store) Prints(disc string) (map[int]ports.TitlePrints, error) {
	rows, err := s.db.Query("SELECT title, intro_at, intro, credits_at, credits FROM segment_prints WHERE disc = ?", disc)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]ports.TitlePrints{}
	for rows.Next() {
		var title int
		var p ports.TitlePrints
		var intro, credits []byte
		if err := rows.Scan(&title, &p.IntroAt, &intro, &p.CreditsAt, &credits); err != nil {
			return nil, err
		}
		p.Intro, p.Credits = unwords(intro), unwords(credits)
		out[title] = p
	}
	return out, rows.Err()
}

// DeleteSegments forgets a disc's openings, credits and prints (it left the libraries).
func (s *Store) DeleteSegments(disc string) error {
	for _, q := range []string{"DELETE FROM segments WHERE disc = ?", "DELETE FROM segment_prints WHERE disc = ?",
		"DELETE FROM segment_discs WHERE disc = ?"} {
		if _, err := s.db.Exec(q, disc); err != nil {
			return err
		}
	}
	return nil
}

func words(p []uint32) []byte {
	b := make([]byte, 4*len(p))
	for i, w := range p {
		binary.LittleEndian.PutUint32(b[4*i:], w)
	}
	return b
}

func unwords(b []byte) []uint32 {
	p := make([]uint32, len(b)/4)
	for i := range p {
		p[i] = binary.LittleEndian.Uint32(b[4*i:])
	}
	return p
}
