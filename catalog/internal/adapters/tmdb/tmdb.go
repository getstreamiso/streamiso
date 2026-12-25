// Package tmdb calls The Movie Database's API and fetches its poster images. It implements ports.MovieDB;
// what to search for and how to read the answers is the app's (app.Metadata).
package tmdb

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"streamiso/internal/adapters/httpx"
	"streamiso/internal/compat"
	"streamiso/internal/config"
)

type Client struct {
	API, ImageURL string
	Key           func() string // read on each call: the settings screen changes it
}

func (c *Client) headers() map[string]string {
	return map[string]string{"User-Agent": "streamiso/" + config.Version}
}

// Get calls the API. params are added in order, then the key.
func (c *Client) Get(path string, params ...[2]string) (map[string]any, error) {
	q := make([]string, 0, len(params)+1)
	for _, p := range params {
		q = append(q, url.QueryEscape(p[0])+"="+url.QueryEscape(p[1]))
	}
	q = append(q, "api_key="+url.QueryEscape(c.Key()))
	body, err := httpx.Get(c.API+path+"?"+strings.Join(q, "&"), c.headers(), 15*time.Second, 0)
	if err != nil {
		return nil, err
	}
	v, err := compat.DecodeJSON(body)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("TMDB sent no object")
	}
	return m, nil
}

var sizeRE = regexp.MustCompile(`/(w\d+|original)$`)

// Image downloads an image, by the path TMDB gives for it ("/abc.jpg"), at the width of ImageURL or at size.
func (c *Client) Image(path, size string) ([]byte, error) {
	base := c.ImageURL
	if size != "" {
		base = sizeRE.ReplaceAllString(base, "/"+size)
	}
	return httpx.Get(base+path, c.headers(), 20*time.Second, 0)
}
