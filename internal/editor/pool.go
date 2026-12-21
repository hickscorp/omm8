package editor

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"omm8/internal/view"
)

// The instrument pool lists every instrument: its name, its level (DRY),
// its chorus, delay and reverb sends (MX, DE, RV) and its EQ bank, a row
// each. It opens above the modulators, which open above an instrument.

// PoolLevels are the pool's columns omm8 sets: the others (NAME, EQ) are
// read only.
var PoolLevels = []string{"DRY", "MX", "DE", "RV"}

// emptySlot is a name in the pool without an instrument.
func emptySlot(name string) bool {
	return strings.Trim(strings.TrimSpace(name), "-") == ""
}

// OpenPool shows the instrument pool: an instrument (whichever opens), its
// modulators, then the pool above them. The instrument view opens from a
// phrase, so the song needs one.
func (e *Editor) OpenPool() (view.View, error) {
	hop := e.prof.Firmware.Nav.Pool
	if _, listed := e.layout().Lists[hop.Kind]; hop.Kind == "" || !listed {
		return e.View(), errorf("omm8 doesn't know how to reach the instrument pool on this M8")
	}
	if v := e.knownView(e.waits().Known); v.Kind == hop.Kind {
		return v, nil
	}
	v, err := e.gotoNumberedView("instrument")
	if err != nil {
		return v, annotate(err, "; the instrument pool opens from an instrument, which opens from a phrase")
	}
	if v, err = e.openMods(); err != nil {
		return v, err
	}
	if v, err = e.hopTo(hop.There, hop.Kind); err != nil {
		return v, err
	}
	if v.Kind != hop.Kind {
		return v, errorf("%s did not open the instrument pool (%s)", hop.There, v.Summary())
	}
	e.at = nil
	return e.Observe()
}

// PoolRow is an instrument as the pool shows it, by column.
type PoolRow map[string]string

// ReadPool reads the pool, page by page, and returns its instruments by
// number ("03"); empty slots are left out.
func (e *Editor) ReadPool() (map[string]PoolRow, error) {
	v, err := e.OpenPool()
	if err != nil {
		return nil, err
	}
	rows, err := e.readList(v, "NAME", func(r map[string]string) bool { return emptySlot(r["NAME"]) })
	out := map[string]PoolRow{}
	for n, r := range rows {
		out[n] = r
	}
	return out, err
}

// readList reads the list view v shows (the instrument pool, the MIDI
// mappings), page by page, and returns its rows by number ("03"), their
// cells trimmed; those empty says are left out. firstCol is where the
// cursor goes when it is on no column.
func (e *Editor) readList(v view.View, firstCol string, empty func(map[string]string) bool) (map[string]map[string]string, error) {
	list, ok := e.layout().Lists[v.Kind]
	if !ok {
		return nil, errorf("%s is not a list omm8 knows", v.Summary())
	}
	out := map[string]map[string]string{}
	found, moved := v.Position(), false
	seen := map[int]bool{}
	for {
		for _, r := range v.Rows {
			seen[r.Row] = true
			row := map[string]string{}
			for c, text := range r.Cells {
				row[c] = strings.TrimSpace(text)
			}
			if !empty(row) {
				out[fmt.Sprintf("%02X", r.Row)] = row
			}
		}
		next := -1 // the first row not seen yet
		for n := 0; n <= list.Last; n++ {
			if !seen[n] {
				next = n
				break
			}
		}
		if next < 0 {
			if moved && found.Row >= 0 {
				// The list's cursor goes back to the row it was found on, as
				// the player left it (in the pool, their current instrument).
				// Best effort: the rows are read, and a press of the
				// player's stops the next press anyway.
				row := found.Row
				_, _ = e.MoveCursor(&row, found.Column)
			}
			return out, nil
		}
		col := ""
		if v.CursorColumn == nil {
			col = firstCol
		}
		// Scrolling down keeps the cursor on the bottom row: aim at the
		// end of the next page, so the whole page shows. Scrolling up
		// keeps it on the top row: aim at the row itself.
		to := min(next+e.layout().GridRows-1, list.Last)
		if next < v.FirstRow {
			to = next
		}
		var err error
		moved = true
		if _, err = e.MoveCursor(&to, col); err != nil {
			return nil, err
		}
		if v, err = e.Observe(); err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(v.Rows, func(r view.Row) bool { return r.Row == next }) {
			return nil, errorf("row %02X did not show in the %s (%s)", next, v.Kind, v.Summary())
		}
	}
}

// SetPool sets the levels of instruments in the pool: by instrument
// number, then DRY, MX, DE or RV, hex 00-FF. Everything is checked before
// the first press; an empty slot is refused.
func (e *Editor) SetPool(levels map[int]map[string]string) (view.View, error) {
	insts := slices.Sorted(maps.Keys(levels))
	last := e.prof.Firmware.Nav.Last["instrument"]
	for _, n := range insts {
		if n < 0 || n > last {
			return e.View(), errorf("instruments are 00-%02X, not %02X", last, n)
		}
		for c, value := range levels[n] {
			if !slices.Contains(PoolLevels, c) {
				return e.View(), errorf("the pool sets %s, not %s (NAME and EQ are read only)", strings.Join(PoolLevels, ", "), quote(c))
			}
			if !hex2.MatchString(strings.ToUpper(strings.TrimSpace(value))) {
				return e.View(), errorf("instrument %02X %s must be hex 00-FF, got %s", n, c, quote(value))
			}
		}
	}
	v, err := e.OpenPool()
	if err != nil {
		return v, err
	}
	// Every slot is checked before the first level changes: cursor moves
	// only, cheaper than reading the whole pool.
	for _, n := range insts {
		row := n
		if v, err = e.MoveCursor(&row, "NAME"); err != nil {
			return v, err
		}
		if name := cellAt(v, n, "NAME"); emptySlot(name) {
			return v, errorf("instrument %02X is an empty slot: nothing to set", n)
		}
	}
	for _, n := range insts {
		for _, c := range slices.Sorted(maps.Keys(levels[n])) {
			value := strings.ToUpper(strings.TrimSpace(levels[n][c]))
			if v, err = e.setHexAt(n, c, &value); err != nil {
				return v, err
			}
		}
	}
	return e.View(), nil
}

// cellAt is the text of a row's column in a grid view, "" when not shown.
func cellAt(v view.View, row int, column string) string {
	for _, r := range v.Rows {
		if r.Row == row {
			return r.Cells[column]
		}
	}
	return ""
}
