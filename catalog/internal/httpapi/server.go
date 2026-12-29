// Package httpapi is the catalog's HTTP side: the web page and the JSON API (see docs/API.md). Each
// handler reads the request, calls a use case in app and writes its answer.
package httpapi

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"streamiso/internal/app"
	"streamiso/internal/compat"
	"streamiso/internal/config"
	"streamiso/internal/domain"
	"streamiso/internal/logbook"
)

type Server struct {
	cfg       config.Config
	catalog   *app.Catalog
	library   *app.Library
	metadata  *app.Metadata
	sessions  *app.PlayerSessions
	accounts  *app.Accounts
	settings  *app.Settings
	tasks     *app.Scheduler
	activity  *app.ActivityLog
	logbook   *logbook.Book
	started   time.Time
	avatars   *app.Avatars
	playlists *app.Playlists
	backups   *backups
	playerLog func() ([]logbook.Line, error)
	music     *app.Music
	// what the player encodes with (settings.go)
	playerEncoder func() (gpu, inUse string)
	// DLNA (dlna.go)
	dlnaPlayer *app.DLNAPlayer
}

func New(cfg config.Config, catalog *app.Catalog, library *app.Library, metadata *app.Metadata,
	sessions *app.PlayerSessions, accounts *app.Accounts, settings *app.Settings) *Server {
	for ext, typ := range map[string]string{
		".ico": "image/vnd.microsoft.icon", ".webmanifest": "application/manifest+json",
		".svg": "image/svg+xml", ".webp": "image/webp", ".js": "text/javascript; charset=utf-8",
	} {
		_ = mime.AddExtensionType(ext, typ)
	}
	return &Server{cfg: cfg, catalog: catalog, library: library, metadata: metadata, sessions: sessions,
		accounts: accounts, settings: settings}
}

// ---------------------------------------------------------------------------------- responses

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(compat.MarshalJSON(v, ""), '\n'))
}

// writeBigJSON is writeJSON for an answer worth compressing, the library's: a tenth of the size on a TV's Wi-Fi.
func writeBigJSON(w http.ResponseWriter, r *http.Request, v any) {
	w.Header().Set("Vary", "Accept-Encoding")
	if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		writeJSON(w, 200, v)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Encoding", "gzip")
	w.WriteHeader(200)
	z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	_, _ = z.Write(append(compat.MarshalJSON(v, ""), '\n'))
	_ = z.Close()
}

// jsonError answers {"error": msg, "code": code}: the message in English, and the code the pages translate
// (the list is in docs/API.md).
func jsonError(w http.ResponseWriter, status int, code, msg string) {
	jsonErrorParams(w, status, code, msg, nil)
}

// jsonErrorParams also gives the values the translation needs, as "params".
func jsonErrorParams(w http.ResponseWriter, status int, code, msg string, params map[string]any) {
	body := map[string]any{"error": msg, "code": code}
	if len(params) > 0 {
		body["params"] = params
	}
	writeJSON(w, status, body)
}

// answerError writes a use case's failure, or fails the request (500) for anything else.
func answerError(w http.ResponseWriter, err error) {
	var f *app.Failure
	if errors.As(err, &f) {
		jsonErrorParams(w, f.Status, f.Code, f.Msg, f.Params)
		return
	}
	panic(err)
}

var httpErrorText = map[int][2]string{
	404: {"Not Found", "The requested URL was not found on the server. If you entered the URL manually please check your spelling and try again."},
	405: {"Method Not Allowed", "The method is not allowed for the requested URL."},
	413: {"Request Entity Too Large", "The data value transmitted exceeds the capacity limit."},
	500: {"Internal Server Error", "The server encountered an internal error and was unable to complete your request. Either the server is overloaded or there is an error in the application."},
}

// htmlError is the error page for a status that is not the API's own (a missing page, a body too large).
func htmlError(w http.ResponseWriter, status int) {
	t := httpErrorText[status]
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<!doctype html>\n<html lang=en>\n<title>%d %s</title>\n<h1>%s</h1>\n<p>%s</p>\n", status, t[0], t[0], t[1])
}

// immutableAge (a year) is the cache time of files whose name changes with their content; they are sent as
// "immutable", so a browser never asks for them again.
const immutableAge = 365 * 24 * 3600

// serveFile sends a file: maxAge < 0 means "no-cache", and ctype "" guesses the type from its name.
func serveFile(w http.ResponseWriter, r *http.Request, p string, maxAge int, ctype string) {
	f, err := os.Open(p)
	if err != nil {
		htmlError(w, 404)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		htmlError(w, 404)
		return
	}
	if ctype == "" {
		ctype = mime.TypeByExtension(strings.ToLower(filepath.Ext(p)))
		if ctype == "" {
			ctype = "application/octet-stream"
		}
		if (strings.HasPrefix(ctype, "text/") || strings.HasSuffix(ctype, "+xml")) && !strings.Contains(ctype, "charset") {
			ctype += "; charset=utf-8"
		}
	}
	w.Header().Set("Content-Type", ctype)
	if maxAge >= immutableAge {
		w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d, immutable", maxAge))
		w.Header().Set("Expires", time.Now().Add(time.Duration(maxAge)*time.Second).UTC().Format(http.TimeFormat))
	} else if maxAge >= 0 {
		w.Header().Set("Cache-Control", fmt.Sprintf("public, max-age=%d", maxAge))
		w.Header().Set("Expires", time.Now().Add(time.Duration(maxAge)*time.Second).UTC().Format(http.TimeFormat))
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
}

// ---------------------------------------------------------------------------------- requests

const maxContentLength = domain.MaxCoverBytes + 256*1024

var errTooLarge = errors.New("too large")

// getJSON is the JSON body, or nil unless the request says it is JSON and it is.
func getJSON(r *http.Request) (any, error) {
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if !(ct == "application/json" || (strings.HasPrefix(ct, "application/") && strings.HasSuffix(ct, "+json"))) {
		return nil, nil
	}
	if r.ContentLength > maxContentLength {
		return nil, errTooLarge
	}
	data, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, maxContentLength))
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, errTooLarge
		}
		return nil, nil
	}
	v, err := compat.DecodeJSON(data)
	if err != nil {
		return nil, nil
	}
	return v, nil
}

// jsonBody reads the JSON body as an object (nil when it is not one). false means the response
// (413) was already sent.
func jsonBody(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	defer bodyWithin(w, time.Minute)()
	v, err := getJSON(r)
	if err == errTooLarge {
		htmlError(w, 413)
		return nil, false
	}
	m, _ := v.(map[string]any)
	return m, true
}

// bodyWithin gives the client that long to send the request's body: one that sends it drop by drop holds a
// connection for good. The func it gives takes the limit back, once the body was read.
func bodyWithin(w http.ResponseWriter, limit time.Duration) func() {
	c := http.NewResponseController(w)
	if c.SetReadDeadline(time.Now().Add(limit)) != nil {
		return func() {} // not a connection (a test's recorder)
	}
	return func() { _ = c.SetReadDeadline(time.Time{}) }
}

// disc is the disc the path names, if the user may see it; nil means the 404 was already sent.
func (s *Server) disc(w http.ResponseWriter, r *http.Request) *domain.Disc {
	d := s.catalog.Disc(r.PathValue("id"))
	if u := userOf(r); d != nil && u != nil && !s.library.Visible(u, d) {
		d = nil
	}
	if d == nil {
		htmlError(w, 404)
	}
	return d
}

// ---------------------------------------------------------------------------------- routing

func (s *Server) staticFile(name string) string {
	return filepath.Join(s.cfg.StaticDir, filepath.FromSlash(name))
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	page := func(name string, maxAge int, ctype string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { serveFile(w, r, s.staticFile(name), maxAge, ctype) }
	}
	mux.HandleFunc("GET /{$}", s.page("index.html"))
	// the library's pages, each at its own address (web/src/library/Library.tsx reads it)
	for _, p := range []string{"/all", "/favorites", "/library/{name}", "/disc/{id}", "/genre/{tag}", "/person/{id}", "/artist/{name}", "/decade/{decade}", "/collections", "/collection/{key}",
		"/playlists", "/playlist/{id}"} {
		mux.HandleFunc("GET "+p, s.page("index.html"))
	}
	mux.HandleFunc("GET /account", s.page("account.html"))
	mux.HandleFunc("GET /login", s.accountPage(false))
	mux.HandleFunc("GET /setup", s.accountPage(true))
	mux.HandleFunc("GET /invite/{token}", s.invitePage)
	mux.HandleFunc("GET /favicon.ico", page("icons/favicon.ico", 86400, ""))
	mux.HandleFunc("GET /manifest.webmanifest", page("manifest.webmanifest", -1, "application/manifest+json"))
	mux.HandleFunc("GET /player", s.page("player.html"))
	mux.HandleFunc("GET /static/{path...}", func(w http.ResponseWriter, r *http.Request) {
		p := path.Clean("/" + r.PathValue("path"))
		maxAge := -1
		if strings.HasPrefix(p, "/assets/") {
			maxAge = immutableAge // Vite names these files after their content: a new build has new names
		}
		serveFile(w, r, s.staticFile(strings.TrimPrefix(p, "/")), maxAge, "")
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "version": config.Version})
	})
	// the accounts (auth.go)
	mux.HandleFunc("GET /api/setup", s.handleSetupInfo)
	mux.HandleFunc("POST /api/setup", s.handleSetup)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/token", s.handleToken)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("GET /api/invite/{token}", s.handleInviteInfo)
	mux.HandleFunc("POST /api/invite/{token}", s.handleInviteAccept)
	mux.HandleFunc("POST /api/quickconnect", s.handleQuickConnect)
	mux.HandleFunc("GET /api/quickconnect/{secret}", s.handleQuickConnectPoll)
	mux.HandleFunc("POST /api/quickconnect/authorize", s.need(anyone, s.handleQuickConnectAuthorize))
	mux.HandleFunc("POST /api/quickconnect/device", s.need(anyone, s.handleQuickConnectDevice))
	mux.HandleFunc("GET /api/me", s.need(anyone, s.handleMe))
	mux.HandleFunc("PUT /api/me", s.need(anyone, s.handleMePut))
	mux.HandleFunc("POST /api/me/password", s.need(anyone, s.handleMePassword))
	mux.HandleFunc("PUT /api/me/avatar", s.need(anyone, s.handleMyAvatar))
	mux.HandleFunc("GET /api/avatars", s.need(anyone, s.handleAvatars))
	mux.HandleFunc("GET /api/avatars/{id}/image", s.needMedia(s.handleAvatarImage))
	mux.HandleFunc("GET /api/me/devices", s.need(anyone, s.handleMyDevices))
	mux.HandleFunc("DELETE /api/me/devices/{did}", s.need(anyone, s.handleDeviceDelete))
	mux.HandleFunc("PUT /api/me/devices/{did}", s.need(anyone, s.handleDeviceQuality))
	mux.HandleFunc("GET /api/devices", s.need(administrator, s.handleDevices))
	mux.HandleFunc("DELETE /api/devices/{did}", s.need(administrator, s.handleDeviceDelete))
	mux.HandleFunc("PUT /api/devices/{did}", s.need(administrator, s.handleDeviceQuality))
	mux.HandleFunc("GET /api/keys", s.need(administrator, s.handleKeys))
	mux.HandleFunc("POST /api/keys", s.need(administrator, s.handleKeyCreate))
	mux.HandleFunc("DELETE /api/keys/{did}", s.need(administrator, s.handleKeyDelete))
	mux.HandleFunc("GET /api/users", s.need(administrator, s.handleUsers))
	mux.HandleFunc("POST /api/users", s.need(administrator, s.handleUserCreate))
	mux.HandleFunc("PUT /api/users/{uid}", s.need(administrator, s.handleUserUpdate))
	mux.HandleFunc("DELETE /api/users/{uid}", s.need(administrator, s.handleUserDelete))
	mux.HandleFunc("GET /api/invites", s.need(administrator, s.handleInvites))
	mux.HandleFunc("POST /api/invites", s.need(administrator, s.handleInviteCreate))
	mux.HandleFunc("DELETE /api/invites/{iid}", s.need(administrator, s.handleInviteDelete))
	mux.HandleFunc("GET /api/settings", s.need(administrator, s.handleSettings))
	mux.HandleFunc("PUT /api/settings", s.need(administrator, s.handleSettingsUpdate))
	mux.HandleFunc("POST /api/settings/jellyfin/test", s.need(administrator, s.handleJellyfinTest))
	mux.HandleFunc("GET /api/folders", s.need(administrator, s.handleFolders))
	mux.HandleFunc("GET /api/dashboard", s.need(administrator, s.handleDashboard))
	mux.HandleFunc("GET /api/activity", s.need(administrator, s.handleActivity))
	mux.HandleFunc("GET /api/logs", s.need(administrator, s.handleLogs))
	mux.HandleFunc("GET /api/stats", s.need(administrator, s.handleStats))
	mux.HandleFunc("GET /api/backups", s.need(administrator, s.handleBackups))
	mux.HandleFunc("GET /api/backups/{name}", s.need(administrator, s.handleBackupFile))
	mux.HandleFunc("DELETE /api/backups/{name}", s.need(administrator, s.handleBackupDelete))
	mux.HandleFunc("POST /api/backups/{name}/restore", s.need(administrator, s.handleBackupRestore))
	mux.HandleFunc("POST /api/backups/restore", s.need(administrator, s.handleBackupUpload))
	mux.HandleFunc("GET /api/tasks", s.need(administrator, s.handleTasks))
	mux.HandleFunc("POST /api/tasks/{task}/run", s.need(administrator, s.handleTaskRun))
	mux.HandleFunc("POST /api/tasks/{task}/cancel", s.need(administrator, s.handleTaskCancel))
	mux.HandleFunc("PUT /api/tasks/{task}/triggers", s.need(administrator, s.handleTaskTriggers))
	mux.HandleFunc("DELETE /api/tasks/{task}/triggers", s.need(administrator, s.handleTaskTriggers))

	mux.HandleFunc("GET /api/discs", s.need(anyone, s.handleDiscs))
	mux.HandleFunc("GET /api/cover/{id}", s.needMedia(s.handleCover))
	mux.HandleFunc("GET /api/disc/{id}", s.need(anyone, s.handleDisc))
	mux.HandleFunc("GET /api/disc/{id}/art/{name}", s.needMedia(s.handleArt))
	mux.HandleFunc("GET /api/disc/{id}/thumb/{name}", s.needMedia(s.handleThumb))
	mux.HandleFunc("GET /api/thumbs", s.need(anyone, s.handleThumbs))
	mux.HandleFunc("GET /api/person/{id}", s.need(anyone, s.handlePerson))
	mux.HandleFunc("GET /api/person/{id}/photo", s.needMedia(s.handlePersonPhoto))
	mux.HandleFunc("GET /api/artist", s.need(anyone, s.handleArtist))
	mux.HandleFunc("GET /api/artist/{mbid}/photo", s.needMedia(s.handleArtistPhoto))
	mux.HandleFunc("GET /api/disc/{id}/album", s.need(anyone, s.handleAlbum))
	mux.HandleFunc("GET /api/disc/{id}/lyrics/{n}", s.need(anyone, s.handleLyrics))
	mux.HandleFunc("POST /api/mix/play", s.need(anyone, s.handleMix))
	mux.HandleFunc("PUT /api/disc/{id}/meta", s.need(anyone, s.handleMetaPut))
	mux.HandleFunc("POST /api/collection", s.need(editor, s.handleCollectionNew))
	mux.HandleFunc("DELETE /api/collection/{key}", s.need(editor, s.handleCollectionDelete))
	mux.HandleFunc("PUT /api/collection/{key}", s.need(editor, s.handleCollection))
	mux.HandleFunc("PUT /api/disc/{id}/episodes", s.need(editor, s.handleEpisodes))
	mux.HandleFunc("POST /api/disc/{id}/watched", s.need(anyone, s.handleWatched))
	mux.HandleFunc("POST /api/disc/{id}/favorite", s.need(anyone, s.handleFavorite))
	mux.HandleFunc("PUT /api/disc/{id}/langs", s.need(anyone, s.handleLangs))
	mux.HandleFunc("GET /api/disc/{id}/matches", s.need(editor, s.handleMatches))
	mux.HandleFunc("POST /api/disc/{id}/match", s.need(editor, s.handleMatch))
	mux.HandleFunc("POST /api/disc/{id}/resume/clear", s.need(anyone, s.handleResumeClear))
	mux.HandleFunc("GET /api/disc/{id}/posters", s.need(editor, s.handlePosters))
	mux.HandleFunc("POST /api/disc/{id}/poster", s.need(editor, s.handlePosterSet))
	mux.HandleFunc("POST /api/disc/{id}/cover", s.need(editor, s.handleCoverUpload))
	mux.HandleFunc("DELETE /api/disc/{id}/cover", s.need(editor, s.handleCoverDelete))
	// playback: the player sessions (sessions.go); POST /api/play/<disc> picks the session
	mux.HandleFunc("POST /api/play/{id}", s.need(anyone, s.handlePlay))
	mux.HandleFunc("GET /api/playlists", s.need(anyone, s.handlePlaylists))
	mux.HandleFunc("POST /api/playlists", s.need(anyone, s.handlePlaylistCreate))
	mux.HandleFunc("GET /api/playlists/{pid}", s.need(anyone, s.handlePlaylist))
	mux.HandleFunc("PUT /api/playlists/{pid}", s.need(anyone, s.handlePlaylistChange))
	mux.HandleFunc("DELETE /api/playlists/{pid}", s.need(anyone, s.handlePlaylistChange))
	mux.HandleFunc("POST /api/playlists/{pid}/items", s.need(anyone, s.handlePlaylistChange))
	mux.HandleFunc("POST /api/playlists/{pid}/play", s.need(anyone, s.handlePlaylistPlay))
	mux.HandleFunc("GET /api/sessions", s.need(anyone, s.handleSessions))
	mux.HandleFunc("GET /api/sessions/{sid}", s.need(anyone, s.seen(s.handleSession)))
	mux.HandleFunc("POST /api/sessions/{sid}/play/{id}", s.need(anyone, s.handlePlay))
	mux.HandleFunc("POST /api/sessions/{sid}/stop", s.need(anyone, s.handleStop))
	mux.HandleFunc("GET /api/sessions/{sid}/status", s.need(anyone, s.seen(s.handlePlayerStatus)))
	mux.HandleFunc("POST /api/sessions/{sid}/command", s.need(anyone, s.seen(s.handlePlayerCmd)))
	mux.HandleFunc("POST /api/sessions/{sid}/hls", s.need(anyone, s.seen(s.handleStreamHLS)))
	mux.HandleFunc("GET /api/sessions/{sid}/hls/{name}", s.needMedia(s.seen(s.handleHLSFile)))
	// watching together (syncplay.go)
	mux.HandleFunc("GET /api/sessions/{sid}/group", s.need(anyone, s.seen(s.handleGroup)))
	mux.HandleFunc("POST /api/sessions/{sid}/chat", s.need(anyone, s.seen(s.handleChat)))
	mux.HandleFunc("PUT /api/sessions/{sid}/control", s.need(anyone, s.seen(s.handleControl)))
	mux.HandleFunc("PUT /api/sessions/{sid}/together", s.need(anyone, s.seen(s.handleTogether)))
	mux.HandleFunc("POST /api/rescan", s.need(anyone, s.handleRescan))
	// DLNA: the TVs' own players (dlna.go)
	s.handleDLNA(mux)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("ERROR: %s %q: %v", r.Method, r.URL.Path, rec)
				htmlError(w, 500)
			}
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin") // an invitation's address holds its token
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			// no other site shows these pages in a frame, to have its visitors click on them unaware
			w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'; base-uri 'self'; object-src 'none'; form-action 'self'")
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		}
		if !s.checkHost(w, r) || !s.guard(w, r) {
			return
		}
		if r.Method == http.MethodOptions { // CORS preflights
			if allow := allowedMethods(mux, r); allow != "" {
				w.Header().Set("Allow", allow)
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(200)
				return
			}
			htmlError(w, 404)
			return
		}
		if _, pattern := mux.Handler(r); pattern == "" { // the HTML error pages, not Go's plain text
			if allow := allowedMethods(mux, r); allow != "" {
				w.Header().Set("Allow", allow)
				htmlError(w, 405)
				return
			}
			htmlError(w, 404)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// allowedMethods lists the methods a path answers to, for the Allow header.
func allowedMethods(mux *http.ServeMux, r *http.Request) string {
	var out []string
	for _, m := range []string{"GET", "POST", "PUT", "DELETE"} {
		probe := r.Clone(r.Context())
		probe.Method = m
		if _, pattern := mux.Handler(probe); pattern != "" && strings.HasPrefix(pattern, m+" ") {
			out = append(out, m)
			if m == "GET" {
				out = append(out, "HEAD")
			}
		}
	}
	if len(out) == 0 {
		return ""
	}
	sort.Strings(out)
	return strings.Join(append(out, "OPTIONS"), ", ")
}
