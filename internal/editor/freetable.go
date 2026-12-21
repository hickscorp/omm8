package editor

import (
	"fmt"
	"strings"
)

// FreeTable finds an empty table that belongs to no instrument (80 up to
// the last table) and that no TBX or TBL omm8 has seen plays, and opens
// it. Tables omm8 knows hold something are skipped without opening them;
// the others are opened in turn until one is empty on the screen. It
// returns the table, and why it was picked.
func (e *Editor) FreeTable() (int, string, error) {
	last := e.prof.Firmware.Nav.Last
	first, ok := last["instrument"]
	if !ok {
		return 0, "", errorf("this M8 has no tables outside its instruments")
	}
	first++
	end := last["table"]
	played := e.tablesPlayed()
	for n := first; n <= end; n++ {
		if played[n] {
			continue
		}
		if e.model != nil {
			if g, ok := e.model.Grid("table", n); ok && !g.Stale && !tableEmpty(g.Rows) {
				continue
			}
		}
		if _, err := e.OpenTable(n); err != nil {
			return 0, "", err
		}
		// Read once the screen is quiet: a table caught mid-redraw has blank
		// cells, which read as empty.
		v, err := e.Observe()
		if err != nil {
			return 0, "", err
		}
		if v.Kind != "table" || v.Number == nil || *v.Number != n {
			return 0, "", errorf("expected table %02X on screen, the M8 shows %s", n, v.Summary())
		}
		rows := map[int]map[string]string{}
		for _, r := range v.Rows {
			rows[r.Row] = r.Cells
		}
		if len(rows) == gridLen && tableEmpty(rows) {
			why := fmt.Sprintf("table %02X is empty, and no TBX or TBL omm8 has seen plays it", n)
			return n, why, nil
		}
	}
	return 0, "", errorf("no empty table from %02X to %02X that no TBX or TBL omm8 has seen plays", first, end)
}

// tablesPlayed are the tables a TBX or TBL in the phrases and tables
// omm8 has seen plays.
func (e *Editor) tablesPlayed() map[int]bool {
	out := map[int]bool{}
	if e.model == nil {
		return out
	}
	for _, kind := range []string{"phrase", "table"} {
		cells := e.model.Cells(kind)
		for k, cmd := range cells {
			if !strings.HasPrefix(k.Column, "fx") || strings.HasSuffix(k.Column, "_value") {
				continue
			}
			if cmd != "TBX" && cmd != "TBL" {
				continue
			}
			vk := k
			vk.Column += "_value"
			if n, ok := hex(cells[vk]); ok {
				out[n] = true
			}
		}
	}
	return out
}

// tableEmpty is whether rows hold nothing: no transpose (00 or --), no
// volume, no effect.
func tableEmpty(rows map[int]map[string]string) bool {
	for _, r := range rows {
		for col, text := range r {
			switch {
			case strings.HasSuffix(col, "_value"):
				// An empty effect shows a value of 00.
			case col == "transpose":
				if n, ok := hex(text); ok && n != 0 {
					return false
				}
			default:
				if _, ok := hex(text); ok || strings.Trim(strings.TrimSpace(text), "-") != "" {
					return false
				}
			}
		}
	}
	return true
}
