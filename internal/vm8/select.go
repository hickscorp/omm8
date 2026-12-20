package vm8

import "omm8/internal/wire"

// Selections in the song view, as seen on a Model:02 with firmware 6.6.5:
// shift+option starts one at the cursor and the arrows extend it; OPTION
// copies it and leaves, with the cursor on the row below the selection in
// the track of the last move; edit+option cuts it (empties its cells; the
// rows below stay) and puts the cursor on its first cell. shift+edit
// pastes the copy at the cursor by inserting it: the cells from the
// cursor down move down in the tracks the paste covers (what passes row
// FF is lost), and the cursor ends below the pasted rows. The cursor is
// not drawn while selecting.

// selection is a song selection under way.
type selection struct{ row, track int } // its anchor

// selectKey handles a chord in the song view for selections, and tells
// whether it took it.
func (m *M8) selectKey(b, down wire.Buttons) bool {
	if m.kind != "song" {
		return false
	}
	switch {
	case m.sel == nil && b == wire.Shift|wire.Option && down&wire.Option != 0:
		m.sel = &selection{m.songRow, m.songTrack}
	case m.sel != nil && b == wire.Option && down == wire.Option:
		r0, r1, t0, t1 := m.selBox()
		m.copySel(r0, r1, t0, t1)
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
