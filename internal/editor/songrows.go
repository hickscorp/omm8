package editor

import (
	"fmt"
	"strings"

	"omm8/internal/model"
	"omm8/internal/view"
)

// songRead is song rows as ReadSong reads them: row -> track -> chain,
// non-empty cells only.
type songRead map[int]map[int]string

// cell is the chain in a song cell, "--" when empty.
func (s songRead) cell(row, track int) string {
	if c, ok := s[row][track]; ok {
		return c
	}
	return "--"
}

// empty tells whether count rows from row on are empty in tracks t0-t1.
func (s songRead) empty(row, count, t0, t1 int) bool {
	for r := row; r < row+count; r++ {
		for t := t0; t <= t1; t++ {
			if s.cell(r, t) != "--" {
				return false
			}
		}
	}
	return true
}

// InsertSongRows inserts count rows at song row at, in tracks t0 to t1
// (1-8): copies of the rows from from on, or empty rows when from < 0.
// The rows from at down move down by count in those tracks. It uses the
// M8's selection: copy the rows, then paste them at the cursor, which
// inserts (fw 6.6.5, md/protocol-notes.md).
//
// It is all or nothing. Before pressing anything it reads the song from
// the first row it touches to FF, and refuses when the insert would push
// a chain past row FF. A press dropped before the paste changes nothing
// in the song. After the paste it reads the rows again, in every track (a
// paste of an earlier copy can cover others), and compares them
// with what the insert should give; when they differ, it writes the
// rows back as they were and fails.
func (e *Editor) InsertSongRows(at, from, count, t0, t1 int) (view.View, error) {
	switch {
	case at < 0 || at >= songRows:
		return e.View(), errorf("row %X is not a song row (00-FF)", at)
	case count < 1:
		return e.View(), errorf("count must be 1 or more, got %d", count)
	case at+count > songRows:
		return e.View(), errorf("%d rows at row %02X would go past row FF", count, at)
	case from >= 0 && from+count > songRows:
		return e.View(), errorf("rows %02X to %02X go past row FF", from, from+count-1)
	case t0 < 1 || t1 > e.layout().Song.Tracks || t0 > t1:
		return e.View(), errorf("tracks %d-%d: tracks are 1-%d", t0, t1, e.layout().Song.Tracks)
	}
	blank := from < 0
	if blank {
		// Copies of empty rows: those ending on row FE when they are empty.
		// After a copy ending on row FF the cursor stays on row FF, which
		// is also where a dropped shift+option leaves it: the paste would
		// then bring back an earlier copy. Ending on FE, the copy check
		// sees it.
		from = max(songRows-1-count, 0)
	}
	first := min(at, from)
	read, err := e.ReadSong(first, songRows-first)
	if err != nil {
		return e.View(), err
	}
	before := songRead(read)
	if blank && !before.empty(from, count, t0, t1) {
		from = songRows - count // the rows the insert pushes out of the song, empty (checked below)
	}
	// Nothing may be pushed past row FF.
	for r := songRows - count; r < songRows; r++ {
		for t := t0; t <= t1; t++ {
			if c := before.cell(r, t); c != "--" {
				return e.View(), errorf("inserting %d rows would push chain %s at row %02X track %d past row FF: "+
					"empty the song's last %d rows in tracks %d-%d first", count, c, r, t, count, t0, t1)
			}
		}
	}
	want := insertedSong(before, at, from, count, t0, t1)
	same := true
	for k, w := range want {
		if before.cell(k.Row, k.Track) != w {
			same = false
			break
		}
	}
	if same { // inserting empty rows where only empty rows follow
		return e.View(), nil
	}
	if v, err := e.copySongRows(from, count, t0, t1); err != nil {
		return v, err
	}
	// Paste, which inserts. The cells it moves are omm8's changes.
	if e.model != nil {
		for k := range want {
			e.model.Expect(k)
		}
	}
	row := at
	if _, err := e.MoveCursor(&row, fmt.Sprintf("track%d", t0)); err != nil {
		return e.View(), err
	}
	// The paste lands wherever the cursor is: check it is still on row at,
	// as any edit does, after the screen settles.
	doing := fmt.Sprintf("pasting rows at song row %02X track %d", at, t0)
	if _, err := e.conn.WaitContentQuiet(e.ctx, e.waits().EditCell.Quiet, e.waits().EditCell.Limit); err != nil {
		return e.View(), err
	}
	v := e.View()
	if err := e.checkPlace(v, doing); err != nil {
		return v, err
	}
	if v.Kind != "song" || v.CursorRow == nil || *v.CursorRow != at || v.CursorColumn == nil || *v.CursorColumn != fmt.Sprintf("track%d", t0) {
		return v, errorf("the cursor is on %s, not song row %02X track %d, before %s: nothing was pasted", v.Summary(), at, t0, doing)
	}
	if v, err := e.Press("shift+edit"); err != nil {
		return v, err
	}
	after, err := e.readInserted(before, want, at, count)
	if err != nil {
		return e.View(), err
	}
	return e.checkInserted(before, after, want, at)
}

// insertedSong is what the rows from at to FF of tracks t0-t1 should hold
// once count rows, copied from from on, are inserted at at.
func insertedSong(before songRead, at, from, count, t0, t1 int) map[model.Key]string {
	want := map[model.Key]string{}
	for t := t0; t <= t1; t++ {
		for r := at; r < songRows; r++ {
			if r < at+count {
				want[model.SongKey(r, t)] = before.cell(from+r-at, t)
			} else {
				want[model.SongKey(r, t)] = before.cell(r-count, t)
			}
		}
	}
	return want
}

// copySongRows selects count rows from song row from on, in tracks t0-t1,
// and copies them (OPTION ends the selection with a copy). A dropped press
// leaves the song unchanged, and is an *Error.
func (e *Editor) copySongRows(from, count, t0, t1 int) (v view.View, err error) {
	if _, err := e.GotoView("song"); err != nil {
		return e.View(), err
	}
	row := from
	if _, err := e.MoveCursor(&row, fmt.Sprintf("track%d", t0)); err != nil {
		return e.View(), err
	}
	// From shift+option on, a failure (a press dropped, the call cancelled)
	// may leave the selection open: it hides the cursor, and turns the
	// player's next EDIT+OPTION into a cut. Close it, even when cancelled.
	defer func() {
		if err != nil {
			_, _ = e.closeSelection("song")
		}
	}()
	moves := []string{"shift+option"}
	if count > 1 {
		moves = append(moves, fmt.Sprintf("down*%d", count-1))
	}
	if t1 > t0 {
		moves = append(moves, fmt.Sprintf("right*%d", t1-t0))
	}
	moves = append(moves, "option")
	if v, err = e.Press(strings.Join(moves, " ")); err != nil {
		return v, err
	}
	// After a copy the cursor is on the row below the selection, in the
	// track of its last move; when the selection ends on row FF, on row FF
	// in its first track. Anywhere else, a press was dropped: the song is
	// unchanged. (On row FF a dropped RIGHT goes unseen here: the paste
	// then covers fewer tracks, and checkInserted finds it and undoes it.)
	wantRow, wantCol := from+count, fmt.Sprintf("track%d", t1)
	if wantRow >= songRows {
		wantRow, wantCol = songRows-1, fmt.Sprintf("track%d", t0)
	}
	copied := func(v view.View) bool {
		return v.Kind == "song" && v.CursorRow != nil && *v.CursorRow == wantRow &&
			v.CursorColumn != nil && *v.CursorColumn == wantCol
	}
	// The cursor shows again a moment after the copy.
	waitCopied := func() view.View { return e.waitFor(copied, e.waits().Copied) }
	if v = waitCopied(); !copied(v) {
		// OPTION dropped leaves the selection open (the cursor shows on
		// its moving end when that cell is empty): OPTION again copies and
		// leaves it. Outside a selection it does nothing here.
		if v, err = e.Press("option"); err != nil {
			return v, err
		}
		v = waitCopied()
	}
	if !copied(v) {
		return v, errorf("selecting rows %02X-%02X of tracks %d-%d went wrong (the cursor ended on %s, not row %02X %s; "+
			"a press was dropped?): the song is unchanged, try again", from, from+count-1, t0, t1, v.Summary(), wantRow, wantCol)
	}
	return v, nil
}

// expected is what song cell (row, track) should hold after the paste:
// want in the insert's tracks, as before in the others.
func expected(before songRead, want map[model.Key]string, row, track int) string {
	if w, ok := want[model.SongKey(row, track)]; ok {
		return w
	}
	return before.cell(row, track)
}

// readInserted reads the song back after the paste, in every track: a
// paste of an earlier copy (a press dropped while selecting) can cover
// other tracks than the insert's. It reads down to a page past the last
// chain the insert moves; below, the rows were empty and are taken to be
// as expected. When the rows read are not as expected, it reads the rest
// of the song too, so that it can all be put back.
func (e *Editor) readInserted(before songRead, want map[model.Key]string, at, count int) (songRead, error) {
	tracks := e.layout().Song.Tracks
	last := at + count - 1
	for r := range before {
		if r >= at {
			last = max(last, r+count)
		}
	}
	end := min(last+e.layout().GridRows, songRows-1)
	read, err := e.ReadSong(at, end-at+1)
	if err != nil {
		return nil, err
	}
	after := songRead(read)
	if end == songRows-1 {
		return after, nil
	}
	for r := at; r <= end; r++ {
		for t := 1; t <= tracks; t++ {
			if after.cell(r, t) != expected(before, want, r, t) {
				rest, err := e.ReadSong(end+1, songRows-1-end)
				if err != nil {
					return nil, err
				}
				for r, cells := range rest {
					after[r] = cells
				}
				return after, nil
			}
		}
	}
	for r := end + 1; r < songRows; r++ { // not read: as expected
		for t := 1; t <= tracks; t++ {
			if w := expected(before, want, r, t); w != "--" {
				if after[r] == nil {
					after[r] = map[int]string{}
				}
				after[r][t] = w
			}
		}
	}
	return after, nil
}

// checkInserted compares the rows after the paste with what they should
// hold, in every track, gives every changed cell a receipt, and, when they
// differ, writes the rows back as they were and fails.
func (e *Editor) checkInserted(before, after songRead, want map[model.Key]string, at int) (view.View, error) {
	var wrong []string
	back := map[SongCell]*int{} // what to write back, if wrong
	for t := 1; t <= e.layout().Song.Tracks; t++ {
		for r := at; r < songRows; r++ {
			k := model.SongKey(r, t)
			was, now, should := before.cell(r, t), after.cell(r, t), expected(before, want, r, t)
			if now != was {
				e.receiptFor(k, was).After = now
				var n *int
				if c, ok := hex(was); ok {
					n = &c
				}
				back[SongCell{r, t}] = n
			}
			if now != should {
				wrong = append(wrong, fmt.Sprintf("row %02X track %d %s, not %s", r, t, now, should))
			}
		}
	}
	if len(wrong) == 0 {
		return e.View(), nil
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
