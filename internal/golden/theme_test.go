package golden_test

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"

	"omm8/internal/golden"
	"omm8/internal/wire"
)

// The recordings' colours, from the M8 they were made on.
var (
	text   = wire.Color{R: 0xE0, G: 0x40, B: 0x60}
	values = wire.Color{R: 0xF0, G: 0xE0, B: 0xC0}
	accent = wire.Color{R: 0xF8, G: 0xC8, B: 0x00}
	empty  = wire.Color{R: 0x20, G: 0x14, B: 0x70}
	bg     = wire.Color{R: 0x08, G: 0x00, B: 0x20}
)

// merge paints one colour as another, as a theme giving two roles the
// same colour does.
func merge(from, to wire.Color) func(wire.Color) wire.Color {
	return func(c wire.Color) wire.Color {
		if c == from {
			return to
		}
		return c
	}
}

// The recordings read the same on an M8 with another theme: omm8 tells
// text, labels, values, the cursor and the accent apart by their colours
// being different, never by what they are.
func TestOtherThemes(t *testing.T) {
	paths, err := filepath.Glob("../../testdata/recordings/*/*.bin")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no recordings: %v", err)
	}
	themes := []struct {
		name  string
		paint func(wire.Color) wire.Color
		// mapLost: the theme leaves no colour of its own to the current
		// view in the view map.
		mapLost bool
	}{
		{"inverted", func(c wire.Color) wire.Color { return wire.Color{R: 255 - c.R, G: 255 - c.G, B: 255 - c.B} }, false},
		{"rotated", func(c wire.Color) wire.Color { return wire.Color{R: c.G, G: c.B, B: c.R} }, false},
		{"values like labels", merge(values, text), false},
		{"empty cells like the background", merge(empty, bg), false},
		{"accent like labels", merge(accent, text), true},
	}
	for _, rec := range paths {
		want, err := golden.Make(rec)
		if err != nil {
			t.Fatal(err)
		}
		byRecord := map[int]golden.Frame{}
		for _, f := range want.Frames {
			byRecord[f.Record] = f
		}
		for _, th := range themes {
			t.Run(filepath.Base(rec)+"/"+th.name, func(t *testing.T) {
				got, err := golden.MakeWith(rec, th.paint)
				if err != nil {
					t.Fatal(err)
				}
				// Frames are compared by record: a theme can change which
				// frames are left out as repeats (the accent is in them).
				bad, compared := 0, 0
				for _, gf := range got.Frames {
					wf, ok := byRecord[gf.Record]
					if !ok {
						continue
					}
					compared++
					g, w := viewOf(t, gf, th.mapLost), viewOf(t, wf, th.mapLost)
					if !reflect.DeepEqual(g, w) || !reflect.DeepEqual(gf.Lines, wf.Lines) {
						if bad++; bad <= 3 {
							t.Errorf("record %d reads differently:\n got  %v\n want %v", gf.Record, g, w)
						}
					}
				}
				if compared < len(want.Frames)*3/4 {
					t.Errorf("only %d of %d frames to compare", compared, len(want.Frames))
				}
			})
		}
	}
}

// viewOf is the view read from a frame, without its map level if lost.
func viewOf(t *testing.T, f golden.Frame, mapLost bool) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(f.View, &v); err != nil {
		t.Fatal(err)
	}
	if mapLost {
		delete(v, "map_level")
	}
	return v
}
