package app

import (
	"reflect"
	"testing"
)

func TestBecause(t *testing.T) {
	film := func(id string, genres, people []string) becauseDisc {
		return becauseDisc{id: id, group: "title:" + id, genres: genres, people: people}
	}
	heat := film("heat", []string{"crime", "drama"}, []string{"pacino", "deniro"})
	heat.played = 20
	discs := []becauseDisc{
		heat,
		film("casino", []string{"crime", "drama"}, []string{"deniro"}),             // 2 genres + a person: 4
		film("scarface", []string{"crime"}, []string{"pacino"}),                    // 3
		film("collateral", []string{"crime", "thriller"}, nil),                     // 1: too little
		film("goodfellas", []string{"crime", "drama"}, nil),                        // 2
		film("irishman", []string{"crime", "drama"}, []string{"pacino", "deniro"}), // 6
		film("seen", []string{"crime", "drama"}, []string{"pacino"}),
		{id: "s1", group: "tv:1", genres: []string{"crime", "drama"}}, // a series: its first disc only
		{id: "s2", group: "tv:1", genres: []string{"crime", "drama"}},
		{id: "heat2", group: "title:heat", genres: []string{"crime", "drama"}}, // the same film's other disc
	}
	discs[6].seen = true
	got := because(discs)
	want := []any{map[string]any{"from": "heat", "discs": []any{"irishman", "casino", "scarface", "goodfellas", "s1"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}

	// a second row, from another disc, without the first row's discs; too few left for it: none
	toy := film("toy", []string{"animation", "family"}, nil)
	toy.played = 10
	discs = append(discs, toy, film("cars", []string{"animation", "family"}, nil))
	if got := because(discs); len(got) != 1 {
		t.Errorf("a row of one disc: %v", got)
	}
	for _, id := range []string{"up", "coco", "nemo"} {
		discs = append(discs, film(id, []string{"animation", "family"}, nil))
	}
	got = because(discs)
	if len(got) != 2 || got[1].(map[string]any)["from"] != "toy" ||
		!reflect.DeepEqual(got[1].(map[string]any)["discs"], []any{"cars", "up", "coco", "nemo"}) {
		t.Errorf("second row: %v", got)
	}

	// nothing played: no rows
	if got := because([]becauseDisc{film("a", []string{"x", "y"}, nil)}); len(got) != 0 {
		t.Errorf("%v", got)
	}
}
