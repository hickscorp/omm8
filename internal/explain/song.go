package explain

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// Grid is a chain, phrase or table as m8_read gives it: row ("0"-"F") ->
// cell -> text, only the cells with something in them; an effect is its
// command and value ("TBX81").
type Grid map[string]map[string]string

// SongIn is a song to map: its rows and what they play, read or seen.
type SongIn struct {
	// Song is song row -> track (1-8) -> chain (hex).
	Song map[int]map[int]string
	// Chains, Phrases and Tables are by number; Grooves are ticks a step.
	Chains, Phrases, Tables map[int]Grid
	Grooves                 map[int][]int
	// Instruments are the instruments whose table is in Tables (00-7F).
	Instruments map[int]bool
	// TICs are the TBL.TIC (hex) omm8 has seen of those instruments.
	TICs  map[int]string
	Tempo float64
}

// AuxTable is a table a TBX or TBL starts, and what it does.
type AuxTable struct {
	Table     string   `json:"table"`
	StartedBy []string `json:"started_by"`
	Does      Table    `json:"does"`
}

// InstrumentTable is an instrument's own table with something generative.
type InstrumentTable struct {
	Instrument string `json:"instrument"`
	Does       Table  `json:"does"`
}

// SongMap is where a song's randomness and control are.
type SongMap struct {
	Loops       []string          `json:"loops,omitempty"`
	Chance      []string          `json:"chance,omitempty"`
	Random      []string          `json:"random,omitempty"`
	AuxTables   []AuxTable        `json:"aux_tables,omitempty"`
	Instruments []InstrumentTable `json:"instrument_tables,omitempty"`
	Conductors  []string          `json:"conductor_tracks,omitempty"`
	Grooves     []string          `json:"grooves,omitempty"`
	Song        []string          `json:"whole_song,omitempty"`
}

// place is where a phrase plays: a song row, a track and a chain row.
type place struct{ row, track, chainRow int }

func (p place) String() string { return fmt.Sprintf("row %02X track %d", p.row, p.track) }

// fxCell is an effect of a phrase step.
type fxCell struct {
	step, col int
	cmd, val  string
}

func (f fxCell) String() string { return f.cmd + f.val }

// phraseFX is a phrase's effects, by step then column.
func phraseFX(g Grid) []fxCell {
	var out []fxCell
	for step := range Steps {
		row := g[fmt.Sprintf("%X", step)]
		for col := 1; col <= 3; col++ {
			if t := row[fmt.Sprintf("fx%d", col)]; len(t) == 5 {
				out = append(out, fxCell{step, col, t[:3], t[3:]})
			}
		}
	}
	return out
}

// Steps is the rows of a chain, phrase or table.
const Steps = 16

// TableRows is a table read (Grid) as the 16 rows of cells Explain takes.
func TableRows(g Grid) []map[string]string {
	rows := make([]map[string]string, Steps)
	for r := range rows {
		cells := map[string]string{"transpose": "00", "volume": "--"}
		for col := 1; col <= 3; col++ {
			cells[fmt.Sprintf("fx%d", col)], cells[fmt.Sprintf("fx%d_value", col)] = "---", "00"
		}
		for k, v := range g[fmt.Sprintf("%X", r)] {
			if strings.HasPrefix(k, "fx") && len(v) == 5 {
				cells[k], cells[k+"_value"] = v[:3], v[3:]
			} else {
				cells[k] = v
			}
		}
		rows[r] = cells
	}
	return rows
}

// Map is where the song's randomness and control are.
func (in SongIn) Map(rules Rules) SongMap {
	var out SongMap
	// Where each phrase plays.
	places := map[int][]place{}
	tracks := map[int]map[int]bool{} // track -> phrases it plays
	for _, row := range slices.Sorted(maps.Keys(in.Song)) {
		for _, track := range slices.Sorted(maps.Keys(in.Song[row])) {
			c, err := strconv.ParseUint(in.Song[row][track], 16, 8)
			if err != nil {
				continue
			}
			for cr := range Steps {
				p, err := strconv.ParseUint(in.Chains[int(c)][fmt.Sprintf("%X", cr)]["phrase"], 16, 8)
				if err != nil {
					continue
				}
				places[int(p)] = append(places[int(p)], place{row, track, cr})
				if tracks[track] == nil {
					tracks[track] = map[int]bool{}
				}
				tracks[track][int(p)] = true
			}
		}
	}
	where := func(phrase int) string {
		ps := places[phrase]
		var s []string
		for _, p := range ps {
			if t := p.String(); !slices.Contains(s, t) {
				s = append(s, t)
			}
		}
		if len(s) > 4 {
			s = append(s[:3], fmt.Sprintf("and %d more", len(s)-3))
		}
		return strings.Join(s, ", ")
	}
	help := func(cmd string) string { return strings.TrimSpace(strings.SplitN(rules.Help[cmd], ":", 2)[0]) }

	started := map[int][]string{} // table -> where a TBX or TBL starts it
	grooves := map[int][]string{} // groove -> where a GRV sets it
	for _, p := range slices.Sorted(maps.Keys(places)) {
		g := in.Phrases[p]
		for _, f := range phraseFX(g) {
			at := fmt.Sprintf("phrase %02X step %X (%s)", p, f.step, where(p))
			v, ok := hexOf(f.val)
			switch f.cmd {
			case "HOP":
				switch {
				case f.val == "FF":
					out.Loops = append(out.Loops, at+": HOPFF stops the track")
				case ok && f.step == 0:
					out.Loops = append(out.Loops, fmt.Sprintf("%s: %s ends the phrase at once, taking no time (seen on the M8); "+
						"the next one starts at step %X", at, f, v&0xF))
				case ok:
					// A HOP step takes no time: the phrase ends with the step
					// before it (seen on the M8, 6.6.5).
					out.Loops = append(out.Loops, fmt.Sprintf("%s: %s ends the phrase after step %X, taking no time itself (seen on the M8); "+
						"the next one starts at step %X", at, f, f.step-1, v&0xF))
				}
			case "SNG":
				if ok && v < 0x80 {
					out.Loops = append(out.Loops, fmt.Sprintf("%s: %s hops the track %d song rows on", at, f, v))
				} else {
					out.Loops = append(out.Loops, fmt.Sprintf("%s: %s hops the track to another song row (how 80-FF count is not documented)", at, f))
				}
			case "RMX":
				out.Loops = append(out.Loops, fmt.Sprintf("%s: %s sends the tracks to its left to another step (RMX00: step 0)", at, f))
			case "CHA":
				if ok {
					out.Chance = append(out.Chance, fmt.Sprintf("%s: %s: what is left of it plays about %d%% of the time, what is right of it about %d%%",
						at, f, (v>>4)*100/15, (v&0xF)*100/15))
				}
			case "RNL", "RND":
				target := "the previous command"
				switch {
				case f.cmd == "RNL" && f.col == 1:
					target = "the step's note and instrument"
				case f.cmd == "RNL":
					if l := g[fmt.Sprintf("%X", f.step)][fmt.Sprintf("fx%d", f.col-1)]; l != "" {
						target = l
					} else {
						target = "nothing (the cell to its left is empty)"
					}
				default:
					if l, ok := phraseAbove(g, f.step, f.col); ok {
						target = fmt.Sprintf("the previous command, %s (step %X)", l, l.step)
					}
				}
				out.Random = append(out.Random, fmt.Sprintf("%s: %s randomizes %s: first digit by up to %X, second by up to %X", at, f, target, v>>4, v&0xF))
			case "REP":
				// REP repeats the command before it, adding its value: a fade when
				// that is VMV (m8_docs generative 2.5).
				if l, ok := phraseAbove(g, f.step, f.col); ok && slices.Contains(rules.SongFX, l.cmd) {
					out.Song = append(out.Song, fmt.Sprintf("%s: %s repeats %s (step %X), adding %s each time: %s moves on its own", at, f, l, l.step, f.val, help(l.cmd)))
				}
			case "TBX", "TBL":
				if ok && v != 0 {
					started[v] = append(started[v], fmt.Sprintf("%s %s", at, f))
				}
			case "GRV":
				if ok {
					grooves[v] = append(grooves[v], at)
				}
			}
			if slices.Contains(rules.SongFX, f.cmd) {
				out.Song = append(out.Song, fmt.Sprintf("%s: %s (%s)", at, f, help(f.cmd)))
			}
		}
	}

	// Tables: those a TBX or TBL starts, then the instruments' own.
	tableRules := rules
	for _, t := range slices.Sorted(maps.Keys(started)) {
		g, ok := in.Tables[t]
		a := AuxTable{Table: fmt.Sprintf("%02X", t), StartedBy: started[t]}
		if ok {
			a.Does = TableIn{Rows: TableRows(g), Instrument: in.Instruments[t], TIC: in.TICs[t], Tempo: in.Tempo}.Explain(tableRules)
		} else {
			a.Does = Table{Speed: "not read"}
		}
		out.AuxTables = append(out.AuxTables, a)
		out.Song = append(out.Song, songLines(fmt.Sprintf("table %02X", t), a.Does)...)
	}
	for _, i := range slices.Sorted(maps.Keys(in.Instruments)) {
		if _, aux := started[i]; aux {
			continue
		}
		g, ok := in.Tables[i]
		if !ok {
			continue
		}
		does := TableIn{Rows: TableRows(g), Instrument: true, TIC: in.TICs[i], Tempo: in.Tempo}.Explain(tableRules)
		if len(does.Chance)+len(does.Random)+len(does.Song) == 0 {
			continue
		}
		out.Instruments = append(out.Instruments, InstrumentTable{Instrument: fmt.Sprintf("%02X", i), Does: does})
		out.Song = append(out.Song, songLines(fmt.Sprintf("instrument %02X's table", i), does)...)
	}

	// Grooves, and the tracks that play no note.
	for _, n := range slices.Sorted(maps.Keys(grooves)) {
		line := fmt.Sprintf("groove %02X, set by GRV at %s", n, strings.Join(grooves[n], "; "))
		if ticks, ok := in.Grooves[n]; ok && len(ticks) > 0 {
			s := make([]string, len(ticks))
			for i, t := range ticks {
				s[i] = fmt.Sprintf("%02X", t)
			}
			line += ": " + strings.Join(s, " ") + " ticks a step"
			if len(ticks) == 1 && rules.TicksPerBeat > 0 {
				line += fmt.Sprintf(" (%s beats a step)", strconv.FormatFloat(float64(ticks[0])/float64(rules.TicksPerBeat), 'f', -1, 64))
			}
		}
		out.Grooves = append(out.Grooves, line)
	}
	for _, t := range slices.Sorted(maps.Keys(tracks)) {
		notes := false
		var fx []string
		for p := range tracks[t] {
			for _, row := range in.Phrases[p] {
				if n := row["note"]; n != "" {
					notes = true
				}
			}
			for _, f := range phraseFX(in.Phrases[p]) {
				if !slices.Contains(fx, f.cmd) {
					fx = append(fx, f.cmd)
				}
			}
		}
		if notes || len(fx) == 0 {
			continue
		}
		slices.Sort(fx)
		ps := slices.Sorted(maps.Keys(tracks[t]))
		names := make([]string, len(ps))
		for i, p := range ps {
			names[i] = fmt.Sprintf("%02X", p)
		}
		out.Conductors = append(out.Conductors, fmt.Sprintf("track %d plays no note: phrases %s, with %s",
			t, strings.Join(names, ", "), strings.Join(fx, ", ")))
	}
	return out
}

// songLines are a table's commands on the whole song, named by where.
func songLines(where string, t Table) []string {
	out := make([]string, len(t.Song))
	for i, l := range t.Song {
		out[i] = where + " " + l
	}
	return out
}

// phraseAbove is the nearest effect above step in column col of a phrase,
// other than RND, RNL or REP.
func phraseAbove(g Grid, step, col int) (fxCell, bool) {
	cells := phraseFX(g)
	for i := len(cells) - 1; i >= 0; i-- {
		c := cells[i]
		if c.col == col && c.step < step && c.cmd != "RND" && c.cmd != "RNL" && c.cmd != "REP" {
			return c, true
		}
	}
	return fxCell{}, false
}
