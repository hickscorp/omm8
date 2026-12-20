package editor

import (
	"strings"
	"testing"

	"omm8/internal/wire"
)

// With several bad rows, the error is always the first one's: the checks
// go through the rows in order, not in the map's random one.
func TestCheckNamesTheFirstBadRow(t *testing.T) {
	steps := map[int]Step{}
	chains := map[int]ChainRow{}
	tables := map[int]TableRow{}
	for r := 2; r < gridLen; r++ {
		steps[r] = Step{Volume: ptr("1FF")}
		chains[r] = ChainRow{Phrase: ptr("1FF")}
		tables[r] = TableRow{Volume: ptr("1FF")}
	}
	for range 20 {
		for what, err := range map[string]error{
			"steps": CheckSteps(steps), "chain rows": CheckChainRows(chains), "table rows": CheckTableRows(tables),
		} {
			if err == nil || !strings.HasPrefix(err.Error(), "row 2 ") {
				t.Fatalf("%s: want the error of row 2, got %v", what, err)
			}
		}
	}
}

// A note goes on a receipt once, however many batches of presses repeat it.
func TestReceiptNoteOnce(t *testing.T) {
	var r Receipt
	r.note(droppedNote)
	r.note(droppedNote)
	r.note("other")
	if len(r.Notes) != 2 {
		t.Errorf("notes %q, want each once", r.Notes)
	}
}

// WriteTable checks its rows before pressing anything, as WritePhrase does.
func TestWriteTableChecksFirst(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	pressed := len(ed.Log)
	if _, err := ed.WriteTable(map[int]TableRow{0: {Volume: ptr("10")}, 3: {Transpose: ptr("1FF")}}); err == nil ||
		!strings.Contains(err.Error(), "out of range") {
		t.Fatalf("want an out-of-range error, got %v", err)
	}
	if len(ed.Log) != pressed {
		t.Errorf("presses after the bad value: %v", ed.Log[pressed:])
	}
}

// An effect value past FF is refused before anything is pressed, also
// when it reaches setFX without the step checks.
func TestSetFXOutOfRange(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	pressed := len(ed.Log)
	if _, err := ed.setFX(0, 1, "ARP", "1FF"); err == nil || !strings.Contains(err.Error(), "not hex 00-FF") {
		t.Fatalf("want a not-hex error, got %v", err)
	}
	if len(ed.Log) != pressed {
		t.Errorf("presses after the bad value: %v", ed.Log[pressed:])
	}
}

// Two unchecked EDITs in a row (a new project's NEW, then OK) are kept out
// of the double-tap window: on a song cell holding a chain in use, a double
// tap would put an unused chain there.
func TestUncheckedEditsAreNoDoubleTap(t *testing.T) {
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.WritePhraseAt(0, 1, 0, map[int]Step{0: {Note: ptr("C-4")}}, false); err != nil {
		r.fail(t, ed, err)
	}
	if _, err := ed.OpenSongCell(0, 1, false); err != nil {
		r.fail(t, ed, err)
	}
	chain := r.m8.Song[0][0]
	for range 2 {
		if err := ed.pressUnchecked(wire.Edit); err != nil {
			r.fail(t, ed, err)
		}
	}
	if c := r.m8.Song[0][0]; c != chain {
		t.Errorf("song 00 track 1 holds chain %d after two EDITs, want %d", c, chain)
	}
}
