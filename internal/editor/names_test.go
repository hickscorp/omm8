package editor

import (
	"testing"
)

// TestClosestName checks which names a near miss is taken for, and that
// one that could be several names is none.
func TestClosestName(t *testing.T) {
	inst := []string{"AMP", "CUTOFF", "RES", "TBL.TIC", "TRANSP.", "SHAPE", "DEL", "REV"}
	fx := []string{"DELAY FEEDBACK", "DELAY TIME L", "DELAY TIME R", "MODFX MOD DEPTH", "REVERB MOD DEPTH", "REVERB ROOM SIZE", "REVERB DECAY"}
	mods := []string{"MOD1", "MOD1 DEC", "MOD1 DEST", "MOD1 AMT", "MOD2", "MOD2 DEC"}
	for _, c := range []struct {
		asked string
		names []string
		want  string
	}{
		{"TRANSP", inst, "TRANSP."}, {"transp.", inst, "TRANSP."}, {"TRANSPOSE", inst, "TRANSP."},
		{"tbl tic", inst, "TBL.TIC"}, {"cutoff", inst, "CUTOFF"}, {"RESONANCE", inst, "RES"},
		{"DE", inst, ""}, {"VOLUME", inst, ""}, {"", inst, ""},
		{"REVERB SIZE", fx, "REVERB ROOM SIZE"}, {"ROOM SIZE", fx, "REVERB ROOM SIZE"}, {"FEEDBACK", fx, "DELAY FEEDBACK"},
		{"MOD DEPTH", fx, ""}, {"DELAY TIME", fx, ""}, {"reverb_decay", fx, "REVERB DECAY"},
		{"MOD1 DECAY", mods, "MOD1 DEC"}, {"mod1 destination", mods, "MOD1 DEST"}, {"MOD3 DEC", mods, ""},
		{"MOD1 DE", mods, ""}, {"MOD1 AMOUNT", mods, "MOD1 AMT"},
	} {
		got, _ := closestName(c.asked, c.names)
		if got != c.want {
			t.Errorf("closestName(%q) = %q, want %q", c.asked, got, c.want)
		}
	}
	// A close name gives way to the name itself when both are given.
	got := closeNames(map[string]string{"TRANSP": "OFF", "TRANSP.": "ON", "res": "10"}, inst)
	if got["TRANSP."] != "ON" || got["TRANSP"] != "OFF" || got["RES"] != "10" {
		t.Errorf("closeNames: %v", got)
	}
}

// TestSetInstrumentCloseNames sets an instrument with names that are not
// quite the M8's, and modulator settings given among the parameters.
func TestSetInstrumentCloseNames(t *testing.T) {
	r, ed := onInstrument(t)
	params := map[string]string{"cutoff": "80", "TRANSP": "OFF", "MOD1 TYPE": "LFO", "MOD1 DEST": "CUTOFF", "MOD1 FREQUENCY": "20"}
	if _, err := ed.SetInstrument(0, "WAVSYNTH", params, map[string]string{"MOD2 AMOUNT": "40"}); err != nil {
		r.fail(t, ed, err)
	}
	in := instrument(r, 0)
	if in.Params["CUTOFF"] != 0x80 || in.Params["TRANSP."] != 0 {
		t.Fatalf("instrument 00: %+v", in)
	}
	if m := in.Mods[0]; m.Type != 3 || m.Dest != 3 || m.Params["FREQ"] != 0x20 || in.Mods[1].Amt != 0x40 {
		t.Fatalf("modulators: %+v", in.Mods)
	}
	// A name that is close to nothing is still refused, and changes nothing.
	if _, err := ed.SetInstrument(0, "", map[string]string{"CUTOFF": "10", "WOBBLE": "10"}, nil); err == nil {
		t.Fatal("WOBBLE accepted")
	}
	if instrument(r, 0).Params["CUTOFF"] != 0x80 {
		t.Fatal("CUTOFF changed by a refused call")
	}
}

// An FM RATIO given as it shows needs no write, in whatever spelling.
func TestSameDecimals(t *testing.T) {
	for _, c := range []struct {
		value string
		same  bool
	}{{"01.00 01.00 03.50 02.00", true}, {"1 1 3.5 2", true}, {"1 1 3 2", false}, {"1 1 3.5", false}, {"1 1 x 2", false}} {
		if got := sameDecimals(c.value, "01.00 01.00 03.50 02.00"); got != c.same {
			t.Errorf("%q: %v", c.value, got)
		}
	}
}
