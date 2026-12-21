package editor

import (
	"slices"
	"strings"
	"testing"

	"omm8/internal/golden"
	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/view"
	"omm8/internal/vm8"
)

// fxIndex is the index of an effect command in the profile's list.
func fxIndex(t *testing.T, name string) int {
	t.Helper()
	i := slices.IndexFunc(profile.Fallback().Firmware.FX, func(f profile.FXCommand) bool { return f.Name == name })
	if i < 0 {
		t.Fatalf("no effect %s", name)
	}
	return i
}

// tableRig is a rig with a song row, a chain and a phrase whose first step
// plays instrument 05: the way to the instrument and table views.
func tableRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Song[0][0], m.Chains[0][0].Phrase = 0, 0
		m.Phrases[0][0].Note, m.Phrases[0][0].Volume, m.Phrases[0][0].Instrument = 48, 0x40, 5
	})
	return r
}

// Tables 80 to FF belong to no instrument: the table view steps its own
// number there. On the way, each table up to 7F made its instrument the
// current one; Restore puts the first one back.
func TestReadTableAbove7F(t *testing.T) {
	r := tableRig(t)
	tsp, rnl := fxIndex(t, "TSP"), fxIndex(t, "RNL")
	r.m8.Do(func(m *vm8.M8) {
		m.Tables[0x81][0].FX[0] = vm8.FX{Command: tsp, Value: 0xFA}
		m.Tables[0x81][0].FX[1] = vm8.FX{Command: rnl, Value: 0x06}
	})
	ed := r.editor()
	g, err := ed.ReadGrid("table", 0x81)
	if err != nil {
		r.fail(t, ed, err)
	}
	if got := g.Rows["0"]; got["fx1"] != "TSPFA" || got["fx2"] != "RNL06" {
		t.Errorf("table 81 row 0 reads %v", got)
	}
	if i := r.m8.Instrument(); i == 5 {
		t.Fatalf("instrument %02X: the steps through tables 15-75 should have moved it", i)
	}
	ed.Restore(view.Position{Kind: "song", Row: 0, Column: "track1"})
	if i := r.m8.Instrument(); i != 5 {
		t.Errorf("instrument %02X after Restore, want 05", i)
	}
	if v := ed.View(); v.Kind != "song" {
		t.Errorf("Restore left the M8 on %s", v.Summary())
	}
}

func TestSetTableAbove7F(t *testing.T) {
	r := tableRig(t)
	ed := r.editor()
	rows := map[int]TableRow{0: {FX: []*FX{{"TSP", "FA"}}}, 0xF: {FX: []*FX{{"TIC", "60"}}}}
	if _, err := ed.SetTable(0x90, rows, false); err != nil {
		r.fail(t, ed, err)
	}
	tsp, tic := fxIndex(t, "TSP"), fxIndex(t, "TIC")
	var got [2]vm8.FX
	r.m8.Do(func(m *vm8.M8) { got = [2]vm8.FX{m.Tables[0x90][0].FX[0], m.Tables[0x90][0xF].FX[0]} })
	if got != [2]vm8.FX{{Command: tsp, Value: 0xFA}, {Command: tic, Value: 0x60}} {
		t.Errorf("table 90 holds %v", got)
	}
	if !ed.HasInstrument(0x7F) || ed.HasInstrument(0x80) {
		t.Error("HasInstrument: 7F is instrument 7F's table, 80 belongs to none")
	}
}

// A user left on table 80 gets put back there.
func TestRestoreTableAbove7F(t *testing.T) {
	r := tableRig(t)
	ed := r.editor()
	ed.Restore(view.Position{Kind: "table", Number: 0x80, Row: 2, Column: "fx1"})
	v := ed.View()
	if !shows(v, "table", 0x80) || v.CursorRow == nil || *v.CursorRow != 2 {
		t.Fatalf("Restore left the M8 on %s", v.Summary())
	}
}

func TestTableAboveFFRefused(t *testing.T) {
	r := tableRig(t)
	ed := r.editor()
	before := r.m8.Presses()
	if _, err := ed.OpenTable(0x100); err == nil || !strings.Contains(err.Error(), "up to FF") {
		t.Fatalf("want a refusal, got %v", err)
	}
	if n := r.m8.Presses() - before; n != 0 {
		t.Fatalf("%d presses before the refusal", n)
	}
}

// replayed is the views read at each golden frame of a recording in
// testdata/recordings/model02.
func replayed(t *testing.T, name string) []view.View {
	t.Helper()
	var vs []view.View
	_, _, err := golden.Replay("../../testdata/recordings/model02/"+name+".golden.json", func(_ golden.Frame, s *raster.Screen) {
		vs = append(vs, view.Parse(s))
	})
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

// On the M8 (6.6.5), omm8 opened table 80 of GEN_FLUTEALCHEMY with
// m8_read: from the song view, from the instrument view, and while the
// song played. Each time it read the table's rows, and went back to the
// song view.
func TestTable80OnTheM8(t *testing.T) {
	for _, name := range []string{"table80-from-song", "table80-from-instrument", "table80-while-playing"} {
		t.Run(name, func(t *testing.T) {
			vs := replayed(t, name)
			found := false
			for _, v := range vs {
				if shows(v, "table", 0x80) && len(v.Rows) == 16 && v.Rows[0].Cells["fx1"]+v.Rows[0].Cells["fx1_value"] == "PVB00" &&
					v.Rows[0xF].Cells["fx3"]+v.Rows[0xF].Cells["fx3_value"] == "TIC60" {
					found = true
				}
			}
			if !found {
				t.Error("table 80 never read whole")
			}
			if last := vs[len(vs)-1]; last.Kind != "song" {
				t.Errorf("left on %s", last.Summary())
			}
		})
	}
}

// The table view's number, stepped by hand on the M8 (6.6.5): by 16 from
// table 00 to 80, then 81; from 70 it stops at FF, and at 00 going down; and the tables up to
// 7F it passed made instrument 70 current.
func TestTableStepsOnTheM8(t *testing.T) {
	numbers := func(name, kind string) []int {
		var ns []int
		for _, v := range replayed(t, name) {
			if v.Kind == kind && v.Number != nil && (len(ns) == 0 || ns[len(ns)-1] != *v.Number) {
				ns = append(ns, *v.Number)
			}
		}
		return ns
	}
	for _, c := range []struct {
		name, kind string
		want       []int
	}{
		{"table-steps-to-81", "table", []int{0x00, 0x10, 0x20, 0x30, 0x40, 0x50, 0x60, 0x70, 0x80, 0x81}},
		{"table-steps-to-ff", "table", []int{0x70, 0x80, 0x90, 0xA0, 0xB0, 0xC0, 0xD0, 0xE0, 0xF0, 0xFF}},
		{"table-81-to-instrument", "instrument", []int{0x70}},
	} {
		if got := numbers(c.name, c.kind); !slices.Equal(got, c.want) {
			t.Errorf("%s: %s %X, want %X", c.name, c.kind, got, c.want)
		}
	}
	down := numbers("table-steps-to-00", "table")
	if len(down) == 0 || down[len(down)-1] != 0 || slices.Contains(down, 0x100) {
		t.Errorf("table-steps-to-00: tables %X", down)
	}
}
