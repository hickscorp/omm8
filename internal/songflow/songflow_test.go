package songflow

import (
	"testing"
	"time"

	"omm8/internal/model"
	"omm8/internal/profile"
	"omm8/internal/view"
)

func ptr[T any](v T) *T { return &v }

// grid is a whole chain or phrase view: cells by row, the rest empty.
func grid(kind string, n int, cells map[int]map[string]string) view.View {
	v := view.View{Kind: kind, Number: ptr(n), CursorRow: ptr(0), CursorText: ptr("--")}
	cols := []string{"phrase", "transpose"}
	if kind == model.Phrase {
		cols = []string{"note", "volume", "instrument", "fx1", "fx1_value", "fx2", "fx2_value", "fx3", "fx3_value"}
	}
	v.CursorColumn = &cols[0]
	for r := range 16 {
		row := view.Row{Row: r, Cells: map[string]string{}}
		for _, c := range cols {
			switch c {
			case "note", "fx1", "fx2", "fx3":
				row.Cells[c] = "---"
			case "transpose", "fx1_value", "fx2_value", "fx3_value":
				row.Cells[c] = "00"
			default:
				row.Cells[c] = "--"
			}
		}
		for c, x := range cells[r] {
			row.Cells[c] = x
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

// song is a whole song view of rows 00-0F, track 1 holding chains.
func song(live bool, chains map[int]string) view.View {
	v := view.View{Kind: "song", CursorRow: ptr(0), CursorColumn: ptr("1"), CursorText: ptr("--")}
	if live {
		v.Kind = "live"
	}
	for r := range 16 {
		row := view.Row{Row: r}
		for t := 1; t <= 8; t++ {
			c := "--"
			if x, ok := chains[r]; ok && t == 1 {
				c = x
			}
			row.Tracks = append(row.Tracks, c)
		}
		v.Rows = append(v.Rows, row)
	}
	return v
}

func TestConditions(t *testing.T) {
	t.Parallel()
	lay := profile.Fallback().Firmware.Layout
	m := model.New(&lay)
	now := time.Now()
	m.Observe(song(false, map[int]string{0: "00", 1: "01", 2: "02", 4: "03"}), now, false)
	if got, want := Conditions(m, 1, 0, 2), "flow FX not checked: chains 00 01 02 unseen"; got != want {
		t.Errorf("nothing seen:\n got %q\nwant %q", got, want)
	}
	m.Observe(grid(model.Chain, 0, map[int]map[string]string{0: {"phrase": "1A"}, 1: {"phrase": "1B"}}), now, false)
	m.Observe(grid(model.Chain, 1, map[int]map[string]string{0: {"phrase": "1A"}}), now, false)
	m.Observe(grid(model.Chain, 2, nil), now, false)
	m.Observe(grid(model.Phrase, 0x1A, map[int]map[string]string{
		7:   {"fx2": "SNG", "fx2_value": "04"},
		9:   {"fx1": "HOP", "fx1_value": "00"}, // not a flow effect
		0xB: {"fx3": "HOP", "fx3_value": "FF"},
	}), now, false)
	if got, want := Conditions(m, 1, 0, 2), "flow FX: SNG 04: phrase 1A step 7, HOPFF: phrase 1A step B; flow FX not checked: phrases 1B unseen"; got != want {
		t.Errorf("1B unseen:\n got %q\nwant %q", got, want)
	}
	m.Observe(grid(model.Phrase, 0x1B, nil), now, false)
	if got, want := Conditions(m, 1, 2, 2), "flow FX: none"; got != want {
		t.Errorf("chain 02 empty:\n got %q\nwant %q", got, want)
	}
	m.Observe(song(true, map[int]string{0: "00", 1: "01", 2: "02", 4: "03"}), now, false)
	if got, want := Conditions(m, 1, 2, 2), "flow FX: none; unless cued"; got != want {
		t.Errorf("live:\n got %q\nwant %q", got, want)
	}
}
