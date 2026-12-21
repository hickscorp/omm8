package editor

import (
	"strings"
	"testing"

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
	_, err := ed.Save("/SONGS", false)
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
	saved, err := ed.Save("/SONGS", false)
	if err != nil || saved != (Saved{Path: "/SONGS/8-OMM8.m8s"}) {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	saved, err = ed.Save("/songs/", true)
	if err != nil || saved != (Saved{Path: "/SONGS/8-OMM8.m8s", Overwrote: true}) {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if !m.Songs["/SONGS/8-OMM8.m8s"] || m.Saves != 1 {
			t.Errorf("songs %v, %d saved over", m.Songs, m.Saves)
		}
	})
	if _, err := ed.Save("/DEMOS", false); err == nil || !strings.Contains(err.Error(), "offers to save to /SONGS") {
		t.Fatalf("want a refusal of another directory, got %v", err)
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
	saved, err := ed.Save("/SONGS", false)
	if err != nil || saved != (Saved{Path: "/SONGS/8.m8s"}) {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		delete(m.Songs, "/SONGS/8.m8s")
		m.DropPresses = map[wire.Buttons]int{wire.Edit: 3}
	})
	if _, err := ed.Save("/SONGS", false); err == nil || !strings.Contains(err.Error(), "did not show") {
		t.Fatalf("want a failure after three dropped EDITs, got %v", err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Songs["/SONGS/8.m8s"] {
			t.Error("saved after three dropped EDITs")
		}
	})
}
