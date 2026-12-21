package model

import (
	"slices"
	"testing"
)

// A chain omm8 puts in the song is listed until its track's marker
// arrives on it; overwritten, it is forgotten.
func TestUnplayed(t *testing.T) {
	t.Parallel()
	m := newModel()
	cells := map[[2]int]string{{0, 2}: "01", {1, 2}: "01", {4, 2}: "05", {6, 3}: "06"}
	song := func(s float64, rows map[int]int) {
		v := songView(cells, 0, 0, "1")
		v.SongPlayRows = rows
		m.Observe(v, at(s), false)
	}
	song(1, map[int]int{2: 1})
	m.WroteChain(SongKey(4, 2), "05")
	m.WroteChain(SongKey(6, 3), "06")
	if got, want := m.Unplayed(), []string{
		"row 04 track 2: not observed (no song view since)",
		"row 06 track 3: not observed (no song view since)",
	}; !slices.Equal(got, want) {
		t.Fatalf("after the write:\n got %q\nwant %q", got, want)
	}
	// Track 2 loops on rows 00-01, three times through.
	for i, r := range []int{0, 1, 0, 1, 0, 1} {
		song(2+float64(i), map[int]int{2: r})
	}
	if got, want := m.Unplayed(), []string{
		"row 04 track 2: not played; played 00-01 x3 since",
		"row 06 track 3: not played; track not seen playing since",
	}; !slices.Equal(got, want) {
		t.Fatalf("looping:\n got %q\nwant %q", got, want)
	}
	// The marker arrives on row 04: played. The user overwrites row 06.
	cells[[2]int{6, 3}] = "07"
	song(10, map[int]int{2: 4})
	if got := m.Unplayed(); len(got) != 0 {
		t.Errorf("played and overwritten: %q", got)
	}
}
