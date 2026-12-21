package editor

import (
	"fmt"
	"strings"

	"omm8/internal/model"
	"omm8/internal/view"
)

// FX is an effect: a command ("ARP", "" to clear) and its hex value.
type FX struct{ Command, Value string }

// Step is one phrase step. A nil field is left alone; "" clears it.
type Step struct {
	Note       *string // "C-4", "OFF", "" (clear)
	Volume     *string // hex "64"
	Instrument *string // hex "00"
	FX         []*FX   // per slot; nil leaves the slot alone
}

// ChainRow is one chain row. A nil field is left alone; "" clears it.
type ChainRow struct {
	Phrase    *string
	Transpose *string
}

// TableRow is one table row. A nil field is left alone; "" clears it.
type TableRow struct {
	Transpose *string // hex semitones (80-FF negative)
	Volume    *string
	FX        []*FX
}

// ptr is a pointer to a copy of v, for the optional fields of a write.
func ptr[T any](v T) *T { return &v }

// hex reads a cell's hex number; false for an empty cell ("--") or text
// that is not hex.
func hex(text string) (int, bool) { return view.HexValue(text) }

// hexEq compares two optional hex texts: both empty, or the same number.
func hexEq(a, b string) bool {
	x, okA := hex(a)
	y, okB := hex(b)
	return okA == okB && x == y
}

// normNote is a note in the M8's spelling: "c-4" -> "C-4", "off" -> "OFF".
func normNote(note string) string {
	n := strings.ToUpper(strings.TrimSpace(note))
	if n == "" || n == "OFF" {
		return n
	}
	if num, ok := view.ParseNote(n); ok {
		return view.NoteName(num)
	}
	return n
}

// fxHave is the command and value in effect slot 1-3 of a row as read,
// normalized; both "" for an empty slot.
func fxHave(row map[string]string, slot int) (command, value string) {
	cmd := model.Normalize(row[fmt.Sprintf("fx%d", slot)])
	if cmd == "" {
		return "", ""
	}
	return cmd, strings.TrimSpace(row[fmt.Sprintf("fx%d_value", slot)])
}

// fxDiff is what must change for the effect slots of a row to be want:
// one entry per slot, nil where the slot is already so or not given.
// exact: a slot not given must be empty. changed tells whether any slot
// must change.
func fxDiff(row map[string]string, want []*FX, exact bool) (out []*FX, changed bool) {
	out = make([]*FX, fxSlots)
	for slot := 1; slot <= fxSlots; slot++ {
		var w *FX
		if slot <= len(want) {
			w = want[slot-1]
		}
		if w == nil && exact {
			w = &FX{"", "00"}
		}
		if w == nil {
			continue
		}
		cmd, val := strings.ToUpper(strings.TrimSpace(w.Command)), strings.ToUpper(strings.TrimSpace(w.Value))
		if cmd != "" && val == "" {
			val = "00" // writeFX writes 00 for a missing value: compare like that
		}
		haveCmd, haveVal := fxHave(row, slot)
		if cmd == haveCmd && (cmd == "" || val == haveVal) {
			continue
		}
		out[slot-1] = &FX{cmd, val}
		changed = true
	}
	return out, changed
}

// stepDiff is what must change for a phrase row to be want; nil if
// nothing. exact: fields not given must be empty.
func stepDiff(row map[string]string, want Step, exact bool) *Step {
	var d Step
	changed := false
	note := want.Note
	if note == nil && exact {
		note = ptr("")
	}
	if note != nil && normNote(*note) != normNote(model.Normalize(row["note"])) {
		d.Note, changed = note, true
	}
	for _, f := range []struct {
		name string
		want *string
		dst  **string
	}{{"volume", want.Volume, &d.Volume}, {"instrument", want.Instrument, &d.Instrument}} {
		v := f.want
		if v == nil && exact {
			v = ptr("")
		}
		// A note deleted clears its step's volume and instrument, and one
		// inserted fills them in: a value wanted is written after the
		// note, even when the step shows it now (dev-write-8).
		if v != nil && (d.Note != nil || !hexEq(*v, row[f.name])) {
			*f.dst, changed = v, true
		}
	}
	fx, fxChanged := fxDiff(row, want.FX, exact)
	if fxChanged {
		d.FX = fx
	}
	if !changed && !fxChanged {
		return nil
	}
	return &d
}

// tableDiff is what must change for a table row to be want; nil if nothing.
func tableDiff(row map[string]string, want TableRow, exact bool) *TableRow {
	var d TableRow
	changed := false
	tsp := want.Transpose
	if tsp == nil && exact {
		tsp = ptr("00")
	}
	if tsp != nil {
		a, _ := hex(*tsp)
		b, _ := hex(row["transpose"])
		if a != b {
			t := *tsp
			if t == "" {
				t = "00"
			}
			d.Transpose, changed = &t, true
		}
	}
	vol := want.Volume
	if vol == nil && exact {
		vol = ptr("")
	}
	if vol != nil && !hexEq(*vol, row["volume"]) {
		d.Volume, changed = vol, true
	}
	fx, fxChanged := fxDiff(row, want.FX, exact)
	if fxChanged {
		d.FX = fx
	}
	if !changed && !fxChanged {
		return nil
	}
	return &d
}

// GridRows is a grid's non-empty rows for agents: {"3": {"note": "C-4",
// "fx1": "ARP37"}}, effects joined with their values, empty cells left out.
func GridRows(columns []string, rows []view.Row) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, r := range rows {
		cells := map[string]string{}
		for _, f := range columns {
			if strings.HasSuffix(f, "_value") {
				continue
			}
			text := model.Normalize(r.Cells[f])
			switch {
			case strings.HasPrefix(f, "fx"):
				if text != "" {
					cells[f] = text + model.Normalize(r.Cells[f+"_value"])
				}
			case text != "" && !(f == "transpose" && text == "00"):
				cells[f] = text
			}
		}
		if len(cells) > 0 {
			out[fmt.Sprintf("%X", r.Row)] = cells
		}
	}
	return out
}
