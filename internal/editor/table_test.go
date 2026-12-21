package editor

import (
	"slices"
	"strings"
	"testing"

	"omm8/internal/profile"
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
