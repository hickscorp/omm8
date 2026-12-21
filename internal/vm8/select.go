package vm8

import "omm8/internal/wire"

// Selections in the song view, as seen on a Model:02 with firmware 6.6.5:
// shift+option starts one at the cursor and the arrows extend it; OPTION
// copies it and leaves, with the cursor on the row below the selection in
// the track of the last move (on row FF, in the selection's first track,
// when the selection ends there); edit+option cuts it (empties its cells; the
// rows below stay) and puts the cursor on its first cell. shift+edit
// pastes the copy at the cursor by inserting it: the cells from the
// cursor down move down in the tracks the paste covers (what passes row
// FF is lost), and the cursor ends below the pasted rows. The cursor is
// not drawn while selecting.

// selection is a song selection under way.
type selection struct{ row, track int } // its anchor

// selectKey handles a chord in the song or chain view for selections, and tells
// whether it took it.
func (m *M8) selectKey(b, down wire.Buttons) bool {
	if m.kind == "chain" {
		return m.chainSelectKey(b, down)
	}
	if m.kind != "song" {
		return false
	}
	switch {
	case m.sel == nil && b == wire.Shift|wire.Option && down&wire.Option != 0:
		m.sel = &selection{m.songRow, m.songTrack}
	case m.sel != nil && b == wire.Option && down == wire.Option:
		r0, r1, t0, t1 := m.selBox()
		m.copySel(r0, r1, t0, t1)
		if r1 == 255 { // no row below: the cursor goes back to its first track
			m.songTrack = t0
		}
		m.songRow, m.sel = min(r1+1, 255), nil
		m.scroll()
	case m.sel != nil && b == wire.Edit|wire.Option && down&(wire.Edit|wire.Option) != 0:
		r0, r1, t0, t1 := m.selBox()
		m.copySel(r0, r1, t0, t1)
		for r := r0; r <= r1; r++ {
			for t := t0; t <= t1; t++ {
				m.Song[r][t] = empty
			}
		}
		m.songRow, m.songTrack, m.sel = r0, t0, nil
		m.scroll()
	case m.sel == nil && b == wire.Shift|wire.Edit && down&wire.Edit != 0 && m.Clip != nil:
		h := len(m.Clip)
		for i := range m.Clip[0] {
			t := m.songTrack + i
			if t >= len(m.Song[0]) {
				break
			}
			for r := 255; r >= m.songRow+h; r-- {
				m.Song[r][t] = m.Song[r-h][t]
			}
			for k := range h {
				if m.songRow+k <= 255 {
					m.Song[m.songRow+k][t] = m.Clip[k][i]
				}
			}
		}
		m.songRow = min(m.songRow+h, 255)
		m.scroll()
	case m.sel != nil && b&wire.Modifiers == 0 && down&(wire.Up|wire.Down|wire.Left|wire.Right) != 0:
		m.move(down&(wire.Up|wire.Down|wire.Left|wire.Right), 1)
	case m.sel != nil:
		// other chords do nothing while selecting
	default:
		return false
	}
	return true
}

// chainSelectKey handles selections in the chain view, as far as clones
// need them: shift+option starts one (the cursor is no longer drawn), the
// arrows move its end, OPTION copies it and leaves (the copy itself is not
// kept), and other chords do nothing meanwhile. It tells whether it took
// the chord.
func (m *M8) chainSelectKey(b, down wire.Buttons) bool {
	switch {
	case m.sel == nil && b == wire.Shift|wire.Option && down&wire.Option != 0:
		m.sel = &selection{m.chainRow, m.chainCol}
	case m.sel != nil && b == wire.Option && down == wire.Option:
		m.sel = nil
	case m.sel != nil && b&wire.Modifiers == 0 && down&(wire.Up|wire.Down|wire.Left|wire.Right) != 0:
		m.move(down&(wire.Up|wire.Down|wire.Left|wire.Right), 1)
	case m.sel != nil:
	default:
		return false
	}
	return true
}

// selBox is the selection's rows and tracks, first to last.
func (m *M8) selBox() (r0, r1, t0, t1 int) {
	return min(m.sel.row, m.songRow), max(m.sel.row, m.songRow), min(m.sel.track, m.songTrack), max(m.sel.track, m.songTrack)
}

// copySel puts the cells of a box into the copy buffer.
func (m *M8) copySel(r0, r1, t0, t1 int) {
	m.Clip = nil
	for r := r0; r <= r1; r++ {
		var row []int
		for t := t0; t <= t1; t++ {
			row = append(row, m.Song[r][t])
		}
		m.Clip = append(m.Clip, row)
	}
}

// scroll keeps the song cursor on screen.
func (m *M8) scroll() {
	if m.songRow < m.songTop {
		m.songTop = m.songRow
	} else if m.songRow >= m.songTop+m.lay.GridRows {
		m.songTop = m.songRow - m.lay.GridRows + 1
	}
}

// cloneKey handles the clone: SHIFT held, OPTION tapped, then EDIT tapped.
// On a chain in the song view the first EDIT clones the chain into an
// unused number, the second its phrases too (deep clone); on a phrase in a
// chain, EDIT clones the phrase. It tells whether it took the chord.
func (m *M8) cloneKey(b, down wire.Buttons) bool {
	switch {
	case b&wire.Shift == 0:
		m.cloneArmed, m.cloneTaps = false, 0
		return false
	case b == wire.Shift|wire.Option && down&wire.Option != 0:
		m.cloneArmed, m.cloneTaps = true, 0
		return false // it starts a selection too
	case !m.cloneArmed || b != wire.Shift|wire.Edit || down&wire.Edit == 0:
		return false
	}
	m.sel = nil
	m.cloneTaps++
	switch {
	case m.kind == "song" && m.cloneTaps == 1:
		if c := m.Song[m.songRow][m.songTrack]; c != empty {
			if n := m.unused("song"); n != empty {
				m.Chains[n] = m.Chains[c]
				m.Song[m.songRow][m.songTrack] = n
			}
		}
	case m.kind == "song" && m.cloneTaps == 2:
		c := m.Song[m.songRow][m.songTrack]
		if c == empty {
			break
		}
		copies := map[int]int{}
		for r, row := range m.Chains[c] {
			if row.Phrase == empty {
				continue
			}
			n, ok := copies[row.Phrase]
			if !ok {
				if n = m.unused("phrase"); n == empty {
					return true
				}
				m.Phrases[n] = m.Phrases[row.Phrase]
				copies[row.Phrase] = n
			}
			m.Chains[c][r].Phrase = n
		}
	case m.kind == "chain" && m.chainCol == 0 && m.cloneTaps == 1:
		if p := m.Chains[m.chain][m.chainRow].Phrase; p != empty {
			if n := m.unused("phrase"); n != empty {
				m.Phrases[n] = m.Phrases[p]
				m.Chains[m.chain][m.chainRow].Phrase = n
			}
		}
	}
	return true
}
