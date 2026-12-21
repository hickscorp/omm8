package editor

import (
	"testing"

	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// m8_midi_mappings from the mixer during playback: a dropped SHIFT+UP on
// the way to the project view failed the read (dev-open-4). The read also
// left the project's cursor on MAPPINGS, which a player who opens the
// project view and presses EDIT finds: it puts back the item it found.
func TestReadMappingsPutsTheProjectBack(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.gotoProjectItem("PROJECT", "LOAD"); err != nil {
		r.fail(t, ed, err)
	}
	item, ok := ed.cursorPlace()
	if !ok {
		t.Fatal("no cursor on the project view")
	}
	if _, err := ed.GotoMixer(); err != nil {
		r.fail(t, ed, err)
	}
	// Two: the first on the way from the mixer to the song view, the
	// second on the way from the song view to the project view.
	r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Shift | wire.Up: 2} })
	ed = r.editor()
	if _, err := ed.ReadMappings(); err != nil {
		r.fail(t, ed, err)
	}
	var n int
	r.m8.Do(func(m *vm8.M8) { n = m.DropPresses[wire.Shift|wire.Up] })
	if n != 0 {
		t.Fatalf("%d drops left: the test shows nothing", n)
	}
	ed = r.editor()
	if _, err := ed.GotoProject(); err != nil {
		r.fail(t, ed, err)
	}
	if at, ok := ed.cursorPlace(); !ok || at != item {
		t.Fatalf("the project's cursor is on %+v (%s), want %+v (LOAD)", at, cursorValue(ed.View()), item)
	}
}
