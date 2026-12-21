package mcpserver

import (
	"slices"
	"strings"
	"testing"
	"time"

	"omm8/internal/model"
	"omm8/internal/profile"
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
			"track 1 loops at the empty row 02, back to row 00: its chains from row 04 are not reached",
			"track 4 has no chain on row 00 or above, so it doesn't play: its chains from row 03 are not reached",
		}},
		{1, []string{
			"track 1 loops at the empty row 02, back to row 00: its chains from row 04 are not reached",
			"track 4 has no chain on row 01 or above, so it doesn't play: its chains from row 03 are not reached",
		}},
		{8, []string{
			"track 1 is empty on row 08: it plays rows 04 above instead, over and over",
			"track 2 is empty on row 08: it plays rows 00-02 above instead, over and over",
			"track 4 is empty on row 08: it plays rows 03 above instead, over and over",
		}},
		{4, []string{
			"track 2 is empty on row 04: it plays rows 00-02 above instead, over and over",
			"track 4 is empty on row 04: it plays rows 03 above instead, over and over",
		}},
	} {
		if got := playWarnings(m, 8, c.start); !slices.Equal(got, c.want) {
			t.Errorf("from row %02X:\n got %q\nwant %q", c.start, got, c.want)
		}
	}
	// Rows never seen: nothing is claimed.
	if got := playWarnings(m, 8, 0x20); len(got) != 0 {
		t.Errorf("from an unseen row: %q", got)
	}
}

// m8_play answers with the warnings of the song it starts.
func TestPlayAnswersWarnings(t *testing.T) {
	t.Parallel()
	cs, m8, _ := client(t)
	m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Song[1][0], m.Song[4][0] = 1, 1, 2 // a gap at 02-03
		m.Song[0][1] = 3
		m.Chains[1][0].Phrase, m.Chains[2][0].Phrase, m.Chains[3][0].Phrase = 1, 2, 3
	})
	out := call(t, cs, "m8_play", nil)
	if want := "track 1 loops at the empty row 02, back to row 00: its chains from row 04 are not reached"; !strings.Contains(out, want) {
		t.Errorf("m8_play: %s", out)
	}
	if !m8.Playing() {
		t.Error("the song isn't playing")
	}
}
