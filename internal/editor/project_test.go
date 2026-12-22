package editor

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"omm8/internal/model"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

// Project settings are set by label, the tempo as two decimal cells, and
// the cursor goes back to the song view.
func TestSetProject(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	_, err := ed.SetProject(map[string]string{
		"TEMPO": "92.5", "TRANSPOSE": "02", "SCALE": "C MAJOR", "LIVE QUANTIZ": "04", "GROOVE": "01",
	})
	if err != nil {
		r.fail(t, ed, err)
	}
	var got vm8.Project
	r.m8.Do(func(m *vm8.M8) { got = m.Project })
	want := vm8.Project{Tempo: 9250, Transpose: 2, Groove: 1, Scale: 1, Quantize: 4}
	if got != want {
		t.Fatalf("project %+v, want %+v\n%s", got, want, r.m8.Text())
	}
	settings, err := ed.ReadProject()
	if err != nil {
		r.fail(t, ed, err)
	}
	if settings["TEMPO"] != "092.50" || settings["SCALE"] != "01C MAJOR" || settings["LIVE QUANTIZ"] != "04STEPS" {
		t.Fatalf("read %v", settings)
	}
	if e, ok := r.model.Get(model.ProjectKey("TEMPO")); !ok || e.Value != "092.50" {
		t.Fatalf("model TEMPO %+v", e)
	}
}

// A setting the project doesn't have, or a bad value, changes nothing.
func TestSetProjectRefuses(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	for _, c := range []struct {
		settings map[string]string
		want     string
	}{
		{map[string]string{"TEMPO": "fast"}, "TEMPO must be"},
		{map[string]string{"SWING": "10"}, "no setting"},
		{map[string]string{"TRANSPOSE": "-1"}, "hex 00-FF"},
		{map[string]string{"NAME": "A/B"}, "can't type"},
	} {
		_, err := ed.SetProject(c.settings)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: want %q, got %v", c.settings, c.want, err)
		}
	}
	if n := len(ed.Log); n != 0 {
		t.Fatalf("%d presses before the refusals: %v", n, ed.Log)
	}
}

// A numbered name far up its list ("30STEPS") is found back at its start
// ("00CHAIN LEN"): stepping right first gave up before getting there.
func TestProjectNameDownTheList(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Project.Quantize = 0x30 })
	ed := r.editor()
	if _, err := ed.SetProject(map[string]string{"LIVE QUANTIZ": "CHAIN LEN"}); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Project.Quantize != 0 {
			t.Errorf("quantize %02X", m.Project.Quantize)
		}
	})
}

// TEMPO set twice: the first call leaves the cursor on the hundredths,
// and the second starts from the beats per minute all the same.
func TestTempoTwice(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	for _, tempo := range []string{"95.25", "90"} {
		if _, err := ed.SetProject(map[string]string{"TEMPO": tempo}); err != nil {
			r.fail(t, ed, err)
		}
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.Project.Tempo != 9000 {
			t.Errorf("tempo %d", m.Project.Tempo)
		}
	})
}

// NAME is typed with the character picker: the characters that differ,
// then the old name's end is deleted.
func TestSetProjectName(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) { copy(m.Project.Name[:], "8") })
	ed := r.editor()
	// From "8", as on the M8: after the first letter, the cursor is on an
	// empty character.
	for _, name := range []string{"omm8 test-12", "lo fi-9"} {
		if _, err := ed.SetProject(map[string]string{"NAME": name}); err != nil {
			r.fail(t, ed, err)
		}
	}
	var name string
	r.m8.Do(func(m *vm8.M8) { name = strings.TrimRight(string(m.Project.Name[:]), "\x00") })
	if name != "LO FI-9" {
		t.Fatalf("name %q\n%s", name, r.m8.Text())
	}
	settings, err := ed.ReadProject()
	if err != nil {
		r.fail(t, ed, err)
	}
	if settings["NAME"] != "LO FI-9-----" {
		t.Fatalf("read %q", settings["NAME"])
	}
	for _, bad := range []string{"TOO LONG A NAME", "NAME-", "a/b"} {
		if _, err := ed.SetProject(map[string]string{"NAME": bad}); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

// A screen cleared and drawn again while NAME is typed (the project view
// redrawn after the character picker), or a cursor not drawn for a moment
// (its animation), is not taken for the cursor leaving NAME.
func TestSetProjectNameBlankScreen(t *testing.T) {
	for blankAt := 1; blankAt <= 30; blankAt++ {
		t.Run(fmt.Sprint(blankAt), func(t *testing.T) {
			r := newRig(t)
			ed := r.editor()
			if _, err := ed.GotoProject(); err != nil {
				r.fail(t, ed, err)
			}
			r.m8.Do(func(m *vm8.M8) {
				presses := 0
				m.AfterPress = func(m *vm8.M8) {
					if presses++; presses == blankAt {
						time.AfterFunc(20*time.Millisecond, func() {
							r.m8.Do(func(m *vm8.M8) {
								if blankAt%2 == 0 {
									m.HideCursor(60 * time.Millisecond) // the cursor's animation
								} else {
									m.Blank(300 * time.Millisecond)
								}
							})
						})
					}
				}
			})
			if _, err := ed.SetProject(map[string]string{"NAME": "SUN"}); err != nil {
				r.fail(t, ed, err)
			}
		})
	}
}

// The project's SCALE cell holds the key (high digit) and the scale: a
// scale number alone keeps the key, as m8_scale set it.
func TestProjectScaleKeepsKey(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Song[0][0], m.Chains[0][0].Phrase = 0, 0 }) // the scale editor opens from a phrase
	ed := r.editor()
	if _, err := ed.SetScale(0, map[string]string{"KEY": "F"}); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.SetProject(map[string]string{"SCALE": "01"}); err != nil {
		r.fail(t, ed, err)
	}
	settings, err := ed.ReadProject()
	if err != nil {
		r.fail(t, ed, err)
	}
	if settings["SCALE"] != "51F MAJOR" {
		t.Fatalf("SCALE %q, want 51F MAJOR", settings["SCALE"])
	}
	// A whole value is written as given.
	if _, err := ed.SetProject(map[string]string{"SCALE": "22"}); err != nil {
		r.fail(t, ed, err)
	}
	if settings, _ = ed.ReadProject(); settings["SCALE"] != "22D MINOR" {
		t.Fatalf("SCALE %q, want 22D MINOR", settings["SCALE"])
	}
}

// A RIGHT dropped between TEMPO's two cells is pressed again: the
// hundredths were left unset, with an error (features-10).
func TestTempoDroppedRight(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.GotoProject(); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.MoveToParam("TEMPO"); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Right: 1} })
	if _, err := ed.SetProject(map[string]string{"TEMPO": "92.5"}); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if m.DropPresses[wire.Right] != 0 {
			t.Errorf("no RIGHT was dropped: the test shows nothing")
		}
		if m.Project.Tempo != 9250 {
			t.Errorf("tempo %d, want 9250", m.Project.Tempo)
		}
	})
}
