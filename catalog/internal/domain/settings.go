package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Settings are what the administrator sets on the settings screen (see app.Settings).
type Settings struct {
	// Metadata
	TMDBKey      string `json:"tmdb_key"`      // DVDs and Blu-rays are only looked up with one
	TMDBLanguage string `json:"tmdb_language"` // the language of titles, synopses and genres, such as pt-BR
	MBContact    string `json:"musicbrainz_contact"`
	OMDbKey      string `json:"omdb_key"` // the IMDb, Rotten Tomatoes and Metacritic ratings on the disc page

	// The avatars of cartoons: TVDB's characters (a key, and a subscriber's PIN for a key of that kind), fanart.tv's
	// character art (a key). fanart.tv also gives the disc page's logos and backdrops.
	TVDBKey   string `json:"tvdb_key"`
	TVDBPIN   string `json:"tvdb_pin"`
	FanartKey string `json:"fanart_key"`

	// The order of the data sources for each kind of data, and the order of TVDB's episodes ("aired", "dvd")
	SourceOrder      SourceOrder `json:"source_order"`
	TVDBEpisodeOrder string      `json:"tvdb_episode_order"`

	// Video quality
	StreamResolution string `json:"stream_resolution"` // the largest picture for DVDs and CDs
	BlurayResolution string `json:"bluray_resolution"` // the largest for Blu-rays; "" is StreamResolution
	StreamFPS        int    `json:"stream_fps"`
	StreamBitrate    int    `json:"stream_bitrate"` // kbit/s, pictures up to 720 lines
	BlurayBitrate    int    `json:"bluray_bitrate"` // kbit/s, taller pictures
	VideoEncoder     string `json:"video_encoder"`  // auto, gpu (the graphics chip) or cpu; the player goes to the CPU when the chip fails
	EncoderThreads   int    `json:"encoder_threads"`
	StreamKeyint     int    `json:"stream_keyint"`   // frames between keyframes; 0 is one a second
	H264Profile      string `json:"h264_profile"`    // baseline (WebRTC's constrained baseline), main or high
	PlayerSessions   int    `json:"player_sessions"` // how many discs may play at once, each in a session of its own
	AutoplayNext     bool   `json:"autoplay_next"`   // when a DVD ends, the next disc of its season plays by itself
	ActivityDays     int    `json:"activity_days"`   // how long the activity log keeps a line

	// DVDs
	Deinterlace         string `json:"deinterlace"`
	DVDMenuLanguage     string `json:"dvd_menu_language"` // two or three letters; "" lets the disc decide
	DVDAudioLanguage    string `json:"dvd_audio_language"`
	DVDSubtitleLanguage string `json:"dvd_subtitle_language"`

	// Access
	ServerName   string   `json:"server_name"`   // what apps list this server as
	AllowedHosts []string `json:"allowed_hosts"` // public names the server is reached by
	PublicURL    string   `json:"public_url"`    // where others open the library, for the links to share; "" for the address each one uses
	PlayerURL    string   `json:"player_url"`    // the player's address behind a reverse proxy; "" for this server's, port 8081

	// Jellyfin accounts: a name that is not a StreamISO account's may log in with a Jellyfin server's user
	JellyfinURL    string `json:"jellyfin_url"`    // the server, such as http://192.168.0.10:8096; "" for none
	JellyfinLogin  bool   `json:"jellyfin_login"`  // Jellyfin's users may log in
	JellyfinAdmins bool   `json:"jellyfin_admins"` // and Jellyfin's administrators are StreamISO's

	// DLNA: the TVs' own players browse the library as this account sees it (its id); 0 turns DLNA off
	DLNAUser int64 `json:"dlna_user"`

	// The libraries: the folders the catalog scans, each with the kind of disc it holds
	Libraries []Library `json:"libraries"`
}

// Library is folders of one kind of disc, under a name the administrator gives it.
type Library struct {
	ID      string   `json:"id"` // made by the server, kept when the library is renamed: what an account's access names
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`    // LibraryVideo or LibraryMusic
	Folders []string `json:"folders"` // as the catalog sees them: absolute, under the media root
	Icon    string   `json:"icon"`    // one of LibraryIcons, shown in the library's tab; "" for the one its name suggests
}

// The kinds of library: DVD and Blu-ray images (.iso, each told apart by its content), and audio CD images
// (.cue + .bin).
const (
	LibraryVideo = "video"
	LibraryMusic = "music"
)

// LibraryKinds are the kinds the settings screen offers.
var LibraryKinds = []string{LibraryVideo, LibraryMusic}

// LibraryIcons are the icons a library may have (the web pages draw them).
var LibraryIcons = []string{"movie", "tv", "music", "headphones", "mic", "kids", "family", "globe", "school", "camera",
	"disc", "star", "heart", "folder"}

// The most libraries, folders in one, and characters in a library's name.
const (
	MaxLibraries      = 50
	MaxLibraryFolders = 50
	MaxLibraryName    = 60
)

// Copy is the settings with slices of their own, so changing one copy leaves the other as it was.
func (s Settings) Copy() Settings {
	c := s
	c.AllowedHosts = append([]string{}, s.AllowedHosts...)
	c.SourceOrder = s.SourceOrder.Copy()
	c.Libraries = make([]Library, len(s.Libraries))
	for i, l := range s.Libraries {
		l.Folders = append([]string{}, l.Folders...)
		c.Libraries[i] = l
	}
	return c
}

// Folders are the folders of the libraries of one kind, each once.
func (s Settings) Folders(kind string) []string {
	out := []string{}
	for _, l := range s.Libraries {
		if l.Kind != kind {
			continue
		}
		for _, f := range l.Folders {
			if !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	return out
}

// SameFolders tells whether two settings scan the same folders for the same kinds.
func SameFolders(a, b Settings) bool {
	for _, k := range LibraryKinds {
		if !slices.Equal(a.Folders(k), b.Folders(k)) {
			return false
		}
	}
	return true
}

// InFolder tells whether p is root or inside it (both clean, absolute, with forward slashes).
func InFolder(root, p string) bool {
	return p == root || root == "/" || strings.HasPrefix(p, strings.TrimSuffix(root, "/")+"/")
}

// The choices the settings screen offers.
var (
	H264Profiles      = []string{"baseline", "main", "high"}
	VideoEncoders     = []string{"auto", "gpu", "cpu"}
	DeinterlaceModes  = []string{"yadif", "yadif2x", "blend", "bob", "linear", "discard", "mean", "x", "phosphor", "ivtc", "off"}
	tmdbLanguageRE    = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)
	discLanguageRE    = regexp.MustCompile(`^[a-z]{2,3}$`)
	hostNameRE        = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	resolutionLimits  = [2][2]int{{160, 7680}, {120, 4320}}
	settingNumberLims = map[string][2]int{
		"stream_fps": {MinFPS, 60}, "stream_bitrate": {300, 100000}, "bluray_bitrate": {300, 100000},
		"encoder_threads": {1, 64}, "stream_keyint": {0, 600}, "player_sessions": {1, MaxPlayerSessions},
		"activity_days": {1, 3650},
	}
)

// MinRate and MaxRate are the slowest and fastest playback speeds, in percent of the normal one.
const (
	MinRate = 50
	MaxRate = 200
)

// MinFPS is the lowest limit of frames a second; 0 is none.
const MinFPS = 10

// MaxPlayerSessions is the most discs the player plays at once.
const MaxPlayerSessions = 8

// DefaultServerName is the server's name until the settings give it another.
const DefaultServerName = "StreamISO"

// MaxServerName is the longest server name, in characters.
const MaxServerName = 60

func DefaultSettings() Settings {
	return Settings{
		TMDBLanguage:     "en-US",
		StreamResolution: "1024x576",
		StreamBitrate:    4000,
		BlurayBitrate:    8000,
		VideoEncoder:     "auto",
		EncoderThreads:   4,
		PlayerSessions:   2,
		AutoplayNext:     true,
		ActivityDays:     90,
		H264Profile:      "baseline",
		Deinterlace:      "yadif",
		ServerName:       DefaultServerName,
		AllowedHosts:     []string{},
		Libraries:        []Library{},
		SourceOrder:      DefaultSourceOrder(),
		TVDBEpisodeOrder: "aired",
	}
}

// ParseSize reads "1920x1080"; ok is false otherwise.
func ParseSize(s string) (width, height int, ok bool) {
	w, h, found := strings.Cut(strings.ToLower(strings.TrimSpace(s)), "x")
	if !found {
		return 0, 0, false
	}
	width, err1 := strconv.Atoi(w)
	height, err2 := strconv.Atoi(h)
	if err1 != nil || err2 != nil || width <= 0 || height <= 0 {
		return 0, 0, false
	}
	return width, height, true
}

// HostName is a host name as the Host check compares it: lower case, without a port, brackets or a final dot.
func HostName(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.TrimSuffix(strings.Trim(host, "[]"), ".")
}

// SplitHosts reads ALLOWED_HOSTS: names separated by commas or spaces.
func SplitHosts(s string) []string {
	out := []string{}
	for _, h := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		if h = HostName(h); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// Screens are the largest pictures for DVDs and CDs, and for Blu-rays.
func (s Settings) Screens() (disc, bluray [2]int) {
	w, h, _ := ParseSize(s.StreamResolution)
	disc = [2]int{w, h}
	bluray = disc
	if w, h, ok := ParseSize(s.BlurayResolution); ok {
		bluray = [2]int{w, h}
	}
	return disc, bluray
}

// ForPlayer is what the player reads from state/settings.json: the sessions at once, and the rest when it opens a
// disc.
func (s Settings) ForPlayer() map[string]any {
	return map[string]any{
		"fps": s.StreamFPS, "bitrate": s.StreamBitrate, "bluray_bitrate": s.BlurayBitrate,
		"encoder": s.VideoEncoder, "threads": s.EncoderThreads, "keyint": s.StreamKeyint, "profile": s.H264Profile,
		"deinterlace": s.Deinterlace, "menu_language": s.DVDMenuLanguage, "audio_language": s.DVDAudioLanguage,
		"subtitle_language": s.DVDSubtitleLanguage, "sessions": s.PlayerSessions,
		"viewer_tokens": true, // the streams open with a StreamToken: the player's viewer password opens none
	}
}

func badSetting(field, msg string) *ValueError {
	return &ValueError{Code: "bad_setting", Msg: field + ": " + msg, Params: map[string]any{"field": field}}
}

// apiKey tells whether k can be a service's key (or PIN): letters, digits, dashes and underscores; "" for none.
func apiKey(k string) bool { return len(k) <= 200 && apiKeyRE.MatchString(k) }

var apiKeyRE = regexp.MustCompile(`^[A-Za-z0-9_-]*$`)

// Clean tidies the values (spaces, letter case, host names) and checks them. The error names the first field
// that is wrong.
func (s *Settings) Clean() error {
	s.TMDBKey = strings.TrimSpace(s.TMDBKey)
	s.TMDBLanguage = strings.TrimSpace(s.TMDBLanguage)
	if l, r, ok := strings.Cut(s.TMDBLanguage, "-"); ok {
		s.TMDBLanguage = strings.ToLower(l) + "-" + strings.ToUpper(r)
	} else {
		s.TMDBLanguage = strings.ToLower(s.TMDBLanguage)
	}
	s.MBContact = strings.TrimSpace(s.MBContact)
	s.TVDBKey = strings.TrimSpace(s.TVDBKey)
	s.TVDBPIN = strings.TrimSpace(s.TVDBPIN)
	s.FanartKey = strings.TrimSpace(s.FanartKey)
	s.OMDbKey = strings.TrimSpace(s.OMDbKey)
	s.StreamResolution = strings.ToLower(strings.ReplaceAll(s.StreamResolution, " ", ""))
	s.BlurayResolution = strings.ToLower(strings.ReplaceAll(s.BlurayResolution, " ", ""))
	s.H264Profile = strings.ToLower(strings.TrimSpace(s.H264Profile))
	if s.H264Profile == "constrained-baseline" || s.H264Profile == "constrained_baseline" || s.H264Profile == "" {
		s.H264Profile = "baseline"
	}
	s.Deinterlace = strings.ToLower(strings.TrimSpace(s.Deinterlace))
	if s.Deinterlace == "" || s.Deinterlace == "none" || s.Deinterlace == "0" {
		s.Deinterlace = "off"
	}
	for _, l := range []*string{&s.DVDMenuLanguage, &s.DVDAudioLanguage, &s.DVDSubtitleLanguage} {
		*l = strings.ToLower(strings.TrimSpace(*l))
	}
	hosts := []string{}
	for _, h := range s.AllowedHosts {
		for _, h := range SplitHosts(h) {
			if !slices.Contains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
	}
	s.AllowedHosts = hosts
	s.ServerName = strings.Join(strings.Fields(s.ServerName), " ")
	if s.ServerName == "" {
		s.ServerName = DefaultServerName
	}
	s.JellyfinURL = strings.TrimRight(strings.TrimSpace(s.JellyfinURL), "/")
	s.PublicURL = strings.TrimRight(strings.TrimSpace(s.PublicURL), "/")
	s.PlayerURL = strings.TrimRight(strings.TrimSpace(s.PlayerURL), "/")
	if err := s.cleanLibraries(); err != nil {
		return err
	}
	s.TVDBEpisodeOrder = strings.ToLower(strings.TrimSpace(s.TVDBEpisodeOrder))
	if err := s.SourceOrder.clean(); err != nil {
		return err
	}

	switch {
	case len(s.TMDBKey) > 200 || strings.ContainsAny(s.TMDBKey, " \t\r\n"):
		return badSetting("tmdb_key", "not a TMDB key")
	case !tmdbLanguageRE.MatchString(s.TMDBLanguage):
		return badSetting("tmdb_language", "use a language such as en-US or pt-BR")
	case len(s.MBContact) > 200:
		return badSetting("musicbrainz_contact", "too long")
	case !apiKey(s.TVDBKey):
		return badSetting("tvdb_key", "not a TVDB key")
	case !apiKey(s.TVDBPIN):
		return badSetting("tvdb_pin", "not a TVDB PIN")
	case !apiKey(s.FanartKey):
		return badSetting("fanart_key", "not a fanart.tv key")
	case !apiKey(s.OMDbKey):
		return badSetting("omdb_key", "not an OMDb key")
	case !slices.Contains(TVDBEpisodeOrders, s.TVDBEpisodeOrder):
		return badSetting("tvdb_episode_order", "aired or dvd")
	case utf8.RuneCountInString(s.ServerName) > MaxServerName:
		return badSetting("server_name", "too long")
	case s.DLNAUser < 0:
		return badSetting("dlna_user", "not an account")
	}
	for _, r := range []struct {
		field, value string
		empty        bool
	}{{"stream_resolution", s.StreamResolution, false}, {"bluray_resolution", s.BlurayResolution, true}} {
		if r.value == "" && r.empty {
			continue
		}
		w, h, ok := ParseSize(r.value)
		if !ok || w < resolutionLimits[0][0] || w > resolutionLimits[0][1] || h < resolutionLimits[1][0] ||
			h > resolutionLimits[1][1] || w%2 != 0 || h%2 != 0 {
			return badSetting(r.field, "use an even width and height such as 1280x720")
		}
	}
	for _, n := range []struct {
		field string
		v     int
	}{{"stream_fps", s.StreamFPS}, {"stream_bitrate", s.StreamBitrate}, {"bluray_bitrate", s.BlurayBitrate},
		{"encoder_threads", s.EncoderThreads}, {"stream_keyint", s.StreamKeyint}, {"player_sessions", s.PlayerSessions},
		{"activity_days", s.ActivityDays}} {
		if n.field == "stream_fps" && n.v == 0 {
			continue // no limit: the disc's own
		}
		if field, v, lim := n.field, n.v, settingNumberLims[n.field]; v < lim[0] || v > lim[1] {
			return &ValueError{Code: "out_of_range", Msg: fmt.Sprintf("%s: use a value between %d and %d", field, lim[0], lim[1]),
				Params: map[string]any{"field": field, "min": lim[0], "max": lim[1]}}
		}
	}
	switch {
	case !slices.Contains(H264Profiles, s.H264Profile):
		return badSetting("h264_profile", "use baseline, main or high")
	case !slices.Contains(VideoEncoders, s.VideoEncoder):
		return badSetting("video_encoder", "use auto, gpu or cpu")
	case !slices.Contains(DeinterlaceModes, s.Deinterlace):
		return badSetting("deinterlace", "unknown mode")
	}
	for _, l := range [][2]string{{"dvd_menu_language", s.DVDMenuLanguage},
		{"dvd_audio_language", s.DVDAudioLanguage}, {"dvd_subtitle_language", s.DVDSubtitleLanguage}} {
		if field, l := l[0], l[1]; l != "" && !discLanguageRE.MatchString(l) {
			return badSetting(field, "use a two-letter code such as pt")
		}
	}
	for _, h := range s.AllowedHosts {
		if len(h) > 253 || !hostNameRE.MatchString(h) {
			return &ValueError{Code: "bad_host", Msg: "Not a host name: " + h, Params: map[string]any{"host": h}}
		}
	}
	if s.PublicURL != "" {
		// the pages are at the root of their address: one with a path would make links that open nothing
		if u, err := url.Parse(s.PublicURL); err != nil || !webAddress(s.PublicURL) || u.Path != "" {
			return badSetting("public_url", "use an address such as https://streamiso.example.com")
		}
	}
	if s.PlayerURL != "" && !webAddress(s.PlayerURL) {
		return badSetting("player_url", "use an address such as https://player.example.com")
	}
	if s.JellyfinURL != "" {
		u, err := url.Parse(s.JellyfinURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
			u.RawQuery != "" || u.Fragment != "" || len(s.JellyfinURL) > 500 {
			return badSetting("jellyfin_url", "use an address such as http://192.168.0.10:8096")
		}
	} else if s.JellyfinLogin {
		return badSetting("jellyfin_login", "Jellyfin login needs the Jellyfin server's address")
	}
	return nil
}

// Hosts are the public names the server is reached by: the ones listed, and the one of the address to share.
func (s *Settings) Hosts() []string {
	u, err := url.Parse(s.PublicURL)
	if err != nil || u.Host == "" {
		return s.AllowedHosts
	}
	name := HostName(u.Host)
	if slices.Contains(s.AllowedHosts, name) {
		return s.AllowedHosts
	}
	return append(slices.Clone(s.AllowedHosts), name)
}

// webAddress is an http:// or https:// address with a host and no name, password, query or fragment.
func webAddress(a string) bool {
	u, err := url.Parse(a)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil &&
		u.RawQuery == "" && u.Fragment == "" && len(a) <= 500
}

var libraryID = regexp.MustCompile(`^[0-9a-f]{8}$`)

// newLibraryID is a new library's id: 8 random hexadecimal digits.
func newLibraryID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func badLibrary(code, msg, name string) *ValueError {
	return &ValueError{Code: code, Msg: "libraries: " + msg, Params: map[string]any{"field": "libraries", "library": name}}
}

// cleanLibraries tidies the libraries (spaces in names, folder paths, a folder named twice) and checks them.
func (s *Settings) cleanLibraries() error {
	if s.Libraries == nil {
		s.Libraries = []Library{}
	}
	if len(s.Libraries) > MaxLibraries {
		return badLibrary("bad_library", "too many libraries", "")
	}
	names := map[string]bool{}
	ids := map[string]bool{}
	for i := range s.Libraries {
		l := &s.Libraries[i]
		if !libraryID.MatchString(l.ID) || ids[l.ID] {
			l.ID = newLibraryID()
		}
		ids[l.ID] = true
		l.Name = strings.Join(strings.Fields(l.Name), " ")
		l.Kind = strings.ToLower(strings.TrimSpace(l.Kind))
		l.Icon = strings.ToLower(strings.TrimSpace(l.Icon))
		folders := []string{}
		for _, f := range l.Folders {
			if f = strings.TrimSpace(strings.ReplaceAll(f, "\\", "/")); f == "" {
				continue
			}
			if !strings.HasPrefix(f, "/") {
				return badLibrary("bad_library_folder", "not an absolute folder: "+f, l.Name)
			}
			if f = path.Clean(f); !slices.Contains(folders, f) {
				folders = append(folders, f)
			}
		}
		l.Folders = folders
		switch key := strings.ToLower(l.Name); {
		case l.Name == "":
			return badLibrary("library_name", "a library needs a name", "")
		case utf8.RuneCountInString(l.Name) > MaxLibraryName:
			return badLibrary("library_name", "the name is too long", l.Name)
		case names[key]:
			return badLibrary("library_twice", "two libraries are named "+l.Name, l.Name)
		case !slices.Contains(LibraryKinds, l.Kind):
			return badLibrary("bad_library", "use the kind video or music", l.Name)
		case len(l.Folders) == 0:
			return badLibrary("library_no_folder", l.Name+" has no folder", l.Name)
		case len(l.Folders) > MaxLibraryFolders:
			return badLibrary("bad_library", "too many folders", l.Name)
		case l.Icon != "" && !slices.Contains(LibraryIcons, l.Icon):
			return badLibrary("bad_library", "no such icon: "+l.Icon, l.Name)
		default:
			names[key] = true
		}
	}
	return nil
}
