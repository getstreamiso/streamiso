package characters

// TVDB as a source of a series' details and episodes (ports.SeriesSource): its synopsis and runtime, and a season's
// episodes as aired or as on the DVDs, in the TMDB language where TVDB has a translation, else in English.

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"streamiso/internal/ports"
)

// tvdbLanguages are TVDB's codes of the TMDB languages ("pt-BR" is TVDB's "pt", Portugal's Portuguese its "por").
var tvdbLanguages = map[string]string{
	"en": "eng", "pt-br": "pt", "pt": "por", "es": "spa", "fr": "fra", "de": "deu", "it": "ita", "ja": "jpn",
	"ko": "kor", "zh": "zho", "ru": "rus", "nl": "nld", "sv": "swe", "da": "dan", "no": "nor", "nb": "nor",
	"fi": "fin", "pl": "pol", "tr": "tur", "cs": "ces", "hu": "hun", "el": "ell", "he": "heb", "ar": "ara",
	"ro": "ron", "uk": "ukr", "th": "tha", "id": "ind", "vi": "vie", "hi": "hin",
}

// tvdbLanguage is TVDB's code of a TMDB language: the language and country, else the language, else English.
func tvdbLanguage(l string) string {
	l = strings.ToLower(l)
	if c, ok := tvdbLanguages[l]; ok {
		return c
	}
	if c, ok := tvdbLanguages[strings.SplitN(l, "-", 2)[0]]; ok {
		return c
	}
	return "eng"
}

func (t *TVDB) Series(tvdbID, lang string) (*ports.SeriesInfo, error) {
	if !isDigits(tvdbID) {
		return nil, nil
	}
	data, err := t.get("/series/" + tvdbID + "/extended?short=true")
	if data == nil || err != nil {
		return nil, err
	}
	var base struct {
		Data struct {
			AverageRuntime int `json:"averageRuntime"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &base); err != nil {
		return nil, err
	}
	out := &ports.SeriesInfo{Runtime: base.Data.AverageRuntime}
	codes := []string{tvdbLanguage(lang)}
	if codes[0] != "eng" {
		codes = append(codes, "eng")
	}
	for i, code := range codes {
		data, err := t.get("/series/" + tvdbID + "/translations/" + url.PathEscape(code))
		if err != nil {
			return nil, err
		}
		var tr struct {
			Data struct {
				Overview string `json:"overview"`
			} `json:"data"`
		}
		if data != nil && json.Unmarshal(data, &tr) == nil && strings.TrimSpace(tr.Data.Overview) != "" {
			out.Overview, out.InLanguage = strings.TrimSpace(tr.Data.Overview), i == 0
			break
		}
	}
	return out, nil
}

// tvdbSeasonTypes are TVDB's names of the episode orders.
var tvdbSeasonTypes = map[string]string{"aired": "default", "dvd": "dvd"}

func (t *TVDB) Season(tvdbID string, season int, order, lang string) ([]ports.SeasonEpisode, error) {
	kind, ok := tvdbSeasonTypes[order]
	if !isDigits(tvdbID) || !ok || season < 0 {
		return nil, nil
	}
	read := func(code string) ([]ports.SeasonEpisode, error) {
		data, err := t.get("/series/" + tvdbID + "/episodes/" + kind + "/" + url.PathEscape(code) +
			"?season=" + strconv.Itoa(season) + "&page=0")
		if data == nil || err != nil {
			return nil, err
		}
		var r struct {
			Data struct {
				Episodes []struct {
					Number       int     `json:"number"`
					SeasonNumber int     `json:"seasonNumber"`
					Name         *string `json:"name"`
					Overview     *string `json:"overview"`
					Runtime      *int    `json:"runtime"`
				} `json:"episodes"`
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		var out []ports.SeasonEpisode
		for _, e := range r.Data.Episodes {
			if e.SeasonNumber != season || e.Number < 1 {
				continue
			}
			ep := ports.SeasonEpisode{N: e.Number}
			if e.Name != nil {
				ep.Name = strings.TrimSpace(*e.Name)
			}
			if e.Overview != nil {
				ep.Overview = strings.TrimSpace(*e.Overview)
			}
			if e.Runtime != nil {
				ep.Runtime = *e.Runtime
			}
			out = append(out, ep)
		}
		return out, nil
	}
	code := tvdbLanguage(lang)
	eps, err := read(code)
	if err != nil || code == "eng" || len(eps) == 0 {
		return eps, err
	}
	// what has no translation comes in English
	missing := false
	for _, e := range eps {
		missing = missing || e.Name == "" || e.Overview == ""
	}
	if !missing {
		return eps, nil
	}
	en, err := read("eng")
	if err != nil {
		return nil, err
	}
	byN := map[int]ports.SeasonEpisode{}
	for _, e := range en {
		byN[e.N] = e
	}
	for i, e := range eps {
		if e.Name == "" {
			eps[i].Name = byN[e.N].Name
		}
		if e.Overview == "" {
			eps[i].Overview = byN[e.N].Overview
		}
	}
	return eps, nil
}

func isDigits(s string) bool {
	if s == "" || s == "0" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
