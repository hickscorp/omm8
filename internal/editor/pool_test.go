package editor

import (
	"strings"
	"testing"

	"omm8/internal/view"
	"omm8/internal/vm8"
)

// An empty slot is refused before any level changes, wherever it is in the
// list.
func TestSetPoolEmptySlotFirst(t *testing.T) {
	r := tableRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Pool[0] = vm8.PoolSlot{Name: "KICK", Dry: 0x90, EQ: -1} })
	ed := r.editor()
	_, err := ed.SetPool(map[int]map[string]string{0: {"DRY": "A0"}, 5: {"DRY": "10"}})
	if err == nil || !strings.Contains(err.Error(), "instrument 05 is an empty slot") {
		t.Fatalf("an empty slot: %v", err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Pool[0].Dry != 0x90 {
			t.Errorf("instrument 00 DRY %02X, want 90: changed before the refusal", m.Pool[0].Dry)
		}
	})
	if rs := ed.Receipts(); len(rs) != 0 {
		t.Errorf("receipts %v", rs)
	}
}

// A list read puts its cursor back on the row it was found on: the MIDI
// mappings were left on row 7F (p-5), and the pool on its last instrument,
// which the pool's cursor makes current.
func TestReadListPutsTheCursorBack(t *testing.T) {
	for name, c := range map[string]struct {
		open func(*Editor) (view.View, error)
		read func(*Editor) error
		row  int
	}{
		"mappings": {
			func(ed *Editor) (view.View, error) { return ed.OpenMappings() },
			func(ed *Editor) error { _, err := ed.ReadMappings(); return err }, 3,
		},
		"pool": {
			func(ed *Editor) (view.View, error) { return ed.OpenPool() },
			func(ed *Editor) error { _, err := ed.ReadPool(); return err }, 5,
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := tableRig(t)
			ed := r.editor()
			if _, err := c.open(ed); err != nil {
				r.fail(t, ed, err)
			}
			if _, err := ed.MoveCursor(ptr(c.row), ""); err != nil {
				r.fail(t, ed, err)
			}
			ed = r.editor()
			was := ed.View().Position()
			if err := c.read(ed); err != nil {
				r.fail(t, ed, err)
			}
			if v := ed.View(); v.Position() != was {
				t.Fatalf("the read left the cursor on %s, want %+v", v.Summary(), was)
			}
		})
	}
}
