package sqlitestore

import (
	"slices"
	"testing"

	"streamiso/internal/domain"
)

func avatarIDs(t *testing.T, s *Store) []string {
	t.Helper()
	list, err := s.ListAvatars()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range list {
		out = append(out, a.ID)
	}
	return out
}

func TestAvatars(t *testing.T) {
	s := open(t, files(t))
	if err := s.ReplaceAvatars("tv:456", []domain.Avatar{
		{ID: "tvdb-2", Name: "Marge", Title: "The Simpsons", Order: 1},
		{ID: "tvdb-1", Name: "Homer", Title: "The Simpsons", Order: 0},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceAvatars("movie:603", []domain.Avatar{{ID: "tmdb-6384", Name: "Keanu Reeves", Role: "Neo", Title: "Matrix"}}); err != nil {
		t.Fatal(err)
	}
	if got := avatarIDs(t, s); !slices.Equal(got, []string{"tmdb-6384", "tvdb-1", "tvdb-2"}) {
		t.Fatalf("by title, then order: %v", got)
	}
	a, err := s.Avatar("tmdb-6384")
	if err != nil || a == nil || a.Role != "Neo" || a.Origin != "movie:603" || a.Title != "Matrix" {
		t.Fatalf("one: %+v %v", a, err)
	}
	if a, err := s.Avatar("nope"); a != nil || err != nil {
		t.Fatalf("none: %+v %v", a, err)
	}

	// A user's choice stays when its title no longer has it; the rest of the title goes.
	u := &domain.User{Username: "ann", Name: "Ann", AllLibraries: true}
	if err := s.CreateUser(u, "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetUserAvatar(u.ID, "tvdb-2"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.UserByID(u.ID); got.Avatar != "tvdb-2" {
		t.Fatalf("the user's avatar: %+v", got)
	}
	if err := s.ReplaceAvatars("tv:456", nil); err != nil {
		t.Fatal(err)
	}
	if got := avatarIDs(t, s); !slices.Equal(got, []string{"tmdb-6384", "tvdb-2"}) {
		t.Fatalf("after the title left: %v", got)
	}
	if o, err := s.AvatarOrigins(); err != nil || !slices.Equal(o, []string{"movie:603", "tv:456"}) {
		t.Fatalf("origins: %v %v", o, err)
	}
	if err := s.SetUserAvatar(u.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceAvatars("tv:456", nil); err != nil {
		t.Fatal(err)
	}
	if got := avatarIDs(t, s); !slices.Equal(got, []string{"tmdb-6384"}) {
		t.Fatalf("no longer chosen: %v", got)
	}
}
