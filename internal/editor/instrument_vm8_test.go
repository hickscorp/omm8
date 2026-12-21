package editor

import (
	"errors"
	"strings"
	"testing"

	"omm8/internal/vm8"
)

// onInstrument is a rig whose song has a phrase, which the instrument
// views open from.
func onInstrument(t *testing.T) (*rig, *Editor) {
	t.Helper()
	r := newRig(t)
	ed := r.editor()
	if _, err := ed.OpenPhrase(0, 1, 0); err != nil {
		r.fail(t, ed, err)
	}
	return r, ed
}

// instrument is instrument n of the virtual M8.
func instrument(r *rig, n int) (in vm8.Instrument) {
	r.m8.Do(func(m *vm8.M8) { in = m.Instruments[n] })
	return in
}

// TestSetInstrument gives an instrument of type NONE a type, values and
// modulators, and reads them back.
func TestSetInstrument(t *testing.T) {
	r, ed := onInstrument(t)
	mods := map[string]string{"MOD1": "LFO", "MOD1 DEST": "CUTOFF", "MOD1 FREQ": "20", "MOD2 AMT": "40"}
	if _, err := ed.SetInstrument(0, "WAVSYNTH", map[string]string{"CUTOFF": "80", "SHAPE": "SQUARE"}, mods); err != nil {
		r.fail(t, ed, err)
	}
	in := instrument(r, 0)
	if in.Type != 1 || in.Params["CUTOFF"] != 0x80 || in.Params["SHAPE"] != 2 {
		t.Fatalf("instrument 00: %+v", in)
	}
	if m := in.Mods[0]; m.Type != 3 || m.Dest != 3 || m.Params["FREQ"] != 0x20 || in.Mods[1].Amt != 0x40 {
		t.Fatalf("modulators: %+v", in.Mods)
	}
	if len(ed.Receipts()) == 0 {
		t.Fatal("no receipts")
	}
	got, err := ed.ReadInstrument(0)
	if err != nil {
		r.fail(t, ed, err)
	}
	if mods, _ := got["mods"].(map[string]string); got["TYPE"] != "WAVSYNTH" || got["CUTOFF"] != "80" || mods["MOD1"] != "03LFO" {
		t.Fatalf("read: %v", got)
	}
	read, _ := got["mods"].(map[string]string) // the modulators, as m8_read gives them
	if read["MOD1"] != "03LFO" || read["MOD1 DEST"] != "03CUTOFF" || read["MOD1 FREQ"] != "20" || read["MOD2 AMT"] != "40" {
		t.Fatalf("modulators read: %v", read)
	}
	// A typo in a modulator's name changes nothing.
	if _, err := ed.SetInstrument(0, "", map[string]string{"CUTOFF": "10"}, map[string]string{"MOD9 AMT": "00"}); err == nil {
		t.Fatal("MOD9 accepted")
	}
	if instrument(r, 0).Params["CUTOFF"] != 0x80 {
		t.Fatal("CUTOFF changed by a refused call")
	}
}

// TestLoseChanges checks LOSE CHANGES TO INSTRUMENT?, which a TYPE change
// on an edited instrument asks: omm8 answers OK for an instrument it set
// up itself from NONE, and CANCEL for anyone else's, which then keeps its
// type.
func TestLoseChanges(t *testing.T) {
	r, ed := onInstrument(t)
	r.m8.Do(func(m *vm8.M8) {
		m.Instruments[1].Type, m.Instruments[1].Edited = 1, true // the player's
	})
	if _, err := ed.SetInstrument(0, "WAVSYNTH", map[string]string{"CUTOFF": "80"}, nil); err != nil {
		r.fail(t, ed, err)
	}
	ed = r.editor()
	if _, err := ed.SetInstrument(0, "MACROSYN", nil, nil); err != nil {
		r.fail(t, ed, err)
	}
	if in := instrument(r, 0); in.Type != 2 {
		t.Fatalf("omm8's instrument: type %d", in.Type)
	}
	if rs := ed.Receipts(); len(rs) == 0 || !strings.Contains(strings.Join(rs[0].Notes, " "), "LOSE CHANGES") {
		t.Fatalf("receipts: %+v", rs)
	}

	ed = r.editor()
	_, err := ed.SetInstrument(1, "SAMPLER", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "LOSE CHANGES TO INSTRUMENT?") || !strings.Contains(err.Error(), "CANCEL") {
		t.Fatalf("the player's instrument: %v", err)
	}
	if in := instrument(r, 1); in.Type != 1 {
		t.Fatalf("the player's instrument changed type: %d", in.Type)
	}
	if v := ed.View(); v.Prompt != nil {
		t.Fatalf("the prompt is left open: %s", v.Summary())
	}
}

// failingCC is a MIDI port that fails.
type failingCC struct{}

func (failingCC) CC(_, _, _ int) error { return errors.New("no MIDI") }

// TestMIDIMap maps a CC to an instrument's value with OPTION held, which
// is let go after, the CC sent or not.
func TestMIDIMap(t *testing.T) {
	r, ed := onInstrument(t)
	if _, err := ed.SetInstrument(0, "WAVSYNTH", nil, nil); err != nil {
		r.fail(t, ed, err)
	}
	msg, err := ed.MIDIMap(r.m8, 0, "CUTOFF", 74, 1)
	if err != nil {
		r.fail(t, ed, err)
	}
	if msg != vm8.MapMessage {
		t.Fatalf("message %q", msg)
	}
	if held := r.conn.Held(); held != 0 {
		t.Fatalf("%s still held", held)
	}
	var mp vm8.Mapping
	r.m8.Do(func(m *vm8.M8) { mp = m.Mappings[0] })
	if mp.Channel != 1 || mp.CC != 74 || mp.Dest != "I00:CUTOFF" {
		t.Fatalf("mapping: %+v", mp)
	}
	// Mapped again: the M8 says nothing, and the CC moves the value.
	msg, err = ed.MIDIMap(r.m8, 0, "CUTOFF", 74, 1)
	if err != nil || !strings.HasPrefix(msg, "already mapped") {
		t.Fatalf("mapped again: %q %v", msg, err)
	}
	if _, err := ed.MIDIMap(failingCC{}, 0, "RES", 75, 1); err == nil {
		t.Fatal("a failed CC mapped")
	}
	if held := r.conn.Held(); held != 0 {
		t.Fatalf("%s still held after a failed CC", held)
	}
}
