package mcpserver

import (
	"fmt"

	"omm8/internal/model"
)

// songRows is the number of song rows (00-FF).
const songRows = 256

// playWarnings tells what playing the song from row start will surprise
// an agent with, from the song cells omm8 has seen: each track plays down
// its column to the first empty cell, then jumps back to the first row
// after the empty cell above; a track empty on the start row jumps back
// the same way, to the chains above it (protocol-notes.md). It says
// nothing about tracks with no chain seen, or whose cells it needs were
// not seen: no warning is not a clean bill of health.
func playWarnings(m *model.Model, tracks, start int) []string {
	var out []string
	for t := 1; t <= tracks; t++ {
		cell := func(r int) (string, bool) { return m.Fresh(model.SongKey(r, t)) }
		// below is the first chain seen at a row after r.
		below := func(r int) (int, bool) {
			for r++; r < songRows; r++ {
				if v, ok := cell(r); ok && v != "" {
					return r, true
				}
			}
			return 0, false
		}
		// top is the first row of the block ending at row r: the row after
		// the empty cell above it, or 00.
		top := func(r int) (int, bool) {
			for ; r > 0; r-- {
				v, ok := cell(r - 1)
				if !ok {
					return 0, false
				}
				if v == "" {
					return r, true
				}
			}
			return 0, true
		}
		v, ok := cell(start)
		if !ok {
			continue
		}
		if v == "" {
			// The track jumps back to the nearest block above.
			last, seen := -1, true
			for r := start - 1; r >= 0 && last < 0 && seen; r-- {
				var w string
				if w, seen = cell(r); seen && w != "" {
					last = r
				}
			}
			if !seen {
				continue
			}
			if last >= 0 {
				first, ok := top(last)
				if !ok {
					continue
				}
				out = append(out, fmt.Sprintf("track %d is empty on row %02X: it plays rows %s above instead, over and over",
					t, start, rowSpan(first, last)))
				continue
			}
			if next, ok := below(start); ok {
				out = append(out, fmt.Sprintf("track %d has no chain on row %02X or above, so it doesn't play: its chains from row %02X are not reached",
					t, start, next))
			}
			continue
		}
		// The track plays down to the first empty cell.
		gap := start + 1
		for ; gap < songRows; gap++ {
			w, ok := cell(gap)
			if !ok {
				gap = songRows // not seen: can't tell
				break
			}
			if w == "" {
				break
			}
		}
		if gap == songRows {
			continue
		}
		next, ok := below(gap)
		if !ok {
			continue
		}
		first, ok := top(start)
		if !ok {
			continue
		}
		out = append(out, fmt.Sprintf("track %d loops at the empty row %02X, back to row %02X: its chains from row %02X are not reached",
			t, gap, first, next))
	}
	return out
}

// rowSpan is "03" or "03-05".
func rowSpan(first, last int) string {
	if first == last {
		return fmt.Sprintf("%02X", first)
	}
	return fmt.Sprintf("%02X-%02X", first, last)
}
