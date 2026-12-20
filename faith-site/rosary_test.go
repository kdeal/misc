package main

import (
	"testing"
	"time"
)

func TestRosarySequence(t *testing.T) {
	r := newRosary()
	spot := -1
	index := 0
	check := func(prayer, kind string, decade, count int) {
		t.Helper()
		if index >= len(r.Steps) {
			t.Fatalf("expected %s at step %d", prayer, index)
		}
		step := r.Steps[index]
		if prayer != "apostles-creed" && prayer != "final-prayer" {
			spot++
		}
		if step.Spot != spot || spot >= len(r.Spots) {
			t.Fatalf("step %d: got spot %d, want %d on strand of length %d", index, step.Spot, spot, len(r.Spots))
		}
		if step.Prayer != prayer || step.Decade != decade || step.Count != count || r.Spots[spot].Kind != kind {
			t.Fatalf("step %d: got %+v on %s, want %s on %s, decade %d, count %d",
				index, step, r.Spots[spot].Kind, prayer, kind, decade, count)
		}
		index++
	}

	check("sign", "crucifix", 0, 0)
	check("apostles-creed", "crucifix", 0, 0)
	check("our-father", "large", 0, 0)
	for n := 1; n <= 3; n++ {
		check("hail-mary", "small", 0, n)
	}
	check("glory-be", "medal", 0, 0)
	for d := 1; d <= 5; d++ {
		check("our-father", "large", d, 0)
		for n := 1; n <= 10; n++ {
			check("hail-mary", "small", d, n)
		}
		check("glory-be", "link", d, 0)
	}
	check("hail-holy-queen", "medal", 0, 0)
	check("final-prayer", "medal", 0, 0)
	if r.Spots[5].Branch != "fifth" || r.Spots[spot].Branch != "first" {
		t.Error("the opposite end of the loop should branch from each medal")
	}
	// The four opening beads pass by on the way back to the crucifix.
	for i := 4; i > 0; i-- {
		spot++
		if spot >= len(r.Spots) || r.Spots[spot].Piece != r.Spots[i].Piece || r.Spots[spot].Marble != "" {
			t.Fatalf("expected to pass opening bead %d again", i)
		}
	}
	check("sign", "crucifix", 0, 0)
	if index != len(r.Steps) || spot+1 != len(r.Spots) {
		t.Errorf("unexpected extra steps or spots on the strand")
	}
}

func TestWeeklyMysteries(t *testing.T) {
	var week [7]string
	for _, set := range mysteries {
		for _, day := range set.Days {
			if week[day] != "" {
				t.Errorf("duplicate mysteries on %s", day)
			}
			week[day] = set.ID
		}
		for i, mystery := range set.Mysteries {
			if mystery == "" {
				t.Errorf("missing %s mystery %d", set.ID, i+1)
			}
		}
	}
	for day, want := range []string{"glorious", "joyful", "sorrowful", "glorious", "luminous", "sorrowful", "joyful"} {
		if week[day] != want {
			t.Errorf("%s: got %s, want %s", time.Weekday(day), week[day], want)
		}
	}
}
