// Package omdb asks the OMDb API (omdbapi.com) for a title's ratings by its IMDb id: IMDb's, Rotten Tomatoes' and
// Metacritic's. It implements ports.RatingSource; it needs a key, the server admin's own.
package omdb

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"streamiso/internal/adapters/httpx"
	"streamiso/internal/config"
	"streamiso/internal/ports"
)

type Client struct {
	API string        // https://www.omdbapi.com
	Key func() string // read on each call: the settings screen changes it
}

func (c *Client) Ready() bool { return c.Key() != "" }

var imdbIDRE = regexp.MustCompile(`^tt\d{5,12}$`)

func (c *Client) Ratings(imdbID string) (*ports.Ratings, error) {
	if !imdbIDRE.MatchString(imdbID) {
		return nil, nil
	}
	data, err := httpx.Get(c.API+"/?i="+url.QueryEscape(imdbID)+"&apikey="+url.QueryEscape(c.Key()),
		map[string]string{"User-Agent": "streamiso/" + config.Version}, 15*time.Second, 1<<20)
	if err != nil {
		return nil, err
	}
	var r struct {
		Response   string `json:"Response"`
		Error      string `json:"Error"`
		IMDbRating string `json:"imdbRating"`
		IMDbVotes  string `json:"imdbVotes"`
		Metascore  string `json:"Metascore"`
		Ratings    []struct {
			Source string `json:"Source"`
			Value  string `json:"Value"`
		} `json:"Ratings"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if r.Response != "True" {
		if strings.Contains(strings.ToLower(r.Error), "not found") {
			return nil, nil
		}
		return nil, errors.New("OMDb: " + r.Error) // a wrong key, or the day's requests used up
	}
	out := &ports.Ratings{IMDb: known(r.IMDbRating), IMDbVotes: known(r.IMDbVotes), Metacritic: known(r.Metascore)}
	for _, x := range r.Ratings {
		switch x.Source {
		case "Rotten Tomatoes":
			out.RottenTomatoes = known(x.Value)
		case "Metacritic":
			if out.Metacritic == "" {
				out.Metacritic = known(strings.TrimSuffix(x.Value, "/100"))
			}
		}
	}
	if *out == (ports.Ratings{}) {
		return nil, nil
	}
	return out, nil
}

// known is OMDb's value, "" for its "N/A".
func known(v string) string {
	v = strings.TrimSpace(v)
	if v == "N/A" {
		return ""
	}
	return v
}
