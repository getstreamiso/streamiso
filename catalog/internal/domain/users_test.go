package domain

import "testing"

func TestCanSee(t *testing.T) {
	libs := []Library{{ID: "0000000a", Name: "Filmes"}, {ID: "0000000b", Name: "Infantil"}}
	film := &Disc{Kind: "dvd", Libraries: []string{"Filmes"}}
	kids := &Disc{Kind: "dvd", Libraries: []string{"Infantil"}}
	cd := &Disc{Kind: "cd", Libraries: []string{"Filmes"}}
	cases := []struct {
		name   string
		u      User
		d      *Disc
		rating string
		want   bool
	}{
		{"an administrator sees all", User{Admin: true, Kids: true}, film, "18", true},
		{"every library", User{AllLibraries: true}, film, "", true},
		{"a library given", User{Libraries: []string{"0000000b"}}, kids, "", true},
		{"a library not given", User{Libraries: []string{"0000000b"}}, film, "", false},
		{"an id with no library", User{Libraries: []string{"0000000f"}}, film, "", false},
		{"Kids: rated 12", User{AllLibraries: true, Kids: true}, film, "12", true},
		{"Kids: rated 14", User{AllLibraries: true, Kids: true}, film, "14", false},
		{"Kids: PG-13", User{AllLibraries: true, Kids: true}, film, "PG-13", false},
		{"Kids: no rating", User{AllLibraries: true, Kids: true}, film, "", false},
		{"Kids: a CD", User{AllLibraries: true, Kids: true}, cd, "", true},
		{"Kids: rated L, but not their library", User{Libraries: []string{"0000000b"}, Kids: true}, film, "L", false},
	}
	for _, c := range cases {
		if got := c.u.CanSee(c.d, libs, c.rating); got != c.want {
			t.Errorf("%s: CanSee = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMinAge(t *testing.T) {
	for rating, want := range map[string]int{"L": 0, "livre": 0, "10": 10, "A12": 12, "14": 14, "18": 18, "G": 0,
		"PG": 10, "PG-13": 13, "R": 17, "NC-17": 17, "TV-Y": 0, "TV-Y7": 7, "TV-PG": 10, "TV-14": 14, "TV-MA": 17,
		"FSK 12": 12, "12A": 12} {
		if got, ok := MinAge(rating); !ok || got != want {
			t.Errorf("MinAge(%q) = %d, %v, want %d", rating, got, ok, want)
		}
	}
	for _, rating := range []string{"", "NR", "Unrated", "999"} {
		if _, ok := MinAge(rating); ok {
			t.Errorf("MinAge(%q) gave an age", rating)
		}
	}
}

func TestUsernames(t *testing.T) {
	for in, want := range map[string]string{"ana": "ana", " Bia2 ": "bia2", "RUBINHOS": "rubinhos"} {
		if got, err := CleanUsername(in); err != nil || got != want {
			t.Errorf("CleanUsername(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ab", "ana maria", "joão", "ana.maria", "ana_m", "a-b-c", "ana!", "x123456789012345678901234567890123"} {
		if _, err := CleanUsername(bad); err == nil {
			t.Errorf("CleanUsername(%q) was let through", bad)
		}
	}
	taken := map[string]bool{"joaosilva": true, "joaosilva2": true}
	for in, want := range map[string]string{"João Silva": "joaosilva3", "Zé": "userze", "Ana-Maria": "anamaria", "李": "user"} {
		if got := UsernameFrom(in, func(n string) bool { return taken[n] }); got != want {
			t.Errorf("UsernameFrom(%q) = %q, want %q", in, got, want)
		}
	}
}
