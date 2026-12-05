package main

import (
	"testing"
	"time"
)

func testRules(t *testing.T) Rules {
	loc, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatal(err)
	}
	return Rules{
		Loc: loc, Slot: 60 * time.Minute, Step: 30 * time.Minute, Buffer: 15 * time.Minute,
		Windows: map[time.Weekday][]Window{
			1: {{420, 540}, {990, 1080}}, 2: {{420, 540}, {990, 1080}},
			3: {{420, 540}, {990, 1080}}, 4: {{420, 540}, {990, 1080}},
			5: {{420, 540}},
		},
		MinNotice:   12 * time.Hour,
		HorizonDays: 14,
	}
}

func TestSkipsWeekendsAndRespectsNotice(t *testing.T) {
	r := testRules(t)
	// Friday 2026-12-04 20:00 Warsaw: notice pushes the first slot to Monday 7:00 (Saturday and Sunday are off).
	now := time.Date(2026, 12, 4, 20, 0, 0, 0, r.Loc)
	c := r.Candidates(now)
	if got := c[0]; !got.Equal(time.Date(2026, 12, 7, 7, 0, 0, 0, r.Loc)) {
		t.Fatalf("first slot = %v", got)
	}
	for _, s := range c {
		if wd := s.In(r.Loc).Weekday(); wd == time.Saturday || wd == time.Sunday {
			t.Fatalf("weekend slot %v", s)
		}
	}
}

func TestSlotsPerDayAcrossDST(t *testing.T) {
	r := testRules(t)
	// DST ends on 2026-10-25 (Sunday). Monday the 26th has 7:00, 7:30, 8:00, 16:30 and 17:00. Friday the 30th has 7:00, 7:30 and 8:00.
	now := time.Date(2026, 10, 23, 0, 0, 0, 0, r.Loc)
	want := map[string]int{"2026-10-26": 5, "2026-10-30": 3}
	for _, d := range r.GroupByDay(r.Candidates(now)) {
		if n, ok := want[d.Date]; ok && len(d.Slots) != n {
			t.Fatalf("slots on %s = %d, want %d", d.Date, len(d.Slots), n)
		}
	}
}

func TestBufferBlocksNeighbours(t *testing.T) {
	r := testRules(t)
	now := time.Date(2026, 12, 4, 0, 0, 0, 0, r.Loc)
	at := func(h, m int) time.Time { return time.Date(2026, 12, 7, h, m, 0, 0, r.Loc) }
	busy := []Interval{{at(8, 50), at(9, 30)}}
	free := map[time.Time]bool{}
	for _, s := range r.Free(r.Candidates(now), busy) {
		free[s] = true
	}
	if free[at(8, 0)] {
		t.Fatal("8:00 slot ends 9:00 and must be blocked by the 8:50 event")
	}
	if !free[at(7, 0)] || !free[at(16, 30)] {
		t.Fatal("7:00 and 16:30 must stay free")
	}
	busy = []Interval{{at(9, 10), at(10, 0)}}
	free = map[time.Time]bool{}
	for _, s := range r.Free(r.Candidates(now), busy) {
		free[s] = true
	}
	if free[at(8, 0)] {
		t.Fatal("8:00 slot plus 15 minute buffer reaches 9:15 and must be blocked by a 9:10 event")
	}
}
