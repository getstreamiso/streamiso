// Package wiki reads the start of Wikipedia's article of a Wikidata entry, and its picture (free, no key): the
// biographies and photos of the artist pages, the descriptions of the album pages. It implements ports.Wiki.
// Wikimedia asks clients to name themselves in the User-Agent.
// https://www.wikidata.org/wiki/Wikidata:Data_access  ·  https://en.wikipedia.org/api/rest_v1/
package wiki

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"streamiso/internal/adapters/httpx"
	"streamiso/internal/compat"
	"streamiso/internal/config"
	"streamiso/internal/ports"
)

type Client struct {
	Wikidata  string                   // "https://www.wikidata.org"
	Wikipedia func(lang string) string // "https://<lang>.wikipedia.org"
}

// New is the client of the real services.
func New() *Client {
	return &Client{Wikidata: "https://www.wikidata.org",
		Wikipedia: func(lang string) string { return "https://" + lang + ".wikipedia.org" }}
}

func (c *Client) get(rawURL string, limit int64) ([]byte, error) {
	return httpx.Get(rawURL, map[string]string{
		"User-Agent": "StreamISO/" + config.Version + " (https://github.com/getstreamiso/streamiso)",
		"Accept":     "application/json"}, 15*time.Second, limit)
}

var qidRE = regexp.MustCompile(`^Q[0-9]{1,12}$`)
var langRE = regexp.MustCompile(`^[a-z]{2,3}$`)

func notFound(err error) bool {
	var h *ports.HTTPError
	return errors.As(err, &h) && (h.Code == 404 || h.Code == 400)
}

// Summary is the article of the entry in the first of langs with one.
func (c *Client) Summary(qid string, langs []string) (*ports.WikiSummary, error) {
	if !qidRE.MatchString(qid) {
		return nil, nil
	}
	body, err := c.get(c.Wikidata+"/wiki/Special:EntityData/"+qid+".json", 4<<20)
	if notFound(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	v, err := compat.DecodeJSON(body)
	if err != nil {
		return nil, err
	}
	data, _ := v.(map[string]any)
	entities, _ := data["entities"].(map[string]any)
	var entity map[string]any
	for _, e := range entities { // one, under its id (or the id it was merged into)
		entity, _ = e.(map[string]any)
	}
	links, _ := entity["sitelinks"].(map[string]any)
	for _, lang := range langs {
		if !langRE.MatchString(lang) {
			continue
		}
		link, _ := links[lang+"wiki"].(map[string]any)
		title := compat.StrOr(link["title"], "")
		if title == "" {
			continue
		}
		s, err := c.page(lang, title)
		if err != nil || s != nil {
			return s, err
		}
	}
	return nil, nil
}

// page is the summary of one article.
func (c *Client) page(lang, title string) (*ports.WikiSummary, error) {
	path := url.PathEscape(strings.ReplaceAll(title, " ", "_"))
	body, err := c.get(c.Wikipedia(lang)+"/api/rest_v1/page/summary/"+path, 1<<20)
	if notFound(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	v, err := compat.DecodeJSON(body)
	if err != nil {
		return nil, err
	}
	p, _ := v.(map[string]any)
	if p == nil || p["type"] == "disambiguation" {
		return nil, nil
	}
	extract := compat.Strip(compat.StrOr(p["extract"], ""))
	if extract == "" {
		return nil, nil
	}
	thumb, _ := p["thumbnail"].(map[string]any)
	urls, _ := p["content_urls"].(map[string]any)
	desktop, _ := urls["desktop"].(map[string]any)
	return &ports.WikiSummary{Title: compat.StrOr(p["title"], title), Extract: extract, Lang: lang,
		URL: compat.StrOr(desktop["page"], c.Wikipedia(lang)+"/wiki/"+path), Image: compat.StrOr(thumb["source"], "")}, nil
}

var thumbWidthRE = regexp.MustCompile(`/(\d+)px-([^/]+)$`)

// bigger is a Wikimedia thumbnail's address 600 pixels wide instead of the summary's 320 or so.
func bigger(src string) string {
	src, _, _ = strings.Cut(src, "?") // the summary's tracking parameters
	m := thumbWidthRE.FindStringSubmatch(src)
	if m == nil {
		return src
	}
	if w, err := strconv.Atoi(m[1]); err != nil || w >= 600 {
		return src
	}
	return src[:len(src)-len(m[0])] + "/600px-" + m[2]
}

// Image downloads a picture of Wikimedia (at most 8 MB): 600 pixels wide when it is that wide, else as given.
func (c *Client) Image(rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix("."+u.Hostname(), ".wikimedia.org") {
		return nil, errors.New("not a Wikimedia picture")
	}
	if big := bigger(rawURL); big != rawURL {
		if data, err := c.get(big, 8<<20); err == nil && len(data) <= 8<<20 {
			return data, nil // a picture narrower than 600 pixels has no such thumbnail
		}
	}
	data, err := c.get(rawURL, 8<<20)
	if err != nil {
		return nil, err
	}
	if len(data) > 8<<20 {
		return nil, errors.New("picture too large")
	}
	return data, nil
}
