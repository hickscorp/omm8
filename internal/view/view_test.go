package view_test

import (
	"fmt"
	"testing"

	"omm8/internal/golden"
	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// TestNoteName checks NoteName, and that NoteNumber reads its names back.
func TestNoteName(t *testing.T) {
	for n, want := range map[int]string{0: "C-0", 48: "C-4", 49: "C#4", 127: "G-A", -1: ""} {
		if got := view.NoteName(n); got != want {
			t.Errorf("NoteName(%d) = %q, want %q", n, got, want)
		}
		if n >= 0 {
			if back, ok := view.NoteNumber(want); !ok || back != n {
				t.Errorf("NoteNumber(%q) = %d, %v", want, back, ok)
			}
		}
	}
}

// TestLayoutWithoutGridRows reads real screens with a layout that has no
// grid rows.
func TestLayoutWithoutGridRows(t *testing.T) {
	// A layout without grid rows reads no rows from a real song screen,
	// and does not panic.
	paths, err := golden.Recordings("../../testdata/recordings")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no recordings: %v", err)
	}
	lay := profile.Fallback().Firmware.Layout
	lay.GridRows = 0
	songs := 0
	_, _, err = golden.Replay(paths[0], func(f golden.Frame, s *raster.Screen) {
		if view.Parse(s).Kind != "song" {
			return
		}
		songs++
		if v := view.ParseWith(s, &lay); len(v.Rows) != 0 {
			t.Fatalf("record %d: rows %v", f.Record, v.Rows)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if songs == 0 {
		t.Fatalf("no song screen in %s", paths[0])
	}
}

// TestValueWordsInTheLabelsColour checks that a word of a value drawn in
// the labels' colour stays in the value.
func TestValueWordsInTheLabelsColour(t *testing.T) {
	// SHAPE 00PULSE 12%: the M8 draws PULSE in the labels' colour, touching
	// 00. It belongs to the value, not a label of its own.
	p := profile.Fallback()
	s := raster.NewScreen(raster.ConfigFor(p))
	cell := p.Hardware.Fonts[0].Cell
	label, value := wire.Color{R: 0x60, G: 0x60, B: 0xFF}, wire.Color{R: 0xFF, G: 0xFF, B: 0xFF}
	draw := func(row, col int, text string, fg wire.Color) {
		for i, ch := range []byte(text) {
			s.Apply(wire.DrawChar{Char: ch, X: (col + i) * cell.X, Y: row * cell.Y, FG: fg})
		}
	}
	for i, l := range []string{"TYPE", "SHAPE", "SIZE", "MULT", "WARP"} {
		draw(5+2*i, 1, l, label)
	}
	draw(5, 9, "WAVSYNTH", value)
	draw(7, 9, "00", value)
	draw(7, 11, "PULSE", label)
	draw(7, 17, "12%", value)
	draw(9, 9, "20", value)
	draw(11, 9, "00", value)
	draw(13, 9, "00", value)
	params := view.ParamLayout(s, &p.Firmware.Layout)
	if got := params["SHAPE"].Value; got != "00PULSE 12%" {
		t.Errorf("SHAPE %q", got)
	}
	if _, ok := params["PULSE"]; ok {
		t.Errorf("PULSE read as a label: %v", params)
	}
}

// TestMultiCell checks which values are several cells side by side.
func TestMultiCell(t *testing.T) {
	for value, want := range map[string]bool{
		"80/00 80/00 80/00 80/00": true, "01.00 01.00 14.00 01.00": true, "3F 00": true,
		"00PULSE 12%": false, "03SQUARE SOFT": false, "80/00": false, "120.00": false, "": false,
	} {
		if got := view.MultiCell(value); got != want {
			t.Errorf("MultiCell(%q) = %v", value, got)
		}
	}
}

// The character picker of a name has no title: it is known by its bottom
// row, RANDOM and the layout switch.
func TestCharPicker(t *testing.T) {
	p := profile.Fallback()
	s := raster.NewScreen(raster.ConfigFor(p))
	cell := p.Hardware.Fonts[0].Cell
	white := wire.Color{R: 0xFF, G: 0xFF, B: 0xFF}
	draw := func(row, col int, text string) {
		for i, ch := range []byte(text) {
			s.Apply(wire.DrawChar{Char: ch, X: (col + i) * cell.X, Y: row * cell.Y, FG: white})
		}
	}
	draw(9, 4, "1 2 3 4 5 6 7 8 9 0")
	draw(11, 4, "Q W E R T Y U I O P")
	if v := view.Parse(s); v.Kind != "unknown" {
		t.Fatalf("keys alone read as %s", v.Kind)
	}
	draw(17, 4, "RANDOM      QWERTY>")
	if v := view.Parse(s); v.Kind != "charpicker" {
		t.Errorf("read as %s", v.Kind)
	}
}

// The modulators view repeats its labels in each block: each is named
// after its block's head.
func TestRepeatedLabels(t *testing.T) {
	p := profile.Fallback()
	s := raster.NewScreen(raster.ConfigFor(p))
	cell := p.Hardware.Fonts[0].Cell
	label, value := wire.Color{R: 0x60, G: 0x60, B: 0xFF}, wire.Color{R: 0xFF, G: 0xFF, B: 0xFF}
	draw := func(row, col int, text string, fg wire.Color) {
		for i, ch := range []byte(text) {
			s.Apply(wire.DrawChar{Char: ch, X: (col + i) * cell.X, Y: row * cell.Y, FG: fg})
		}
	}
	draw(3, 1, "INST. MODS 02", value)
	for _, b := range []struct {
		row    int
		labels []string
	}{{5, []string{"MOD1", "DEST", "AMT", "ATK", "HOLD", "DEC"}}, {13, []string{"MOD2", "DEST", "AMT", "ATK", "HOLD", "DEC"}}} {
		for i, l := range b.labels {
			draw(b.row+i, 1, l, label)
			draw(b.row+i, 6, fmt.Sprintf("%02X", b.row+i), value)
		}
	}
	params := view.ParamLayout(s, &p.Firmware.Layout)
	for name, want := range map[string]string{"MOD1": "05", "MOD1 DEC": "0A", "MOD2 DEC": "12", "MOD2 DEST": "0E"} {
		if got := params[name].Value; got != want {
			t.Errorf("%s = %q, want %q (all: %v)", name, got, want, params)
		}
	}
	if _, ok := params["DEC"]; ok {
		t.Error("a bare DEC is left")
	}
	// MOD2 an LFO: its block has no DEC, and MOD1's stays "MOD1 DEC".
	for i, l := range []string{"MOD2", "DEST", "AMT", "OSC", "TRIG", "FREQ"} {
		draw(13+i, 1, l+"    "[len(l)-1:], label)
	}
	params = view.ParamLayout(s, &p.Firmware.Layout)
	for _, name := range []string{"MOD1 DEC", "MOD1 ATK", "MOD2 FREQ"} {
		if _, ok := params[name]; !ok {
			t.Errorf("no %s: %v", name, params)
		}
	}
	// On a view not laid out in blocks, a label's first showing keeps its
	// name, and a later one is named after its head.
	draw(3, 1, "INSTRUMENT 02", value)
	params = view.ParamLayout(s, &p.Firmware.Layout)
	for name, want := range map[string]string{"DEST": "06", "MOD2 DEST": "0E", "DEC": "0A", "MOD1": "05"} {
		if got := params[name].Value; got != want {
			t.Errorf("%s = %q, want %q (all: %v)", name, got, want, params)
		}
	}
}

// TestParseNote checks the spellings of notes agents may write.
func TestParseNote(t *testing.T) {
	for in, want := range map[string]int{
		"C-4": 48, "c-4": 48, "C4": 48, "C#4": 49, "C#-4": 49, "D#-4": 51, "d#4": 51,
		"Eb4": 51, "EB4": 51, "eb-4": 51, "Bb3": 46, "BB-3": 46, "B-3": 47, "B3": 47,
		"Cb4": 47, "G-A": 127, "C-0": 0, " A-2 ": 33,
	} {
		if got, ok := view.ParseNote(in); !ok || got != want {
			t.Errorf("ParseNote(%q) = %d %v, want %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "C", "H-4", "C-44", "C##4", "Cb0", "G#A", "OFF", "C-Z"} {
		if n, ok := view.ParseNote(in); ok {
			t.Errorf("ParseNote(%q) = %d, want refused", in, n)
		}
	}
}

// Summary gives the row as m8_state does, decimal, with its hex on a grid
// or a list, and no column for a cursor without one: the effect settings
// read "row 11 None 'EQ'" (p-11).
func TestSummary(t *testing.T) {
	for _, c := range []struct {
		v    view.View
		want string
	}{
		{view.View{Kind: "effect settings", CursorRow: new(17), CursorText: new("EQ")}, "EFFECT SETTINGS, cursor row 17 'EQ'"},
		{view.View{Kind: "song", CursorRow: new(31), CursorColumn: new("track2"), CursorText: new("01"), Rows: []view.Row{{Row: 31}}},
			"SONG, cursor row 31 (1F) track2 '01'"},
		{view.View{Kind: "phrase", Number: new(3), CursorRow: new(4), CursorColumn: new("note"), CursorText: new("C-4"), Rows: []view.Row{{Row: 4}}},
			"PHRASE 03, cursor row 4 note 'C-4'"},
		{view.View{Kind: "mixer"}, "MIXER, cursor ?"},
	} {
		if got := c.v.Summary(); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// TestCuedRowMarkers reads a live view with a cue pending, as the M8
// draws it (Model:02, firmware 6.6.5): tracks 1 and 2 play row 22 and
// have row 20 cued, whose markers blink beside the playing ones in the
// same colour. Their play rows can't be told from one screen.
func TestCuedRowMarkers(t *testing.T) {
	p := profile.Fallback()
	s := raster.NewScreen(raster.ConfigFor(p))
	cell := p.Hardware.Fonts[0].Cell
	fg := wire.Color{R: 0xF8, G: 0xC8}
	for row, text := range map[int]string{
		3: " LIVE (SHIFT+LEFT TO EXIT)",
		5: "    1  2  3  4  5  6  7  8        T>075",
		6: " 20>01>02 -- -- -- -- -- --",
		7: " 21 01 02 -- -- -- -- -- --",
		8: " 22>01>02 -- -- -- -- -->--",
		9: " 23 01 02 -- -- -- -- -- --",
	} {
		for i, ch := range []byte(text) {
			if ch != ' ' {
				s.Apply(wire.DrawChar{Char: ch, X: i * cell.X, Y: row * cell.Y, FG: fg})
			}
		}
	}
	v := view.Parse(s)
	if v.Kind != "live" {
		t.Fatalf("kind %q", v.Kind)
	}
	if got, want := fmt.Sprint(v.SongMarks), "map[1:[32 34] 2:[32 34]]"; got != want {
		t.Errorf("SongMarks = %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(v.SongPlayRows), "map[8:34]"; got != want {
		t.Errorf("SongPlayRows = %s, want %s", got, want)
	}
	if got, want := fmt.Sprint(v.PlayingTracks), "[1 2 8]"; got != want {
		t.Errorf("PlayingTracks = %s, want %s", got, want)
	}
}
