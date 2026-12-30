package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParseSize(t *testing.T) {
	for in, want := range map[string][3]int{
		"1920x1080": {1920, 1080, 1}, " 1024X576 ": {1024, 576, 1},
		"": {0, 0, 0}, "1920": {0, 0, 0}, "x1080": {0, 0, 0}, "0x576": {0, 0, 0}, "1920x1080@30": {0, 0, 0},
	} {
		w, h, ok := ParseSize(in)
		okInt := 0
		if ok {
			okInt = 1
		}
		if [3]int{w, h, okInt} != want {
			t.Errorf("ParseSize(%q) = %d, %d, %v; want %v", in, w, h, ok, want)
		}
	}
}

func TestSettingsClean(t *testing.T) {
	s := DefaultSettings()
	if err := s.Clean(); err != nil {
		t.Fatalf("the defaults: %v", err)
	}

	s.TMDBLanguage, s.H264Profile, s.Deinterlace = " PT-br ", "constrained-baseline", ""
	s.DVDAudioLanguage = " PT "
	s.ServerName = "  Living \t room "
	s.AllowedHosts = []string{"Movies.Example.com:443, tv.example.com.", "movies.example.com"}
	if err := s.Clean(); err != nil {
		t.Fatal(err)
	}
	if s.TMDBLanguage != "pt-BR" || s.H264Profile != "baseline" || s.Deinterlace != "off" || s.DVDAudioLanguage != "pt" ||
		s.ServerName != "Living room" {
		t.Errorf("not tidied: %+v", s)
	}
	if s.ServerName = " "; s.Clean() != nil || s.ServerName != DefaultServerName {
		t.Errorf("an empty name: %q", s.ServerName)
	}
	if !slices.Equal(s.AllowedHosts, []string{"movies.example.com", "tv.example.com"}) {
		t.Errorf("hosts: %q", s.AllowedHosts)
	}

	for field, change := range map[string]func(*Settings){
		"tmdb_language":      func(s *Settings) { s.TMDBLanguage = "portuguese" },
		"stream_resolution":  func(s *Settings) { s.StreamResolution = "1280" },
		"bluray_resolution":  func(s *Settings) { s.BlurayResolution = "1921x1080" },
		"stream_fps":         func(s *Settings) { s.StreamFPS = 5 },
		"stream_bitrate":     func(s *Settings) { s.StreamBitrate = 100 },
		"h264_profile":       func(s *Settings) { s.H264Profile = "extended" },
		"video_encoder":      func(s *Settings) { s.VideoEncoder = "magic" },
		"deinterlace":        func(s *Settings) { s.Deinterlace = "magic" },
		"dvd_menu_language":  func(s *Settings) { s.DVDMenuLanguage = "pt-BR" },
		"tmdb_key":           func(s *Settings) { s.TMDBKey = "a b" },
		"tvdb_key":           func(s *Settings) { s.TVDBKey = "a/b" },
		"tvdb_pin":           func(s *Settings) { s.TVDBPIN = "12 34" },
		"fanart_key":         func(s *Settings) { s.FanartKey = "k?x=1" },
		"omdb_key":           func(s *Settings) { s.OMDbKey = "k&x" },
		"tvdb_episode_order": func(s *Settings) { s.TVDBEpisodeOrder = "absolute" },
		"source_order":       func(s *Settings) { s.SourceOrder.Logos = []string{"tvdb"} },
		"server_name":        func(s *Settings) { s.ServerName = strings.Repeat("é", MaxServerName+1) },
	} {
		s := DefaultSettings()
		change(&s)
		var ve *ValueError
		if err := s.Clean(); !errors.As(err, &ve) || ve.Params["field"] != field {
			t.Errorf("%s: got %v", field, err)
		}
	}

	for _, fps := range []int{0, MinFPS, 60} { // 0: the disc's own
		if s = DefaultSettings(); s.StreamFPS != 0 {
			t.Errorf("frames a second limited at first: %d", s.StreamFPS)
		}
		if s.StreamFPS = fps; s.Clean() != nil {
			t.Errorf("%d frames a second refused", fps)
		}
	}

	s = DefaultSettings()
	s.AllowedHosts = []string{"bad_name.com"}
	var ve *ValueError
	if err := s.Clean(); !errors.As(err, &ve) || ve.Code != "bad_host" {
		t.Errorf("a bad host: %v", err)
	}
}

func TestScreens(t *testing.T) {
	s := DefaultSettings()
	disc, bd := s.Screens()
	if disc != [2]int{1024, 576} || bd != disc {
		t.Errorf("one size: %v %v", disc, bd)
	}
	s.BlurayResolution = "1920x1080"
	if _, bd = s.Screens(); bd != [2]int{1920, 1080} {
		t.Errorf("Blu-ray: %v", bd)
	}
}

func TestJellyfinSettings(t *testing.T) {
	s := DefaultSettings()
	s.JellyfinURL, s.JellyfinLogin = " http://192.168.0.10:8096/ ", true
	if err := s.Clean(); err != nil || s.JellyfinURL != "http://192.168.0.10:8096" {
		t.Errorf("a good address: %v, %q", err, s.JellyfinURL)
	}
	for _, bad := range []string{"192.168.0.10:8096", "ftp://nas", "http://", "http://user:pw@nas:8096", "http://nas/?a=1"} {
		s := DefaultSettings()
		s.JellyfinURL = bad
		var ve *ValueError
		if err := s.Clean(); !errors.As(err, &ve) || ve.Params["field"] != "jellyfin_url" {
			t.Errorf("%q: %v", bad, err)
		}
	}
	s = DefaultSettings()
	s.JellyfinLogin = true
	var ve *ValueError
	if err := s.Clean(); !errors.As(err, &ve) || ve.Params["field"] != "jellyfin_login" {
		t.Errorf("Jellyfin login without an address: %v", err)
	}
}

func TestPublicAddress(t *testing.T) {
	for address, ok := range map[string]bool{
		"": true, "https://movies.example.com": true, "http://100.64.0.1:8080/": true, "https://nas.tail.ts.net:8443": true,
		"movies.example.com": false, "ftp://movies.example.com": false, "https://movies.example.com/streamiso": false,
		"https://ana:secret@movies.example.com": false, "https://movies.example.com?x=1": false, "javascript:alert(1)": false,
	} {
		s := DefaultSettings()
		s.PublicURL = address
		if err := s.Clean(); (err == nil) != ok {
			t.Errorf("%q: %v", address, err)
		}
	}
	s := DefaultSettings()
	s.AllowedHosts, s.PublicURL = []string{"tv.example.com"}, "https://Movies.example.com:8443"
	if got := s.Hosts(); !slices.Equal(got, []string{"tv.example.com", "movies.example.com"}) || len(s.AllowedHosts) != 1 {
		t.Errorf("hosts: %q, listed: %q", got, s.AllowedHosts)
	}
}
