// Package config reads the settings from the environment (set by docker-compose.yml from .env).
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

const Version = "0.7.0"

type Config struct {
	DVDDir, CDDir, BlurayDir       string
	DataDir, StateFile             string
	VLCHost                        string
	VLCPort                        int
	NekoPort, NekoPublicURL        string
	NekoUser, NekoPassword         string
	NekoInternalURL, NekoAdminPass string
	HLSDir                         string
	PlayerInfoDir                  string // what the player writes for the catalog (the player-info volume)
	TMDBAPI, TMDBImg               string
	MBURL, CAAURL                  string
	Port, StaticDir                string
	PublicPort                     int // the port apps reach the catalog by (CATALOG_PORT), for discovery
	DiscoveryPort                  int // the UDP port that answers apps looking for servers; 0 for none

	// Initial are the settings the first start stores, from .env (TMDB_API_KEY, STREAM_RESOLUTION...). From
	// then on the settings screen decides, and these are not read again.
	Initial domain.Settings

	// Under DataDir
	CoverDir       string // covers downloaded from TMDB or the Cover Art Archive
	CustomCoverDir string // covers uploaded by the user
	MetaDir        string // what the lookups found
	DBFile         string // the database: the edits, the accounts, what each user watched and where they stopped
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

// cleanPath has no trailing slash, no "." parts and no doubled slashes.
func cleanPath(p string) string {
	if p == "" {
		return "."
	}
	return filepath.Clean(p)
}

func Load() (Config, error) {
	var c Config
	media := env("MEDIA_DIR", "")
	first := func(vals ...string) string {
		for _, v := range vals {
			if v != "" {
				return v
			}
		}
		return ""
	}
	c.DVDDir = cleanPath(first(os.Getenv("DVD_DIR"), media, "/media/dvds"))
	c.CDDir = cleanPath(first(os.Getenv("CD_DIR"), media, "/media/cds"))
	c.BlurayDir = cleanPath(first(os.Getenv("BLURAY_DIR"), media, "/media/blurays"))
	c.DataDir = cleanPath(env("DATA_DIR", "/data"))
	c.StateFile = cleanPath(env("STATE_FILE", "/state/current"))
	c.VLCHost = env("VLC_RC_HOST", "player")
	port, err := strconv.Atoi(env("VLC_RC_PORT", "4212"))
	if err != nil {
		return c, fmt.Errorf("VLC_RC_PORT: %v", err)
	}
	c.VLCPort = port
	c.NekoPort = env("NEKO_PORT", "8081")
	c.NekoPublicURL = strings.TrimRight(env("NEKO_PUBLIC_URL", ""), "/")
	c.NekoUser = env("NEKO_USER", "tv")
	c.NekoPassword = env("NEKO_PASSWORD", "neko")
	c.NekoInternalURL = strings.TrimRight(env("NEKO_INTERNAL_URL", "http://player:8080"), "/")
	c.NekoAdminPass = env("NEKO_ADMIN_PASSWORD", "")
	c.HLSDir = env("HLS_DIR", "/hls")
	c.PlayerInfoDir = env("PLAYER_INFO_DIR", "/info")
	c.Initial = initial()
	c.TMDBAPI = strings.TrimRight(env("TMDB_API_URL", "https://api.themoviedb.org/3"), "/")
	c.TMDBImg = strings.TrimRight(env("TMDB_IMAGE_URL", "https://image.tmdb.org/t/p/w500"), "/")
	c.MBURL = strings.TrimRight(env("MUSICBRAINZ_URL", "https://musicbrainz.org/ws/2"), "/")
	c.CAAURL = strings.TrimRight(env("COVERART_URL", "https://coverartarchive.org"), "/")
	c.Port = env("PORT", "8080")
	c.StaticDir = env("STATIC_DIR", "static")
	if c.PublicPort, err = strconv.Atoi(env("PUBLIC_PORT", c.Port)); err != nil {
		return c, fmt.Errorf("PUBLIC_PORT: %v", err)
	}
	switch v := strings.ToLower(strings.TrimSpace(env("DISCOVERY_PORT", ""))); v {
	case "0", "off", "no", "false":
	case "":
		c.DiscoveryPort = 7360
	default:
		if c.DiscoveryPort, err = strconv.Atoi(v); err != nil {
			return c, fmt.Errorf("DISCOVERY_PORT: %v", err)
		}
	}
	c.CoverDir = filepath.Join(c.DataDir, "covers")
	c.CustomCoverDir = filepath.Join(c.DataDir, "covers_custom")
	c.MetaDir = filepath.Join(c.DataDir, "meta")
	c.DBFile = filepath.Join(c.DataDir, "streamiso.db")
	return c, nil
}

// initial reads the settings of the settings screen from .env; an empty or missing one keeps its default.
func initial() domain.Settings {
	s := domain.DefaultSettings()
	text := func(key string, to *string) {
		if v := compat.Strip(env(key, "")); v != "" {
			*to = v
		}
	}
	number := func(key string, to *int) {
		if v, err := strconv.Atoi(strings.TrimSpace(env(key, ""))); err == nil {
			*to = v
		}
	}
	text("TMDB_API_KEY", &s.TMDBKey)
	text("TMDB_LANGUAGE", &s.TMDBLanguage)
	text("MUSICBRAINZ_CONTACT", &s.MBContact)
	// With nothing in .env, the CPU decides what costs it the most: Blu-rays at 1080p, and the encoder's threads.
	switch n := runtime.NumCPU(); {
	case n >= 8:
		s.BlurayResolution = "1920x1080"
	case n >= 4:
		s.BlurayResolution = "1280x720"
	}
	s.EncoderThreads = min(s.EncoderThreads, runtime.NumCPU())
	text("STREAM_RESOLUTION", &s.StreamResolution)
	text("BLURAY_RESOLUTION", &s.BlurayResolution)
	number("STREAM_FPS", &s.StreamFPS)
	number("STREAM_BITRATE", &s.StreamBitrate)
	number("BLURAY_BITRATE", &s.BlurayBitrate)
	number("ENCODER_THREADS", &s.EncoderThreads)
	number("STREAM_KEYINT", &s.StreamKeyint)
	text("STREAM_H264_PROFILE", &s.H264Profile)
	text("DVD_DEINTERLACE", &s.Deinterlace)
	text("DVD_MENU_LANGUAGE", &s.DVDMenuLanguage)
	text("DVD_AUDIO_LANGUAGE", &s.DVDAudioLanguage)
	text("DVD_SUBTITLE_LANGUAGE", &s.DVDSubtitleLanguage)
	s.AllowedHosts = domain.SplitHosts(env("ALLOWED_HOSTS", ""))
	return s
}
