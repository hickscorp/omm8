package editor

import (
	"testing"

	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// A dropped press on the way to the mixer or the project view is pressed
// again, as on the way to the other views.
func TestReachDroppedPress(t *testing.T) {
	r := newRig(t)
	for chord, read := range map[wire.Buttons]func(*Editor) error{
		wire.Shift | wire.Down: func(ed *Editor) error { _, err := ed.ReadMixer(); return err },
		wire.Shift | wire.Up:   func(ed *Editor) error { _, err := ed.ReadProject(); return err },
	} {
		ed := r.editor()
		if _, err := ed.GotoView("song"); err != nil {
			r.fail(t, ed, err)
		}
		r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{chord: 1} })
		if err := read(ed); err != nil {
			r.fail(t, ed, err)
		}
	}
}
