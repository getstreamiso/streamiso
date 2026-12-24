package domain

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Settings are what the administrator sets on the settings screen. The first time the catalog starts, they
// come from .env; from then on the screen decides (see app.Settings).
type Settings struct {
	// Metadata
	TMDBKey      string `json:"tmdb_key"`      // DVDs and Blu-rays are only looked up with one
	TMDBLanguage string `json:"tmdb_language"` // the language of titles, synopses and genres, such as pt-BR
	MBContact    string `json:"musicbrainz_contact"`

	// Video quality
	StreamResolution string `json:"stream_resolution"` // the largest picture for DVDs and CDs
	BlurayResolution string `json:"bluray_resolution"` // the largest for Blu-rays; "" is StreamResolution
	StreamFPS        int    `json:"stream_fps"`
	StreamBitrate    int    `json:"stream_bitrate"` // kbit/s, pictures up to 720 lines
	BlurayBitrate    int    `json:"bluray_bitrate"` // kbit/s, taller pictures
	EncoderThreads   int    `json:"encoder_threads"`
	StreamKeyint     int    `json:"stream_keyint"` // frames between keyframes; 0 is one a second
	H264Profile      string `json:"h264_profile"`  // baseline (WebRTC's constrained baseline), main or high

	// DVDs
	Deinterlace         string `json:"deinterlace"`
	DVDMenuLanguage     string `json:"dvd_menu_language"` // two or three letters; "" lets the disc decide
	DVDAudioLanguage    string `json:"dvd_audio_language"`
	DVDSubtitleLanguage string `json:"dvd_subtitle_language"`

	// Access
	ServerName   string   `json:"server_name"`   // what apps list this server as
	AllowedHosts []string `json:"allowed_hosts"` // public names the server is reached by

	// Jellyfin accounts: a name that is not a StreamISO account's may log in with a Jellyfin server's user
	JellyfinURL    string `json:"jellyfin_url"`    // the server, such as http://192.168.0.10:8096; "" for none
	JellyfinLogin  bool   `json:"jellyfin_login"`  // Jellyfin's users may log in
	JellyfinAdmins bool   `json:"jellyfin_admins"` // and Jellyfin's administrators are StreamISO's
}

// The choices the settings screen offers.
var (
	H264Profiles      = []string{"baseline", "main", "high"}
	DeinterlaceModes  = []string{"yadif", "yadif2x", "blend", "bob", "linear", "discard", "mean", "x", "phosphor", "ivtc", "off"}
	tmdbLanguageRE    = regexp.MustCompile(`^[a-z]{2}(-[A-Z]{2})?$`)
	discLanguageRE    = regexp.MustCompile(`^[a-z]{2,3}$`)
	hostNameRE        = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	resolutionLimits  = [2][2]int{{160, 7680}, {120, 4320}}
	settingNumberLims = map[string][2]int{
		"stream_fps": {10, 60}, "stream_bitrate": {300, 100000}, "bluray_bitrate": {300, 100000},
		"encoder_threads": {1, 64}, "stream_keyint": {0, 600},
	}
)

// DefaultSettings are the values with nothing in .env.
// DefaultServerName is the server's name until the settings give it another.
const DefaultServerName = "StreamISO"

// MaxServerName is the longest server name, in characters.
const MaxServerName = 60

func DefaultSettings() Settings {
	return Settings{
		TMDBLanguage:     "en-US",
		StreamResolution: "1024x576",
		StreamFPS:        30,
		StreamBitrate:    4000,
		BlurayBitrate:    8000,
		EncoderThreads:   4,
		H264Profile:      "baseline",
		Deinterlace:      "yadif",
		ServerName:       DefaultServerName,
		AllowedHosts:     []string{},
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

// ForPlayer is what the player reads from state/settings.json when it opens a disc.
func (s Settings) ForPlayer() map[string]any {
	return map[string]any{
		"fps": s.StreamFPS, "bitrate": s.StreamBitrate, "bluray_bitrate": s.BlurayBitrate,
		"threads": s.EncoderThreads, "keyint": s.StreamKeyint, "profile": s.H264Profile,
		"deinterlace": s.Deinterlace, "menu_language": s.DVDMenuLanguage, "audio_language": s.DVDAudioLanguage,
		"subtitle_language": s.DVDSubtitleLanguage,
	}
}

func badSetting(field, msg string) *ValueError {
	return &ValueError{Code: "bad_setting", Msg: field + ": " + msg, Params: map[string]any{"field": field}}
}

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

	switch {
	case len(s.TMDBKey) > 200 || strings.ContainsAny(s.TMDBKey, " \t\r\n"):
		return badSetting("tmdb_key", "not a TMDB key")
	case !tmdbLanguageRE.MatchString(s.TMDBLanguage):
		return badSetting("tmdb_language", "use a language such as en-US or pt-BR")
	case len(s.MBContact) > 200:
		return badSetting("musicbrainz_contact", "too long")
	case utf8.RuneCountInString(s.ServerName) > MaxServerName:
		return badSetting("server_name", "too long")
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
		{"encoder_threads", s.EncoderThreads}, {"stream_keyint", s.StreamKeyint}} {
		if field, v, lim := n.field, n.v, settingNumberLims[n.field]; v < lim[0] || v > lim[1] {
			return &ValueError{Code: "out_of_range", Msg: fmt.Sprintf("%s: use a value between %d and %d", field, lim[0], lim[1]),
				Params: map[string]any{"field": field, "min": lim[0], "max": lim[1]}}
		}
	}
	switch {
	case !slices.Contains(H264Profiles, s.H264Profile):
		return badSetting("h264_profile", "use baseline, main or high")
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
