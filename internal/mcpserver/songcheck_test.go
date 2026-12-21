package mcpserver

import (
	"slices"
	"strings"
	"testing"
	"time"

	"omm8/internal/model"
	"omm8/internal/profile"
	"omm8/internal/songflow"
	"omm8/internal/view"
	"omm8/internal/vm8"
)

// seenSong is a model that has seen song rows 00-0F with these chains, by
// (row, track).
func seenSong(cells map[[2]int]string) *model.Model {
	lay := profile.Fallback().Firmware.Layout
	m := model.New(&lay)
	cursor, column, text := 0, "1", "--"
	v := view.View{Kind: "song", CursorRow: &cursor, CursorColumn: &column, CursorText: &text}
	for r := range 16 {
		row := view.Row{Row: r}
		for t := 1; t <= 8; t++ {
			c := "--"
			if x, ok := cells[[2]int{r, t}]; ok {
				c = x
			}
			row.Tracks = append(row.Tracks, c)
		}
		v.Rows = append(v.Rows, row)
	}
	m.Observe(v, time.Now(), false)
	return m
}

func TestPlayWarnings(t *testing.T) {
	t.Parallel()
	cells := map[[2]int]string{
		{0, 1}: "00", {1, 1}: "01", {4, 1}: "02", // a gap at 02-03
		{0, 2}: "03", {1, 2}: "03", {2, 2}: "03", // ends at 03, nothing below
		{3, 4}: "04", // nothing on row 00
	}
	for r := range 16 {
		cells[[2]int{r, 5}] = "05" // filled past what was seen: not checked
	}
	m := seenSong(cells)
	for _, c := range []struct {
		start int
		want  []string
	}{
		{0, []string{
			"track 1: loops at empty row 02 back to row 00, chains from row 04 not played (song rows); flow FX not checked: chains 00 01 unseen",
			"track 4: no chain on row 00 or above, silent; chains from row 03 not played (song rows)",
		}},
		{1, []string{
			"track 1: loops at empty row 02 back to row 00, chains from row 04 not played (song rows); flow FX not checked: chains 00 01 unseen",
			"track 4: no chain on row 01 or above, silent; chains from row 03 not played (song rows)",
		}},
		{8, []string{
			"track 1: empty on row 08, plays rows 04 instead (song rows), which may end playback; flow FX not checked: chains 02 unseen",
			"track 2: empty on row 08, plays rows 00-02 instead (song rows), which may end playback; flow FX not checked: chains 03 unseen",
			"track 4: empty on row 08, plays rows 03 instead (song rows), which may end playback; flow FX not checked: chains 04 unseen",
		}},
		{4, []string{
			"track 2: empty on row 04, plays rows 00-02 instead (song rows), which may end playback; flow FX not checked: chains 03 unseen",
			"track 4: empty on row 04, plays rows 03 instead (song rows), which may end playback; flow FX not checked: chains 04 unseen",
		}},
	} {
		if got := playWarnings(m, 8, c.start, false); !slices.Equal(got, c.want) {
			t.Errorf("from row %02X:\n got %q\nwant %q", c.start, got, c.want)
		}
	}
	// Rows never seen: nothing is claimed.
	if got := playWarnings(m, 8, 0x20, false); len(got) != 0 {
		t.Errorf("from an unseen row: %q", got)
	}
}

// m8_play answers with the warnings of the song it starts, naming the
// flow effects in the loop's phrases omm8 has seen.
func TestPlayAnswersWarnings(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	sng := slices.IndexFunc(profile.Fallback().Firmware.FX, func(f profile.FXCommand) bool { return f.Name == "SNG" })
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Song[1][0], m.Song[4][0] = 1, 1, 2 // a gap at 02-03
		m.Song[0][1] = 3
		m.Chains[1][0].Phrase, m.Chains[2][0].Phrase, m.Chains[3][0].Phrase = 1, 2, 3
		m.Phrases[1][7].FX[1] = vm8.FX{Command: sng, Value: 4}
	})
	// A read under load can catch a grid half drawn, and the model then
	// lacks rows (the warning says "not checked"): read again until it
	// has them all.
	for _, what := range []string{"chain", "phrase"} {
		for try := 0; ; try++ {
			call(t, cs, "m8_read", map[string]any{"what": what, "number": "01", "refresh": try > 0})
			if g, ok := s.model.Grid(what, 1); ok && !g.Stale && len(g.Rows) == 16 {
				break
			}
			if try == 4 {
				t.Fatalf("the model doesn't have %s 01 whole after 5 reads", what)
			}
		}
	}
	for try := 0; ; try++ {
		call(t, cs, "m8_read", map[string]any{"what": "song", "rows": 5, "refresh": try > 0})
		known := true
		for r := range 5 {
			_, ok := songflow.Chain(s.model, r, 1)
			known = known && ok
		}
		if known {
			break
		}
		if try == 4 {
			t.Fatal("the model doesn't have song rows 00-04 after 5 reads")
		}
	}
	out := call(t, cs, "m8_play", nil)
	if want := "track 1: loops at empty row 02 back to row 00, chains from row 04 not played (song rows); flow FX: SNG 04: phrase 01 step 7"; !strings.Contains(out, want) {
		t.Errorf("m8_play: %s", out)
	}
	if !m8.Playing() {
		t.Error("the song isn't playing")
	}
}

// A song write notes a chain put outside a playing track's loop, and an
// emptied cell that ends a block; m8_state lists the chain until the
// track plays it.
func TestSongWriteFlow(t *testing.T) {
	t.Parallel()
	cs, m8, s := client(t)
	s.turns.Recent = 0 // the player is away: the cursor stays in the song view
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Song[1][0], m.Song[2][0] = 1, 1, 1
		m.PlayRows = map[int]int{1: 0}
	})
	out := call(t, cs, "m8_set_song", map[string]any{"cells": []map[string]any{{"row": "05", "track": 1, "chain": "02"}}})
	if want := "track 1: chains on rows 05 outside its loop, rows 00-02 (song rows); flow FX not checked: chains 01 unseen"; !strings.Contains(out, want) {
		t.Errorf("outside the loop: %s", out)
	}
	state := func(want string) {
		t.Helper()
		if out := call(t, cs, "m8_state", nil); !strings.Contains(out, want) {
			t.Errorf("m8_state, want %q:\n%s", want, out)
		}
	}
	state(`"unplayed": ["row 05 track 1: not played; played 00 since"]`)
	m8.Do(func(m *vm8.M8) { m.PlayRows = map[int]int{1: 2} })
	state(`"row 05 track 1: not played; played 00 02 since"`)
	m8.Do(func(m *vm8.M8) { m.PlayRows = map[int]int{1: 0} })
	state(`"row 05 track 1: not played; played 00 02 x2 since"`)
	m8.Do(func(m *vm8.M8) { m.PlayRows = map[int]int{1: 5} })
	state(`"unplayed": null`)

	out = call(t, cs, "m8_set_song", map[string]any{"cells": []map[string]any{{"row": "01", "track": 1, "chain": ""}}})
	if want := "track 1: empty row 01 ends rows 00, chains from row 02 not played from them (song rows); flow FX not checked: chains 01 unseen"; !strings.Contains(out, want) {
		t.Errorf("a split: %s", out)
	}
}
