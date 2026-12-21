package editor

import (
	"slices"
	"strings"
	"testing"

	"omm8/internal/view"
	"omm8/internal/vm8"
	"omm8/internal/wire"
)

func TestPlanNudge(t *testing.T) {
	for _, c := range []struct {
		cur, target, big, top int
		chords                string
	}{
		{0, 0x10, 16, 0xFF, "edit+up*1"},
		{0, 0x03, 16, 0xFF, "edit+right*3"},
		{0x20, 0x1D, 16, 0xFF, "edit+left*3"},
		{0x00, 0x0F, 16, 0xFF, "edit+up*1 edit+left*1"}, // overshoot and come back
		{0x40, 0x31, 16, 0xFF, "edit+down*1 edit+right*1"},
		{0xF8, 0xFF, 16, 0xFF, "edit+right*7"},            // overshoot would pass FF
		{0x10, 0x7A, 16, 0x7F, "edit+up*6 edit+right*10"}, // or pass the highest volume
		{0x10, 0x7A, 16, 0xFF, "edit+up*7 edit+left*6"},
	} {
		p := planNudge(c.cur, c.target, c.big, c.top)
		if p.chords != c.chords || p.expect != c.target {
			t.Errorf("%02X to %02X: %q expecting %02X, want %q", c.cur, c.target, p.chords, p.expect, c.chords)
		}
	}
}

func TestRowMoves(t *testing.T) {
	for _, c := range []struct {
		d     int
		jump  int
		moves string
	}{
		{3, 16, "down*3"},
		{-2, 0, "up*2"},
		{35, 16, "option+down*2 down*3"},
		{-16, 16, "option+up*1"},
		{35, 0, "down*35"},
		{-19, 8, "option+up*2 up*3"},
	} {
		if got := strings.Join(rowMoves(c.d, c.jump), " "); got != c.moves {
			t.Errorf("rowMoves(%d, %d) = %q, want %q", c.d, c.jump, got, c.moves)
		}
	}
}

// A bad effect value is refused before anything is pressed.
func TestSetFXBadValueTouchesNothing(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	pressed := len(ed.Log)
	_, err := ed.WritePhrase(map[int]Step{0: {FX: []*FX{{"ARP", "zz"}}}}, false)
	if err == nil || !strings.Contains(err.Error(), "not hex") {
		t.Fatalf("want a not-hex error, got %v", err)
	}
	if len(ed.Log) != pressed {
		t.Errorf("presses after the bad value: %v", ed.Log[pressed:])
	}
}

// A value out of range in a later row is refused before the first row is
// written, and so is a new phrase with a bad step.
func TestOutOfRangeTouchesNothing(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	pressed := len(ed.Log)
	steps := map[int]Step{0: {Note: ptr("C-4")}, 1: {Volume: ptr("1FF")}}
	if _, err := ed.WritePhrase(steps, false); err == nil || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("want an out-of-range error, got %v", err)
	}
	if _, err := ed.WritePhraseAt(3, 2, 0, map[int]Step{16: {Note: ptr("C-4")}}, false); err == nil {
		t.Fatal("row 16 was accepted")
	}
	if len(ed.Log) != pressed {
		t.Errorf("presses after the bad value: %v", ed.Log[pressed:])
	}
}

// A phrase or chain holding only effects or transposes is not new: the
// check after a double tap counts every column.
func TestEmptyCell(t *testing.T) {
	for _, c := range []struct {
		column, text string
		empty        bool
	}{
		{"note", "---", true}, {"note", "C-4", false}, {"volume", "--", true}, {"instrument", "00", false},
		{"fx1", "---", true}, {"fx1", "ARP", false}, {"fx1_value", "00", true}, {"fx1_value", "37", false},
		{"phrase", "--", true}, {"transpose", "00", true}, {"transpose", "0C", false},
	} {
		if got := emptyCell(c.column, c.text); got != c.empty {
			t.Errorf("emptyCell(%s, %q) = %v", c.column, c.text, got)
		}
	}
}

// The manual's names (LOW-PASS) are the screen's without their punctuation
// (01LOWPASS).
func TestNameMatches(t *testing.T) {
	for _, c := range []struct {
		text, target string
		want         bool
	}{
		{"01LOWPASS", "LOWPASS", true},
		{"01LOWPASS", "LOW-PASS", true},
		{"01LOWPASS", "low pass", true},
		{"01LOWPASS", "01LOWPASS", true},
		{"02HIGHPASS", "LOW-PASS", false},
		{"03SQUARE SOFT", "SQUARE SOFT", true},
		{"03SQUARE SOFT", "SQUARE", false},
		{"HYPERSYN", "HYPERSYNTH", true},
		{"ADSR ENV", "ADSR ENV", true},
		{"AHD ENV", "ADSR ENV", false},
		{"07[A>B]+[C>D]", "[A>B]+[C>D]", true},
		{"ON", "OFF", false},
	} {
		if got := nameMatches(c.text, c.target); got != c.want {
			t.Errorf("nameMatches(%q, %q) = %v, want %v", c.text, c.target, got, c.want)
		}
	}
}

// Named values go first, so that one missing from its list fails before
// any hex value has changed.
func TestParamOrder(t *testing.T) {
	got := paramOrder(map[string]string{"CUTOFF": "C0", "FILTER": "LOW-PASS", "DEGRADE": "10", "SHAPE": "SNARE", "RES": "40"})
	want := []string{"FILTER", "SHAPE", "CUTOFF", "DEGRADE", "RES"}
	if !slices.Equal(got, want) {
		t.Errorf("paramOrder = %v, want %v", got, want)
	}
}

func TestNearFirst(t *testing.T) {
	chains := []int{0x01, 0x02, 0x10, 0xFE, 0x0F, 0x11}
	nearFirst(chains, 0xFE)
	if chains[0] != 0xFE {
		t.Errorf("phrase FE: %X", chains)
	}
	nearFirst(chains, 0x10)
	if want := []int{0x10, 0x0F, 0x11, 0x02, 0x01, 0xFE}; !slices.Equal(chains, want) {
		t.Errorf("phrase 10: %X, want %X", chains, want)
	}
}

// A value of several cells splits into the cells the cursor visits: FM
// ratios and levels are two cells each, a chord its number and six notes.
func TestCellValues(t *testing.T) {
	for value, want := range map[string][]string{
		"01.00 14.00":           {"01", "00", "14", "00"},
		"38/00 80/00":           {"38", "00", "80", "00"},
		"8000 3810":             {"80", "00", "38", "10"},
		"00> 00 04 07 0a 0e 00": {"00", "00", "04", "07", "0A", "0E", "00"},
		"00 00 04 07 0A 0E 00":  {"00", "00", "04", "07", "0A", "0E", "00"},
	} {
		if got := cellValues(value); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", value, got, want)
		}
	}
	if !view.MultiCell("00> 00 00 00 00 00 00") {
		t.Error("a chord is not taken for several cells")
	}
}

// A volume near the highest the M8 takes is reached without overshooting
// it: the M8 stops at 7F, and the steps back would land short, which looked
// like a dropped press.
func TestVolumeNearTheTop(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(1, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) { m.Phrases[0][0].Note, m.Phrases[0][0].Volume = 48, 0x10 })
	if _, err := ed.WritePhrase(map[int]Step{0: {Volume: ptr("7A")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	if v := r.m8.Phrases[0][0].Volume; v != 0x7A {
		t.Fatalf("phrase 00 row 0 volume %02X", v)
	}
	for _, rc := range ed.Receipts() {
		if len(rc.Notes) > 0 {
			t.Fatalf("%s: %v (the M8 stopped at 7F, and no press was dropped)", rc.Cell, rc.Notes)
		}
	}
}

// Notes step along the project's scale: with scale 02 (C minor) edit+left
// takes D-4 to C-4, then A#3, one press each. A step of one note of the
// scale is omm8's own, and a note the scale skips is refused.
func TestNotesStepAlongTheScale(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) { m.Project.Scale = 2 })
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	note := func() (n int) { r.m8.Do(func(m *vm8.M8) { n = m.Phrases[0][0].Note }); return n }
	for _, want := range []string{"D-4", "A#3", "G-4", "D-5", "F-3"} {
		ed = r.editor()
		if _, err := ed.WritePhrase(map[int]Step{0: {Note: ptr(want)}}, false); err != nil {
			r.fail(t, ed, err)
		}
		if n, _ := view.ParseNote(want); note() != n {
			t.Fatalf("note %s, want %s (presses %v)", view.NoteName(note()), want, ed.Log)
		}
	}
	// C#3 is not in C minor: edit+right from C-3 shows D-3.
	ed = r.editor()
	if _, err := ed.WritePhrase(map[int]Step{0: {Note: ptr("C#3")}}, false); err == nil || IsInterference(err) ||
		!strings.Contains(err.Error(), "C#3 is not a note of the project's scale") {
		t.Fatalf("C#3 in C minor: %v (presses %v)", err, ed.Log)
	}
	if n := view.NoteName(note()); n != "C-3" && n != "D-3" {
		t.Fatalf("note %s after C#3", n)
	}
}

// An empty transpose shows 00, and its first edit+right inserts the last
// transpose used plus one: that probe, dropped, is pressed again, not
// taken for 00 (engine-14).
func TestDroppedProbe(t *testing.T) {
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) { m.EmptyTransposes = true; m.Song[0][0] = 5 })
	ed := r.editor()
	if _, err := ed.SetChain(5, map[int]ChainRow{0: {Phrase: ptr("03"), Transpose: ptr("10")}, 1: {Phrase: ptr("04")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) { m.DropPresses = map[wire.Buttons]int{wire.Edit | wire.Right: 1} })
	ed = r.editor()
	if _, err := ed.SetChain(5, map[int]ChainRow{1: {Transpose: ptr("05")}}, false, false); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if tr := m.Chains[5][1].Transpose; tr != 5 {
			t.Errorf("chain 05 row 1 transpose %02X, want 05 (presses %v)", tr, ed.Log)
		}
	})
}

// A note delete the M8 draws late is pressed again, and that press writes
// a note-off on the emptied step: omm8 clears it, as its own (engine-12).
func TestLateDeleteBecomesNoteOff(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(1, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.WritePhrase(map[int]Step{0: {Note: ptr("C-4"), Volume: ptr("10"), Instrument: ptr("00")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	deletes := 0
	r.m8.Do(func(m *vm8.M8) {
		m.AfterPress = func(m *vm8.M8) {
			st := &m.Phrases[0][0]
			if st.Note != vm8.Empty || deletes >= 2 {
				return
			}
			switch deletes++; deletes {
			case 1: // the first delete: drawn only later
				st.Note, st.Volume, st.Instrument = 48, 0x10, 0
			case 2: // the press again lands on the step the first one emptied
				st.Note = vm8.Off
			}
		}
	})
	ed = r.editor()
	if _, err := ed.WritePhrase(map[int]Step{0: {Note: ptr("")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	r.m8.Do(func(m *vm8.M8) {
		if st := m.Phrases[0][0]; st.Note != vm8.Empty || deletes != 2 {
			t.Errorf("step 0 %+v after %d deletes", st, deletes)
		}
	})
	rs := ed.Receipts()
	if len(rs) == 0 || rs[0].After != "---" && rs[0].After != "" || !strings.Contains(strings.Join(rs[0].Notes, " "), "cleared at once") {
		t.Errorf("receipts %+v", rs)
	}
}
