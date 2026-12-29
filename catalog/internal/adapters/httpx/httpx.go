// Package httpx fetches URLs for the adapters that call outside services.
package httpx

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"streamiso/internal/ports"
)

var httpClient = &http.Client{}

// Get fetches a URL (following redirects). limit > 0 reads at most limit+1 bytes.
func Get(rawURL string, headers map[string]string, timeout time.Duration, limit int64) ([]byte, error) {
	req, err := http.NewRequest("GET", rawURL, nil)
	if err != nil {
		return nil, err
	}
	return do(req, headers, timeout, limit, nil)
}

// GetFrom is Get for an address that came from outside: no redirect leaves the addresses allowed.
func GetFrom(allowed func(*url.URL) bool, rawURL string, headers map[string]string, timeout time.Duration, limit int64) ([]byte, error) {
	req, err := http.NewRequest("GET", rawURL, nil)
	if err != nil {
		return nil, err
	}
	return do(req, headers, timeout, limit, allowed)
}

func do(req *http.Request, headers map[string]string, timeout time.Duration, limit int64, allowed func(*url.URL) bool) ([]byte, error) {
	rawURL := req.URL.String()
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c := *httpClient
	c.Timeout = timeout
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || (allowed != nil && !allowed(r.URL)) {
			return errors.New("redirected to " + r.URL.Host)
		}
		return nil
	}
	resp, err := c.Do(req)
	if err != nil {
		// net/http's error holds the whole address, with the API key some services take in it
		var ue *url.Error
		if errors.As(err, &ue) {
			err = fmt.Errorf("%s %s: %w", req.Method, req.URL.Host, ue.Err)
		}
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		return nil, &ports.HTTPError{Code: resp.StatusCode, URL: rawURL}
	}
	var r io.Reader = resp.Body
	if limit > 0 {
		r = io.LimitReader(resp.Body, limit+1)
	}
	return io.ReadAll(r)
}

// Post sends body (JSON) to a URL and reads the answer, as Get does.
func Post(rawURL string, body []byte, headers map[string]string, timeout time.Duration, limit int64) ([]byte, error) {
	req, err := http.NewRequest("POST", rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return do(req, headers, timeout, limit, nil)
}
