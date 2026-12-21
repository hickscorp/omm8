package vm8

import (
	"fmt"

	"omm8/internal/wire"
)

// The MIDI mappings, as on a Model:02 with firmware 6.6.5: EDIT on
// PROJECT > MIDI > MAPPINGS opens them, OPTION goes back. A row per
// mapping (00-7F): the channel, the CC, its value V ("--" until set), the
// range and the destination, 16 rows on screen, scrolling like the pool.
// The cursor visits CH, CTL, V and the range's two ends, not DEST.
// Nothing here edits a mapping; the view has no view map.

// Mapping is a MIDI mapping; an empty Dest is an empty row.
type Mapping struct {
	Channel, CC int
	Value       int // empty: "--"
	Min, Max    int
	Dest        string // "I00:CUTOFF"
}

// mappingCols are the columns the cursor visits.
const mappingCols = 5

// mappingsTap opens the mappings: a lone EDIT on PROJECT > MIDI >
// MAPPINGS. It tells whether it did.
func (m *M8) mappingsTap() bool {
	if m.kind != "project" || projectCells[m.projRow][m.projCol] != "midi_mappings" {
		return false
	}
	m.kind = "midi mapping"
	m.mapMove(0, 0)
	return true
}

// mappingsKey is OPTION let go on the mappings, with nothing pressed
// with it: back to the project view. option+up/down pages instead.
func (m *M8) mappingsKey(b, was wire.Buttons) bool {
	if m.kind != "midi mapping" || was != wire.Option || b != 0 || !m.optionOnly {
		return false
	}
	m.kind = "project"
	return true
}

// mapMove moves the cursor by dr rows and dc columns, scrolling to keep it
// on screen.
func (m *M8) mapMove(dr, dc int) {
	m.mapRow = clamp(m.mapRow+dr, 0, len(m.Mappings)-1)
	m.mapCol = clamp(m.mapCol+dc, 0, mappingCols-1)
	rows := m.lay.GridRows
	if m.mapRow < m.mapTop {
		m.mapTop = m.mapRow
	}
	if m.mapRow >= m.mapTop+rows {
		m.mapTop = m.mapRow - rows + 1
	}
}

// drawMappings draws the mappings, and returns the cursor.
func (m *M8) drawMappings(put putFunc) (curRow, curCol, curW int) {
	cs := m.lay.Lists["midi mapping"].Columns
	put(5, cs[0].Col, "CH CTL V  RANGE DEST", white, black)
	for i := range m.lay.GridRows {
		n := m.mapTop + i
		if n >= len(m.Mappings) {
			break
		}
		row := m.lay.GridTop + i
		put(row, m.lay.Song.RowCol, fmt.Sprintf("%02X", n), white, black)
		mp := m.Mappings[n]
		texts := []string{"--", "---", "--", "--", "--", "--"}
		if mp.Dest != "" {
			texts = []string{fmt.Sprintf("%02d", mp.Channel), fmt.Sprintf("%03d", mp.CC), "--", hex(mp.Min), hex(mp.Max), mp.Dest}
			if mp.Value != empty {
				texts[2] = hex(mp.Value)
			}
		}
		for j, t := range texts {
			put(row, cs[j].Col, t, white, black)
		}
		put(row, cs[3].Col+2, ">", white, black)
	}
	c := cs[m.mapCol]
	return m.lay.GridTop + m.mapRow - m.mapTop, c.Col, c.Width
}
