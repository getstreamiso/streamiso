// Package jellyfin checks a user's name and password with a Jellyfin server, for the login with a Jellyfin
// account (ports.Jellyfin). Jellyfin opens a session for each login it answers; this one is closed again at once,
// so that StreamISO does not fill the server's list of devices.
package jellyfin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"streamiso/internal/config"
	"streamiso/internal/ports"
)

type Client struct {
	http *http.Client
}

func New() *Client {
	return &Client{http: &http.Client{
		Timeout: 10 * time.Second,
		// A login is not sent on to another address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// authorization is the header Jellyfin asks of its clients; token is the session's, once there is one.
func authorization(token string) string {
	h := fmt.Sprintf(`MediaBrowser Client="StreamISO", Device="StreamISO server", DeviceId="streamiso-server", Version="%s"`,
		config.Version)
	if token != "" {
		h += fmt.Sprintf(`, Token="%s"`, token)
	}
	return h
}

func (c *Client) do(method, url, token string, body any) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", authorization(token))
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.http.Do(req)
}

func (c *Client) Authenticate(base, name, password string) (*ports.JellyfinUser, error) {
	resp, err := c.do("POST", base+"/Users/AuthenticateByName", "", map[string]string{"Username": name, "Pw": password})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		return nil, ports.ErrJellyfinLogin
	case resp.StatusCode != http.StatusOK:
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		return nil, &ports.HTTPError{Code: resp.StatusCode, URL: base + "/Users/AuthenticateByName"}
	}
	var answer struct {
		AccessToken string
		User        struct {
			ID     string `json:"Id"`
			Name   string
			Policy struct {
				IsAdministrator bool
				IsDisabled      bool
			}
		}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&answer); err != nil {
		return nil, fmt.Errorf("not a Jellyfin answer: %w", err)
	}
	if answer.User.ID == "" {
		return nil, errors.New("not a Jellyfin answer: no user")
	}
	if answer.AccessToken != "" {
		c.logout(base, answer.AccessToken)
	}
	if answer.User.Policy.IsDisabled {
		return nil, ports.ErrJellyfinLogin
	}
	return &ports.JellyfinUser{ID: answer.User.ID, Name: answer.User.Name, Admin: answer.User.Policy.IsAdministrator}, nil
}

// logout closes the session Jellyfin opened for a login.
func (c *Client) logout(base, token string) {
	resp, err := c.do("POST", base+"/Sessions/Logout", token, nil)
	if err == nil {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
		resp.Body.Close()
	}
}

func (c *Client) Info(base string) (string, string, error) {
	resp, err := c.do("GET", base+"/System/Info/Public", "", nil)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", &ports.HTTPError{Code: resp.StatusCode, URL: base + "/System/Info/Public"}
	}
	var info struct {
		ServerName, Version, ProductName string
		ID                               string `json:"Id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info); err != nil || info.ID == "" {
		return "", "", errors.New("not a Jellyfin server")
	}
	return info.ServerName, info.Version, nil
}
