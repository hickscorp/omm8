package editor

import (
	"slices"
	"strings"
	"testing"

	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// grooveRig is a rig whose song has a phrase, which the groove view opens
// from.
func grooveRig(t *testing.T) (*rig, *Editor) {
	t.Helper()
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Song[0][0], m.Chains[0][0].Phrase, m.Phrases[0][0].Note = 0, 0, 48 })
	return r, r.editor()
}

// groove is what the virtual M8's groove number holds, up to its end.
func groove(r *rig, number int) []int {
	var g []int
	r.m8.Do(func(m *vm8.M8) {
		for _, t := range m.Grooves[number] {
			if t < 0 {
				break
			}
			g = append(g, t)
		}
	})
	return g
}

// On 6.6.5 edit+up/down on a groove's ticks moves the swing: a tick from
// row 1 to row 0, or back (o-08-phrase-hop.rec).
func TestGrooveSwing(t *testing.T) {
	r, ed := grooveRig(t)
	if _, err := ed.OpenGroove(0x1E); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.Press("edit+up"); err != nil {
		r.fail(t, ed, err)
	}
	if g := groove(r, 0x1E); !slices.Equal(g, []int{7, 5}) {
		t.Fatalf("edit+up on 06 06 gave %02X, want 07 05", g)
	}
	if _, err := ed.Press("edit+down*2"); err != nil {
		r.fail(t, ed, err)
	}
	if g := groove(r, 0x1E); !slices.Equal(g, []int{5, 7}) {
		t.Fatalf("edit+down*2 on 07 05 gave %02X, want 05 07", g)
	}
}

// Values far from the current ones are written with edit+left/right only,
// and leave the other rows alone: on 6.6.5 the edit+up omm8 pressed for 16
// moved the swing, and 30 ended as 03 00 (dev-open-1). The conductor's 60
// is in its own test.
func TestGrooveFarValues(t *testing.T) {
	r, ed := grooveRig(t)
	for _, ticks := range [][]int{{0x30}, {0x1A, 6}, {6, 0x10}} {
		ed.Log = nil
		if _, err := ed.SetGroove(0x1E, ticks); err != nil {
			r.fail(t, ed, err)
		}
		if g := groove(r, 0x1E); !slices.Equal(g, ticks) {
			t.Fatalf("groove 1E holds %02X, want %02X", g, ticks)
		}
		for _, chords := range ed.Log {
			if strings.Contains(chords, "edit+up") || strings.Contains(chords, "edit+down") {
				t.Fatalf("%02X: pressed %q, which moves the swing", ticks, chords)
			}
		}
	}
}

// A row that can't be set puts back the rows the write had set before it.
func TestGrooveFailurePutsBack(t *testing.T) {
	r, ed := grooveRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Grooves[3][2] = 6
		m.AfterPress = func(m *vm8.M8) {
			if m.Grooves[3][1] == 9 { // row 0 and row 1 written: row 2 stays stuck
				m.DropPresses = map[wire.Buttons]int{wire.Edit | wire.Right: 1000}
				m.AfterPress = nil
			}
		}
	})
	_, err := ed.SetGroove(3, []int{8, 9, 0xA})
	if err == nil {
		t.Fatalf("no error, groove 03 holds %02X", groove(r, 3))
	}
	if !strings.Contains(err.Error(), "put back what this call had set: step 1 06, step 0 06") {
		t.Fatalf("error: %v", err)
	}
	if g := groove(r, 3); !slices.Equal(g, []int{6, 6, 6}) {
		t.Fatalf("groove 03 holds %02X, not 06 06 06 as before\n%s", g, r.m8.Text())
	}
	for _, rc := range ed.Receipts() {
		if rc.Before != rc.After {
			t.Errorf("receipt of a change left: %+v", rc)
		}
	}
}
