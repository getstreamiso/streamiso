// Package config reads what Docker gives the catalog: its folders and ports, from the environment.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"streamiso/internal/domain"
)

const Version = "0.9.6"

type Config struct {
	MediaRoot         string // the folder Docker mounts the discs at; the libraries are inside it
	DataDir           string
	StateDir          string // the catalog's files for the player: settings.json, and a folder per session
	VLCHost           string
	VLCPort           int    // session 1's rc port; session n's is VLCPort + n - 1
	PlayerPort        string // the port browsers reach the player's stream page at
	PlayerUser        string
	PlayerInternalURL string
	HLSDir            string
	PlayerInfoDir     string // what the player writes for the catalog (the player-info volume)
	TMDBAPI, TMDBImg  string
	MBURL, CAAURL     string
	GitHubAPI         string // where the "check for updates" task asks for the newest release
	AniListAPI        string // the avatars of anime
	TVDBAPI, TVDBArt  string // the avatars of series: TVDB's API and where its pictures are
	FanartAPI         string // fanart.tv: the avatars of series (character art), and the logos and backdrops
	OMDbAPI           string // the IMDb, Rotten Tomatoes and Metacritic ratings
	Port, StaticDir   string
	PublicPort        int  // the port apps reach the catalog by, for discovery
	DiscoveryPort     int  // the UDP port that answers apps looking for servers; 0 for none
	DLNA              bool // SSDP answers DLNA's searches on UDP 1900 (DLNA=off: not)

	// Initial are the settings the first start stores: the defaults, with some fitted to this machine's CPU.
	// From then on the settings screen decides.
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
	var err error
	c.MediaRoot = filepath.ToSlash(cleanPath(env("MEDIA_MOUNT", "/media")))
	c.DataDir = cleanPath(env("DATA_DIR", "/data"))
	c.StateDir = cleanPath(env("STATE_DIR", "/state"))
	c.VLCHost = env("VLC_RC_HOST", "player")
	var port int
	port, err = strconv.Atoi(env("VLC_RC_PORT", "4212"))
	if err != nil {
		return c, fmt.Errorf("VLC_RC_PORT: %v", err)
	}
	c.VLCPort = port
	c.PlayerPort = env("PLAYER_PORT", "8081")
	c.PlayerUser = "tv"
	c.PlayerInternalURL = strings.TrimRight(env("PLAYER_INTERNAL_URL", "http://player:8080"), "/")
	c.HLSDir = env("HLS_DIR", "/hls")
	c.PlayerInfoDir = env("PLAYER_INFO_DIR", "/info")
	c.Initial = initial()
	c.TMDBAPI = strings.TrimRight(env("TMDB_API_URL", "https://api.themoviedb.org/3"), "/")
	c.TMDBImg = strings.TrimRight(env("TMDB_IMAGE_URL", "https://image.tmdb.org/t/p/w500"), "/")
	c.MBURL = strings.TrimRight(env("MUSICBRAINZ_URL", "https://musicbrainz.org/ws/2"), "/")
	c.CAAURL = strings.TrimRight(env("COVERART_URL", "https://coverartarchive.org"), "/")
	c.GitHubAPI = strings.TrimRight(env("GITHUB_API_URL", "https://api.github.com"), "/")
	c.AniListAPI = env("ANILIST_URL", "https://graphql.anilist.co")
	c.TVDBAPI = strings.TrimRight(env("TVDB_URL", "https://api4.thetvdb.com/v4"), "/")
	c.TVDBArt = strings.TrimRight(env("TVDB_ARTWORK_URL", "https://artworks.thetvdb.com"), "/")
	c.FanartAPI = strings.TrimRight(env("FANART_URL", "https://webservice.fanart.tv/v3"), "/")
	c.OMDbAPI = strings.TrimRight(env("OMDB_URL", "https://www.omdbapi.com"), "/")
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
	switch strings.ToLower(strings.TrimSpace(env("DLNA", ""))) {
	case "0", "off", "no", "false":
	default:
		c.DLNA = true
	}
	c.CoverDir = filepath.Join(c.DataDir, "covers")
	c.CustomCoverDir = filepath.Join(c.DataDir, "covers_custom")
	c.MetaDir = filepath.Join(c.DataDir, "meta")
	c.DBFile = filepath.Join(c.DataDir, "streamiso.db")
	return c, nil
}

// initial are the settings of the first start: the defaults, with what costs the CPU the most fitted to it
// (Blu-rays at 1080p, and the encoder's threads).
func initial() domain.Settings {
	s := domain.DefaultSettings()
	switch n := runtime.NumCPU(); {
	case n >= 8:
		s.BlurayResolution = "1920x1080"
	case n >= 4:
		s.BlurayResolution = "1280x720"
	}
	s.EncoderThreads = min(s.EncoderThreads, runtime.NumCPU())
	return s
}

// PlayerPasswords are the passwords the player made for its stream page and its admin calls (see
// src/Settings.cs in streamiso-player, Secrets); both are empty until the player has started once.
func (c Config) PlayerPasswords() (viewer, admin string) {
	s := c.playerSecrets()
	return s.Viewer, s.Admin
}

// PlayerTakesTokens tells whether the player opens its streams with domain.StreamToken (an older one does not).
func (c Config) PlayerTakesTokens() bool {
	s := c.playerSecrets()
	return s.ViewerTokens && s.Admin != ""
}

type playerSecrets struct {
	Viewer, Admin string
	ViewerTokens  bool `json:"viewer_tokens"`
}

func (c Config) playerSecrets() playerSecrets {
	var saved playerSecrets
	data, err := os.ReadFile(filepath.Join(c.PlayerInfoDir, "secrets.json"))
	if err != nil || json.Unmarshal(data, &saved) != nil {
		return playerSecrets{}
	}
	return saved
}
