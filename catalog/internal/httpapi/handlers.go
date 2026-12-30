package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"streamiso/internal/app"
	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// ---------------------------------------------------------------------------------- library

func (s *Server) handleDiscs(w http.ResponseWriter, r *http.Request) {
	discs, genres, aliases, playing := s.library.Discs(userOf(r))
	set := s.settings.Get()
	folders := set.Folders(domain.LibraryVideo)
	for _, f := range set.Folders(domain.LibraryMusic) {
		if !slices.Contains(folders, f) {
			folders = append(folders, f)
		}
	}
	u := userOf(r)
	libraries := []map[string]string{} // the ones the user sees, each a tab
	for _, l := range set.Libraries {
		if u.Admin || u.AllLibraries || slices.Contains(u.Libraries, l.ID) {
			libraries = append(libraries, map[string]string{"id": l.ID, "name": l.Name, "kind": l.Kind, "icon": l.Icon})
		}
	}
	writeBigJSON(w, r, map[string]any{"discs": discs, "genres": genres, "genre_aliases": aliases, "folders": folders,
		"libraries": libraries, "because": s.library.Because(u, discs),
		"tmdb": s.metadata.TMDB(), "musicbrainz": s.metadata.MusicBrainz(), "playing": playing, "media_token": s.accounts.MediaToken(userOf(r).ID)})
}

// handleDisc is the disc page: the disc as in /api/discs, with a CD's tracks.
func (s *Server) handleDisc(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	writeJSON(w, 200, s.detail(d, r))
}

// detail is the disc page's details, with the languages a DVD opens with when the user chose none for it.
func (s *Server) detail(d *domain.Disc, r *http.Request) map[string]any {
	out := s.library.Detail(d, userOf(r).ID)
	if _, ok := out["langs"]; ok {
		cur := s.settings.Get()
		out["default_langs"] = domain.DiscLangs{Menu: cur.DVDMenuLanguage, Audio: cur.DVDAudioLanguage, Subtitles: cur.DVDSubtitleLanguage}
	}
	return out
}

// handleLangs keeps the audio and subtitle languages the user chose for a DVD.
func (s *Server) handleLangs(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	var langs domain.DiscLangs
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&langs); err != nil {
		jsonError(w, 400, "invalid_json", "Invalid JSON")
		return
	}
	for _, l := range []*string{&langs.Menu, &langs.Audio, &langs.Subtitles} {
		*l = strings.ToLower(strings.TrimSpace(*l))
	}
	if err := s.library.SetLangs(d, userOf(r).ID, langs); err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, langs)
}

// handleArt sends a disc's backdrop or logo.
func (s *Server) handleArt(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	name := r.PathValue("name")
	file := ""
	if slices.Contains(app.ArtNames, name) {
		file = s.library.Art(d, name)
	}
	if file == "" {
		htmlError(w, 404)
		return
	}
	serveFile(w, r, file, 86400, "")
}

// handleThumb serves a chapter's still (see app.Thumbs).
func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	file := ""
	if name := r.PathValue("name"); app.IsThumbName(name) {
		file = s.library.Art(d, name)
	}
	if file == "" {
		htmlError(w, 404)
		return
	}
	serveFile(w, r, file, 86400, "")
}

// handlePerson is a person's page: their details from TMDB, and the discs they are in that the user may see.
func (s *Server) handlePerson(w http.ResponseWriter, r *http.Request) {
	u := userOf(r)
	p, err := s.library.Person(r.PathValue("id"), func(d *domain.Disc) bool { return s.library.Visible(u, d) })
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, p)
}

// handlePersonPhoto serves a person's photo (downloaded from TMDB the first time).
func (s *Server) handlePersonPhoto(w http.ResponseWriter, r *http.Request) {
	file := s.metadata.PersonPhoto(r.PathValue("id"))
	if file == "" {
		htmlError(w, 404)
		return
	}
	serveFile(w, r, file, 7*86400, "")
}

// handleThumbs is the progress of the chapters' stills.
func (s *Server) handleThumbs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.library.ThumbsStatus())
}

func (s *Server) handleCover(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	file, maxAge, kind, placeholder := s.library.Cover(d)
	if file != "" {
		serveFile(w, r, file, maxAge, kind)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.WriteString(w, placeholder)
}

func (s *Server) handleMetaPut(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if payload == nil {
		jsonError(w, 400, "invalid_json", "Invalid JSON")
		return
	}
	u := userOf(r)
	if !u.MayEdit() {
		// someone who may not edit can still mark the disc watched from the editor
		if err := s.library.SetWatched(d, u.ID, compat.Truthy(payload["watched"])); err != nil {
			panic(err)
		}
		s.recordWatched(r, d, compat.Truthy(payload["watched"]))
		writeJSON(w, 200, s.library.View(d, u.ID))
		return
	}
	view, err := s.library.SaveEdits(d, payload, u.ID)
	if err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityEdit, d, "")
	writeJSON(w, 200, view)
}

// handleCollectionNew makes a collection of the discs given, {"name", "discs": [ids]}. Gives {"key"}, its key.
func (s *Server) handleCollectionNew(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	list, _ := payload["discs"].([]any)
	ids := make([]string, 0, len(list))
	for _, id := range list {
		ids = append(ids, compat.Str(id))
	}
	key, discs, err := s.library.CreateCollection(userOf(r), compat.StrOr(payload["name"], ""), ids)
	if err != nil {
		answerError(w, err)
		return
	}
	for _, d := range discs {
		s.record(r, domain.ActivityEdit, d, "")
	}
	writeJSON(w, 200, map[string]any{"key": key})
}

// handleCollectionDelete undoes a collection; its discs stay in the library.
func (s *Server) handleCollectionDelete(w http.ResponseWriter, r *http.Request) {
	changed, err := s.library.DeleteCollection(userOf(r), r.PathValue("key"))
	if err != nil {
		answerError(w, err)
		return
	}
	for _, d := range changed {
		s.record(r, domain.ActivityEdit, d, "")
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// handleCollection names a collection and says its films, {"name", "discs": [ids]}, or with {"reset": true} leaves it
// as TMDB says. Gives {"key"}, the collection's from now on ("" when it is no more).
func (s *Server) handleCollection(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	list, isList := payload["discs"].([]any)
	reset := compat.Truthy(payload["reset"])
	if !isList && !reset {
		jsonError(w, 400, "invalid_json", "Invalid JSON")
		return
	}
	ids := make([]string, 0, len(list))
	for _, id := range list {
		ids = append(ids, compat.Str(id))
	}
	key, changed, err := s.library.EditCollection(userOf(r), r.PathValue("key"), compat.StrOr(payload["name"], ""), ids, reset)
	if err != nil {
		answerError(w, err)
		return
	}
	for _, d := range changed {
		s.record(r, domain.ActivityEdit, d, "")
	}
	writeJSON(w, 200, map[string]any{"key": key})
}

// handleEpisodes numbers a series disc's titles by hand, and answers the disc page's details.
func (s *Server) handleEpisodes(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if err := s.library.SetEpisodes(d, payload); err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityEpisodes, d, "")
	writeJSON(w, 200, s.detail(d, r))
}

func (s *Server) handleWatched(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	watched := payload != nil && compat.Truthy(payload["watched"])
	if err := s.library.SetWatched(d, userOf(r).ID, watched); err != nil {
		panic(err)
	}
	s.recordWatched(r, d, watched)
	writeJSON(w, 200, map[string]any{"watched": watched})
}

func (s *Server) handleFavorite(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	favorite := payload != nil && compat.Truthy(payload["favorite"])
	if err := s.library.SetFavorite(d, userOf(r).ID, favorite); err != nil {
		panic(err)
	}
	writeJSON(w, 200, map[string]any{"favorite": favorite})
}

func (s *Server) handleResumeClear(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	s.library.ForgetResume(d, userOf(r).ID)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleCoverUpload(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	defer bodyWithin(w, 2*time.Minute)()
	r.Body = http.MaxBytesReader(w, r.Body, maxContentLength)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			htmlError(w, 413)
			return
		}
	}
	if r.MultipartForm != nil { // the server removes only what its own request holds, and this is a copy (need)
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	f, _, err := r.FormFile("cover")
	if err != nil {
		jsonError(w, 400, "missing_cover", "Missing cover file")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, domain.MaxCoverBytes+1))
	if err != nil {
		panic(err)
	}
	if err := s.library.SaveCover(d, data); err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityCover, d, "upload")
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleCoverDelete(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	s.library.DeleteCover(d)
	s.record(r, domain.ActivityCover, d, "removed")
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleRescan(w http.ResponseWriter, r *http.Request) {
	// at most one every few seconds: a scan reads every folder, and anyone may ask for it
	writeJSON(w, 200, map[string]any{"count": s.catalog.Rescan(5 * time.Second).Len()})
}

// ---------------------------------------------------------------------------------- lookups

var thumbRE = regexp.MustCompile(`/w\d+$`)

// thumbURL is where TMDB's small images are: TMDB_IMAGE_URL's "w500" becomes "w185".
func (s *Server) thumbURL() string { return thumbRE.ReplaceAllString(s.cfg.TMDBImg, "/w185") }

// handleMatches lists what "Search as" finds, for the user to pick one (GET ?query=).
func (s *Server) handleMatches(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	out, err := s.metadata.Matches(d, compat.Slice(compat.Strip(r.URL.Query().Get("query")), 200))
	if err != nil {
		answerError(w, err)
		return
	}
	out["thumb_url"] = s.thumbURL()
	writeJSON(w, 200, out)
}

// handleMatch makes the match the user picked the disc's details, in place of the edited ones; with "cover"
// (unless false) its poster also replaces the cover.
func (s *Server) handleMatch(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	cover := payload == nil || payload["cover"] != false
	got, err := s.metadata.Match(d, payload, cover)
	if err != nil {
		answerError(w, err)
		return
	}
	if cover && got {
		s.library.DeleteCover(d) // an uploaded cover would hide the new one
	}
	if err := s.library.ForgetDetails(d, payload); err != nil {
		panic(err)
	}
	s.record(r, domain.ActivityMatch, d, "")
	writeJSON(w, 200, map[string]any{"cover": got, "disc": s.library.View(d, userOf(r).ID)})
}

func (s *Server) handlePosters(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	if err := s.metadata.CheckPosters(d); err != nil {
		answerError(w, err)
		return
	}
	thumbURL := s.thumbURL()
	q := r.URL.Query()
	kind, tmdbID := q.Get("tmdb_kind"), q.Get("tmdb_id")
	if kind != "" || tmdbID != "" { // only the posters of one title: ?tmdb_kind=movie&tmdb_id=597
		if (kind != "tv" && kind != "movie") || !compat.IsAllDigits(tmdbID) {
			jsonError(w, 400, "invalid_title", "Invalid title")
			return
		}
		id, _ := strconv.ParseInt(tmdbID, 10, 64)
		posters, err := s.metadata.TitlePosters(d, kind, id)
		if err != nil {
			answerError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"posters": posters, "thumb_url": thumbURL})
		return
	}
	out, err := s.metadata.PosterChoices(d, compat.Slice(compat.Strip(q.Get("query")), 200))
	if err != nil {
		answerError(w, err)
		return
	}
	out["thumb_url"] = thumbURL // smaller images for the thumbnails
	out["covered"] = s.library.Covered(d)
	writeJSON(w, 200, out)
}

func (s *Server) handlePosterSet(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	if err := s.metadata.CheckPosters(d); err != nil {
		answerError(w, err)
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	if err := s.metadata.SetPoster(d, payload); err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityCover, d, "poster")
	writeJSON(w, 200, map[string]any{"disc": s.library.View(d, userOf(r).ID), "covered": s.library.Covered(d)})
}

// ---------------------------------------------------------------------------------- playback

// handlePlay opens a disc: in the session the route names, or (POST /api/play/<disc>) in the one it picks.
func (s *Server) handlePlay(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	// {"title": n, "chapter": n}: a DVD's title (from 1) and chapter (from 1), instead of where it was left
	var start *app.StartAt
	if payload != nil && payload["title"] != nil {
		title, okT := wholeNumber(payload["title"])
		chapter, okC := wholeNumber(compat.GetOr(payload, "chapter", int64(0)))
		if !okT || !okC {
			answerError(w, &app.Failure{Status: 400, Code: "no_such_title", Msg: "The disc has no such title or chapter"})
			return
		}
		start = &app.StartAt{Title: title, Chapter: chapter}
	}
	resume := payload != nil && compat.Truthy(payload["resume"])
	var out map[string]any
	var err error
	if sid := sessionID(r); sid != "" {
		if !s.mayControl(w, r) {
			return
		}
		out, err = s.sessions.Play(sid, d, resume, start, userOf(r), sessionOf(r))
	} else {
		out, err = s.sessions.Start(d, resume, start, userOf(r), sessionOf(r))
	}
	if err != nil {
		answerError(w, err)
		return
	}
	// {"together": true}: watching together on from the start (Watch together on the disc's page)
	if payload != nil && compat.Truthy(payload["together"]) {
		sid, _ := out["session"].(string)
		if err := s.sessions.SetTogether(sid, userOf(r), true); err != nil {
			answerError(w, err)
			return
		}
		out["together"] = true
	}
	s.record(r, domain.ActivityPlay, d, "")
	writeJSON(w, 200, out)
}

// wholeNumber reads a whole number from 0 to 999 of a request.
func wholeNumber(v any) (int64, bool) {
	f, ok := compat.ToFloat(v)
	if !compat.IsInt(v) || !ok || f < 0 || f > 999 {
		return 0, false
	}
	return int64(f), true
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(w, r, s.sessions.MayStop) {
		return
	}
	if err := s.sessions.Stop(sessionID(r)); err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

// streamPassword opens a session's stream page: a token of that session that lapses. A player from before the tokens
// gets its viewer password, the same for everyone.
func (s *Server) streamPassword(sid string) string {
	viewer, admin := s.cfg.PlayerPasswords()
	if !s.cfg.PlayerTakesTokens() {
		return viewer
	}
	return domain.StreamToken(admin, sid, time.Now().Add(domain.StreamTokenLife).Unix())
}

// streamURL is the address of a session's stream page, as the client reaches the server.
func (s *Server) streamURL(sid string, r *http.Request) string {
	viewer := s.streamPassword(sid)
	query := "usr=" + url.QueryEscape(s.cfg.PlayerUser) + "&pwd=" + url.QueryEscape(viewer) + "&cast=1"
	if public := s.settings.Get().PlayerURL; public != "" {
		return public + "/" + sid + "/?" + query
	}
	host := r.Host
	if at := strings.LastIndex(host, "@"); at >= 0 {
		host = host[at+1:]
	}
	if strings.HasPrefix(host, "[") {
		if end := strings.Index(host, "]"); end > 0 {
			host = host[1:end]
		}
	} else if i := strings.Index(host, ":"); i >= 0 {
		host = host[:i]
	}
	host = strings.ToLower(host)
	if host == "" {
		host = "localhost"
	}
	if strings.Contains(host, ":") { // IPv6
		host = "[" + host + "]"
	}
	return "http://" + host + ":" + s.cfg.PlayerPort + "/" + sid + "/?" + query
}

func (s *Server) playerInfo(p *app.Playback, sid string, r *http.Request) map[string]any {
	out := p.Info()
	out["url"] = s.streamURL(sid, r)
	if public := s.settings.Get().PublicURL; public != "" {
		out["public_url"] = public
	}
	return out
}

// handlePlayerStatus is the state of the player; asking for it counts as watching the session, unless the page
// asking is a remote control (?remote=1).
func (s *Server) handlePlayerStatus(w http.ResponseWriter, r *http.Request) {
	p := s.player(w, r)
	if p == nil {
		return
	}
	st, err := p.Status()
	if err != nil {
		panic(err)
	}
	if !remoteControl(r) {
		s.sessions.Watching(sessionID(r), userOf(r), sessionOf(r))
	}
	writeJSON(w, 200, st)
}

// remoteControl says a request comes from a remote control (the player page's ?remote=1 view on a phone): it
// controls the session without watching it, so it is not listed among its viewers.
func remoteControl(r *http.Request) bool {
	return r.URL.Query().Get("remote") == "1"
}

func (s *Server) handlePlayerCmd(w http.ResponseWriter, r *http.Request) {
	p := s.player(w, r)
	if p == nil {
		return
	}
	if !p.IsOpen() {
		jsonError(w, 409, "nothing_playing", "Nothing is playing")
		return
	}
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	// starting a disc opened paused is every page's to do; the rest is for whoever controls the session
	if a := payload["action"]; a != "start" && a != "resume_apply" && !s.mayControl(w, r) {
		return
	}
	if err := s.sessions.Command(sessionID(r), payload); err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func (s *Server) handleStreamHLS(w http.ResponseWriter, r *http.Request) {
	p := s.player(w, r)
	if p == nil {
		return
	}
	if err := p.StartPlainVideo(); err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"url": "/api/sessions/" + sessionID(r) + "/hls/index.m3u8?t=" +
		url.QueryEscape(s.accounts.MediaToken(userOf(r).ID))})
}

func (s *Server) handleHLSFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	pb, err := s.sessions.Playback(sessionID(r))
	if err != nil {
		htmlError(w, 404)
		return
	}
	p := pb.PlainVideoFile(name)
	if p == "" {
		htmlError(w, 404)
		return
	}
	if !strings.HasSuffix(name, ".m3u8") {
		serveFile(w, r, p, -1, "video/mp2t")
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		htmlError(w, 404)
		return
	}
	// The segments' URLs carry the media token the playlist was asked with, so the player can fetch them.
	if t := r.URL.Query().Get("t"); t != "" {
		lines := strings.Split(string(data), "\n")
		for i, l := range lines {
			if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
				lines[i] = l + "?t=" + url.QueryEscape(t)
			}
		}
		data = []byte(strings.Join(lines, "\n"))
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}
