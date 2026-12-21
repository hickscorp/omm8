package editor

import (
	"strings"
	"testing"

	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// A press dropped while stepping an EQ value is pressed again: the value
// asked for is reached, not left a large step away (features-2).
func TestSetEQDroppedPresses(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Edit | wire.Right: 1} })
	ed := r.editor()
	if _, err := ed.SetEQ("MIX", map[string]string{"LOW GAIN": "-0.5"}); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if g := m.EQs["mix eq"][0].Gain; g != -50 {
			t.Errorf("LOW GAIN %d, want -50 (presses %v)", g, ed.Log)
		}
	})

	r.m8.Do(func(m *vm8.M8) { m.DropEvery = 7 })
	ed = r.editor()
	if _, err := ed.SetEQ("DELAY", map[string]string{"MID FREQ": "1500", "MID Q": "53", "LOW GAIN": "-1.5"}); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		b := m.EQs["delay eq"]
		if b[0].Gain != -150 || b[1].Q != 53 || b[1].Freq < 1482 || b[1].Freq > 1518 {
			t.Errorf("delay eq %+v (presses %v)", *b, ed.Log)
		}
	})
}

// A value asked for past the end of its range stops there, and says so.
func TestSetEQPastItsRange(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	_, err := ed.SetEQ("MIX", map[string]string{"HIGH GAIN": "30"})
	if err == nil || !strings.Contains(err.Error(), "HIGH GAIN stuck at '24.00' aiming for 30: the end of its range") {
		t.Fatalf("past the range: %v (presses %v)", err, ed.Log)
	}
}
