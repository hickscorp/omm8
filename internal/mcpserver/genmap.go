package mcpserver

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"omm8/internal/editor"
	"omm8/internal/explain"
)

// generativeMap reads what the song rows read play (their chains, the
// phrases in them, the tables those phrases start or whose instruments
// they play, and the grooves they set), from what omm8 has seen when it is
// up to date, and maps where the randomness and the control are.
func (s *Server) generativeMap(ed *editor.Editor, song map[int]map[int]string) (explain.SongMap, map[string]int, error) {
	in := explain.SongIn{Song: song, Chains: map[int]explain.Grid{}, Phrases: map[int]explain.Grid{},
		Tables: map[int]explain.Grid{}, Grooves: map[int][]int{}, Instruments: map[int]bool{}, Tempo: ed.Tempo()}
	counts := map[string]int{}
	grid := func(kind string, n int) (explain.Grid, error) {
		counts[kind+"s"]++
		if seen, ok := s.seenGrid(kind, n); ok {
			return seen, nil
		}
		counts["visited"]++
		g, err := ed.ReadGrid(kind, n)
		return g.Rows, err
	}
	hexes := func(g explain.Grid, cells ...string) []int {
		var out []int
		for _, row := range g {
			for _, c := range cells {
				if n, err := strconv.ParseUint(row[c], 16, 8); err == nil && !slices.Contains(out, int(n)) {
					out = append(out, int(n))
				}
			}
		}
		slices.Sort(out)
		return out
	}
	for _, tracks := range song {
		for _, c := range tracks {
			n, err := strconv.ParseUint(c, 16, 8)
			if err != nil {
				continue
			}
			if _, done := in.Chains[int(n)]; done {
				continue
			}
			if in.Chains[int(n)], err = grid("chain", int(n)); err != nil {
				return explain.SongMap{}, counts, err
			}
		}
	}
	for _, chain := range slices.Sorted(maps.Keys(in.Chains)) {
		for _, p := range hexes(in.Chains[chain], "phrase") {
			if _, done := in.Phrases[p]; done {
				continue
			}
			g, err := grid("phrase", p)
			if err != nil {
				return explain.SongMap{}, counts, err
			}
			in.Phrases[p] = g
		}
	}
	tables, grooves := map[int]bool{}, map[int]bool{}
	for _, g := range in.Phrases {
		for _, i := range hexes(g, "instrument") {
			if ed.HasInstrument(i) {
				tables[i], in.Instruments[i] = true, true
			}
		}
		for _, row := range g {
			for col := 1; col <= 3; col++ {
				fx := row[fmt.Sprintf("fx%d", col)]
				if len(fx) != 5 {
					continue
				}
				n, err := strconv.ParseUint(fx[3:], 16, 8)
				switch {
				case err != nil:
				case (fx[:3] == "TBX" || fx[:3] == "TBL") && n != 0:
					tables[int(n)] = true
					in.Instruments[int(n)] = in.Instruments[int(n)] || ed.HasInstrument(int(n)) && fx[:3] == "TBL"
				case fx[:3] == "GRV":
					grooves[int(n)] = true
				}
			}
		}
	}
	for _, t := range slices.Sorted(maps.Keys(tables)) {
		g, err := grid("table", t)
		if err != nil {
			return explain.SongMap{}, counts, err
		}
		in.Tables[t] = g
	}
	for _, n := range slices.Sorted(maps.Keys(grooves)) {
		g, err := grid("groove", n)
		if err != nil {
			return explain.SongMap{}, counts, err
		}
		for r := range 16 {
			v, err := strconv.ParseUint(g[fmt.Sprintf("%X", r)]["ticks"], 16, 8)
			if err != nil {
				break
			}
			in.Grooves[n] = append(in.Grooves[n], int(v))
		}
	}
	// An instrument's table plays at its TBL.TIC, as omm8 last saw it.
	in.TICs = map[int]string{}
	for i, own := range in.Instruments {
		if tic, ok := s.model.Instrument(i)["TBL.TIC"]; ok && own {
			in.TICs[i] = tic.Value
		}
	}
	return in.Map(ed.ExplainRules()), counts, nil
}
