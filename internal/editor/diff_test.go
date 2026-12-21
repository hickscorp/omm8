package editor

import (
	"reflect"
	"testing"

	"omm8/internal/view"
)

func phraseRow(kv ...string) map[string]string {
	r := map[string]string{"note": "---", "volume": "--", "instrument": "--", "fx1": "---", "fx1_value": "00",
		"fx2": "---", "fx2_value": "00", "fx3": "---", "fx3_value": "00"}
	for i := 0; i < len(kv); i += 2 {
		r[kv[i]] = kv[i+1]
	}
	return r
}

func TestExplained(t *testing.T) {
	// 10 + 16 - 2 (one big step up, two small down) = 1E
	if !explained(0x10, 0x1E, 16, 1, -1, 2) || !explained(0x10, 0x0E, 16, 1, -1, 2) ||
		!explained(0x10, 0x18, 16, 1, -1, 2) {
		t.Error("presses that can explain the value")
	}
	if explained(0x10, 0x05, 16, 1, -1, 2) || explained(0x10, 0x30, 16, 1, -1, 2) {
		t.Error("someone else's value explained")
	}
}

func TestStepDiff(t *testing.T) {
	row := phraseRow("note", "C-4", "volume", "40", "fx1", "ARP", "fx1_value", "37")
	if stepDiff(row, Step{Note: ptr("C-4"), Volume: ptr("40")}, false) != nil {
		t.Error("no change expected")
	}
	if stepDiff(row, Step{Note: ptr("c-4"), Volume: ptr("40"), FX: []*FX{{"ARP", "37"}}}, false) != nil {
		t.Error("no change expected with the same effect")
	}
	d := stepDiff(row, Step{Note: ptr("C-4")}, true) // volume and ARP must go
	if d.Note != nil || d.Volume == nil || *d.Volume != "" || d.Instrument != nil {
		t.Fatalf("%+v", d)
	}
	if !reflect.DeepEqual(d.FX, []*FX{{"", "00"}, nil, nil}) {
		t.Fatalf("fx %v", d.FX)
	}
	d = stepDiff(row, Step{Note: ptr("D-4"), FX: []*FX{nil, {"DEL", "03"}}}, false)
	if *d.Note != "D-4" || !reflect.DeepEqual(d.FX, []*FX{nil, {"DEL", "03"}, nil}) {
		t.Fatalf("%+v", d)
	}
}

func TestTableDiff(t *testing.T) {
	row := map[string]string{"transpose": "00", "volume": "--", "fx1": "THO", "fx1_value": "00",
		"fx2": "---", "fx2_value": "00", "fx3": "---", "fx3_value": "00"}
	if tableDiff(row, TableRow{Transpose: ptr("00"), FX: []*FX{{"THO", "00"}}}, true) != nil {
		t.Error("no change expected")
	}
	d := tableDiff(row, TableRow{Transpose: ptr("0C")}, true)
	if *d.Transpose != "0C" || !reflect.DeepEqual(d.FX, []*FX{{"", "00"}, nil, nil}) {
		t.Fatalf("%+v", d)
	}
}

func TestGridRows(t *testing.T) {
	rows := []view.Row{
		{Row: 0, Cells: phraseRow("note", "C-4", "fx1", "ARP", "fx1_value", "37")},
		{Row: 1, Cells: phraseRow()},
	}
	cols := []string{"note", "volume", "instrument", "fx1", "fx1_value", "fx2", "fx2_value", "fx3", "fx3_value"}
	want := map[string]map[string]string{"0": {"note": "C-4", "fx1": "ARP37"}}
	if got := GridRows(cols, rows); !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}

func TestNotes(t *testing.T) {
	if n, ok := view.NoteNumber("C-4"); !ok || n != 48 || view.NoteName(n) != "C-4" {
		t.Fatal(n)
	}
	if n, ok := view.NoteNumber("G#A"); !ok || view.NoteName(n) != "G#A" {
		t.Fatal("hex octave")
	}
	if normNote(" off ") != "OFF" || normNote("a#2") != "A#2" {
		t.Fatal("normNote")
	}
}

// An effect given without a value means 00, and then it is already so.
func TestFxDiffEmptyValueIsZero(t *testing.T) {
	row := map[string]string{"fx1": "ARP", "fx1_value": "00"}
	if _, changed := fxDiff(row, []*FX{{"ARP", ""}}, false); changed {
		t.Error("ARP with no value differs from ARP00")
	}
}

// A note cleared takes its step's volume and instrument with it: an exact
// write that keeps them writes them again after the note (dev-write-8).
func TestStepDiffKeepsWhatAClearTakes(t *testing.T) {
	row := phraseRow("note", "D#4", "volume", "60", "instrument", "7E", "fx1", "ARP", "fx1_value", "37")
	d := stepDiff(row, Step{Volume: ptr("60")}, true)
	if d == nil || d.Note == nil || *d.Note != "" || d.Volume == nil || *d.Volume != "60" ||
		d.Instrument == nil || *d.Instrument != "" {
		t.Fatalf("%+v", d)
	}
	d = stepDiff(row, Step{Note: ptr(""), Volume: ptr("60"), Instrument: ptr("7E")}, false)
	if d == nil || d.Volume == nil || *d.Volume != "60" || d.Instrument == nil || *d.Instrument != "7E" {
		t.Fatalf("%+v", d)
	}
	// Left alone when the note stays.
	if d = stepDiff(row, Step{Note: ptr("D#4"), Volume: ptr("60")}, false); d != nil {
		t.Fatalf("%+v", d)
	}
}
