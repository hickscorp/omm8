package editor

import (
	"strings"
	"testing"
	"time"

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

// GAIN goes from -40.00 to 40.00 dB (6.6.5: 30 and 40 were set, 99 and
// -41 stuck at the ends): a gain past them is refused before any press,
// and both ends are reached by 1 dB steps.
func TestSetEQPastItsRange(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.SetEQ("MIX", map[string]string{"HIGH GAIN": "30"}); err != nil {
		r.fail(t, ed, err)
	}
	for _, gain := range []string{"99", "-41", "40.25"} {
		ed = r.editor()
		_, err := ed.SetEQ("MIX", map[string]string{"HIGH GAIN": gain})
		if err == nil || !strings.Contains(err.Error(), "HIGH GAIN is -40 to 40 dB, got '"+gain+"'") || len(ed.Log) != 0 {
			t.Fatalf("%s, past the range: %v (presses %v)", gain, err, ed.Log)
		}
	}
	for gain, want := range map[string]int{"-40": -4000, "40": 4000} {
		ed = r.editor()
		if _, err := ed.SetEQ("MIX", map[string]string{"HIGH GAIN": gain}); err != nil {
			r.fail(t, ed, err)
		}
		r.m8.Do(func(m *vm8.M8) {
			if g := m.EQs["mix eq"][2].Gain; g != want {
				t.Errorf("HIGH GAIN %d, want %d", g, want)
			}
		})
	}
}

// The mixer's track row is the song's track column: reading the mix's EQ
// walks it, and puts it back (features-14).
func TestReadEQPutsTheTrackBack(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.GotoView("song"); err != nil {
		r.fail(t, ed, err)
	}
	row := 0
	if _, err := ed.MoveCursor(&row, "track3"); err != nil {
		r.fail(t, ed, err)
	}
	ed = r.editor()
	if _, err := ed.SetEQ("MIX", map[string]string{"LOW GAIN": "1"}); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.ReadEQ("MIX"); err != nil {
		r.fail(t, ed, err)
	}
	if v := ed.View(); v.Kind != "song" || v.CursorColumn == nil || *v.CursorColumn != "track3" {
		t.Fatalf("song cursor after the mix's EQ: %s (presses %v)", v.Summary(), ed.Log)
	}
}

// An EQ editor whose cursor shows late, after the wait for its opening,
// is read once more before omm8 moves on it (dev-write-13).
func TestSetEQCursorLate(t *testing.T) {
	r := newRig(t)
	hidden := false
	r.m8.Do(func(m *vm8.M8) {
		m.AfterPress = func(m *vm8.M8) {
			if !hidden && m.Kind() == "mix eq" {
				hidden = true
				m.Theme = map[wire.Color]wire.Color{vm8.ColorCursor: vm8.ColorBG}
				go func() {
					time.Sleep(1500 * time.Millisecond)
					r.m8.Do(func(m *vm8.M8) { m.Theme = nil; m.Repaint() })
				}()
			}
		}
	})
	ed := r.editor()
	ed.prof.Hardware.Waits.EQOpen = time.Second
	if _, err := ed.SetEQ("MIX", map[string]string{"LOW GAIN": "-0.5"}); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if g := m.EQs["mix eq"][0].Gain; !hidden || g != -50 {
			t.Errorf("LOW GAIN %d, want -50 (cursor hidden %v)", g, hidden)
		}
	})
}

// Read from the mixer itself, its cursor on a track: the walk to the EQ
// button crosses the track row, which moved the song's track column, and
// nothing put it back, as reach saw no song view (features-14).
func TestReadEQFromTheMixerPutsTheTrackBack(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.GotoMixer(); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.MoveToParam("TRACK 3"); err != nil {
		r.fail(t, ed, err)
	}
	ed = r.editor()
	was := ed.View().Position()
	if _, err := ed.ReadEQ("MIX"); err != nil {
		r.fail(t, ed, err)
	}
	ed = r.editor()
	if v := ed.View(); v.Position() != was {
		t.Errorf("the mix's EQ read left the M8 on %s, want %+v (presses %v)", v.Summary(), was, ed.Log)
	}
	if v, err := ed.GotoView("song"); err != nil || v.CursorColumn == nil || *v.CursorColumn != "track3" {
		t.Fatalf("song cursor after the mix's EQ: %s (%v)", v.Summary(), err)
	}
}
