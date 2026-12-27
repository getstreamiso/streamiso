package domain

import "testing"

func TestCollection(t *testing.T) {
	meta := map[string]any{"collection": map[string]any{"id": "1241", "name": "Harry Potter"}}
	if c := Collection(nil, meta, nil); c["key"] != "tmdb:1241" || c["name"] != "Harry Potter" {
		t.Errorf("TMDB's: %v", c)
	}
	if c := Collection(map[string]any{"collection": "Wizarding World"}, meta, nil); c["key"] != "name:wizarding world" || c["name"] != "Wizarding World" {
		t.Errorf("the edits name another: %v", c)
	}
	if c := Collection(map[string]any{"no_collection": true}, meta, nil); c != nil {
		t.Errorf("the edits say none: %v", c)
	}
	if c := Collection(nil, map[string]any{}, nil); c != nil {
		t.Errorf("in none: %v", c)
	}
}

func TestCleanMetaCollection(t *testing.T) {
	out, err := CleanMeta(map[string]any{"collection": "  Harry Potter  "})
	if err != nil || out["collection"] != "Harry Potter" {
		t.Errorf("a name: %v %v", out, err)
	}
	out, _ = CleanMeta(map[string]any{"collection": "Harry Potter", "no_collection": true})
	if out["collection"] != nil || out["no_collection"] != true {
		t.Errorf("none wins: %v", out)
	}
	out, _ = CleanMeta(map[string]any{"collection": "   "})
	if _, ok := out["collection"]; ok {
		t.Errorf("blank falls back to TMDB's: %v", out)
	}
	long := ""
	for len(long) < 150 {
		long += "abcdefghij"
	}
	out, _ = CleanMeta(map[string]any{"collection": long})
	if len([]rune(out["collection"].(string))) != MaxCollectionName {
		t.Errorf("cut at %d: %d", MaxCollectionName, len(out["collection"].(string)))
	}
}
