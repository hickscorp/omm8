package raster

import (
	"image"
	"reflect"
	"testing"

	"omm8/internal/profile"
	"omm8/internal/wire"
)

var (
	black = wire.Color{}
	white = wire.Color{R: 255, G: 255, B: 255}
	blue  = wire.Color{G: 120, B: 255}
)

// An unknown font: 12x16 cells, origin y=2. Nothing tells the screen.
func unknownFont() *Screen {
	return NewScreen(Config{Size: image.Pt(480, 320), Cursor: profile.Default.Hardware[0].Cursor})
}

// text draws str on the unknown font's grid, from column col of row row.
func text(s *Screen, str string, col, row int) {
	for i := range len(str) {
		s.Apply(wire.DrawChar{Char: str[i], X: (col + i) * 12, Y: row*16 + 2, FG: white, BG: black})
	}
}

// TestInferredGrid checks that the grid of an unknown font is inferred from
// where characters are drawn.
func TestInferredGrid(t *testing.T) {
	s := unknownFont()
	s.Apply(wire.DrawRect{W: 480, H: 320, Color: black})
	text(s, "PHRASE 00", 1, 0)
	text(s, "N   V  I", 3, 2)
	text(s, "0 C-4 64 00", 1, 3)
	text(s, "1 --- -- --", 1, 5)
	m, ok := s.Metrics()
	if !ok || m != (Metrics{12, 16, 0, 2}) {
		t.Fatalf("metrics %+v", m)
	}
	want := []string{" PHRASE 00", "", "   N   V  I", " 0 C-4 64 00", "", " 1 --- -- --"}
	if got := s.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("lines %q", got)
	}
}

// TestEraseAndCursor checks that background rectangles erase text and that
// the cursor's brackets frame its cells.
func TestEraseAndCursor(t *testing.T) {
	s := NewScreen(DefaultConfig()) // 12x14
	s.Apply(wire.DrawRect{W: 480, H: 320, Color: black})
	for i, ch := range []byte("C-4") {
		s.Apply(wire.DrawChar{Char: ch, X: (3 + i) * 12, Y: 6 * 14, FG: white, BG: black})
	}
	// Bracket corners around columns 3-5 of row 6.
	x0, y0, x1, y1 := 3*12, 6*14, 6*12, 7*14
	for _, p := range [][2]int{{x0, y0}, {x1 - 3, y0}, {x0, y1 - 1}, {x1 - 3, y1 - 1}} {
		s.Apply(wire.DrawRect{X: p[0], Y: p[1], W: 3, H: 1, Color: blue})
	}
	cur := s.Cursor()
	if len(cur) != 1 || cur[0].Row != 6 || cur[0].ColStart != 3 || cur[0].ColEnd != 5 || cur[0].Text != "C-4" {
		t.Fatalf("cursor %+v", cur)
	}
	if a, ok := s.AccentColor(); !ok || a != white {
		t.Fatalf("accent %v %v", a, ok)
	}
	// A tiny background rectangle erases a corner, never text.
	s.Apply(wire.DrawRect{X: x0, Y: y0, W: 3, H: 1, Color: black})
	if s.Lines()[6] != "   C-4" {
		t.Fatalf("tiny rect erased text: %q", s.Lines())
	}
	// A cell-sized one erases the character under it.
	s.Apply(wire.DrawRect{X: 4 * 12, Y: 6 * 14, W: 12, H: 14, Color: black})
	if s.Lines()[6] != "   C 4" {
		t.Fatalf("erase: %q", s.Lines()[6])
	}
}

// An EQ editor draws its curve in the cursor's colour, with bars of the
// size of a corner's here and there: they are no cursor, and don't widen
// it (seen on 6.6.5: eight cursor lines, rows 11-17, while it showed).
func TestCurveIsNoCursor(t *testing.T) {
	s := NewScreen(DefaultConfig()) // 12x14
	s.Apply(wire.DrawRect{W: 480, H: 320, Color: black})
	for r, line := range map[int]string{16: "LOW        MID", 17: "00.00      00.00"} {
		for i, ch := range []byte(line) {
			s.Apply(wire.DrawChar{Char: ch, X: (7 + i) * 12, Y: r * 14, FG: white, BG: black})
		}
	}
	// The corners around columns 7-11 of row 17, as on the M8.
	for _, p := range [][2]int{{80, 239}, {143, 239}, {80, 254}, {143, 254}} {
		s.Apply(wire.DrawRect{X: p[0], Y: p[1], W: 3, H: 1, Color: blue})
	}
	// The curve's bars, from the DELAY EQ (eq-editors.bin, record 5419).
	for _, p := range [][2]int{{245, 163}, {248, 162}, {431, 159}, {434, 160}} {
		s.Apply(wire.DrawRect{X: p[0], Y: p[1], W: 3, H: 1, Color: blue})
	}
	cur := s.Cursor()
	if len(cur) != 1 || cur[0].Row != 17 || cur[0].ColStart != 7 || cur[0].ColEnd != 11 || cur[0].Text != "00.00" {
		t.Fatalf("cursor %+v", cur)
	}
}

// rects lists the rectangles kept, oldest first.
func rects(s *Screen) [][5]any {
	var out [][5]any
	s.Rects(func(x, y, w, h int, c wire.Color) bool {
		out = append(out, [5]any{x, y, w, h, c})
		return true
	})
	return out
}

// The M8 wipes a view one pixel row at a time, with full-width background
// rectangles: a line crossing those rows goes with them, though none
// covers it whole (the PROJECT view showed the previous view's column
// lines, s1.rec at 131 s, until this was so).
func TestRowWipeErasesLines(t *testing.T) {
	s := NewScreen(DefaultConfig())
	s.Apply(wire.DrawRect{W: 480, H: 320, Color: black})
	s.Apply(wire.DrawRect{X: 17, Y: 86, W: 1, H: 140, Color: blue})
	s.Apply(wire.DrawRect{X: 458, Y: 178, W: 1, H: 2, Color: white})
	s.Apply(wire.DrawRect{X: 40, Y: 40, W: 3, H: 1, Color: white}) // above the wipe
	for y := 85; y < 240; y++ {
		s.Apply(wire.DrawRect{X: 0, Y: y, W: 480, H: 1, Color: black})
	}
	if got, want := rects(s), [][5]any{{40, 40, 3, 1, white}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after the wipe: %v, want %v", got, want)
	}
}

// A background rectangle over part of another leaves the rest of it, in
// its place among the others.
func TestEraseLeavesTheRest(t *testing.T) {
	s := NewScreen(DefaultConfig())
	s.Apply(wire.DrawRect{W: 480, H: 320, Color: black})
	s.Apply(wire.DrawRect{X: 10, Y: 10, W: 10, H: 10, Color: blue})
	s.Apply(wire.DrawRect{X: 100, Y: 100, W: 3, H: 1, Color: white})
	s.Apply(wire.DrawRect{X: 12, Y: 12, W: 4, H: 4, Color: black}) // a hole
	want := [][5]any{
		{10, 10, 10, 2, blue}, // above
		{10, 12, 2, 4, blue},  // left
		{16, 12, 4, 4, blue},  // right
		{10, 16, 10, 4, blue}, // below
		{100, 100, 3, 1, white},
	}
	if got := rects(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

// TestSystemInfoConfigures checks that a SystemInfo resolves the profile,
// resizes the screen and clears it.
func TestSystemInfoConfigures(t *testing.T) {
	s := NewScreen(DefaultConfig())
	text(s, "X", 0, 0)
	s.Apply(wire.SystemInfo{Hardware: uint8(profile.Model01), Firmware: wire.Version{Major: 6, Minor: 6, Patch: 5}, Font: 0})
	if s.Size() != image.Pt(320, 240) || s.Profile == nil || s.Profile.Verified() {
		t.Fatalf("size %v profile %v", s.Size(), s.Profile)
	}
	if len(s.Lines()) != 0 {
		t.Fatal("a new SystemInfo should clear the screen")
	}
}

// TestOmapOrder checks that the ordered map keeps insertion order through
// updates, deletes and compaction.
func TestOmapOrder(t *testing.T) {
	m := newOmap[string, int]()
	m.Set("a", 1)
	m.Set("b", 2)
	m.Set("a", 3) // keeps its place
	m.Delete("b")
	m.Set("b", 4) // moves to the end
	var keys []string
	m.All(func(k string, _ int) bool { keys = append(keys, k); return true })
	if !reflect.DeepEqual(keys, []string{"a", "b"}) {
		t.Fatal(keys)
	}
	for i := range 500 { // compaction keeps the order
		m.Set(string(rune('c'+i%20))+string(rune(i)), i)
		if i%2 == 0 {
			m.Delete(string(rune('c'+i%20)) + string(rune(i)))
		}
	}
	if k, _ := m.First(); k != "a" {
		t.Fatal(k)
	}
}
