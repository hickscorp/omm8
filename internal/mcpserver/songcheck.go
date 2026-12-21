package mcpserver

import (
	"fmt"

	"omm8/internal/model"
	"omm8/internal/songflow"
)

// playWarnings tells what playing the song from row start will surprise
// an agent with, as facts about the song rows omm8 has seen, each with
// what can change it (songflow.Conditions): each track plays down its
// column to the first empty cell, then jumps back to the first row after
// the empty cell above; a track empty on the start row jumps back the
// same way, to the chains above it (protocol-notes.md). It says nothing
// about tracks with no chain seen, or whose cells it needs were not seen:
// no warning is not a clean bill of health. live tells whether the M8 is
// in live mode, read before playback started.
func playWarnings(m *model.Model, tracks, start int, live bool) []string {
	var out []string
	for t := 1; t <= tracks; t++ {
		v, ok := songflow.Chain(m, start, t)
		if !ok {
			continue
		}
		if v == "" {
			// The track jumps back to the nearest block above.
			last, ok := songflow.Above(m, t, start)
			if !ok {
				continue
			}
			if last >= 0 {
				first, ok := songflow.Top(m, t, last)
				if !ok {
					continue
				}
				// They play, with their play markers, and playback goes on
				// (6.6.5: from an empty row 01, the tracks with a chain on
				// row 00 played it).
				out = append(out, fmt.Sprintf("track %d: empty on row %02X, plays the chains above instead, rows %s (song rows); %s",
					t, start, songflow.Span(first, last), songflow.ConditionsLive(m, t, first, last, live)))
				continue
			}
			if next, ok := songflow.Below(m, t, start); ok {
				w := fmt.Sprintf("track %d: no chain on row %02X or above, silent; chains from row %02X not played (song rows)",
					t, start, next)
				if live {
					w += "; unless cued"
				}
				out = append(out, w)
			}
			continue
		}
		// The track plays down to the first empty cell.
		gap, ok := songflow.Gap(m, t, start)
		if !ok || gap == songflow.Rows {
			continue
		}
		next, ok := songflow.Below(m, t, gap)
		if !ok {
			continue
		}
		first, ok := songflow.Top(m, t, start)
		if !ok {
			continue
		}
		out = append(out, fmt.Sprintf("track %d: loops at empty row %02X back to row %02X, chains from row %02X not played (song rows); %s",
			t, gap, first, next, songflow.ConditionsLive(m, t, first, gap-1, live)))
	}
	return out
}
