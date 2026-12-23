// Package config reads the settings from the environment (set by docker-compose.yml from .env).
package config

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"streamiso/internal/compat"
)

const Version = "0.7.0"

type Config struct {
	DVDDir, CDDir, BlurayDir           string
	DataDir, StateFile                 string
	VLCHost                            string
	VLCPort                            int
	NekoPort, NekoPublicURL            string
	NekoUser, NekoPassword             string
	NekoInternalURL, NekoAdminPass     string
	HLSDir                             string
	PlayerInfoDir                      string   // what the player writes for the catalog (the player-info volume)
	StreamResolution, BlurayResolution string   // the screen for discs, and for Blu-ray ("" keeps one size)
	DVDMenuLanguage                    string   // the player's DVD menu language (DVD_MENU_LANGUAGE), to read the same menus
	APIKey                             string   // lets other apps (the TV apps) call the API from any origin
	AllowedHosts                       []string // public names the server is reached by (ALLOWED_HOSTS), besides IPs and home names
	TMDBKey, TMDBLanguage              string
	TMDBAPI, TMDBImg                   string
	MBURL, CAAURL, MBContact           string
	Port, StaticDir                    string

	// Under DataDir
	CoverDir       string // covers downloaded from TMDB or the Cover Art Archive
	CustomCoverDir string // covers uploaded by the user
	MetaDir        string // what the lookups found
	DBFile         string // the database: the user's edits, where each disc was left
	LibFile        string // the user's edits before the database (imported once, then renamed *.migrated)
	ResumeFile     string // where each disc was left, before the database (the same)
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
	c.StreamResolution = env("STREAM_RESOLUTION", "")
	c.BlurayResolution = env("BLURAY_RESOLUTION", "")
	c.DVDMenuLanguage = strings.ToLower(env("DVD_MENU_LANGUAGE", ""))
	c.APIKey = compat.Strip(env("API_KEY", ""))
	for _, h := range strings.Split(env("ALLOWED_HOSTS", ""), ",") {
		// Each name as the Host check compares it: lower case, without a port or a final dot.
		h = strings.ToLower(strings.TrimSpace(h))
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		if h = strings.TrimSuffix(strings.Trim(h, "[]"), "."); h != "" {
			c.AllowedHosts = append(c.AllowedHosts, h)
		}
	}
	c.TMDBKey = compat.Strip(env("TMDB_API_KEY", ""))
	c.TMDBLanguage = env("TMDB_LANGUAGE", "en-US")
	c.TMDBAPI = strings.TrimRight(env("TMDB_API_URL", "https://api.themoviedb.org/3"), "/")
	c.TMDBImg = strings.TrimRight(env("TMDB_IMAGE_URL", "https://image.tmdb.org/t/p/w500"), "/")
	c.MBURL = strings.TrimRight(env("MUSICBRAINZ_URL", "https://musicbrainz.org/ws/2"), "/")
	c.CAAURL = strings.TrimRight(env("COVERART_URL", "https://coverartarchive.org"), "/")
	c.MBContact = compat.Strip(env("MUSICBRAINZ_CONTACT", ""))
	c.Port = env("PORT", "8080")
	c.StaticDir = env("STATIC_DIR", "static")
	c.CoverDir = filepath.Join(c.DataDir, "covers")
	c.CustomCoverDir = filepath.Join(c.DataDir, "covers_custom")
	c.MetaDir = filepath.Join(c.DataDir, "meta")
	c.DBFile = filepath.Join(c.DataDir, "streamiso.db")
	c.LibFile = filepath.Join(c.DataDir, "library.json")
	c.ResumeFile = filepath.Join(c.DataDir, "resume.json")
	return c, nil
}
