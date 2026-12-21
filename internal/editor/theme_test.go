package editor

import (
	"fmt"
	"testing"

	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// themes are other looks the M8 can be given (THEME in the project view):
// omm8 reads by shapes and colour differences, not by colour values.
var themes = map[string]map[wire.Color]wire.Color{
	"light": {
		vm8.ColorBG: {R: 0xF0, G: 0xF0, B: 0xE8}, vm8.ColorText: {R: 0x20, G: 0x20, B: 0x20},
		vm8.ColorAccent: {R: 0xC0, G: 0x00, B: 0x00}, vm8.ColorCursor: {R: 0xA0, G: 0xC0, B: 0xFF},
		vm8.ColorLabel: {R: 0x60, G: 0x60, B: 0x60}, vm8.ColorRowAccent: {R: 0x00, G: 0x60, B: 0xC0},
	},
	"one colour": {
		vm8.ColorAccent: vm8.ColorText, vm8.ColorRowAccent: vm8.ColorText, vm8.ColorLabel: vm8.ColorText,
	},
	"dark blue": { // the theme the M8 was measured with
		vm8.ColorBG: {R: 0x08, G: 0x00, B: 0x20}, vm8.ColorText: {R: 0xE0, G: 0x40, B: 0x60},
		vm8.ColorAccent: {R: 0xF8, G: 0xC8, B: 0x00}, vm8.ColorCursor: {R: 0x20, G: 0x14, B: 0x70},
	},
}

// Writing and reading the song, a chain and a phrase work in every theme.
func TestThemes(t *testing.T) {
	for name, theme := range themes {
		t.Run(name, func(t *testing.T) {
			r := newThemedRig(t, theme)
			ed := r.editor()
			if _, err := ed.SetSong(map[SongCell]*int{{0x12, 3}: ptr(5), {0, 1}: ptr(0x21)}); err != nil {
				r.fail(t, ed, err)
			}
			if r.m8.Song[0x12][2] != 5 || r.m8.Song[0][0] != 0x21 {
				t.Fatalf("song cells %d %d", r.m8.Song[0x12][2], r.m8.Song[0][0])
			}
			ed = r.editor()
			if _, err := ed.SetChain(5, map[int]ChainRow{0: {Phrase: ptr("03"), Transpose: ptr("0C")}, 2: {Phrase: ptr("1F")}}, false, false); err != nil {
				r.fail(t, ed, err)
			}
			if c := r.m8.Chains[5]; c[0].Phrase != 3 || c[0].Transpose != 0x0C || c[2].Phrase != 0x1F {
				t.Fatalf("chain 05 rows %v", c[:3])
			}
			ed = r.editor()
			if _, err := ed.SetPhrase(3, map[int]Step{0: {Note: ptr("C-4"), Volume: ptr("64"), FX: []*FX{{"ARP", "37"}}}, 4: {Note: ptr("OFF")}}, false, false); err != nil {
				r.fail(t, ed, err)
			}
			if p := r.m8.Phrases[3]; p[0].Note != 48 || p[0].Volume != 0x64 || p[4].Note != vm8.Off {
				t.Fatalf("phrase 03 rows %v", p[:5])
			}
			ed = r.editor()
			song, err := ed.ReadSong(0x10, 4)
			if err != nil || song[0x12][3] != "05" {
				t.Fatalf("song read: %v %v", song, err)
			}
			g, err := ed.ReadGrid("phrase", 3)
			if err != nil || g.Rows["0"]["note"] != "C-4" || g.Rows["0"]["fx1"] != "ARP37" {
				t.Fatalf("phrase read: %+v %v", g, err)
			}
			// The same phrase again writes nothing: the screen was read right.
			ed = r.editor()
			if _, err := ed.SetPhrase(3, map[int]Step{0: {Note: ptr("C-4"), Volume: ptr("64")}}, false, false); err != nil {
				r.fail(t, ed, err)
			}
			if rs := ed.Receipts(); len(rs) != 0 {
				t.Errorf("a repeated write wrote %v", rs)
			}
			// The views off the main row: omm8 opens each and finds its way
			// back, which the view map alone can't show in one colour.
			r.m8.Do(func(m *vm8.M8) { m.Pool[0].Name = "KICK" })
			for name, read := range map[string]func(*Editor) error{
				"effect settings": func(ed *Editor) error { _, err := ed.ReadEffects(); return err },
				"scale":           func(ed *Editor) error { _, err := ed.ReadScale(2); return err },
				"pool":            func(ed *Editor) error { _, err := ed.ReadPool(); return err },
				"modulators": func(ed *Editor) error { // opened and left open: GotoView must find the way back
					if _, err := ed.GotoNumbered("instrument", 0); err != nil {
						return err
					}
					_, err := ed.openMods()
					return err
				},
				"groove": func(ed *Editor) error { _, err := ed.OpenGroove(1); return err },
			} {
				ed = r.editor()
				if err := read(ed); err != nil {
					r.fail(t, ed, fmt.Errorf("%s: %w", name, err))
				}
				if _, err := ed.GotoView("song"); err != nil {
					r.fail(t, ed, fmt.Errorf("back from %s: %w", name, err))
				}
			}
		})
	}
}
