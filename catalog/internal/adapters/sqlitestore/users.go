package sqlitestore

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"time"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// ---------------------------------------------------------------------------------- accounts

const userCols = "id, username, display_name, admin, can_edit, all_libraries, libraries, kids, lang, created, jellyfin_id, avatar, quality"

type scanner interface{ Scan(dest ...any) error }

func scanUser(row scanner, extra ...any) (*domain.User, error) {
	var u domain.User
	var libs string
	dest := append([]any{&u.ID, &u.Username, &u.Name, &u.Admin, &u.CanEdit, &u.AllLibraries, &libs, &u.Kids, &u.Lang,
		&u.Created, &u.JellyfinID, &u.Avatar, &u.Quality}, extra...)
	if err := row.Scan(dest...); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	u.Libraries = splitIDs(libs)
	return &u, nil
}

// splitIDs is a list of ids as stored, comma-separated.
func splitIDs(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow("SELECT count(*) FROM users").Scan(&n)
	return n, err
}

// CreateUser adds an account and sets its ID.
func (s *Store) CreateUser(u *domain.User, passwordHash string) error {
	return insertUser(s.db, u, passwordHash)
}

func insertUser(db interface {
	Exec(string, ...any) (sql.Result, error)
}, u *domain.User, passwordHash string) error {
	res, err := db.Exec("INSERT INTO users (username, display_name, password, admin, can_edit, all_libraries, libraries, kids, lang, created, jellyfin_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		u.Username, u.Name, passwordHash, u.Admin, u.CanEdit, u.AllLibraries, strings.Join(u.Libraries, ","), u.Kids, u.Lang, u.Created, u.JellyfinID)
	if err != nil {
		return err
	}
	u.ID, err = res.LastInsertId()
	return err
}

func (s *Store) UserByID(id int64) (*domain.User, error) {
	return scanUser(s.db.QueryRow("SELECT "+userCols+" FROM users WHERE id = ?", id))
}

// UserByUsername is the account that logs in with that username (in any case), with its password hash.
func (s *Store) UserByUsername(name string) (*domain.User, string, error) {
	var hash string
	u, err := scanUser(s.db.QueryRow("SELECT "+userCols+", password FROM users WHERE username = ?", name), &hash)
	return u, hash, err
}

// UserByJellyfinID is the account linked to that Jellyfin user, or nil.
func (s *Store) UserByJellyfinID(id string) (*domain.User, error) {
	if id == "" {
		return nil, nil
	}
	return scanUser(s.db.QueryRow("SELECT "+userCols+" FROM users WHERE jellyfin_id = ?", id))
}

func (s *Store) ListUsers() ([]domain.User, error) {
	rows, err := s.db.Query("SELECT " + userCols + " FROM users ORDER BY display_name COLLATE NOCASE, username")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (s *Store) UpdateUser(u *domain.User) error {
	_, err := s.db.Exec("UPDATE users SET username = ?, display_name = ?, admin = ?, can_edit = ?, all_libraries = ?, libraries = ?, kids = ?, lang = ?, quality = ? WHERE id = ?",
		u.Username, u.Name, u.Admin, u.CanEdit, u.AllLibraries, strings.Join(u.Libraries, ","), u.Kids, u.Lang, u.Quality, u.ID)
	return err
}

func (s *Store) SetPasswordHash(id int64, hash string) error {
	_, err := s.db.Exec("UPDATE users SET password = ? WHERE id = ?", hash, id)
	return err
}

// DeleteUser removes an account, with its sessions and what was its own (ON DELETE CASCADE).
func (s *Store) DeleteUser(id int64) error {
	_, err := s.db.Exec("DELETE FROM users WHERE id = ?", id)
	s.dropUserDiscCache()
	return err
}

// ---------------------------------------------------------------------------------- sessions

const sessionCols = "s.id, s.user_id, s.kind, s.name, s.agent, s.addr, s.created, s.seen, s.quality"

func sessionDest(ss *domain.Session) []any {
	return []any{&ss.ID, &ss.UserID, &ss.Kind, &ss.Name, &ss.Agent, &ss.Addr, &ss.Created, &ss.Seen, &ss.Quality}
}

// CreateSession stores a session under its token's hash and sets its ID.
func (s *Store) CreateSession(hash string, ss *domain.Session) error {
	res, err := s.db.Exec("INSERT INTO sessions (token, user_id, kind, name, agent, addr, created, seen) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		hash, ss.UserID, ss.Kind, ss.Name, ss.Agent, ss.Addr, ss.Created, ss.Seen)
	if err != nil {
		return err
	}
	ss.ID, err = res.LastInsertId()
	return err
}

func (s *Store) SessionByToken(hash string) (*domain.Session, *domain.User, error) {
	var ss domain.Session
	u, err := scanUser(s.db.QueryRow("SELECT u.id, u.username, u.display_name, u.admin, u.can_edit, u.all_libraries, u.libraries, u.kids, u.lang, u.created, u.jellyfin_id, u.avatar, u.quality, "+sessionCols+
		" FROM sessions s JOIN users u ON u.id = s.user_id WHERE s.token = ?", hash), sessionDest(&ss)...)
	if err != nil || u == nil {
		return nil, nil, err
	}
	return &ss, u, nil
}

// SetSessionQuality sets the quality a device asks for ("": its user's).
func (s *Store) SetSessionQuality(id int64, quality string) error {
	_, err := s.db.Exec("UPDATE sessions SET quality = ? WHERE id = ?", quality, id)
	return err
}

func (s *Store) SessionByID(id int64) (*domain.Session, error) {
	var ss domain.Session
	err := s.db.QueryRow("SELECT "+sessionCols+" FROM sessions s WHERE s.id = ?", id).Scan(sessionDest(&ss)...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ss, nil
}

func (s *Store) TouchSession(id, now int64, addr string) error {
	_, err := s.db.Exec("UPDATE sessions SET seen = ?, addr = ? WHERE id = ?", now, addr, id)
	return err
}

// ListSessions lists one user's sessions (all users' for uid 0), most recently used first: the API keys with
// keys, else the browsers and apps.
func (s *Store) ListSessions(uid int64, keys bool) ([]domain.Session, error) {
	q := "SELECT " + sessionCols + " FROM sessions s WHERE (? = 0 OR s.user_id = ?) AND (s.kind = 'key') = ? ORDER BY s.seen DESC, s.id DESC"
	rows, err := s.db.Query(q, uid, uid, keys)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Session{}
	for rows.Next() {
		var ss domain.Session
		if err := rows.Scan(sessionDest(&ss)...); err != nil {
			return nil, err
		}
		out = append(out, ss)
	}
	return out, rows.Err()
}

func (s *Store) DeleteSession(hash string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE token = ?", hash)
	return err
}

func (s *Store) DeleteSessionByID(id int64) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE id = ?", id)
	return err
}

// DeleteUserSessions ends a user's logins, browsers and apps, except one ("" for none). API keys stay.
func (s *Store) DeleteUserSessions(uid int64, except string) error {
	_, err := s.db.Exec("DELETE FROM sessions WHERE user_id = ? AND token != ? AND kind != 'key'", uid, except)
	return err
}

// DeleteUserAccess ends the invitations an account made and, with keys, its API keys.
func (s *Store) DeleteUserAccess(uid int64, keys bool) error {
	if keys {
		if _, err := s.db.Exec("DELETE FROM sessions WHERE user_id = ? AND kind = 'key'", uid); err != nil {
			return err
		}
	}
	_, err := s.db.Exec("DELETE FROM invites WHERE by_user = ?", uid)
	return err
}

// ---------------------------------------------------------------------------------- secrets

// Secret is the server's secret of that name, made by fresh the first time it is asked for.
func (s *Store) Secret(name string, fresh func() []byte) ([]byte, error) {
	if _, err := s.db.Exec("INSERT OR IGNORE INTO secrets (name, value) VALUES (?, ?)", name, fresh()); err != nil {
		return nil, err
	}
	var v []byte
	err := s.db.QueryRow("SELECT value FROM secrets WHERE name = ?", name).Scan(&v)
	return v, err
}

// ---------------------------------------------------------------------------------- each user's discs

// UserDiscs is the ports.UserDiscs of this store. It is cached: the status poll asks for positions every second.
func (s *Store) UserDiscs() *UserDiscs { return (*UserDiscs)(s) }

type UserDiscs Store

type userDisc struct {
	watched, favorite bool
	resume            map[string]any
	langs             domain.DiscLangs
	played            int64
}

func (s *Store) dropUserDiscCache() {
	s.udMu.Lock()
	s.udCache = nil
	s.udMu.Unlock()
}

// userLocked is the user's discs, read on first use.
func (d *UserDiscs) userLocked(uid int64) map[string]*userDisc {
	if d.udCache == nil {
		d.udCache = map[int64]map[string]*userDisc{}
	}
	if m, ok := d.udCache[uid]; ok {
		return m
	}
	m := map[string]*userDisc{}
	rows, err := d.db.Query("SELECT fp, watched, favorite, resume, langs, played FROM user_discs WHERE user_id = ?", uid)
	if err != nil {
		log.Printf("WARNING: Could not read a user's discs: %v", err)
		return m // not cached: read again next time
	}
	defer rows.Close()
	for rows.Next() {
		var fp string
		var watched, favorite bool
		var resume sql.NullString
		var langs string
		var played int64
		if err := rows.Scan(&fp, &watched, &favorite, &resume, &langs, &played); err != nil {
			log.Printf("WARNING: Could not read a user's discs: %v", err)
			return m
		}
		e := &userDisc{watched: watched, favorite: favorite, played: played}
		if resume.Valid {
			if v, err := compat.DecodeJSON([]byte(resume.String)); err == nil {
				e.resume, _ = v.(map[string]any)
			}
		}
		if langs != "" {
			_ = json.Unmarshal([]byte(langs), &e.langs)
		}
		m[fp] = e
	}
	d.udCache[uid] = m
	return m
}

func (d *UserDiscs) Resume(uid int64, fp string) map[string]any {
	d.udMu.Lock()
	defer d.udMu.Unlock()
	if e := d.userLocked(uid)[fp]; e != nil && e.resume != nil {
		return compat.CopyMap(e.resume)
	}
	return nil
}

func (d *UserDiscs) SetResume(uid int64, fp string, entry map[string]any) {
	d.udMu.Lock()
	defer d.udMu.Unlock()
	m := d.userLocked(uid)
	e := m[fp]
	if entry == nil && (e == nil || e.resume == nil) {
		return
	}
	var data any
	var played int64 // a position saved is a disc played now; one forgotten keeps when it was
	if e != nil {
		played = e.played
	}
	if entry != nil {
		data = string(compat.MarshalJSON(entry, ""))
		played = time.Now().UnixNano()
	}
	_, err := d.db.Exec(`INSERT INTO user_discs (user_id, fp, resume, played) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id, fp) DO UPDATE SET resume = excluded.resume, played = excluded.played`, uid, fp, data, played)
	if err != nil {
		log.Printf("WARNING: Could not save the resume position: %v", err)
		return
	}
	if e == nil {
		e = &userDisc{}
		m[fp] = e
	}
	e.resume = entry
	e.played = played
}

func (d *UserDiscs) Langs(uid int64, fp string) domain.DiscLangs {
	d.udMu.Lock()
	defer d.udMu.Unlock()
	if e := d.userLocked(uid)[fp]; e != nil {
		return e.langs
	}
	return domain.DiscLangs{}
}

func (d *UserDiscs) SetLangs(uid int64, fp string, langs domain.DiscLangs) error {
	d.udMu.Lock()
	defer d.udMu.Unlock()
	m := d.userLocked(uid)
	if e := m[fp]; (e == nil && langs == domain.DiscLangs{}) || (e != nil && e.langs == langs) {
		return nil
	}
	data := ""
	if langs != (domain.DiscLangs{}) {
		b, err := json.Marshal(langs)
		if err != nil {
			return err
		}
		data = string(b)
	}
	_, err := d.db.Exec(`INSERT INTO user_discs (user_id, fp, langs) VALUES (?, ?, ?)
		ON CONFLICT (user_id, fp) DO UPDATE SET langs = excluded.langs`, uid, fp, data)
	if err != nil {
		return err
	}
	if m[fp] == nil {
		m[fp] = &userDisc{}
	}
	m[fp].langs = langs
	return nil
}

func (d *UserDiscs) Watched(uid int64) map[string]bool {
	d.udMu.Lock()
	defer d.udMu.Unlock()
	out := map[string]bool{}
	for fp, e := range d.userLocked(uid) {
		if e.watched {
			out[fp] = true
		}
	}
	return out
}

func (d *UserDiscs) Played(uid int64) map[string]int64 {
	d.udMu.Lock()
	defer d.udMu.Unlock()
	out := map[string]int64{}
	for fp, e := range d.userLocked(uid) {
		if e.played != 0 {
			out[fp] = e.played
		}
	}
	return out
}

func (d *UserDiscs) Favorites(uid int64) map[string]bool {
	d.udMu.Lock()
	defer d.udMu.Unlock()
	out := map[string]bool{}
	for fp, e := range d.userLocked(uid) {
		if e.favorite {
			out[fp] = true
		}
	}
	return out
}

func (d *UserDiscs) SetFavorite(uid int64, fp string, favorite bool) error {
	d.udMu.Lock()
	defer d.udMu.Unlock()
	m := d.userLocked(uid)
	_, err := d.db.Exec(`INSERT INTO user_discs (user_id, fp, favorite) VALUES (?, ?, ?)
		ON CONFLICT (user_id, fp) DO UPDATE SET favorite = excluded.favorite`, uid, fp, favorite)
	if err != nil {
		return err
	}
	if m[fp] == nil {
		m[fp] = &userDisc{}
	}
	m[fp].favorite = favorite
	return nil
}

func (d *UserDiscs) SetWatched(uid int64, fp string, watched bool) error {
	d.udMu.Lock()
	defer d.udMu.Unlock()
	m := d.userLocked(uid)
	// marked watched: played now; marked unwatched: never played (a position saved later plays it again)
	var played int64
	if watched {
		played = time.Now().UnixNano()
	}
	_, err := d.db.Exec(`INSERT INTO user_discs (user_id, fp, watched, played) VALUES (?, ?, ?, ?)
		ON CONFLICT (user_id, fp) DO UPDATE SET watched = excluded.watched, played = excluded.played`, uid, fp, watched, played)
	if err != nil {
		return err
	}
	if m[fp] == nil {
		m[fp] = &userDisc{}
	}
	m[fp].watched = watched
	m[fp].played = played
	return nil
}
