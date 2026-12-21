package explain

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

var rules = Rules{
	SongFX:       []string{"TPO", "TSP", "VMV", "DJC"},
	Help:         map[string]string{"TSP": "GLOBAL TRANSP.:0", "VMV": "MIX VOLUME:00"},
	TicksPerBeat: 24,
}

// table is 16 rows from lines such as "0: PVB00 RNL25 CHA80" (effects) or
// "0: 0C 40 |" (transpose and volume, then effects after the bar).
func table(lines ...string) []map[string]string {
	rows := make([]map[string]string, tableRows)
	for i := range rows {
		rows[i] = map[string]string{"transpose": "--", "volume": "--"}
		for c := 1; c <= 3; c++ {
			rows[i][fmt.Sprintf("fx%d", c)] = "---"
			rows[i][fmt.Sprintf("fx%d_value", c)] = "00"
		}
	}
	for _, l := range lines {
		var r int
		fmt.Sscanf(l, "%X:", &r)
		rest := strings.TrimSpace(l[strings.Index(l, ":")+1:])
		if nv, fx, ok := strings.Cut(rest, "|"); ok {
			f := strings.Fields(nv)
			rows[r]["transpose"], rows[r]["volume"] = f[0], f[1]
			rest = fx
		}
		for c, x := range strings.Fields(rest) {
			if x == "---" {
				continue
			}
			rows[r][fmt.Sprintf("fx%d", c+1)] = x[:3]
			rows[r][fmt.Sprintf("fx%d_value", c+1)] = x[3:]
		}
	}
	return rows
}

func show(t Table) string {
	b, _ := json.MarshalIndent(t, "", " ")
	return string(b)
}

// has fails unless one of lines contains want.
func has(t *testing.T, got Table, lines []string, want string) {
	t.Helper()
	for _, l := range lines {
		if strings.Contains(l, want) {
			return
		}
	}
	t.Errorf("no line has %q:\n%s", want, show(got))
}

// The vibrato that wavers (m8_docs generative 2.2): table 80 at TIC60.
func TestWaveringVibrato(t *testing.T) {
	got := TableIn{Rows: table(
		"0: PVB00 RNL25 CHA80",
		"1: HOP00 HOP00 HOP00",
		"F: TIC60 TIC60 TIC60",
	), Tempo: 120}.Explain(rules)
	if want := "TIC60 on row F: a row every 96 ticks (4 beats, 2.00 s at 120 BPM)"; got.Speed != want {
		t.Errorf("speed %q, want %q", got.Speed, want)
	}
	has(t, got, got.Loop, "FX1, FX2, FX3 play row 0 again and again: 1 row, 96 ticks (4 beats, 2.00 s at 120 BPM)")
	has(t, got, got.Loop, "row F is never played (a TIC there still sets the speed)")
	has(t, got, got.Chance, "row 0: PVB00 RNL25 plays CHA80 = about 50% of the time")
	has(t, got, got.Random, "row 0 RNL25: randomizes PVB00: its first digit by up to 2 and its second by up to 5")
	has(t, got, got.Random, "once a loop of 96 ticks (4 beats, 2.00 s at 120 BPM), about 50% of the time (CHA80)")
	if len(got.Song) != 0 {
		t.Errorf("nothing acts on the whole song:\n%s", show(got))
	}
}

// The drift that drifts (2.3): RND re-rolls the commands above it.
func TestDrift(t *testing.T) {
	got := TableIn{Rows: table(
		"0: LF302 LF402",
		"1: RND01 RND07",
		"2: HOP01 HOP01",
		"F: TIC18 TIC18",
	), Instrument: true, TIC: "06"}.Explain(rules)
	if !strings.HasPrefix(got.Speed, "TIC18 on row F: a row every 24 ticks (1 beat; the tempo is not known yet: m8_project reads it)") {
		t.Errorf("speed %q", got.Speed)
	}
	has(t, got, got.Loop, "FX1, FX2 play row 0 once, then row 1 again and again: 1 row, 24 ticks")
	has(t, got, got.Random, "row 1 RND07: randomizes the previous command, LF402 (row 0)")
	has(t, got, got.Random, "row 1 RND01: randomizes the previous command, LF302 (row 0): its first digit by up to 0 and its second by up to 1")
}

// A conductor table: a random transpose of the whole song, most of the time.
func TestWholeSong(t *testing.T) {
	got := TableIn{Rows: table(
		"0: TSPFA RNL06 CHAC0",
		"1: --- --- ---",
		"1: THO00",
		"F: TIC30 TIC30 TIC30",
	), Tempo: 90}.Explain(rules)
	has(t, got, got.Loop, "play row 0 again and again: 1 row, 48 ticks (2 beats, 1.33 s at 90 BPM)")
	has(t, got, got.Song, "row 0 TSPFA (GLOBAL TRANSP.) changes the whole song, the player's too: once a loop")
	has(t, got, got.Song, "about 75% of the time (CHAC0)")
	has(t, got, got.Random, "row 0 RNL06: randomizes TSPFA: its first digit by up to 0 and its second by up to 6")
}

func TestSpeed(t *testing.T) {
	for _, c := range []struct {
		in   TableIn
		want string
	}{
		{TableIn{}, "no TIC: a TIC on the phrase row of its TBX, or in the table, sets its speed"},
		{TableIn{Instrument: true}, "its instrument's TBL.TIC, not seen yet (m8_read the instrument)"},
		{TableIn{Instrument: true, TIC: "06", Tempo: 120}, "its instrument's TBL.TIC 06: a row every 6 ticks (0.25 beats, 0.12 s at 120 BPM)"},
		{TableIn{Instrument: true, TIC: "00"}, "its instrument's TBL.TIC 00: a row each time a note triggers the instrument"},
		// Beats with at most 3 decimals (the M8 counts 24 ticks a beat).
		{TableIn{Instrument: true, TIC: "01", Tempo: 120}, "its instrument's TBL.TIC 01: a row every 1 tick (0.042 beats, 0.02 s at 120 BPM)"},
		{TableIn{Instrument: true, TIC: "10", Tempo: 120}, "its instrument's TBL.TIC 10: a row every 16 ticks (0.667 beats, 0.33 s at 120 BPM)"},
		{TableIn{Rows: table("F: TICFF")}, "TICFF on row F: a row every 5 ms (200 Hz), whatever the tempo"},
		{TableIn{Rows: table("0: TIC06 TIC0C"), Tempo: 120}, "FX1: TIC06 on row 0: a row every 6 ticks (0.25 beats, 0.12 s at 120 BPM); FX2: TIC0C on row 0: a row every 12 ticks (0.5 beats, 0.25 s at 120 BPM)"},
		{TableIn{Rows: table("0: TIC06", "8: TIC0C")}, "TIC06 on row 0, TIC0C on row 8: its speed changes as it plays, so no times are given"},
	} {
		if got := c.in.Explain(rules).Speed; got != c.want {
			t.Errorf("speed %q, want %q", got, c.want)
		}
	}
}

func TestHops(t *testing.T) {
	// HOP 2 times back to row 0, then on: rows 0-2 three times, then 3-F
	// (the HOP row takes no time while it hops, a row once its count has
	// run out).
	got := TableIn{Rows: table("0: 0C 40 |", "3: HOP20"), Instrument: true, TIC: "01"}.Explain(rules)
	// The transpose and volume follow FX1's HOPs (seen on the M8, 6.6.5).
	has(t, got, got.Loop, "transpose and volume, FX1 play rows 0, 1, 2, 0, 1, 2, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, A, B, C, D, E, F again and again: 22 rows")

	got = TableIn{Rows: table("0: 0C 40 |", "3: HOP03")}.Explain(rules)
	has(t, got, got.Loop, "transpose and volume, FX1 play rows 0-2 once, then stops on row 3 (a HOP to its own row)")

	got = TableIn{Rows: table("0: 0C 40 | VMV40", "4: THO00", "8: 00 7F |")}.Explain(rules)
	has(t, got, got.Loop, "play rows 0-3 again and again: 4 rows")
	has(t, got, got.Loop, "row 8 is never played")
	has(t, got, got.Song, "row 0 VMV40 (MIX VOLUME) changes the whole song, the player's too: once a loop")
}

// A HOP or THO row takes no time (seen on the M8, 6.6.5): aux table 82
// with HOP00 in each column on row 2 at TIC18 showed rows 0 and 1 only, and
// a gate whose THO00 shares the off row never closed.
func TestHopRowsTakeNoTime(t *testing.T) {
	got := TableIn{Rows: table(
		"0: PVB00 RNL25 CHA80",
		"2: HOP00 HOP00 HOP00",
		"F: TIC18 TIC18 TIC18",
	), Tempo: 120}.Explain(rules)
	has(t, got, got.Loop, "play rows 0-1 again and again: 2 rows, 48 ticks (2 beats, 1.00 s at 120 BPM)")

	got = TableIn{Rows: table(
		"0: 00 7F |",
		"1: 00 00 | CHAFF THO00",
		"F: TIC06 TIC06 TIC06",
	), Tempo: 120}.Explain(rules)
	has(t, got, got.Loop, "play row 0 again and again: 1 row")
	has(t, got, got.Loop, "row 1 takes no time (a HOP or THO there moves on at once): its volume 00, CHAFF never last a row")
	got = TableIn{Rows: table("0: 00 7F |", "1: 00 00 | HOP00", "F: TIC0C")}.Explain(rules)
	has(t, got, got.Loop, "row 1 takes no time (a HOP or THO there moves on at once): its volume 00 never lasts a row")
	if strings.Contains(show(got), "row 1 is never played") {
		t.Errorf("a row passed is not a row never played:\n%s", show(got))
	}

	// Moved to the row after the off row, the THO lets it last.
	got = TableIn{Rows: table(
		"0: 00 7F |",
		"1: 00 00 | CHAFF",
		"2: --- THO00",
		"F: TIC06 TIC06 TIC06",
	), Tempo: 120}.Explain(rules)
	has(t, got, got.Loop, "play rows 0-1 again and again: 2 rows, 12 ticks")
	if strings.Contains(show(got), "takes no time") {
		t.Errorf("nothing is lost:\n%s", show(got))
	}
}

// A HOP row takes no time only when it hops: once a counted HOP's count has
// run out, its row lasts a row and what is on it plays (seen on the M8,
// 6.6.5: TIC0C, row 1 volume 00 with HOP10 between rows of volume 7F, gave
// a silence 0.5-0.75 s into every note; HOP00 there gave none).
func TestSpentHopTakesARow(t *testing.T) {
	got := TableIn{Rows: table(
		"0: 00 7F |",
		"1: 00 00 | HOP10",
		"2: 00 7F |",
		"F: TIC0C",
	), Tempo: 120}.Explain(rules)
	has(t, got, got.Loop, "transpose and volume, FX1 play rows 0, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, A, B, C, D, E, F again and again: 17 rows, 204 ticks")
	has(t, got, got.Loop, "row 1 takes no time while its HOP hops; once the HOP's count has run out it lasts a row and its volume 00 plays")
	if s := show(got); strings.Contains(s, "never lasts") || strings.Contains(s, "never last ") {
		t.Errorf("row 1's volume plays once a loop:\n%s", s)
	}

	// A THO the column reaches after the spent HOP still moves it on at
	// once (seen on the M8, 6.6.5: no silence from row 2's volume 00).
	got = TableIn{Rows: table(
		"0: 00 7F |",
		"1: 00 7F | HOP10",
		"2: 00 00 | --- THO00",
		"F: TIC0C TIC0C TIC0C",
	), Tempo: 120}.Explain(rules)
	has(t, got, got.Loop, "transpose and volume, FX1 play rows 0, 0, 1 again and again: 3 rows, 36 ticks")
	has(t, got, got.Loop, "FX2, FX3 play rows 0-1 again and again: 2 rows")
	has(t, got, got.Loop, "row 2 takes no time (a HOP or THO there moves on at once): its volume 00 never lasts a row")
}

// Each FX column runs at the speed of a TIC in it, the transpose and
// volume at FX1's (seen on the M8, 6.6.5: with TIC in FX1 only, FX2 and FX3
// ran about 8 times faster). A gate whose TIC is in FX1 only, as omm8's
// gate recipe was, times its THO in FX2 by nothing known.
func TestColumnsTimedApart(t *testing.T) {
	got := TableIn{Rows: table(
		"0: 00 7F |",
		"1: 00 00 | CHAFF",
		"2: --- THO00",
		"F: TIC30",
	), Tempo: 120}.Explain(rules)
	want := "transpose and volume, FX1: TIC30 on row F: a row every 48 ticks (2 beats, 1.00 s at 120 BPM); " +
		"FX2: no TIC in the column: another column's TIC doesn't time it (seen on the M8), so no times are given"
	if got.Speed != want {
		t.Errorf("speed %q, want %q", got.Speed, want)
	}
	has(t, got, got.Loop, "transpose and volume, FX1 play rows 0-1 again and again: 2 rows, 96 ticks (4 beats, 2.00 s at 120 BPM)")
	has(t, got, got.Loop, "FX2 plays rows 0-1 again and again: 2 rows")

	// A HOP in FX1 moves the transpose and volume too; FX2 and FX3, in step,
	// go on to the THO, which moves them both.
	got = TableIn{Rows: table(
		"0: 0C 7F |",
		"1: HOP00",
		"3: --- THO05",
		"F: TIC18 TIC18 TIC18",
	)}.Explain(rules)
	has(t, got, got.Loop, "transpose and volume, FX1 play row 0 again and again: 1 row")
	has(t, got, got.Loop, "FX2, FX3 play rows 0, 1, 2, 5, 6, 7, 8, 9, A, B, C, D, E, F again and again: 14 rows")
}

// RND re-rolls the command above it in its column, never the one beside
// it (seen on the M8, 6.6.5: RNDFF beside TIC30 left FX1 steady for 10
// loops, RNDFF below it made FX1's rows last 0.8 to 10 s).
func TestRNDAbove(t *testing.T) {
	got := TableIn{Rows: table("0: TIC30 RNDFF", "1: --- HOP00 HOP00")}.Explain(rules)
	has(t, got, got.Random, "row 0 RNDFF: randomizes the previous command in FX2, none above it, not one beside it")
	if strings.Contains(show(got), "previous command, TIC30") {
		t.Errorf("RND beside TIC30 doesn't re-roll it:\n%s", show(got))
	}
	got = TableIn{Rows: table("0: TIC30", "1: RNDFF")}.Explain(rules)
	has(t, got, got.Random, "row 1 RNDFF: randomizes the previous command, TIC30 (row 0)")
}
