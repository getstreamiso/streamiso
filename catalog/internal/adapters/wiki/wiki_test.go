package wiki

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSummaryInTheFirstLanguageWithAnArticle(t *testing.T) {
	asked := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		switch r.URL.Path {
		case "/wiki/Special:EntityData/Q15862.json":
			w.Write([]byte(`{"entities":{"Q15862":{"sitelinks":{"enwiki":{"title":"Queen (band)"},"dewiki":{"title":"Queen (Band)"}}}}}`))
		case "/en/api/rest_v1/page/summary/Queen_(band)":
			w.Write([]byte(`{"type":"standard","title":"Queen (band)","extract":" Queen are a British rock band. ",
				"thumbnail":{"source":"https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/Queen.jpg/320px-Queen.jpg"},
				"content_urls":{"desktop":{"page":"https://en.wikipedia.org/wiki/Queen_(band)"}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{Wikidata: srv.URL, Wikipedia: func(lang string) string { return srv.URL + "/" + lang }}
	s, err := c.Summary("Q15862", []string{"pt", "en"})
	if err != nil || s == nil {
		t.Fatalf("summary %v, %v (asked %v)", s, err, asked)
	}
	if s.Extract != "Queen are a British rock band." || s.Lang != "en" || s.URL != "https://en.wikipedia.org/wiki/Queen_(band)" {
		t.Errorf("summary %+v", s)
	}
	if s, _ := c.Summary("not-a-qid", []string{"en"}); s != nil {
		t.Errorf("summary of a bad id %+v", s)
	}
	if s, err := c.Summary("Q1", []string{"en"}); s != nil || err != nil {
		t.Errorf("summary of an unknown entry %+v, %v", s, err)
	}
}

func TestBigger(t *testing.T) {
	for in, want := range map[string]string{
		"https://upload.wikimedia.org/a/b/x.jpg/320px-x.jpg":            "https://upload.wikimedia.org/a/b/x.jpg/600px-x.jpg",
		"https://upload.wikimedia.org/a/b/x.jpg/800px-x.jpg":            "https://upload.wikimedia.org/a/b/x.jpg/800px-x.jpg",
		"https://thumb.wikimedia.org/a/x.jpg/330px-x.jpg?utm_source=pt": "https://thumb.wikimedia.org/a/x.jpg/600px-x.jpg",
		"https://upload.wikimedia.org/wikipedia/commons/x.jpg":          "https://upload.wikimedia.org/wikipedia/commons/x.jpg",
	} {
		if got := bigger(in); got != want {
			t.Errorf("bigger(%s) = %s", in, got)
		}
	}
}

func TestImageOnlyFromWikimedia(t *testing.T) {
	if _, err := New().Image("http://example.com/x.jpg"); err == nil {
		t.Error("a picture from elsewhere")
	}
}
