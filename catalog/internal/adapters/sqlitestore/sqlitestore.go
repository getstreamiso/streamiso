// Package sqlitestore keeps the user's data in DATA_DIR/streamiso.db, an SQLite database: the edits of each disc,
// the accounts and their login sessions (browsers, apps and API keys), what is each user's own (watched, where
// each disc was left), the settings of the settings screen, and the server's secrets. It implements
// ports.Library, ports.Users, ports.UserDiscs and ports.SettingsStore.
//
// The schema grows by numbered migrations (PRAGMA user_version counts the ones applied). Data from older versions
// is never imported here; tools/import-0.7.sh does that from outside.
//
// Each disc's record of edits is kept as JSON with its numbers as written (compat.DecodeJSON).
package sqlitestore

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"sync"

	_ "modernc.org/sqlite" // the "sqlite" driver, in pure Go: the catalog builds without cgo

	"streamiso/internal/compat"
)

type Store struct {
	db *sql.DB

	libMu sync.Mutex

	udMu    sync.Mutex
	udCache map[int64]map[string]*userDisc // by user, then fingerprint; filled on first use
}

// Open opens (or creates) the database at path and brings its schema up to date.
func Open(path string) (*Store, error) {
	// The rollback journal rather than WAL: WAL needs shared memory, which a folder shared from Windows or
	// macOS into the container (Docker Desktop) does not always give. One connection: only this process uses
	// the file, and the writes are small.
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=synchronous(FULL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	// It holds the password hashes and the services' keys. Some shared folders have no permissions to change.
	_ = os.Chmod(path, 0o600)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ---------------------------------------------------------------------------------- migrations

// A migration runs in the transaction that records it, so a failed one leaves the database as it was.
var migrations = []string{
	// 1: the discs' edits, the accounts, their sessions, and what is each user's own about a disc
	`CREATE TABLE disc_edits (fp TEXT PRIMARY KEY, data TEXT NOT NULL) STRICT;
	CREATE TABLE users (
		id       INTEGER PRIMARY KEY,
		name     TEXT NOT NULL UNIQUE COLLATE NOCASE,
		password TEXT NOT NULL,
		admin    INTEGER NOT NULL DEFAULT 0,
		can_edit INTEGER NOT NULL DEFAULT 0,
		kinds    TEXT NOT NULL DEFAULT 'dvd,bluray,cd',
		lang     TEXT NOT NULL DEFAULT '',
		created  INTEGER NOT NULL
	) STRICT;
	CREATE TABLE sessions (
		token   TEXT PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		device  TEXT NOT NULL DEFAULT '',
		created INTEGER NOT NULL,
		seen    INTEGER NOT NULL
	) STRICT;
	CREATE INDEX sessions_user ON sessions (user_id);
	CREATE TABLE user_discs (
		user_id  INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		fp       TEXT NOT NULL,
		watched  INTEGER NOT NULL DEFAULT 0,
		favorite INTEGER NOT NULL DEFAULT 0,
		resume   TEXT,
		PRIMARY KEY (user_id, fp)
	) STRICT;`,
	// 2: the settings screen, one row a setting with its value as JSON
	`CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT;`,
	// 3: sessions get an id, a kind (browser, app, API key), a name and an address, for the list of connected
	// devices; and the server's secrets (the key that signs media tokens)
	`CREATE TABLE sessions_new (
		id      INTEGER PRIMARY KEY,
		token   TEXT NOT NULL UNIQUE,
		user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		kind    TEXT NOT NULL DEFAULT 'web',
		name    TEXT NOT NULL DEFAULT '',
		agent   TEXT NOT NULL DEFAULT '',
		addr    TEXT NOT NULL DEFAULT '',
		created INTEGER NOT NULL,
		seen    INTEGER NOT NULL
	) STRICT;
	INSERT INTO sessions_new (token, user_id, agent, created, seen) SELECT token, user_id, device, created, seen FROM sessions;
	DROP TABLE sessions;
	ALTER TABLE sessions_new RENAME TO sessions;
	CREATE INDEX sessions_user ON sessions (user_id);
	CREATE TABLE secrets (name TEXT PRIMARY KEY, value BLOB NOT NULL) STRICT;`,
	// 4: an account may be a Jellyfin user's, who logs in with Jellyfin's password (and has none here)
	`ALTER TABLE users ADD COLUMN jellyfin_id TEXT NOT NULL DEFAULT '';
	CREATE UNIQUE INDEX users_jellyfin ON users (jellyfin_id) WHERE jellyfin_id != '';`,
	// 5: the audio and subtitle languages a user chose for a disc (domain.DiscLangs, as JSON; empty: none chosen)
	`ALTER TABLE user_discs ADD COLUMN langs TEXT NOT NULL DEFAULT '';`,
	// 6: the scheduled tasks: the triggers the administrator chose (NULL: the task's own) and the last run
	`CREATE TABLE tasks (
		id           TEXT PRIMARY KEY,
		triggers     TEXT,
		last_start   INTEGER NOT NULL DEFAULT 0,
		last_end     INTEGER NOT NULL DEFAULT 0,
		last_result  TEXT NOT NULL DEFAULT '',
		last_details TEXT NOT NULL DEFAULT '',
		last_error   TEXT NOT NULL DEFAULT ''
	) STRICT;`,
	// 7: the avatars' gallery (domain.Avatar), and the one each user chose ('' for none)
	`CREATE TABLE avatars (
		id     TEXT PRIMARY KEY,
		name   TEXT NOT NULL,
		role   TEXT NOT NULL,
		title  TEXT NOT NULL,
		origin TEXT NOT NULL,
		ord    INTEGER NOT NULL
	) STRICT;
	CREATE INDEX avatars_origin ON avatars (origin);
	ALTER TABLE users ADD COLUMN avatar TEXT NOT NULL DEFAULT '';`,
	// 8: the invitations (domain.Invite), stored under their token's hash as the sessions are
	`CREATE TABLE invites (
		id       INTEGER PRIMARY KEY,
		token    TEXT NOT NULL UNIQUE,
		name     TEXT NOT NULL,
		admin    INTEGER NOT NULL,
		can_edit INTEGER NOT NULL,
		kinds    TEXT NOT NULL,
		by_user  INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		created  INTEGER NOT NULL,
		expires  INTEGER NOT NULL
	) STRICT;`,
	// 9: an account's username (a code, what it logs in with) apart from the name shown; access by library (every
	// one, or a list of ids) instead of by kind of disc; Kids accounts. The libraries get an id each, and the
	// invitations take the same fields.
	`ALTER TABLE users RENAME COLUMN name TO username;
	ALTER TABLE users ADD COLUMN display_name TEXT NOT NULL DEFAULT '';
	UPDATE users SET display_name = username, username = lower(username);
	ALTER TABLE users ADD COLUMN all_libraries INTEGER NOT NULL DEFAULT 1;
	ALTER TABLE users ADD COLUMN libraries TEXT NOT NULL DEFAULT '';
	ALTER TABLE users ADD COLUMN kids INTEGER NOT NULL DEFAULT 0;
	UPDATE users SET all_libraries = (admin OR kinds = 'dvd,bluray,cd');
	ALTER TABLE users DROP COLUMN kinds;
	UPDATE settings SET value = (SELECT json_group_array(json_set(j.value, '$.id', lower(hex(randomblob(4)))) ORDER BY j.key)
		FROM json_each(settings.value) j) WHERE key = 'libraries';
	DROP TABLE invites;
	CREATE TABLE invites (
		id            INTEGER PRIMARY KEY,
		token         TEXT NOT NULL UNIQUE,
		username      TEXT NOT NULL,
		display_name  TEXT NOT NULL,
		admin         INTEGER NOT NULL,
		can_edit      INTEGER NOT NULL,
		all_libraries INTEGER NOT NULL,
		libraries     TEXT NOT NULL,
		kids          INTEGER NOT NULL,
		by_user       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		created       INTEGER NOT NULL,
		expires       INTEGER NOT NULL
	) STRICT;`,
	// 10: the users' playlists (domain.Playlist) and what each plays, in order
	`CREATE TABLE playlists (
		id      INTEGER PRIMARY KEY,
		user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
		name    TEXT NOT NULL,
		created INTEGER NOT NULL,
		updated INTEGER NOT NULL
	) STRICT;
	CREATE INDEX playlists_user ON playlists (user_id);
	CREATE TABLE playlist_items (
		playlist_id INTEGER NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
		pos         INTEGER NOT NULL,
		disc        TEXT NOT NULL,
		title       INTEGER NOT NULL,
		chapter     INTEGER NOT NULL,
		track       INTEGER NOT NULL,
		PRIMARY KEY (playlist_id, pos)
	) STRICT;`,
	// 11: when the user last played the disc (Unix nanoseconds; 0: never), for "Because you watched..."
	`ALTER TABLE user_discs ADD COLUMN played INTEGER NOT NULL DEFAULT 0;`,
	// 12: the activity log (domain.Activity); user_id stays when the account goes, with the name it had
	`CREATE TABLE activity (
		id      INTEGER PRIMARY KEY,
		at      INTEGER NOT NULL,
		user_id INTEGER NOT NULL,
		user    TEXT NOT NULL,
		kind    TEXT NOT NULL,
		disc    TEXT NOT NULL,
		title   TEXT NOT NULL,
		detail  TEXT NOT NULL,
		device  TEXT NOT NULL,
		addr    TEXT NOT NULL
	) STRICT;
	CREATE INDEX activity_at ON activity (at);`,
	// 13: the quality each user and each device asks for
	`ALTER TABLE users ADD COLUMN quality TEXT NOT NULL DEFAULT '';
	ALTER TABLE sessions ADD COLUMN quality TEXT NOT NULL DEFAULT '';`,
	// 14: where each DVD title's opening and end credits are, and the sound prints they were found with
	`CREATE TABLE segments (
		disc        TEXT NOT NULL,
		title       INTEGER NOT NULL,
		intro_start REAL NOT NULL,
		intro_end   REAL NOT NULL,
		credits     REAL NOT NULL,
		next        INTEGER NOT NULL,
		intro_chapter INTEGER NOT NULL,
		PRIMARY KEY (disc, title)
	) STRICT;
	CREATE TABLE segment_prints (
		disc       TEXT NOT NULL,
		title      INTEGER NOT NULL,
		intro_at   REAL NOT NULL,
		intro      BLOB NOT NULL,
		credits_at REAL NOT NULL,
		credits    BLOB NOT NULL,
		PRIMARY KEY (disc, title)
	) STRICT;
	CREATE TABLE segment_discs (disc TEXT PRIMARY KEY, version INTEGER NOT NULL) STRICT;`,
	// 15: an avatar once for each of its titles: an actor of two films is under both
	`CREATE TABLE avatars_new (
		id     TEXT NOT NULL,
		name   TEXT NOT NULL,
		role   TEXT NOT NULL,
		title  TEXT NOT NULL,
		origin TEXT NOT NULL,
		ord    INTEGER NOT NULL,
		PRIMARY KEY (id, origin)
	) STRICT;
	INSERT INTO avatars_new (id, name, role, title, origin, ord) SELECT id, name, role, title, origin, ord FROM avatars;
	DROP TABLE avatars;
	ALTER TABLE avatars_new RENAME TO avatars;
	CREATE INDEX avatars_origin ON avatars (origin);`,
	// 16: the frames a second were the rate of every disc, and are now a limit, none at first: a disc plays at its own
	`DELETE FROM settings WHERE key = 'stream_fps';`,
}

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("the database is from a newer StreamISO (schema %d, this one knows %d)", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		_, err = tx.Exec(migrations[i])
		if err == nil {
			_, err = tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1))
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
	}
	return nil
}

func insertAll(tx *sql.Tx, table string, m map[string]any) error {
	stmt, err := tx.Prepare("INSERT INTO " + table + " (fp, data) VALUES (?, ?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for fp, rec := range m {
		if _, err := stmt.Exec(fp, string(compat.MarshalJSON(rec, ""))); err != nil {
			return err
		}
	}
	return nil
}

// readAll is a table as {fp: record}. A record that is not valid JSON (written by hand) is skipped.
func (s *Store) readAll(table string) (map[string]any, error) {
	rows, err := s.db.Query("SELECT fp, data FROM " + table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]any{}
	for rows.Next() {
		var fp, data string
		if err := rows.Scan(&fp, &data); err != nil {
			return nil, err
		}
		if v, err := compat.DecodeJSON([]byte(data)); err == nil {
			out[fp] = v
		}
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------------- disc edits

// Library is the ports.Library of this store.
func (s *Store) Library() *Library { return (*Library)(s) }

type Library Store

func (l *Library) Lock()   { l.libMu.Lock() }
func (l *Library) Unlock() { l.libMu.Unlock() }

// Load is every disc's edits, read afresh: the callers change the map they get.
func (l *Library) Load() map[string]any {
	m, err := (*Store)(l).readAll("disc_edits")
	if err != nil {
		log.Printf("WARNING: Could not read the disc edits: %v", err)
		return map[string]any{}
	}
	return m
}

// Save replaces every disc's edits, in one transaction.
func (l *Library) Save(lib map[string]any) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM disc_edits"); err == nil {
		err = insertAll(tx, "disc_edits", lib)
	}
	if err == nil {
		return tx.Commit()
	}
	_ = tx.Rollback()
	return err
}
