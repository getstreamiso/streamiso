package omdb

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"streamiso/internal/ports"
)

func TestRatings(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("apikey") != "ok":
			w.Write([]byte(`{"Response": "False", "Error": "Invalid API key!"}`))
		case q.Get("i") == "tt0090605":
			w.Write([]byte(`{"Response": "True", "imdbRating": "8.4", "imdbVotes": "800,000", "Metascore": "84",
				"Ratings": [{"Source": "Internet Movie Database", "Value": "8.4/10"}, {"Source": "Rotten Tomatoes", "Value": "97%"}]}`))
		case q.Get("i") == "tt0000001":
			w.Write([]byte(`{"Response": "True", "imdbRating": "N/A", "imdbVotes": "N/A", "Metascore": "N/A", "Ratings": []}`))
		default:
			w.Write([]byte(`{"Response": "False", "Error": "Incorrect IMDb ID."}`))
		}
	}))
	defer srv.Close()
	key := "ok"
	c := &Client{API: srv.URL, Key: func() string { return key }}
	r, err := c.Ratings("tt0090605")
	if err != nil || r == nil || *r != (ports.Ratings{IMDb: "8.4", IMDbVotes: "800,000", RottenTomatoes: "97%", Metacritic: "84"}) {
		t.Fatalf("got %+v %v", r, err)
	}
	if r, err := c.Ratings("tt0000001"); r != nil || err != nil {
		t.Errorf("all N/A: %+v %v", r, err)
	}
	if r, err := c.Ratings("tt9999999"); r != nil || err == nil && r != nil {
		t.Errorf("unknown: %+v %v", r, err)
	}
	if r, err := c.Ratings("../x"); r != nil || err != nil {
		t.Errorf("not an IMDb id: %+v %v", r, err)
	}
	key = "bad"
	if _, err := c.Ratings("tt0090605"); err == nil {
		t.Error("a wrong key is an error")
	}
}
