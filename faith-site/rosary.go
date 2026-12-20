package main

import (
	"fmt"
	"strings"
	"time"
)

type mysterySet struct {
	ID, Name  string
	Days      []time.Weekday
	Mysteries [5]string
}

func (set mysterySet) Weekdays() string {
	var names []string
	for _, day := range set.Days {
		names = append(names, day.String())
	}
	return strings.Join(names, " & ")
}

var mysteries = []mysterySet{
	{"joyful", "Joyful", []time.Weekday{time.Monday, time.Saturday}, [5]string{
		"The Annunciation", "The Visitation", "The Nativity",
		"The Presentation in the Temple", "The Finding in the Temple",
	}},
	{"luminous", "Luminous", []time.Weekday{time.Thursday}, [5]string{
		"The Baptism of Christ in the Jordan", "The Wedding Feast at Cana",
		"The Proclamation of the Kingdom of God", "The Transfiguration", "The Institution of the Eucharist",
	}},
	{"sorrowful", "Sorrowful", []time.Weekday{time.Tuesday, time.Friday}, [5]string{
		"The Agony in the Garden", "The Scourging at the Pillar", "The Crowning with Thorns",
		"The Carrying of the Cross", "The Crucifixion and Death",
	}},
	{"glorious", "Glorious", []time.Weekday{time.Wednesday, time.Sunday}, [5]string{
		"The Resurrection", "The Ascension", "The Descent of the Holy Spirit",
		"The Assumption", "The Coronation of Mary",
	}},
}

type rosaryStep struct {
	Spot, Decade, Count int
	Prayer              string
}

type rosarySpot struct {
	Kind   string
	Piece  string
	Marble string
	Branch string
}

type rosary struct {
	Sets  []mysterySet
	Spots []rosarySpot
	Steps []rosaryStep
}

// Lay the Rosary out in prayer order. A second prayer on the same spot
// advances the text without sliding the strand.
func newRosary() rosary {
	r := rosary{Sets: mysteries}
	// Each row in marble.webp contains six stones. The first two rows are
	// green, and the last row is honey marble for the larger beads.
	green, honey := 0, 0
	pray := func(kind, prayer string, decade, count int) {
		if kind != "" {
			spot := rosarySpot{Kind: kind}
			switch kind {
			case "small":
				spot.Marble = fmt.Sprintf("%d %d 1 1", green%6, green/6%2)
				green++
			case "large":
				spot.Marble = fmt.Sprintf("%d 2 1 1", honey%6)
				honey++
			}
			if spot.Marble != "" {
				// The other side of the loop can refer to this exact stone.
				spot.Piece = fmt.Sprintf("%s-%d-%d", kind, decade, count)
			}
			r.Spots = append(r.Spots, spot)
		}
		r.Steps = append(r.Steps, rosaryStep{len(r.Spots) - 1, decade, count, prayer})
	}

	pray("crucifix", "sign", 0, 0)
	pray("", "apostles-creed", 0, 0)
	pray("large", "our-father", 0, 0)
	for n := 1; n <= 3; n++ {
		pray("small", "hail-mary", 0, n)
	}
	pendant := r.Spots[1:]
	pray("medal", "glory-be", 0, 0)
	r.Spots[len(r.Spots)-1].Branch = "fifth"

	for d := 1; d <= 5; d++ {
		pray("large", "our-father", d, 0)
		for n := 1; n <= 10; n++ {
			pray("small", "hail-mary", d, n)
		}
		pray("link", "glory-be", d, 0)
	}
	pray("medal", "hail-holy-queen", 0, 0)
	r.Spots[len(r.Spots)-1].Branch = "first"
	pray("", "final-prayer", 0, 0)
	// Pass the same four stones in reverse on the way back to the crucifix.
	// They scroll by without introducing extra prayer steps.
	for i := len(pendant) - 1; i >= 0; i-- {
		stone := pendant[i]
		r.Spots = append(r.Spots, rosarySpot{Kind: stone.Kind, Piece: stone.Piece})
	}
	pray("crucifix", "sign", 0, 0)
	return r
}
