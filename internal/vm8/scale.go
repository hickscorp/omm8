package vm8

import (
	"fmt"
	"strings"
)

// The scale editor, above the groove view (shift+up there, shift+down
// back), as on a Model:02 with firmware 6.6.5: it opens on the project's
// scale, option+direction steps the number. Its rows are KEY, the twelve
// notes (EN, then the offset in semitones and hundredths), TUNE, NAME,
// and LOAD SAVE. The cursor keeps its column from row to row.
//
// edit+right and edit+left turn a note's EN between -- and ON, as
// m8_scale did on the M8; how the offsets, TUNE and NAME are edited wasn't
// seen, so here they don't change.

// Scale is one of the M8's scales.
type Scale struct {
	Key  int      // 0 is C
	On   [12]bool // the notes on, from the key
	Name string
}

// noteNames are the scale editor's note rows, and KEY's names.
var noteNames = []string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}

// scaleStops are the cursor's stops: the column and width of each, by row
// (KEY, the notes, TUNE, NAME, LOAD SAVE).
func scaleStops(row int) [][2]int {
	switch {
	case row == 0:
		return [][2]int{{7, 2}}
	case row <= 12:
		return [][2]int{{4, 2}, {7, 2}, {10, 2}}
	case row == 13:
		return [][2]int{{7, 4}, {11, 2}}
	case row == 14:
		return [][2]int{{7, 1}}
	}
	return [][2]int{{7, 4}, {12, 4}}
}

// scaleRows is how many rows the cursor stops on.
const scaleRows = 16

// newScales are a new project's scales: all notes on, but 02, C minor.
func newScales() [16]Scale {
	var s [16]Scale
	for i := range s {
		for n := range s[i].On {
			s[i].On[n] = true
		}
	}
	s[2] = Scale{Name: "MINOR"}
	for _, n := range []int{0, 2, 3, 5, 7, 8, 10} {
		s[2].On[n] = true
	}
	return s
}

// noteStep is edit+left or edit+right on a note: the next note of the
// project's scale that way (dc is -1 or 1), as on the M8 with scale 02 (C
// minor), where edit+left took D-4 to C-4, then A#3. Past the last note
// of the scale nothing changes.
func (m *M8) noteStep(n, dc int) int {
	s := m.Scales[clamp(m.Project.Scale, 0, len(m.Scales)-1)]
	for next := n + dc; next >= 0 && next <= 119; next += dc {
		if s.On[((next-s.Key)%12+12)%12] {
			return next
		}
	}
	return n
}

// scaleMove moves the scale editor's cursor; it keeps its column.
func (m *M8) scaleMove(dr, dc int) {
	m.scaleRow = clamp(m.scaleRow+dr, 0, scaleRows-1)
	if dc != 0 {
		m.scaleCol = clamp(min(m.scaleCol, len(scaleStops(m.scaleRow))-1)+dc, 0, len(scaleStops(m.scaleRow))-1)
	}
}

// scaleAdjust is edit+direction on the scale editor: KEY steps through
// the notes, a note's EN turns on (right) or off (left).
func (m *M8) scaleAdjust(dc int) {
	s := &m.Scales[m.scale]
	col := min(m.scaleCol, len(scaleStops(m.scaleRow))-1)
	switch {
	case m.scaleRow == 0: // the project's key, which every scale shows (manual p. 28)
		key := clamp(s.Key+dc, 0, 11)
		for i := range m.Scales {
			m.Scales[i].Key = key
		}
	case m.scaleRow <= 12 && col == 0 && dc != 0:
		s.On[m.scaleRow-1] = dc > 0
	}
}

// drawScale draws the scale editor, and returns where the cursor is.
func (m *M8) drawScale(put putFunc) (curRow, curCol, curW int) {
	s := m.Scales[m.scale]
	put(5, 1, "KEY", white, black)
	put(5, 7, noteNames[s.Key], white, black)
	put(6, 4, "EN OFFSET", white, black)
	for n, name := range noteNames {
		text := "-- -- --"
		if s.On[n] {
			text = "ON 00.00"
		}
		put(7+n, 1, name, white, black)
		put(7+n, 4, text, white, black)
	}
	put(19, 1, "TUNE", white, black)
	put(19, 7, "440.00", white, black)
	put(20, 1, "NAME", white, black)
	put(20, 7, s.Name+strings.Repeat("-", 16-len(s.Name)), white, black)
	put(21, 7, "LOAD SAVE", white, black)
	stops := scaleStops(m.scaleRow)
	stop := stops[min(m.scaleCol, len(stops)-1)]
	row := 5 // KEY; the notes start below the EN OFFSET header
	if m.scaleRow > 0 {
		row = 6 + m.scaleRow
	}
	return row, stop[0], stop[1]
}

// scaleTitle is the scale editor's title.
func (m *M8) scaleTitle() string { return fmt.Sprintf("SCALE %02X", m.scale) }
