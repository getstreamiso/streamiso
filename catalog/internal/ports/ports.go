// Package ports names what the application needs from the outside world. The services in app use only
// these interfaces; the adapters implement them, and cmd/catalog plugs one into the other.
package ports

import (
	"context"
	"errors"
	"fmt"
	"time"

	"streamiso/internal/domain"
)

// MediaScanner reads the media folders: DVD images and audio CD images.
type MediaScanner interface {
	Scan() *domain.Catalog
}

// Library holds the user's edits, keyed by the disc's fingerprint. Lock around a
// load-change-save, so two edits at once do not undo each other.
type Library interface {
	Load() map[string]any
	Save(lib map[string]any) error
	Lock()
	Unlock()
}

// Metadata holds what a lookup found for each disc (TMDB or MusicBrainz), by disc id.
type Metadata interface {
	Read(id string) map[string]any
	Store(id string, meta map[string]any) error
	Has(id string) bool
}

// UserDiscs holds what is each user's own about a disc, by user id and fingerprint: whether they watched it,
// whether it is one of their favorites, and where they left it.
type UserDiscs interface {
	Resume(uid int64, fp string) map[string]any
	SetResume(uid int64, fp string, entry map[string]any) // nil forgets it
	Watched(uid int64) map[string]bool                    // the discs the user watched (or listened to)
	Played(uid int64) map[string]int64                    // when the user last played each disc they played (ns)
	SetWatched(uid int64, fp string, watched bool) error
	Favorites(uid int64) map[string]bool // the user's favorite discs
	SetFavorite(uid int64, fp string, favorite bool) error
	Langs(uid int64, fp string) domain.DiscLangs // the languages the user chose for the disc (none: zero)
	SetLangs(uid int64, fp string, langs domain.DiscLangs) error
}

// ActivityStore holds the activity log (see domain.Activity).
type ActivityStore interface {
	AddActivity(a *domain.Activity) error
	Activity(f domain.ActivityFilter) (lines []domain.Activity, more bool, err error) // newest first
	DeleteActivityBefore(at int64) (int64, error)                                     // how many lines went
	ActivitySince(at int64, kinds []string) ([]domain.Activity, error)                // oldest first
}

// Playlists holds the users' playlists (see domain.Playlist).
type Playlists interface {
	Playlists(uid int64) ([]domain.Playlist, error) // newest change first
	Playlist(id int64) (*domain.Playlist, error)    // nil: none
	CountPlaylists(uid int64) (int, error)
	SavePlaylist(p *domain.Playlist) error // a new one (ID 0) gets its id; its items replace the ones kept
	DeletePlaylist(id int64) (bool, error) // false: there was none
}

// Users holds the accounts and their login sessions. A session is found by the hash of its token
// (domain.TokenHash); the token itself is never stored.
type Users interface {
	CountUsers() (int, error)
	// CreateUser adds an account and sets its ID.
	CreateUser(u *domain.User, passwordHash string) error
	UserByID(id int64) (*domain.User, error)                  // nil when there is none
	UserByUsername(name string) (*domain.User, string, error) // in any case, and the password hash; nil when none
	UserByJellyfinID(id string) (*domain.User, error)         // the account linked to that Jellyfin user; nil when none
	ListUsers() ([]domain.User, error)                        // by name
	UpdateUser(u *domain.User) error                          // name, rights, language
	SetPasswordHash(id int64, hash string) error
	DeleteUser(id int64) error

	// Sessions are stored under the hash of their token (domain.TokenHash).
	CreateSession(hash string, s *domain.Session) error                // sets its ID
	SessionByToken(hash string) (*domain.Session, *domain.User, error) // nil when there is none
	SessionByID(id int64) (*domain.Session, error)                     // nil when there is none
	TouchSession(id, now int64, addr string) error                     // marks it used
	ListSessions(uid int64, keys bool) ([]domain.Session, error)       // uid 0: everyone's; keys: the API keys, else the logins
	DeleteSession(hash string) error
	DeleteSessionByID(id int64) error
	SetSessionQuality(id int64, quality string) error  // the quality a device asks for ("": its user's)
	DeleteUserSessions(uid int64, except string) error // a user's logins but one ("" for none); API keys stay
	// DeleteUserAccess ends the invitations an account made and, with keys, its API keys.
	DeleteUserAccess(uid int64, keys bool) error

	// Invitations are stored under the hash of their token, as sessions are.
	CreateInvite(hash string, inv *domain.Invite) error           // sets its ID
	InviteByToken(hash string, now int64) (*domain.Invite, error) // nil when there is none or it has lapsed
	ListInvites(now int64) ([]domain.Invite, error)               // the ones not lapsed, newest first
	DeleteInvite(id int64) (bool, error)                          // false when there was none
	// AcceptInvite spends the invitation and makes the account at once; false when the invitation is gone.
	AcceptInvite(hash string, now int64, u *domain.User, passwordHash string) (bool, error)

	// Secret is the server's secret of that name, made by fresh the first time.
	Secret(name string, fresh func() []byte) ([]byte, error)
}

// Jellyfin checks a name and password with a Jellyfin server (base is its address, such as
// http://192.168.0.10:8096). A wrong name or password is ErrJellyfinLogin; a server that does not answer, or not
// as Jellyfin does, another error.
type Jellyfin interface {
	Authenticate(base, name, password string) (*JellyfinUser, error)
	// Info is the server's name and version, to check the address (GET /System/Info/Public).
	Info(base string) (name, version string, err error)
}

// JellyfinUser is who a Jellyfin server says logged in.
type JellyfinUser struct {
	ID, Name string
	Admin    bool
}

// ErrJellyfinLogin is a name and password that Jellyfin refused.
var ErrJellyfinLogin = errors.New("Jellyfin refused the name or password")

// SettingsStore keeps the settings of the settings screen.
type SettingsStore interface {
	// LoadSettings reads what was stored over into (the defaults); saved is false when nothing was.
	LoadSettings(into *domain.Settings) (saved bool, err error)
	SaveSettings(s domain.Settings) error
}

// ArtFile is a downloaded image: a disc's cover (Name "") or other image (a still, a backdrop), or a person's
// photo (ID "person-<id>").
type ArtFile struct {
	ID, Name string
	Size     int64
	path     string
}

// NewArtFile is how an ArtFiles adapter names one of its files.
func NewArtFile(id, name, path string, size int64) ArtFile {
	return ArtFile{ID: id, Name: name, Size: size, path: path}
}

// Path is where the file is.
func (f ArtFile) Path() string { return f.path }

// ArtFiles lists the downloaded images, for the "clean up" task. A cover the user uploaded is not one.
type ArtFiles interface {
	ArtFiles() ([]ArtFile, error)
	RemoveArtFile(f ArtFile) error
}

// Avatars keeps the avatars' gallery (domain.Avatar) and the one each user chose.
type Avatars interface {
	ListAvatars() ([]domain.Avatar, error)                    // by title, then in each title's order
	Avatar(id string) (*domain.Avatar, error)                 // nil when there is none
	ReplaceAvatars(origin string, list []domain.Avatar) error // a title's, keeping those a user chose
	AvatarOrigins() ([]string, error)                         // the titles it has avatars for
	SetUserAvatar(uid int64, id string) error                 // "" for none
}

// TitleRef is a film or series of the library, as a CharacterSource looks it up.
type TitleRef struct {
	Kind          string // "movie" or "tv" (TMDB's)
	TMDBID        string
	TVDBID        string // a series' TVDB id, from TMDB; "" when unknown
	IMDBID        string // "tt0046183"; "" when unknown
	Title         string // in English
	OriginalTitle string
	Year          string
}

// Character is a main character a source has a picture of.
type Character struct {
	Key   string // the source's id for it (digits and lower-case letters)
	Name  string // "" when the source names none
	Image string // the picture's absolute address
	Actor string // who plays it; "" when the source does not say
}

// CharacterSource finds the main characters of a title, with their pictures (TVDB, fanart.tv, AniList), at most
// domain.MaxAvatarsPerTitle. Ready is false while it cannot be asked (no key).
type CharacterSource interface {
	Name() string // the avatars' id prefix: "tvdb", "fanart", "anilist"
	Ready() bool
	Characters(t TitleRef) ([]Character, error)
}

// ArtImage is a picture of a title on fanart.tv: its address, its language ("" for none) and how many liked it.
type ArtImage struct {
	URL, Lang string
	Likes     int
}

// ArtSource finds a title's logos and backdrops (fanart.tv), the most liked first. Ready is false without a key.
type ArtSource interface {
	Ready() bool
	Art(t TitleRef) (logos, backdrops []ArtImage, err error)
}

// Ratings are a title's ratings as OMDb gives them, "" for each it does not have: IMDb's ("7.8", of 10, with its
// votes, "1,234"), Rotten Tomatoes' ("94%") and Metacritic's ("74", of 100).
type Ratings struct {
	IMDb, IMDbVotes, RottenTomatoes, Metacritic string
}

// RatingSource finds a title's ratings by its IMDb id (OMDb); nil when it has none. Ready is false without a key.
type RatingSource interface {
	Ready() bool
	Ratings(imdbID string) (*Ratings, error)
}

// SeriesInfo is what a source other than TMDB says of a series: its synopsis (InLanguage: in the language asked
// for, else in English) and its episodes' runtime in minutes (0 when unknown).
type SeriesInfo struct {
	Overview   string
	InLanguage bool
	Runtime    int
}

// SeasonEpisode is an episode of a season: its number in the order asked for, name, synopsis and minutes (0: unknown).
type SeasonEpisode struct {
	N              int
	Name, Overview string
	Runtime        int
}

// SeriesSource gives a series' details and a season's episodes by its TVDB id (TVDB), in a TMDB language
// ("pt-BR"; English where it has no translation). order is one of domain.TVDBEpisodeOrders. Ready is false
// without a key.
type SeriesSource interface {
	Ready() bool
	Series(tvdbID, lang string) (*SeriesInfo, error)
	Season(tvdbID string, season int, order, lang string) ([]SeasonEpisode, error)
}

// Images downloads a picture from an address a CharacterSource or an ArtSource gave.
type Images interface {
	Fetch(url string) ([]byte, error)
}

// Releases finds StreamISO's newest release: its version ("0.8.0") and page; empty when there is none.
type Releases interface {
	Latest() (version, url string, err error)
}

// TaskStore keeps the scheduled tasks' triggers and last runs, and does the database's own tasks.
type TaskStore interface {
	// TaskState: custom is false while the task's own triggers apply; last is nil for a task never run.
	TaskState(id string) (triggers []domain.TaskTrigger, custom bool, last *domain.TaskRun, err error)
	SaveTaskTriggers(id string, triggers []domain.TaskTrigger) error // nil: the task's own
	SaveTaskRun(id string, run domain.TaskRun) error
	// Backup copies the database into a new file in dir, keeping the newest keep there; it returns the name.
	Backup(ctx context.Context, dir string, keep int) (string, error)
	// Optimize refreshes the query statistics and compacts the file; it returns the bytes given back.
	Optimize(ctx context.Context) (int64, error)
}

// PlayerSettings hands the player its settings (state/settings.json, see domain.Settings.ForPlayer). The
// player reads them each time it opens a disc.
type PlayerSettings interface {
	WriteSettings(v map[string]any) error
}

// PlayerState is what the player opens: an image path, or "" for nothing. The player container watches it.
type PlayerState interface {
	Read() string           // what is open (the first line)
	Has(option string) bool // whether it was opened with this option
	// Write tells the player what to open, with the options to open it with (such as "audio-language=pt"),
	// one a line after it. The player container watches it (player/src/Launcher.cs).
	Write(state string, options ...string) error
	// Signal passes a command to the player that its remote-control port cannot carry ("popup": a
	// Blu-ray's pop-up menu; "menu-title" and "menu-<n>": a DVD's menus). The player container watches it
	// too (player/src/Launcher.cs).
	Signal(command string) error
	// BlurayTracks is what the player found on the Blu-ray image at iso: the ISO 639-2 languages of its main
	// title's audio and subtitle tracks, in order (VLC names them wrongly when it plays with menus).
	BlurayTracks(iso string) (audio, subtitles []string, ok bool)
}

// Covers holds the covers: the ones the user uploaded (by fingerprint) and the downloaded ones (by id).
type Covers interface {
	Custom(fp string) string // the file, or ""
	SaveCustom(fp, ext string, data []byte) error
	DeleteCustom(fp string)
	Downloaded(id string) string // the file, or ""
	SaveDownloaded(id string, data []byte) error
	// Art is a disc's other downloaded image ("backdrop", "logo"): the file, or "". SaveArt keeps one, or
	// removes it when data is nil.
	Art(id, name string) string
	SaveArt(id, name string, data []byte) error
	Version(d *domain.Disc) int64 // changes whenever the disc's cover does
}

// Player drives the program that plays the disc (VLC). Its errors are *Unavailable when it does not answer,
// and *domain.ValueError for a bad command.
type Player interface {
	Status() (map[string]any, error)
	Playback(withLength bool) (map[string]any, error)
	Time() (any, error)
	Length() (any, error)
	SetTitle(n int64) error
	Title() (int64, error)    // the DVD title playing, from 1 (0 in a menu)
	SetChapter(n int64) error // from 1, in the title playing
	Nav(direction string) error
	Pause() error // pauses what plays, and plays what is paused
	Play() error  // plays what is paused; nothing when it plays already
	SeekTo(seconds int64) error
	SetVolume(percent int64) error
	SetRate(percent int64) error // the playback speed: 100 is normal (domain.MinRate to MaxRate)
	NextChapter() error
	PrevChapter() error
	SetAudio(id int64) error
	SetSubtitle(id int64) error
	PartMenu() error
}

// Sound gives the sound of pieces of a disc image's video (chapters' domain.DVDTitle.Spans, in turn): at most
// seconds of it, mono, at rate samples a second.
type Sound interface {
	Sound(path string, spans [][2]int64, seconds float64, rate int) ([]int16, error)
}

// TitlePrints are the sound prints of a DVD title's start and end (fingerprint.Print), and the second each starts at.
type TitlePrints struct {
	IntroAt   float64
	Intro     []uint32
	CreditsAt float64
	Credits   []uint32
}

// SegmentStore keeps where the DVD titles' openings and end credits are.
type SegmentStore interface {
	SegmentsVersion(disc string) (int, error)
	SaveSegments(disc string, version int, list map[int]domain.Segment) error
	Segments(disc string) (map[int]domain.Segment, error)
	SavePrints(disc string, title int, p TitlePrints) error
	Prints(disc string) (map[int]TitlePrints, error)
	DeleteSegments(disc string) error
}

// Frames takes a still from a piece of a disc image's video (an MPEG program stream, from byte from to byte to):
// a small JPEG, for a chapter's thumbnail.
type Frames interface {
	Frame(path string, from, to int64) ([]byte, error)
}

// DVDMenus reads which menus a DVD image has, from its IFO files.
type DVDMenus interface {
	Layout(path string) (*domain.DVDLayout, error)
}

// Unavailable means a service did not answer (the player is starting, for example).
type Unavailable struct{ Msg string }

func (e *Unavailable) Error() string { return e.Msg }

// MovieDB is TMDB's API: a GET of one of its paths, and its poster images.
type MovieDB interface {
	Get(path string, params ...[2]string) (map[string]any, error)
	// Image downloads an image by the path TMDB gives for it; size ("w1280", "original") replaces the
	// default width, "" keeps it.
	Image(path, size string) ([]byte, error)
}

// AlbumHit is the album a music lookup found.
type AlbumHit struct {
	MBID, Title, Artist, Year string
	Genres                    []string
	Thumb                     string // a small picture of its front cover, on the Cover Art Archive (it may have none)
}

// MusicDB finds audio CDs and their covers (MusicBrainz and the Cover Art Archive).
type MusicDB interface {
	LookupAlbum(title, artist string) (*AlbumHit, error)
	SearchAlbums(title, artist string) ([]AlbumHit, error) // for a choice by hand
	Album(mbid string) (*AlbumHit, error)                  // nil when there is no such album
	FetchCover(mbid string) ([]byte, error)                // nil when there is none
	Pause()                                                // the wait the service asks for between requests
}

// ArtistRef is an artist of an album's credit.
type ArtistRef struct{ MBID, Name string }

// ArtistInfo is an artist as MusicBrainz knows them. Begin and End are dates ("1962", "1962-10-05"); Ended says
// a group split, or a person died. Wikidata is its entry's id (Q...), or "".
type ArtistInfo struct {
	MBID, Name, Type, Area, BeginArea, Begin, End, Disambiguation, Wikidata string
	Ended                                                                   bool
	Genres                                                                  []string
}

// AlbumInfo is what the album page adds of an album: its artists and its Wikidata id.
type AlbumInfo struct {
	Artists  []ArtistRef
	Wikidata string
}

// ArtistDB finds artists and what MusicBrainz links to artists and albums (MusicBrainz).
type ArtistDB interface {
	Artist(mbid string) (*ArtistInfo, error)   // nil when there is none
	FindArtist(name string) (string, error)    // the artist of that name: its id, or ""
	AlbumInfo(mbid string) (*AlbumInfo, error) // nil when there is no such album
	Pause()                                    // the wait the service asks for between requests
}

// WikiSummary is the start of a Wikipedia article: its text, its address and its picture's ("" for none).
type WikiSummary struct{ Title, Extract, URL, Image, Lang string }

// Wiki reads Wikipedia's articles of Wikidata's entries.
type Wiki interface {
	// Summary is the article of the entry in the first of langs that has one ("pt", "en"); nil when none has.
	Summary(qid string, langs []string) (*WikiSummary, error)
	Image(url string) ([]byte, error)
}

// LyricLine is a line of timed lyrics: when it is sung (seconds from the song's start) and its words.
type LyricLine struct {
	Time float64
	Text string
}

// Lyrics are a song's words, and the same line by line with their times when someone timed them.
type Lyrics struct {
	Plain        string
	Synced       []LyricLine
	Instrumental bool
}

// LyricsSource finds songs' lyrics (LRCLIB). Nil when there are none.
type LyricsSource interface {
	Lyrics(artist, title, album string, seconds float64) (*Lyrics, error)
}

// PlainVideo is the HLS stream for TVs whose WebRTC cannot connect (see docs/API.md).
type PlainVideo interface {
	Available() bool
	Start() error
	WaitReady(timeout time.Duration) bool
	Stop()
	File(name string) string // the playlist or a segment, or ""; counts as watching
}

// Screen is the largest picture the player sends (the video quality settings).
type Screen interface {
	SetScreenSize(width, height int) error
	SetBitrateCap(kbps int) error // the most kbit/s it sends, 0 for the settings' own
}

// HTTPError is an answer with an error status from an outside service.
type HTTPError struct {
	Code int
	URL  string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP Error %d", e.Code) }
