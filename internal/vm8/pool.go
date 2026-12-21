package vm8

import (
	"fmt"
	"strings"
)

// The instrument pool, above the modulators (shift+up there, shift+down
// back), as on a Model:02 with firmware 6.6.5: a row per instrument, its
// name then DRY, MX, DE, RV and EQ, 16 rows on screen, scrolling over all
// the instruments. Up and down move by one, option+up/down by the
// profile's PoolJump; left and right along the columns. edit+direction
// steps a level of an instrument that is there; names and EQ don't
// change here. The modulators view is drawn empty: omm8 only passes
// through it.

// PoolSlot is an instrument as the pool shows it; an empty Name is an
// empty slot.
type PoolSlot struct {
	Name                string
	Dry, MX, DE, RV, EQ int
}

// poolLevel points at column c (1 DRY to 4 RV) of a slot; nil for NAME
// and EQ.
func (s *PoolSlot) poolLevel(c int) *int {
	switch c {
	case 1:
		return &s.Dry
	case 2:
		return &s.MX
	case 3:
		return &s.DE
	case 4:
		return &s.RV
	}
	return nil
}

// poolMove moves the pool's cursor by dr rows and dc columns, scrolling
// to keep it on screen. The instrument under the cursor becomes the
// current one: after a read of the pool the M8 showed INST. 7F, its last
// row (fw 6.6.5).
func (m *M8) poolMove(dr, dc int) {
	m.poolRow = clamp(m.poolRow+dr, 0, m.lastOf("instrument"))
	m.inst = m.poolRow
	m.poolCol = clamp(m.poolCol+dc, 0, len(m.lay.Lists["instrument pool"].Columns)-1)
	rows := m.lay.GridRows
	if m.poolRow < m.poolTop {
		m.poolTop = m.poolRow
	}
	if m.poolRow >= m.poolTop+rows {
		m.poolTop = m.poolRow - rows + 1
	}
}

// poolAdjust is edit+direction in the pool.
func (m *M8) poolAdjust(d int) {
	s := &m.Pool[m.poolRow]
	if s.Name == "" {
		return
	}
	if p := s.poolLevel(m.poolCol); p != nil {
		*p = clamp(*p+d, 0, 0xFF)
	}
}

// drawPool draws the instrument pool, and returns its cursor.
func (m *M8) drawPool(put putFunc) (curRow, curCol, curW int) {
	cs := m.lay.Lists["instrument pool"].Columns
	put(5, 4, "INST.", white, black)
	put(5, cs[1].Col, "DRY MX DE RV EQ", white, black)
	for i := range m.lay.GridRows {
		n := m.poolTop + i
		if n > m.lastOf("instrument") {
			break
		}
		s := m.Pool[n]
		row := m.lay.GridTop + i
		put(row, m.lay.Song.RowCol, fmt.Sprintf("%02X", n), white, black)
		name := strings.Repeat("-", cs[0].Width)
		levels := []string{"--", "--", "--", "--", "--"}
		if s.Name != "" {
			name = (s.Name + name)[:cs[0].Width]
			levels = []string{hex(s.Dry), hex(s.MX), hex(s.DE), hex(s.RV), "--"}
			if s.EQ != empty {
				levels[4] = hex(s.EQ)
			}
		}
		put(row, cs[0].Col, name, white, black)
		for j, l := range levels {
			put(row, cs[j+1].Col, l, white, black)
		}
	}
	c := cs[m.poolCol]
	return m.lay.GridTop + m.poolRow - m.poolTop, c.Col, c.Width
}
