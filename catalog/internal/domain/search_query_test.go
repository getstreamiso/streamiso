package domain

import "testing"

func TestSeasonLast(t *testing.T) {
	for q, want := range map[string]string{
		"Simpsons Season 6":                "Simpsons Season 6",
		"6ª temporada Simpsons":            "Simpsons season 6",
		"Simpsons 6ª Temporada":            "Simpsons season 6",
		"6th season of The Simpsons":       "The Simpsons season 6",
		"Season 6 Simpsons":                "Simpsons season 6",
		"temporada 6 dos Simpsons":         "Simpsons season 6",
		"Simpsons 6a temporada disco 2":    "Simpsons season 6 disco 2",
		"temporada 6 dos Simpsons disco 2": "Simpsons season 6 disc 2",
		"Season 6":                         "Season 6",
		"Open Season":                      "Open Season",
		"Titanic":                          "Titanic",
	} {
		if got := SeasonLast(q); got != want {
			t.Errorf("%q: %q, want %q", q, got, want)
		}
	}
}

func TestLooseYear(t *testing.T) {
	for q, want := range map[string][2]string{
		"Dracula 1992": {"Dracula", "1992"}, "1992 Dracula": {"Dracula", "1992"}, "1984": {"", ""}, "Dracula": {"", ""}, "Movie 43": {"", ""},
	} {
		if name, year := LooseYear(q); name != want[0] || year != want[1] {
			t.Errorf("%q: %q %q", q, name, year)
		}
	}
}
