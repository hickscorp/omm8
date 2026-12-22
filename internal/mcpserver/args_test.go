package mcpserver

import (
	"strings"
	"testing"
)

// A row past F is refused saying that rows count in hex, and which hex
// row a decimal one is.
func TestRowArgDecimal(t *testing.T) {
	if _, err := rowArg("12", "row"); err == nil || !strings.Contains(err.Error(), "0 to 9 then A to F (decimal 12 is C)") {
		t.Errorf("12: %v", err)
	}
	if _, err := rowArg("1A", "row"); err == nil || strings.Contains(err.Error(), "decimal") {
		t.Errorf("1A: %v", err)
	}
}

// tracksArg takes a track or a range of them, and refuses anything else
// rather than reading what it can of it.
func TestTracksArg(t *testing.T) {
	for in, want := range map[string][2]int{"1-8": {1, 8}, "3": {3, 3}, " 2 - 4 ": {2, 4}} {
		if first, last, err := tracksArg(in); err != nil || first != want[0] || last != want[1] {
			t.Errorf("%q: %d-%d, %v", in, first, last, err)
		}
	}
	for _, in := range []string{"", "1,3", "1 3", "1.5", "3abc", "2-4x", "0-2", "5-3", "1-9"} {
		if first, last, err := tracksArg(in); err == nil {
			t.Errorf("%q read as %d-%d", in, first, last)
		}
	}
}

// A song cell given twice is refused, before any press, like a row given
// twice to the other writes.
func TestSetSongCellTwice(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	out := call(t, cs, "m8_set_song", map[string]any{"cells": []map[string]any{
		{"row": "02", "track": 3, "chain": "01"}, {"row": "2", "track": 3, "chain": "05"},
	}})
	if !strings.HasPrefix(out, "FAILED: song row 02 track 3 is given twice") {
		t.Fatalf("%s", out)
	}
}

// m8_goto refuses half a position rather than go to the view alone.
func TestGotoHalfPosition(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	for _, args := range []map[string]any{
		{"view": "phrase", "song_row": "10"},
		{"view": "chain", "track": 2},
		{"view": "chain", "song_row": "00", "track": 1, "chain_row": "0"},
		{"view": "phrase", "chain_row": "0"},
	} {
		if out := call(t, cs, "m8_goto", args); !strings.HasPrefix(out, "FAILED: ") {
			t.Errorf("%v: %s", args, out)
		}
	}
}

// A sweep is bounded, and its length can't be negative: its changes count
// as omm8's while it runs.
func TestSweepLength(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	for _, ms := range []int{-1, 1_000_000_000} {
		out := call(t, cs, "m8_midi_cc", map[string]any{"cc": 1, "value": 10, "from_value": 0, "duration_ms": ms})
		if !strings.HasPrefix(out, "FAILED: duration_ms must be 0-300000") {
			t.Errorf("%d ms: %s", ms, out)
		}
	}
}

// A song row under rows that are empty on every track never plays from
// the top: m8_set_song and m8_save warn of it, and stop once it is moved up.
func TestSongGapWarning(t *testing.T) {
	t.Parallel()
	cs, _, _ := client(t)
	cells := func(cs ...[2]string) map[string]any {
		var out []map[string]any
		for _, c := range cs {
			out = append(out, map[string]any{"row": c[0], "track": 1, "chain": c[1]})
		}
		return map[string]any{"cells": out, "force": true}
	}
	if out := call(t, cs, "m8_set_song", cells([2]string{"00", "01"}, [2]string{"01", "01"})); strings.Contains(out, "warning") {
		t.Fatalf("rows 00-01: %s", out)
	}
	// One empty row is a block to cue: only m8_save warns of it.
	if out := call(t, cs, "m8_set_song", cells([2]string{"03", "01"})); strings.Contains(out, "warning") {
		t.Fatalf("row 03: %s", out)
	}
	if out := call(t, cs, "m8_save", map[string]any{"name": "BLOCKS", "force": true}); !strings.Contains(out, `"warning": "song rows 03 hold chains, but rows 02 above`) {
		t.Fatalf("save of blocks: %s", out)
	}
	call(t, cs, "m8_set_song", cells([2]string{"03", ""}))
	out := call(t, cs, "m8_set_song", cells([2]string{"09", "01"}, [2]string{"10", "01"}))
	if !strings.Contains(out, "warning: song rows 09 hold chains, but rows 02-08 above them are empty on every track") ||
		!strings.Contains(out, "02 comes after 01") {
		t.Fatalf("row 09: %s", out)
	}
	// A later write above the gap says nothing of rows it didn't write.
	if out := call(t, cs, "m8_set_song", cells([2]string{"01", "01"})); strings.Contains(out, "warning") {
		t.Fatalf("row 01 again: %s", out)
	}
	if out := call(t, cs, "m8_save", map[string]any{"name": "GAP", "force": true}); !strings.Contains(out, `"warning": "song rows 09 hold chains`) {
		t.Fatalf("save: %s", out)
	}
	out = call(t, cs, "m8_set_song", cells([2]string{"09", ""}, [2]string{"10", ""}, [2]string{"02", "01"}))
	if !strings.HasPrefix(out, "ok") || strings.Contains(out, "warning") {
		t.Fatalf("moved up: %s", out)
	}
}
