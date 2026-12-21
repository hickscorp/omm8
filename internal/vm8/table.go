package vm8

import (
	"fmt"

	"omm8/internal/wire"
)

// The instrument and table views, right of the phrase view on the main
// row, as seen on a Model:02 with firmware 6.6.5. The instrument view shows
// only its TYPE (NONE). Its number steps with option+arrows (left/right by
// one, up/down by 16), stopping at 00 and at the last instrument (7F); the
// table view's number steps the same way up to the last table (FF), and
// each table up to the last instrument makes that instrument the current
// one. Tables above it belong to no instrument and leave it as it was.

// TableRow is a table row; an empty volume is -1.
type TableRow struct {
	Transpose, Volume int
	FX                [3]FX
}

// emptyTableRow is a table row with nothing in it.
func emptyTableRow() TableRow {
	return TableRow{0, empty, [3]FX{{empty, 0}, {empty, 0}, {empty, 0}}}
}

// Instrument is the current instrument: the instrument view's number.
func (m *M8) Instrument() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inst
}

// lastOf is the highest number of a numbered kind, from the profile.
func (m *M8) lastOf(kind string) int {
	if n, ok := m.prof.Firmware.Nav.Last[kind]; ok {
		return n
	}
	return 0xFF
}

// enterInstrument opens the instrument view from the phrase view: the
// instrument of the step under the cursor, or the current one.
func (m *M8) enterInstrument() {
	if i := m.Phrases[m.phrase][m.phraseRow].Instrument; i != empty {
		m.inst = i
	}
	m.kind = "instrument"
}

// stepNumber is option+direction on the instrument and table views.
func (m *M8) stepNumber(dir wire.Buttons) {
	dr, dc := step(dir)
	d := dc - dr*16
	switch m.kind {
	case "instrument":
		m.inst = clamp(m.inst+d, 0, m.lastOf("instrument"))
	case "table":
		m.table = clamp(m.table+d, 0, m.lastOf("table"))
		if m.table <= m.lastOf("instrument") {
			m.inst = m.table
		}
	case "scale":
		m.scale = clamp(m.scale+d, 0, m.lastOf("scale"))
	}
}

// tableAt points at the table cell under the cursor, as at does.
func (m *M8) tableAt() (*int, string) {
	r := &m.Tables[m.table][m.tableRow]
	col := m.columns()[m.tableCol]
	switch col {
	case "transpose":
		return &r.Transpose, col
	case "volume":
		return &r.Volume, col
	}
	return fxAt(&r.FX, col)
}

// fxAt points at an effect cell of a phrase step or table row.
func fxAt(fx *[3]FX, col string) (*int, string) {
	slot := fxSlot(col)
	if col[len(col)-1] == 'e' { // "fx1_value"
		if fx[slot].Command == empty {
			return nil, col
		}
		return &fx[slot].Value, "fx_value"
	}
	return &fx[slot].Command, "fx"
}

// drawInstrument draws the instrument view: its TYPE, under the cursor.
func (m *M8) drawInstrument(put putFunc) (curRow, curCol, curW int) {
	put(5, 1, "TYPE", labelColor, black)
	put(5, 9, "NONE", white, black)
	return 5, 9, 4
}

// drawTable draws the table view's rows, and returns its cursor.
func (m *M8) drawTable(put putFunc) (curRow, curCol, curW int) {
	lay, cs := m.lay, m.lay.Table.Columns
	for r, t := range m.Tables[m.table] {
		row := lay.GridTop + r
		put(row, 1, fmt.Sprintf("%X", r), white, black)
		put(row, cs[0].Col, fmt.Sprintf("%02X", t.Transpose), white, black)
		put(row, cs[1].Col, hex(t.Volume), white, black)
		for i, f := range t.FX {
			cmd, val := "---", "00"
			if f.Command != empty {
				cmd, val = m.prof.Firmware.FX[f.Command].Name, fmt.Sprintf("%02X", f.Value)
			}
			put(row, cs[2+2*i].Col, cmd, white, black)
			put(row, cs[3+2*i].Col, val, white, black)
		}
	}
	c := cs[m.tableCol]
	return lay.GridTop + m.tableRow, c.Col, c.Width
}
