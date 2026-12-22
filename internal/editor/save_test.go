package editor

import (
	"strings"
	"testing"
	"time"

	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// Saving never replaces a song unless asked: the M8's question is
// cancelled. Under a new name the song is saved, and its path returned.
func TestSave(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		copy(m.Project.Name[:], "8")
		m.Songs["/SONGS/8.m8s"] = true
	})
	ed := r.editor()
	_, err := ed.Save("/SONGS", nil)
	if err == nil || !strings.Contains(err.Error(), "/SONGS/8.m8s is on the SD card already") {
		t.Fatalf("want a refusal, got %v", err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Saves != 0 {
			t.Errorf("saved over the song")
		}
	})
	if v := ed.View(); v.Kind != "project" || v.Prompt != nil {
		t.Fatalf("left on %s", v.Summary())
	}
	if _, err := ed.SetProject(map[string]string{"NAME": "8-omm8"}); err != nil {
		r.fail(t, ed, err)
	}
	saved, err := ed.Save("/SONGS", nil)
	if err != nil || saved != (Saved{Path: "/SONGS/8-OMM8.m8s"}) {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	saved, err = ed.Save("/songs/", func(string) bool { return true })
	if err != nil || saved != (Saved{Path: "/SONGS/8-OMM8.m8s", Overwrote: true}) {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if !m.Songs["/SONGS/8-OMM8.m8s"] || m.Saves != 1 {
			t.Errorf("songs %v, %d saved over", m.Songs, m.Saves)
		}
	})
	if _, err := ed.Save("/DEMOS", nil); err == nil || !strings.Contains(err.Error(), "no directory DEMOS in / (it has: SONGS)") {
		t.Fatalf("want a refusal of a directory that isn't there, got %v", err)
	}
	if v := ed.View(); v.Kind != "project" || v.Prompt != nil {
		t.Fatalf("left on %s", v.Summary())
	}
}

// An EDIT on SAVE dropped during playback is pressed again, twice at
// most: then saving fails, with nothing saved.
func TestSaveDroppedEdit(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		copy(m.Project.Name[:], "8")
		m.DropPresses = map[wire.Buttons]int{wire.Edit: 1}
	})
	ed := r.editor()
	saved, err := ed.Save("/SONGS", nil)
	if err != nil || saved != (Saved{Path: "/SONGS/8.m8s"}) {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		delete(m.Songs, "/SONGS/8.m8s")
		m.DropPresses = map[wire.Buttons]int{wire.Edit: 3}
	})
	if _, err := ed.Save("/SONGS", nil); err == nil || !strings.Contains(err.Error(), "did not show") {
		t.Fatalf("want a failure after three dropped EDITs, got %v", err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Songs["/SONGS/8.m8s"] {
			t.Error("saved after three dropped EDITs")
		}
	})
}

// Saving goes to the directory asked for from wherever the browser opens:
// up through "/.." and down through the directories there.
func TestSaveDirectories(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		copy(m.Project.Name[:], "JAM")
		m.Songs["/SONGS/OLD/A.m8s"] = true
		m.Dirs["/BACKUP/2026"] = true
	})
	ed := r.editor()
	for _, c := range []struct{ dir, path string }{
		{"/SONGS/OLD", "/SONGS/OLD/JAM.m8s"},
		{"/backup/2026", "/BACKUP/2026/JAM.m8s"}, // from /SONGS/OLD: up twice, down twice
		{"/", "/JAM.m8s"},
		{"/SONGS", "/SONGS/JAM.m8s"},
	} {
		saved, err := ed.Save(c.dir, nil)
		if err != nil || saved.Path != c.path {
			t.Fatalf("save to %s: %+v, %v", c.dir, saved, err)
		}
		r.m8.Do(func(m *vm8.M8) {
			if !m.Songs[c.path] {
				t.Errorf("save to %s: no %s among %v", c.dir, c.path, m.Songs)
			}
		})
	}
	if _, err := ed.Save("/SONGS/NEW", nil); err == nil || !strings.Contains(err.Error(), "no directory NEW in /SONGS (it has: OLD)") {
		t.Fatalf("want a refusal, got %v", err)
	}
}

// A player's move in the save browser while omm8 waits out the double-tap
// window, before its EDIT on SAVE TO: the cursor is read again after the
// wait, and nothing is saved.
func TestSaveCursorMovedBeforeEdit(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		copy(m.Project.Name[:], "8")
		fired := false
		m.AfterPress = func(m *vm8.M8) {
			// The browser opens on SAVE TO /SONGS: the player's DOWN lands
			// within the double-tap window of the EDIT that opened it.
			if !fired && m.BrowserEntry() == "SAVE TO /SONGS" {
				fired = true
				go func() { time.Sleep(200 * time.Millisecond); m.UserPress(wire.Down) }()
			}
		}
	})
	ed := r.editor()
	ed.prof.Hardware.Waits.Saved = time.Second
	if saved, err := ed.Save("/SONGS", nil); err == nil || !strings.Contains(err.Error(), "nothing saved") {
		t.Fatalf("want a refusal, got %+v, %v", saved, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if len(m.Songs) != 0 {
			t.Errorf("saved %v", m.Songs)
		}
	})
	if v := ed.View(); v.Kind != "project" || v.Prompt != nil {
		t.Fatalf("left on %s", v.Summary())
	}
}

// An EDIT dropped on SAVE TO, or on the overwrite question's OK, saves
// nothing: the browser or the question is cancelled, and EDIT isn't
// pressed again there.
func TestSaveDroppedSaveTo(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	ed.prof.Hardware.Waits.Saved = time.Second
	for _, overwrite := range []bool{false, true} {
		r.m8.Do(func(m *vm8.M8) {
			copy(m.Project.Name[:], "8")
			if overwrite {
				m.Songs["/SONGS/8.m8s"] = true
			}
			browsing := false
			m.AfterPress = func(m *vm8.M8) {
				switch at := m.BrowserEntry(); {
				case at == "SAVE TO /SONGS" && !overwrite:
					m.DropPresses = map[wire.Buttons]int{wire.Edit: 1}
					m.AfterPress = nil
				case at == "SAVE TO /SONGS":
					browsing = true
				case browsing: // the EDIT on SAVE TO opened the question
					m.DropPresses = map[wire.Buttons]int{wire.Edit: 1}
					m.AfterPress = nil
				}
			}
		})
		saved, err := ed.Save("/SONGS", func(string) bool { return overwrite })
		if err == nil || !strings.Contains(err.Error(), "nothing saved") || saved.Overwrote {
			t.Fatalf("overwrite %v: want nothing saved, got %+v, %v", overwrite, saved, err)
		}
		r.m8.Do(func(m *vm8.M8) {
			if m.Saves != 0 || !overwrite && len(m.Songs) != 0 {
				t.Errorf("overwrite %v: saved %v, %d over", overwrite, m.Songs, m.Saves)
			}
		})
		if v := ed.View(); v.Kind != "project" || v.Prompt != nil {
			t.Fatalf("overwrite %v: left on %s", overwrite, v.Summary())
		}
	}
}
