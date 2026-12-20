package editor

import (
	"fmt"
	"strings"
	"time"

	"omm8/internal/model"
	"omm8/internal/view"
)

// InsertSongRows inserts count rows at song row at, in tracks t0 to t1
// (1-8): copies of the rows from from on, or empty rows when from < 0.
// The rows from at down move down by count in those tracks. It uses the
// M8's selection: copy the rows, then paste them at the cursor, which
// inserts (fw 6.6.5, md/protocol-notes.md).
//
// It is all or nothing. Before pressing anything it reads the song from
// the first row it touches to FF, and refuses when the insert would push
// a chain past row FF. A press dropped before the paste changes nothing
// in the song. After the paste it reads the rows again and compares them
// with what the insert should give; when they differ, it writes the
// rows back as they were and fails.
func (e *Editor) InsertSongRows(at, from, count, t0, t1 int) (view.View, error) {
	switch {
	case at < 0 || at >= songRows:
		return e.View(), errorf("row %X is not a song row (00-FF)", at)
	case count < 1 || at+count > songRows:
		return e.View(), errorf("%d rows at row %02X would go past row FF", count, at)
	case from >= 0 && from+count > songRows:
		return e.View(), errorf("rows %02X to %02X go past row FF", from, from+count-1)
	case t0 < 1 || t1 > e.layout().Song.Tracks || t0 > t1:
		return e.View(), errorf("tracks %d-%d: tracks are 1-%d", t0, t1, e.layout().Song.Tracks)
	}
	blank := from < 0
	if blank { // copies of the empty rows the insert pushes out of the song
		from = songRows - count
	}
	first := min(at, from)
	before, err := e.ReadSong(first, songRows-first)
	if err != nil {
		return e.View(), err
	}
	cell := func(song map[int]map[int]string, r, t int) string {
		if c, ok := song[r][t]; ok {
			return c
		}
		return "--"
	}
	// Nothing may be pushed past row FF.
	for r := songRows - count; r < songRows; r++ {
		for t := t0; t <= t1; t++ {
			if c := cell(before, r, t); c != "--" {
				return e.View(), errorf("inserting %d rows would push chain %s at row %02X track %d past row FF: "+
					"empty the song's last %d rows in tracks %d-%d first", count, c, r, t, count, t0, t1)
			}
		}
	}
	// What the rows should hold afterwards, in the tracks the insert covers.
	want := map[model.Key]string{}
	for t := t0; t <= t1; t++ {
		for r := at; r < songRows; r++ {
			switch {
			case r < at+count:
				want[model.SongKey(r, t)] = cell(before, from+r-at, t)
			default:
				want[model.SongKey(r, t)] = cell(before, r-count, t)
			}
		}
	}
	same := true
	for k, w := range want {
		if cell(before, k.Row, k.Track) != w {
			same = false
			break
		}
	}
	if same { // inserting empty rows where only empty rows follow
		return e.View(), nil
	}

	// Copy the source rows.
	if _, err := e.GotoView("song"); err != nil {
		return e.View(), err
	}
	row := from
	if _, err := e.MoveCursor(&row, fmt.Sprintf("track%d", t0)); err != nil {
		return e.View(), err
	}
	moves := []string{"shift+option"}
	if count > 1 {
		moves = append(moves, fmt.Sprintf("down*%d", count-1))
	}
	if t1 > t0 {
		moves = append(moves, fmt.Sprintf("right*%d", t1-t0))
	}
	moves = append(moves, "option")
	v, err := e.Press(strings.Join(moves, " "))
	if err != nil {
		return v, err
	}
	// After a copy the cursor is on the row below the selection, in the
	// track of its last move. Anywhere else, a press was dropped: the song
	// is unchanged.
	wantRow, wantCol := min(from+count, songRows-1), fmt.Sprintf("track%d", t1)
	copied := func(v view.View) bool {
		return v.Kind == "song" && v.CursorRow != nil && *v.CursorRow == wantRow &&
			v.CursorColumn != nil && *v.CursorColumn == wantCol
	}
	settle := func() view.View { // the cursor shows again a moment after the copy
		deadline := time.Now().Add(500 * time.Millisecond)
		v := e.View()
		for !copied(v) && time.Now().Before(deadline) && sleep(e.ctx, 20*time.Millisecond) == nil {
			v = e.View()
		}
		return v
	}
	if v = settle(); !copied(v) {
		// OPTION dropped leaves the selection open (the cursor shows on
		// its moving end when that cell is empty): OPTION again copies and
		// leaves it. Outside a selection it does nothing here.
		if v, err = e.Press("option"); err != nil {
			return v, err
		}
		v = settle()
	}
	if !copied(v) {
		return v, errorf("selecting rows %02X-%02X of tracks %d-%d went wrong (the cursor ended on %s, not row %02X %s; "+
			"a press was dropped?): the song is unchanged, try again", from, from+count-1, t0, t1, v.Summary(), wantRow, wantCol)
	}

	// Paste, which inserts.
	row = at
	if _, err := e.MoveCursor(&row, fmt.Sprintf("track%d", t0)); err != nil {
		return e.View(), err
	}
	if v, err = e.Press("shift+edit"); err != nil {
		return v, err
	}
	// Read back down to a page past the last chain the insert moved:
	// below, the rows were empty and stay so.
	last := at + count - 1
	for r := range before {
		for t := t0; t <= t1; t++ {
			if _, ok := before[r][t]; ok && r >= at {
				last = max(last, r+count)
			}
		}
	}
	end := min(last+e.layout().GridRows, songRows-1)
	after, err := e.ReadSong(at, end-at+1)
	if err != nil {
		return e.View(), err
	}
	for r := end + 1; r < songRows; r++ { // not read: as expected
		for t := t0; t <= t1; t++ {
			if w := want[model.SongKey(r, t)]; w != "--" {
				if after[r] == nil {
					after[r] = map[int]string{}
				}
				after[r][t] = w
			}
		}
	}
	var wrong []string
	for t := t0; t <= t1; t++ {
		for r := at; r < songRows; r++ {
			k := model.SongKey(r, t)
			was, now := cell(before, r, t), cell(after, r, t)
			if now != was {
				rc := e.receiptFor(k, was)
				rc.After = now
			}
			if now != want[k] {
				wrong = append(wrong, fmt.Sprintf("row %02X track %d %s, not %s", r, t, now, want[k]))
			}
		}
	}
	if len(wrong) == 0 {
		return e.View(), nil
	}
	// Put the rows back as they were, cell by cell.
	back := map[SongCell]*int{}
	for t := t0; t <= t1; t++ {
		for r := at; r < songRows; r++ {
			if was := cell(before, r, t); cell(after, r, t) != was {
				var n *int
				if c, ok := hex(was); ok {
					n = &c
				}
				back[SongCell{r, t}] = n
			}
		}
	}
	msg := fmt.Sprintf("the paste did not give the rows expected (%s", strings.Join(wrong[:min(len(wrong), 4)], "; "))
	if len(wrong) > 4 {
		msg += fmt.Sprintf("; %d more", len(wrong)-4)
	}
	if v, berr := e.SetSong(back); berr != nil {
		return v, errorf("%s); putting the rows back failed too: %v", msg, berr)
	}
	return e.View(), errorf("%s); the rows were put back as they were", msg)
}
