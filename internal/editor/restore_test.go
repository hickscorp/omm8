package editor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"omm8/internal/view"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// A player off the main row gets their view and cursor back after an
// action that took the M8 to the song view.
func TestRestoreOffMainRow(t *testing.T) {
	for name, open := range map[string]func(*Editor) (view.View, error){
		"project": func(ed *Editor) (view.View, error) { return ed.gotoProjectItem("PROJECT", "SAVE") },
		"groove": func(ed *Editor) (view.View, error) {
			if _, err := ed.OpenGroove(3); err != nil {
				return view.View{}, err
			}
			return ed.MoveCursor(ptr(2), "ticks")
		},
		"scale": func(ed *Editor) (view.View, error) {
			if _, err := ed.OpenScale(2); err != nil {
				return view.View{}, err
			}
			return ed.MoveToParam("D EN")
		},
		"modulators": func(ed *Editor) (view.View, error) {
			if _, err := ed.GotoNumbered("instrument", 7); err != nil {
				return view.View{}, err
			}
			return ed.openMods()
		},
		"pool": func(ed *Editor) (view.View, error) {
			if _, err := ed.OpenPool(); err != nil {
				return view.View{}, err
			}
			return ed.MoveCursor(ptr(0x13), "DE")
		},
		"mix eq": func(ed *Editor) (view.View, error) {
			if _, err := ed.OpenEQ("MIX"); err != nil {
				return view.View{}, err
			}
			return ed.MoveToParam("MID FREQ")
		},
		"delay eq": func(ed *Editor) (view.View, error) {
			if _, err := ed.OpenEQ("DELAY"); err != nil {
				return view.View{}, err
			}
			return ed.MoveToParam("HIGH Q")
		},
		"midi mapping": func(ed *Editor) (view.View, error) {
			if _, err := ed.OpenMappings(); err != nil {
				return view.View{}, err
			}
			return ed.MoveCursor(ptr(3), "CTL")
		},
		"mixer": func(ed *Editor) (view.View, error) {
			if _, err := ed.GotoMixer(); err != nil {
				return view.View{}, err
			}
			return ed.MoveToParam("TRACK 2")
		},
		"effect settings": func(ed *Editor) (view.View, error) {
			if _, err := ed.GotoEffects(); err != nil {
				return view.View{}, err
			}
			return ed.MoveToParam("DELAY FEEDBACK")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := tableRig(t)
			ed := r.editor()
			if _, err := open(ed); err != nil {
				r.fail(t, ed, err)
			}
			ed = r.editor()
			p := ed.Where()
			if _, err := ed.SetSong(map[SongCell]*int{{0x20, 5}: ptr(4)}); err != nil {
				r.fail(t, ed, err)
			}
			if err := ed.Restore(p); err != nil {
				t.Errorf("Restore: %v", err)
			}
			if got := r.editor().View(); got.Position() != p {
				t.Errorf("Restore left the M8 on %s, want %+v", got.Summary(), p)
			}
			// The song cursor too, which the write moved (not checked where
			// the player's way crossed the mixer's track row, which moves it).
			if v, err := r.editor().GotoView("song"); name != "mixer" && name != "mix eq" && (err != nil || v.Position() != view.Position{Kind: "song", Number: -1, Row: 0, Column: "track1"}) {
				t.Errorf("song cursor on %s (%v)", v.Summary(), err)
			}
		})
	}
}

// A player in a phrase reached from the first song rows gets it back
// after a read of rows further down, which leaves the song cursor there,
// with no model to say where the phrase is: the song cell and chain row
// they came through lead back to it.
func TestRestorePhraseAfterSongRead(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][7], m.Chains[7][3].Phrase = 7, 0xFD
		m.Phrases[0xFD][8].Note = 48
	})
	r.userGoes(t, func(v view.View) bool { return shows(v, "phrase", 0xFD) },
		wire.Right, wire.Right, wire.Right, wire.Right, wire.Right, wire.Right, wire.Right,
		wire.Shift|wire.Right, wire.Down, wire.Down, wire.Down, wire.Shift|wire.Right)
	ed := New(r.ctx, r.conn, nil, nil) // a fresh session: nothing seen yet
	p := ed.Where()
	if p.Kind != "phrase" || p.Number != 0xFD {
		t.Fatalf("set up on %+v", p)
	}
	if _, err := ed.ReadSong(0x10, 0x20); err != nil {
		r.fail(t, ed, err)
	}
	if err := ed.Restore(p); err != nil {
		t.Errorf("Restore: %v", err)
	}
	if v := ed.View(); v.Position() != p {
		t.Fatalf("Restore left the M8 on %s, want %+v", v.Summary(), p)
	}
	// The song cursor is back on the player's cell too.
	ed = r.editor()
	if v, err := ed.GotoView("song"); err != nil || v.CursorRow == nil || *v.CursorRow != 0 || v.CursorColumn == nil || *v.CursorColumn != "track8" {
		t.Errorf("song cursor on %s (%v)", v.Summary(), err)
	}
}

// Actions that pass through the instrument, table or pool views make other
// instruments current: Restore puts the player's back, whichever view the
// player was on. (A pool read puts its cursor back itself: here the
// cursor moves on to another instrument.)
func TestRestoreInstrument(t *testing.T) {
	for name, read := range map[string]func(*Editor) error{
		"pool": func(ed *Editor) error {
			if _, err := ed.OpenPool(); err != nil {
				return err
			}
			_, err := ed.MoveCursor(ptr(0x30), "NAME")
			return err
		},
		"instrument": func(ed *Editor) error { _, err := ed.ReadInstrument(0x21); return err },
		"table":      func(ed *Editor) error { _, err := ed.ReadGrid("table", 0x40); return err },
	} {
		t.Run(name, func(t *testing.T) {
			r := tableRig(t)
			r.m8.Do(func(m *vm8.M8) { m.Pool[0x30].Name = "BASS" })
			// The player visits instrument 05, which makes it current, and
			// goes back to the song view.
			r.userGoes(t, func(v view.View) bool { return v.Kind == "song" },
				wire.Shift|wire.Right, wire.Shift|wire.Right, wire.Shift|wire.Right, wire.Shift|wire.Left, wire.Shift|wire.Left, wire.Shift|wire.Left)
			if i := r.m8.Instrument(); i != 5 {
				t.Fatalf("instrument %02X current, want 05", i)
			}
			ed := r.editor()
			p := ed.Where()
			if p.Kind != "song" {
				t.Fatalf("set up on %+v", p)
			}
			if err := read(ed); err != nil {
				r.fail(t, ed, err)
			}
			if i := r.m8.Instrument(); i == 5 {
				t.Fatalf("the read left instrument 05 current: the test shows nothing")
			}
			if err := ed.Restore(p); err != nil {
				t.Errorf("Restore: %v", err)
			}
			if i := r.m8.Instrument(); i != 5 {
				t.Errorf("instrument %02X current after Restore, want 05", i)
			}
			if v := ed.View(); v.Position() != p {
				t.Errorf("Restore left the M8 on %s, want %+v", v.Summary(), p)
			}
		})
	}
}

// userGoes presses chords on the M8 as the player, which omm8 does not
// see, and waits for the screen to show where they lead.
func (r *rig) userGoes(t *testing.T, there func(view.View) bool, chords ...wire.Buttons) {
	t.Helper()
	for _, c := range chords {
		r.m8.UserPress(c)
	}
	ed := New(r.ctx, r.conn, nil, nil)
	if v := ed.waitFor(there, 2*time.Second); !there(v) {
		t.Fatalf("the player's presses led to %s", v.Summary())
	}
}

// A way back that fails is tried once more: eight dropped presses on the
// way from the instrument view to the song view ended the first try, and
// left the player on the instrument (dev-write-12). A way back that keeps
// failing says so.
func TestRestoreTriesAgain(t *testing.T) {
	for _, c := range []struct {
		drops int
		ok    bool
	}{{8, true}, {100, false}} {
		t.Run(fmt.Sprint(c.drops), func(t *testing.T) {
			r := tableRig(t)
			ed := r.editor()
			p := ed.Where()
			if p.Kind != "song" {
				t.Fatalf("set up on %+v", p)
			}
			if _, err := ed.GotoNumbered("instrument", 0x7E); err != nil {
				r.fail(t, ed, err)
			}
			r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Shift | wire.Left: c.drops} })
			err := ed.Restore(p)
			r.m8.Do(func(m *vm8.M8) { m.DropPresses = nil })
			v := r.editor().View()
			switch {
			case c.ok && (err != nil || v.Position() != p):
				t.Fatalf("Restore: %v, on %s, want %+v\npresses: %v", err, v.Summary(), p, ed.Log)
			case !c.ok && (err == nil || !strings.Contains(err.Error(), "could not be put back on song row 0 track1")):
				t.Fatalf("Restore that never arrives: %v, on %s", err, v.Summary())
			}
		})
	}
}

// The way to the MIDI mappings moves the project's item to MAPPINGS:
// Restore puts back the item the player left (LOAD), even when they were
// on another view (dev-baseline-21).
func TestRestoreProjectItem(t *testing.T) {
	r := tableRig(t)
	ed := r.editor()
	if _, err := ed.gotoProjectItem("PROJECT", "LOAD"); err != nil {
		r.fail(t, ed, err)
	}
	item, ok := ed.cursorPlace()
	if !ok {
		t.Fatal("no cursor on the project view")
	}
	if _, err := ed.GotoView("song"); err != nil {
		r.fail(t, ed, err)
	}
	ed = r.editor()
	p := ed.Where()
	if _, err := ed.ReadMappings(); err != nil {
		r.fail(t, ed, err)
	}
	if err := ed.Restore(p); err != nil {
		t.Errorf("Restore: %v", err)
	}
	if v := ed.View(); v.Position() != p {
		t.Errorf("Restore left the M8 on %s, want %+v", v.Summary(), p)
	}
	ed = r.editor()
	if _, err := ed.GotoProject(); err != nil {
		r.fail(t, ed, err)
	}
	if at, ok := ed.cursorPlace(); !ok || at != item {
		t.Fatalf("the project's cursor is on %+v (%s), want %+v (LOAD)", at, cursorValue(ed.View()), item)
	}
}

// A player on the project view, cursor on LOAD, gets it back after a song
// read with its chains' lengths and a chain read, from a session that has
// seen nothing yet: Restore went back only to the main row (dev-open-2).
func TestRestoreProjectAfterReads(t *testing.T) {
	r := tableRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Song[2][7], m.Chains[0xFD][0].Phrase = 0xFD, 1 })
	ed := r.editor()
	if _, err := ed.gotoProjectItem("PROJECT", "LOAD"); err != nil {
		r.fail(t, ed, err)
	}
	item, ok := ed.cursorPlace()
	if !ok {
		t.Fatal("no cursor on the project view")
	}
	for name, read := range map[string]func(*Editor) error{
		"song": func(ed *Editor) error {
			if _, err := ed.ReadSong(0, 0x10); err != nil {
				return err
			}
			_, err := ed.ReadGrid("chain", 0xFD)
			return err
		},
		"chain": func(ed *Editor) error { _, err := ed.ReadGrid("chain", 0); return err },
	} {
		ed := New(r.ctx, r.conn, nil, nil) // a new session
		p := ed.Where()
		if p.Kind != "project" {
			t.Fatalf("set up on %+v", p)
		}
		if err := read(ed); err != nil {
			r.fail(t, ed, err)
		}
		if err := ed.Restore(p); err != nil {
			t.Errorf("%s: Restore: %v", name, err)
		}
		ed = r.editor()
		if v := ed.View(); v.Kind != "project" {
			t.Fatalf("%s: Restore left the M8 on %s, want the project view", name, v.Summary())
		}
		if at, ok := ed.cursorPlace(); !ok || at != item {
			t.Fatalf("%s: the project's cursor is on %+v (%s), want %+v (LOAD)", name, at, cursorValue(ed.View()), item)
		}
	}
}
