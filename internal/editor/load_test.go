package editor

import (
	"slices"
	"strings"
	"testing"
	"time"

	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// Loading climbs from wherever the browser opens to the root, goes down
// the song's directories, and loads it: the M8's question is answered OK.
// A song or a directory that isn't there loads nothing.
func TestLoad(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Songs["/SONGS/JAM.m8s"] = true
		m.Songs["/SONGS/OLD/GEN_FLUTE.m8s"] = true
		m.Songs["/DEMOS/DEMO1.m8s"] = true
	})
	ed := r.editor()
	// A save first leaves the cursor on SAVE, right of LOAD.
	r.m8.Do(func(m *vm8.M8) { copy(m.Project.Name[:], "8") })
	if _, err := ed.Save("/SONGS", false); err != nil {
		r.fail(t, ed, err)
	}
	loaded, err := ed.Load("/demos/demo1")
	if err != nil || loaded != (Loaded{Path: "/DEMOS/DEMO1.M8S", Name: "DEMO1"}) {
		t.Fatalf("loaded %+v, %v", loaded, err)
	}
	loaded, err = ed.Load("/SONGS/OLD/GEN_FLUTE.m8s") // the browser opens on /DEMOS now
	if err != nil || loaded.Path != "/SONGS/OLD/GEN_FLUTE.M8S" {
		t.Fatalf("loaded %+v, %v", loaded, err)
	}
	for _, c := range []struct{ file, want string }{
		{"/SONGS/NOPE.m8s", "no song NOPE.m8s in /SONGS (it has: 8.M8S, JAM.M8S)"},
		{"/NOPE/JAM.m8s", "no directory NOPE in / (it has: DEMOS, SONGS)"},
		{"/", "no song in"},
	} {
		if _, err := ed.Load(c.file); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("load %s: want %q, got %v", c.file, c.want, err)
		}
		if v := ed.View(); v.Kind != "project" || v.Prompt != nil {
			t.Fatalf("load %s: left on %s", c.file, v.Summary())
		}
	}
	r.m8.Do(func(m *vm8.M8) {
		if want := []string{"/DEMOS/DEMO1.m8s", "/SONGS/OLD/GEN_FLUTE.m8s"}; !slices.Equal(m.Loads, want) {
			t.Errorf("loaded %v, want %v", m.Loads, want)
		}
	})
}

// A player's move in the load browser while omm8 waits out the double-tap
// window, before its EDIT on the song: the cursor is read again after the
// wait, so the other song isn't loaded (nor named as the one asked for).
func TestLoadCursorMovedBeforeEdit(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Songs["/SONGS/A.m8s"] = true
		m.Songs["/SONGS/B.m8s"] = true
		fired := false
		m.AfterPress = func(m *vm8.M8) {
			// The DOWN onto A.M8S follows the EDIT that opened /SONGS: the
			// player's DOWN lands within that EDIT's double-tap window.
			if !fired && m.BrowserEntry() == "A.M8S" {
				fired = true
				go func() { time.Sleep(200 * time.Millisecond); m.UserPress(wire.Down) }()
			}
		}
	})
	ed := r.editor()
	loaded, err := ed.Load("/SONGS/A.m8s")
	if err == nil || !strings.Contains(err.Error(), "nothing loaded") {
		t.Fatalf("want a refusal, got %+v, %v", loaded, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if len(m.Loads) != 0 {
			t.Errorf("loaded %v", m.Loads)
		}
	})
	if v := ed.View(); v.Kind != "project" || v.Prompt != nil {
		t.Fatalf("left on %s", v.Summary())
	}
}

// A song whose NAME isn't its file's name loads, with a note saying so.
func TestLoadNameNote(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Songs["/SONGS/A.m8s"] = true
		m.AfterPress = func(m *vm8.M8) {
			if len(m.Loads) == 1 && m.Project.Name[0] == 'A' {
				m.Project.Name = [12]byte{}
				copy(m.Project.Name[:], "OTHER") // saved under another NAME, then renamed
			}
		}
	})
	ed := r.editor()
	loaded, err := ed.Load("/SONGS/A")
	if err != nil || loaded.Name != "OTHER" || !strings.Contains(loaded.Note, `NAME is 'OTHER', not 'A'`) {
		t.Fatalf("loaded %+v, %v", loaded, err)
	}
}
