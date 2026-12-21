package explain

import (
	"slices"
	"strings"
	"testing"
)

func TestSongMap(t *testing.T) {
	in := SongIn{
		Song: map[int]map[int]string{0: {1: "00", 2: "01", 8: "02"}, 1: {1: "03"}},
		Chains: map[int]Grid{
			0: {"0": {"phrase": "00"}},
			1: {"0": {"phrase": "00", "transpose": "0C"}},
			2: {"0": {"phrase": "02"}},
			3: {"0": {"phrase": "03"}},
		},
		Phrases: map[int]Grid{
			0: {"0": {"note": "C-7", "fx1": "PAN00", "fx2": "RNLFF", "fx3": "TBX80"}, "1": {"note": "C-7", "fx1": "CHAF8"}, "2": {"fx1": "HOP01"}},
			2: {"0": {"fx1": "GRV1F", "fx2": "TBX81", "fx3": "VMVE0"}, "F": {"fx1": "SNG01"}},
			3: {"0": {"note": "OFF", "fx1": "HOPFF"}},
		},
		Tables: map[int]Grid{
			0x80: {"0": {"fx1": "PVB00", "fx2": "RNL25", "fx3": "CHA80"}, "1": {"fx1": "HOP00", "fx2": "HOP00", "fx3": "HOP00"}, "F": {"fx1": "TIC60", "fx2": "TIC60", "fx3": "TIC60"}},
			0x81: {"0": {"fx1": "TSPFA", "fx2": "RNL06", "fx3": "CHAC0"}, "1": {"fx1": "HOP00", "fx2": "HOP00", "fx3": "HOP00"}, "F": {"fx1": "TIC60", "fx2": "TIC60", "fx3": "TIC60"}},
			0x05: {"0": {"fx1": "PIT00", "fx2": "RND0F"}},
			0x06: {"0": {"transpose": "0C"}},
		},
		Instruments: map[int]bool{5: true, 6: true},
		Grooves:     map[int][]int{0x1F: {0x60}},
		Tempo:       120,
	}
	got := in.Map(rules)
	for _, c := range []struct {
		lines []string
		want  string
	}{
		{got.Loops, "phrase 00 step 2 (row 00 track 1, row 00 track 2): HOP01 ends the phrase after step 1, taking no time itself (seen on the M8); the next one starts at step 1"},
		{got.Loops, "phrase 02 step F (row 00 track 8): SNG01 hops the track 1 song rows on"},
		{got.Loops, "phrase 03 step 0 (row 01 track 1): HOPFF stops the track"},
		{got.Chance, "phrase 00 step 1 (row 00 track 1, row 00 track 2): CHAF8: what is left of it plays about 100% of the time, what is right of it about 53%"},
		{got.Random, "phrase 00 step 0 (row 00 track 1, row 00 track 2): RNLFF randomizes PAN00: first digit by up to F, second by up to F"},
		{got.Conductors, "track 8 plays no note: phrases 02, with GRV, SNG, TBX, VMV"},
		{got.Grooves, "groove 1F, set by GRV at phrase 02 step 0 (row 00 track 8): 60 ticks a step (4 beats a step)"},
		{got.Song, "phrase 02 step 0 (row 00 track 8): VMVE0 (MIX VOLUME)"},
		{got.Song, "table 81 row 0 TSPFA (GLOBAL TRANSP.) changes the whole song"},
	} {
		found := false
		for _, l := range c.lines {
			found = found || strings.Contains(l, c.want)
		}
		if !found {
			t.Errorf("no %q in %q", c.want, c.lines)
		}
	}
	if len(got.AuxTables) != 2 || got.AuxTables[0].Table != "80" || !strings.Contains(got.AuxTables[0].StartedBy[0], "TBX80") ||
		!strings.Contains(got.AuxTables[0].Does.Speed, "TIC60") || got.AuxTables[1].StartedBy[0] != "phrase 02 step 0 (row 00 track 8) TBX81" {
		t.Errorf("aux tables %+v", got.AuxTables)
	}
	// Instrument 05's table re-rolls a command; 06's only transposes.
	if len(got.Instruments) != 1 || got.Instruments[0].Instrument != "05" {
		t.Errorf("instrument tables %+v", got.Instruments)
	}
	for _, c := range got.Conductors {
		if strings.Contains(c, "track 1") || strings.Contains(c, "track 2 ") {
			t.Errorf("a voice is no conductor: %s", c)
		}
	}
}

// RND re-rolls the command above it in its column, and REP after a VMV is a
// fade of the whole song.
func TestSongMapRepeats(t *testing.T) {
	in := SongIn{
		Song:    map[int]map[int]string{0: {8: "00"}},
		Chains:  map[int]Grid{0: {"0": {"phrase": "00"}}},
		Phrases: map[int]Grid{0: {"0": {"fx1": "VMVE0", "fx2": "PIT00"}, "4": {"fx1": "REPF0", "fx2": "RND0F"}}},
	}
	got := in.Map(rules)
	if want := "phrase 00 step 4 (row 00 track 8): REPF0 repeats VMVE0 (step 0), adding F0 each time: MIX VOLUME moves on its own"; !slices.Contains(got.Song, want) {
		t.Errorf("no %q in %q", want, got.Song)
	}
	if len(got.Random) != 1 || !strings.Contains(got.Random[0], "RND0F randomizes the previous command, PIT00 (step 0)") {
		t.Errorf("random %q", got.Random)
	}
}

// An instrument's table plays at the instrument's TBL.TIC, when omm8 has
// seen it.
func TestSongMapInstrumentTIC(t *testing.T) {
	in := SongIn{
		Song:        map[int]map[int]string{0: {1: "00"}},
		Chains:      map[int]Grid{0: {"0": {"phrase": "00"}}},
		Phrases:     map[int]Grid{0: {"0": {"note": "C-4", "instrument": "01"}}},
		Tables:      map[int]Grid{1: {"0": {"fx1": "PVB00", "fx2": "RNL25", "fx3": "CHA80"}}},
		Instruments: map[int]bool{1: true},
		TICs:        map[int]string{1: "02"},
	}
	got := in.Map(rules)
	if len(got.Instruments) != 1 || !strings.HasPrefix(got.Instruments[0].Does.Speed, "its instrument's TBL.TIC 02") {
		t.Errorf("instruments %+v", got.Instruments)
	}
}
