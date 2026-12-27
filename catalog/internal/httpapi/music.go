package httpapi

// The artist and album pages (see app.Music).

import (
	"math/rand"
	"net/http"
	"strconv"
	"time"

	"streamiso/internal/app"
	"streamiso/internal/compat"
	"streamiso/internal/domain"
)

// UseMusic adds the artist and album pages; without it they answer only the name.
func (s *Server) UseMusic(m *app.Music) { s.music = m }

// handleArtist is an artist page's own part: GET /api/artist?name=<the name on their albums>.
func (s *Server) handleArtist(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if name == "" || len(name) > 300 {
		writeJSON(w, 400, map[string]any{"error": "Give the artist's name", "code": "bad_artist"})
		return
	}
	if s.music == nil {
		writeJSON(w, 200, map[string]any{"name": name})
		return
	}
	writeJSON(w, 200, s.music.Artist(name))
}

// handleArtistPhoto serves an artist's picture (downloaded from Wikimedia the first time).
func (s *Server) handleArtistPhoto(w http.ResponseWriter, r *http.Request) {
	file := ""
	if s.music != nil {
		file = s.music.ArtistPhoto(r.PathValue("mbid"))
	}
	if file == "" {
		htmlError(w, 404)
		return
	}
	serveFile(w, r, file, 7*86400, "")
}

// handleLyrics are a CD track's words: GET /api/disc/<id>/lyrics/<n> (n from 1).
func (s *Server) handleLyrics(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || s.music == nil {
		writeJSON(w, 404, map[string]any{"error": "No lyrics found for this track", "code": "no_lyrics"})
		return
	}
	l, err := s.music.Lyrics(d, n, compat.Str(compat.FirstTruthy(d.Title, s.library.ShownTitle(d))))
	if err != nil {
		answerError(w, err)
		return
	}
	writeJSON(w, 200, l)
}

// handleMix plays a mix or a radio of the CDs: POST /api/mix/play {by, value, radio, together}.
func (s *Server) handleMix(w http.ResponseWriter, r *http.Request) {
	payload, ok := jsonBody(w, r)
	if !ok {
		return
	}
	by, value := compat.Str(compat.FirstTruthy("", payload["by"])), compat.Str(compat.FirstTruthy("", payload["value"]))
	radio := compat.Truthy(payload["radio"])
	var extra []string
	if by == "artist" && radio && s.music != nil {
		extra = s.music.ArtistGenres(value)
	}
	q, err := s.library.Mix(userOf(r), by, value, radio, extra, rand.New(rand.NewSource(time.Now().UnixNano())))
	if err != nil {
		answerError(w, err)
		return
	}
	out, err := s.sessions.PlayQueue(q, userOf(r), sessionOf(r))
	if err != nil {
		answerError(w, err)
		return
	}
	s.record(r, domain.ActivityPlay, nil, "mix")
	if compat.Truthy(payload["together"]) {
		sid, _ := out["session"].(string)
		if err := s.sessions.SetTogether(sid, userOf(r), true); err != nil {
			answerError(w, err)
			return
		}
		out["together"] = true
	}
	writeJSON(w, 200, out)
}

// handleAlbum is an album page's own part for a CD: its artists and its description.
func (s *Server) handleAlbum(w http.ResponseWriter, r *http.Request) {
	d := s.disc(w, r)
	if d == nil {
		return
	}
	if s.music == nil {
		writeJSON(w, 200, map[string]any{"artists": []any{}, "about": "", "about_url": ""})
		return
	}
	writeJSON(w, 200, s.music.Album(d.ID))
}
