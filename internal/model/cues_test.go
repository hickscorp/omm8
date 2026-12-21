package model

import (
	"fmt"
	"slices"
	"testing"
)

// A cue pending in live mode shows a second, blinking marker on the cued
// row. The playing row stays the one the track showed before, the cued
// one is reported until it starts, and the blinking isn't taken for loops
// (the 0.4.0 demo's "played 00-01 x45").
func TestCuedRowMarkers(t *testing.T) {
	t.Parallel()
	m := newModel()
	cells := map[[2]int]string{{0, 1}: "01", {1, 1}: "01"}
	song := func(s float64, rows map[int]int, marks map[int][]int) {
		v := songView(cells, 0, 0, "1")
		v.Kind = "live"
		v.SongPlayRows, v.SongMarks = rows, marks
		for tr := range rows {
			v.PlayingTracks = append(v.PlayingTracks, tr)
		}
		for tr := range marks {
			v.PlayingTracks = append(v.PlayingTracks, tr)
		}
		m.Observe(v, at(s), false)
	}
	check := func(what, play, cued string) {
		t.Helper()
		ui := m.UI()
		if got := fmt.Sprint(ui.SongPlayRows); got != play {
			t.Errorf("%s: play rows %s, want %s", what, got, play)
		}
		if got := fmt.Sprint(ui.SongCued); got != cued {
			t.Errorf("%s: cued %s, want %s", what, got, cued)
		}
	}
	// A track seen with two markers before any other frame: unknown.
	song(0.5, nil, map[int][]int{1: {0, 1}})
	check("first frame", "map[]", "map[]")
	cells[[2]int{2, 1}] = "01"
	song(1, map[int]int{1: 1}, nil)
	check("row 01", "map[1:1]", "map[]")
	m.WroteChain(SongKey(2, 1), "01")
	// Row 00 cued: its marker blinks for the rest of row 01.
	for i := range 20 {
		s := 2 + float64(i)/8
		if i%2 == 0 {
			song(s, nil, map[int][]int{1: {0, 1}})
		} else {
			song(s, map[int]int{1: 1}, nil)
		}
		check(fmt.Sprintf("blinking at %.2fs", s), "map[1:1]", "map[1:0]")
	}
	// The cue starts: row 00 plays, then 01, then the row written.
	song(5, map[int]int{1: 0}, nil)
	check("cue started", "map[1:0]", "map[]")
	song(18, map[int]int{1: 1}, nil)
	if got, want := m.Unplayed(), []string{"row 02 track 1: not played; played 00-01 x2 since"}; !slices.Equal(got, want) {
		t.Errorf("before row 02:\n got %q\nwant %q", got, want)
	}
	song(31, map[int]int{1: 2}, nil)
	if got := m.Unplayed(); len(got) != 0 {
		t.Errorf("row 02 played: %q", got)
	}
	// The second marker can be told from the cue known, even when the
	// playing row moved on meanwhile (a quantize longer than a chain).
	song(32, nil, map[int][]int{1: {0, 2}})
	song(32.2, map[int]int{1: 2}, nil)
	song(45, nil, map[int][]int{1: {0, 3}})
	check("next row, cue pending", "map[1:3]", "map[1:0]")
	// Stopped: no marker, no cue.
	song(46, nil, nil)
	check("stopped", "map[]", "map[]")
}
