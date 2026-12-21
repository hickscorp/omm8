package editor

import (
	"strings"
	"testing"

	"omm8/internal/view"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// songOf is tracks 1-3 of song rows 00-07 as text, "--" for empty.
func songOf(m8 *vm8.M8) string {
	var b strings.Builder
	m8.Do(func(m *vm8.M8) {
		for r := range 8 {
			for t := range 3 {
				if c := m.Song[r][t]; c == vm8.Empty {
					b.WriteString(" --")
				} else {
					b.WriteString(" " + strings.ToUpper(strings.TrimLeft(string("0123456789ABCDEF"[c>>4])+string("0123456789ABCDEF"[c&15]), "")))
				}
			}
			b.WriteString("\n")
		}
	})
	return b.String()
}

func songRig(t *testing.T) *rig {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Song[0][1], m.Song[0][2] = 0x01, 0x02, 0x03
		m.Song[1][0], m.Song[1][1], m.Song[1][2] = 0x04, 0x05, 0x06
		m.Song[2][0], m.Song[2][1] = 0x07, 0x08
	})
	return r
}

// Copies of rows 00-01 inserted at row 01, in tracks 1-2: track 3 stays.
func TestInsertSongRowsCopies(t *testing.T) {
	r := songRig(t)
	ed := r.editor()
	seq := r.model.Seq()
	if _, err := ed.InsertSongRows(1, 0, 2, 1, 2); err != nil {
		r.fail(t, ed, err)
	}
	// The cells the paste moves are omm8's changes, not the player's.
	for _, c := range r.model.ChangesAfter(seq) {
		if c.Source != "omm8" {
			t.Errorf("%s changed by %s", c.Cell, c.Source)
		}
	}
	want := " 01 02 03\n 01 02 06\n 04 05 --\n 04 05 --\n 07 08 --\n -- -- --\n -- -- --\n -- -- --\n"
	if got := songOf(r.m8); got != want {
		t.Fatalf("song:\n%s\nwant\n%s", got, want)
	}
	if n := len(ed.Receipts()); n != 8 {
		t.Errorf("%d receipts, want 8 (rows 01-04 of tracks 1-2): %+v", n, ed.Receipts())
	}
}

// Empty rows inserted at row 01, in every track.
func TestInsertSongRowsBlank(t *testing.T) {
	r := songRig(t)
	ed := r.editor()
	if _, err := ed.InsertSongRows(1, -1, 1, 1, 8); err != nil {
		r.fail(t, ed, err)
	}
	want := " 01 02 03\n -- -- --\n 04 05 06\n 07 08 --\n -- -- --\n -- -- --\n -- -- --\n -- -- --\n"
	if got := songOf(r.m8); got != want {
		t.Fatalf("song:\n%s\nwant\n%s", got, want)
	}
}

// Empty rows inserted where only empty rows follow change nothing.
func TestInsertSongRowsNothingToDo(t *testing.T) {
	r := songRig(t)
	ed := r.editor()
	if _, err := ed.InsertSongRows(0xF0, -1, 2, 1, 8); err != nil {
		r.fail(t, ed, err)
	}
	if got := songOf(r.m8); !strings.HasPrefix(got, " 01 02 03\n 04 05 06\n 07 08 --\n") || len(ed.Receipts()) != 0 {
		t.Fatalf("an insert of empty rows below the song changed it:\n%s%+v", got, ed.Receipts())
	}
	for _, p := range ed.Log {
		if strings.Contains(p, "shift+") {
			t.Fatalf("pressed %s: nothing was to be done", p)
		}
	}
}

// A chain the insert would push past row FF is refused, before any press.
func TestInsertSongRowsKeepsTheEnd(t *testing.T) {
	r := songRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Song[0xFF][1] = 0x09 })
	ed := r.editor()
	_, err := ed.InsertSongRows(0, -1, 1, 1, 8)
	if err == nil || !strings.Contains(err.Error(), "would push chain 09 at row FF track 2 past row FF") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if got := songOf(r.m8); !strings.HasPrefix(got, " 01 02 03\n 04 05 06\n") {
		t.Fatalf("the song changed:\n%s", got)
	}
}

// A move dropped while selecting is caught before the paste: the song is
// unchanged.
func TestInsertSongRowsDroppedMove(t *testing.T) {
	r := songRig(t)
	r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Right: 1} })
	ed := r.editor()
	_, err := ed.InsertSongRows(2, 0, 2, 1, 3)
	if err == nil || !strings.Contains(err.Error(), "the song is unchanged") {
		t.Fatalf("want a failure before the paste, got %v", err)
	}
	if got := songOf(r.m8); !strings.HasPrefix(got, " 01 02 03\n 04 05 06\n 07 08 --\n -- -- --\n") {
		t.Fatalf("the song changed:\n%s", got)
	}
}

// A song read from a row that is not at the top of a page goes on a page
// at a time, not a row at a time.
func TestReadSongUnaligned(t *testing.T) {
	r := songRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Song[0xFF][3] = 0x09 })
	ed := r.editor()
	before := r.m8.Presses()
	song, err := ed.ReadSong(1, 255)
	if err != nil {
		r.fail(t, ed, err)
	}
	if n := r.m8.Presses() - before; n > 60 {
		t.Errorf("%d presses to read the song from row 01", n)
	}
	if len(song) != 3 || song[1][3] != "06" || song[2][2] != "08" || song[0xFF][4] != "09" || song[0] != nil {
		t.Errorf("read %v", song)
	}
}

// A song page with a row left out, or a cell half drawn, isn't whole.
func TestSongPageMissing(t *testing.T) {
	row := func(n int, tracks ...string) view.Row { return view.Row{Row: n, Tracks: tracks} }
	whole := view.View{Rows: []view.Row{row(0, "01", "--"), row(1, "--", "--"), row(2, "0A", "FF")}}
	if got := songPageMissing(whole, 0, 3); got != -1 {
		t.Errorf("whole page: row %d missing", got)
	}
	if got := songPageMissing(view.View{Rows: []view.Row{row(0, "01", "--"), row(2, "--", "--")}}, 0, 3); got != 1 {
		t.Errorf("row 1 left out: got %d", got)
	}
	if got := songPageMissing(view.View{Rows: []view.Row{row(0, "01", "0"), row(1, "--", "--")}}, 0, 2); got != 0 {
		t.Errorf("half-drawn cell: got %d", got)
	}
	if got := songPageMissing(whole, 1, 3); got != -1 {
		t.Errorf("rows 1-2 of a whole page: row %d missing", got)
	}
}
