// Package releases asks GitHub for StreamISO's newest release (ports.Releases), for the "check for updates" task.
package releases

import (
	"encoding/json"
	"strings"
	"time"

	"streamiso/internal/adapters/httpx"
	"streamiso/internal/config"
)

// Client reads the releases of a GitHub repository through GitHub's public API (no account, no key).
type Client struct {
	API  string // https://api.github.com
	Repo string // getstreamiso/streamiso
}

// Latest is the newest release that is not a draft (a pre-release counts): its version, without the "v" of
// its tag, and its page. Empty when there is none.
func (c *Client) Latest() (version, url string, err error) {
	data, err := httpx.Get(strings.TrimRight(c.API, "/")+"/repos/"+c.Repo+"/releases?per_page=10",
		map[string]string{"User-Agent": "streamiso/" + config.Version, "Accept": "application/vnd.github+json"},
		20*time.Second, 1<<20)
	if err != nil {
		return "", "", err
	}
	var list []struct {
		Tag   string `json:"tag_name"`
		URL   string `json:"html_url"`
		Draft bool   `json:"draft"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return "", "", err
	}
	for _, r := range list { // newest first
		if !r.Draft && r.Tag != "" {
			return strings.TrimPrefix(r.Tag, "v"), r.URL, nil
		}
	}
	return "", "", nil
}
