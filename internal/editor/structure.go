package editor

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"omm8/internal/model"
	"omm8/internal/safety"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// isHexCell tells whether a cell text holds a hex number (not "--").
func isHexCell(text *string) bool {
	if text == nil {
		return false
	}
	_, ok := hex(*text)
	return ok
}

// createHere double-taps EDIT on the empty cell under the cursor to create
// a new chain or phrase (kind), enters it, then checks in its view that it is new (empty and
// unshared). A missed double tap (a press dropped during playback) inserts
// the last number used instead: then the cell is cleared again and the
// double tap tried once more, before an error is returned.
func (e *Editor) createHere(kind string) (view.View, error) {
	for try := 1; ; try++ {
		v, err := e.createTap(kind)
		var m *missedTap
		if errors.As(err, &m) && m.cleared && try < 2 {
			continue
		}
		return v, err
	}
}

// notNew says why a view just entered is not a new chain or phrase: its
// title mark, or its first cell that holds something.
func (e *Editor) notNew(v view.View) string {
	if v.Shared {
		return fmt.Sprintf("its title mark %s says it is used elsewhere", quote(v.Marks))
	}
	for _, r := range v.Rows {
		for _, c := range e.columns(v.Kind) {
			if text := r.Cells[c]; !emptyCell(c, text) {
				return fmt.Sprintf("row %X %s holds %s", r.Row, c, quote(strings.TrimSpace(text)))
			}
		}
	}
	return "its rows could not be read"
}

// missedTap is a double tap that inserted a number in use. cleared: the
// cell is empty again, under the cursor, ready for another try.
type missedTap struct {
	error
	cleared bool
}

// Unwrap is the *Error that says what happened.
func (m *missedTap) Unwrap() error { return m.error }

// createTap double-taps EDIT, enters what it created, a chain or phrase
// (kind), and checks that it is new. When it is not, it removes the
// number again and fails with a *missedTap.
func (e *Editor) createTap(kind string) (view.View, error) {
	v, err := e.editPress("edit*2", "creating a "+kind, nowFilled)
	if err != nil {
		return v, err
	}
	cell := v.Position()
	if !isHexCell(v.CursorText) {
		return v, errorf("could not create a %s (%s)", kind, v.Summary())
	}
	number := *v.CursorText
	inner, err := e.GotoView(kind)
	if err != nil {
		return inner, err
	}
	// Anything set counts: notes, numbers, effect commands, transposes.
	empty := len(inner.Rows) > 0
	for _, r := range inner.Rows {
		for c, text := range r.Cells {
			if !emptyCell(c, text) {
				empty = false
			}
		}
	}
	if empty && !inner.Shared {
		return inner, nil
	}
	// Back to the cell, to undo the insert. Only there: the number is
	// someone's chain or phrase, and EDIT+OPTION anywhere else (on a chain
	// row showing the same number) would delete theirs. SHIFT+LEFT again
	// only while the inner view still shows: on the song view it toggles
	// live mode.
	back := inner
	for range 2 { // presses are sometimes dropped during playback
		if back, err = e.pressUntil("shift+left", func(w view.View) bool { return w.Position() == cell }, e.waits().Moved); err != nil {
			return back, err
		}
		if back.Position() == cell || back.Kind != kind {
			break
		}
	}
	if back.Position() != cell {
		return back, &missedTap{errorf("%s %s inserted by EDIT is not new (%s; a missed double tap inserts the last "+
			"number used), and omm8 could not go back to its cell to remove it (%s): it is still there",
			kind, number, e.notNew(inner), back.Summary()), false}
	}
	back = e.placed(back)
	for range 2 { // presses are sometimes dropped during playback
		if back.Position() != cell || back.CursorText == nil || *back.CursorText != number {
			break
		}
		if back, err = e.editPress("edit+option", "removing it again", nowEmpty); err != nil {
			if !IsInterference(err) {
				return back, err
			}
			// The cursor is the user's now. Never follow it: their cell may
			// show the same number, and EDIT+OPTION there would empty it.
			return back, &missedTap{fmt.Errorf("%w (%s %s, inserted at %s by a missed double tap, may still be there)",
				err, kind, number, fmtPos(cell)), false}
		}
	}
	cleared := back.Position() == cell && back.CursorText != nil && !isHexCell(back.CursorText)
	return back, &missedTap{errorf("%s %s inserted by EDIT is not new (%s; a missed double tap inserts the last "+
		"number used); removed it again", kind, number, e.notNew(inner)), cleared}
}

// OpenSongCell shows the song view with the cursor on (song row, track
// 1-8), creating a chain there if it is empty and create is set.
func (e *Editor) OpenSongCell(row, track int, create bool) (view.View, error) {
	if _, err := e.GotoView("song"); err != nil {
		return view.View{}, err
	}
	v, err := e.MoveCursor(&row, fmt.Sprintf("track%d", track))
	if err != nil {
		return v, err
	}
	if !isHexCell(v.CursorText) && create {
		if _, err := e.createHere("chain"); err != nil {
			return v, err
		}
		return e.GotoView("song")
	}
	return v, nil
}

// OpenChain shows the chain at (song row, track), creating it if missing.
func (e *Editor) OpenChain(row, track int) (view.View, error) {
	if _, err := e.OpenSongCell(row, track, true); err != nil {
		return view.View{}, err
	}
	return e.GotoView("chain")
}

// OpenPhrase shows the phrase at (song row, track, chain row), creating
// what is missing.
func (e *Editor) OpenPhrase(songRow, track, chainRow int) (view.View, error) {
	if _, err := e.OpenChain(songRow, track); err != nil {
		return view.View{}, err
	}
	v, err := e.MoveCursor(&chainRow, "phrase")
	if err != nil {
		return v, err
	}
	if !isHexCell(v.CursorText) {
		if v.Shared {
			return v, errorf("chain %02X is used elsewhere in the song (title mark %s%s): a new phrase in it "+
				"would play in every use; use another chain", deref(v.Number), quote(v.Marks), e.usedAt(deref(v.Number)))
		}
		return e.createHere("phrase")
	}
	return e.GotoView("phrase")
}

// WritePhraseAt writes steps into the phrase at (song row, track, chain
// row), creating what is missing (WriteChainAt).
func (e *Editor) WritePhraseAt(songRow, track, chainRow int, steps map[int]Step, allowShared bool) (view.View, error) {
	return e.WriteChainAt(songRow, track, map[int]map[int]Step{chainRow: steps}, allowShared)
}

// WriteChainAt writes the phrases of the chain at (song row, track), by
// chain row, creating what is missing. While the song plays, a new chain
// is not built in its song cell: there it would be empty for a while, and
// an empty or short chain makes its track run ahead of the others. It is
// built in a song cell no track reaches, then put in its song cell once
// its phrases are written.
func (e *Editor) WriteChainAt(songRow, track int, phrases map[int]map[int]Step, allowShared bool) (view.View, error) {
	tracks := e.layout().Song.Tracks
	if len(phrases) == 0 {
		return e.View(), errorf("no phrase to write")
	}
	rows := slices.Sorted(maps.Keys(phrases))
	for _, r := range rows {
		if songRow < 0 || songRow >= songRows || track < 1 || track > tracks || r < 0 || r >= gridLen {
			return e.View(), errorf("no song row %02X, track %d, chain row %X (rows 00-FF, tracks 1-%d, chain rows 0-F)",
				songRow, track, r, tracks)
		}
		if err := CheckSteps(phrases[r]); err != nil {
			return e.View(), err
		}
		if err := e.checkVolumes(stepVolumes(phrases[r])); err != nil {
			return e.View(), err
		}
	}
	v, err := e.OpenSongCell(songRow, track, false)
	if err != nil {
		return v, err
	}
	// A phrase in a chain that plays in several song cells plays in each,
	// and the M8 marks only the chain.
	if chain, ok := cursorHex(v); ok && !allowShared {
		if cells := e.chainCells(v, chain); len(cells) > 1 {
			return v, errorf("song row %02X track %d holds chain %02X, which plays in %d song cells (chain %02X in %s): "+
				"writing its phrase changes every one; allow_shared=true does that, or clone the chain in this cell first "+
				"(m8_clone with deep)", songRow, track, chain, len(cells), chain, strings.Join(cells, ", "))
		}
	}
	// write writes the phrases in the chain at song row at.
	write := func(at int) (view.View, error) {
		var v view.View
		for _, r := range rows {
			if v, err = e.OpenPhrase(at, track, r); err != nil {
				return v, err
			}
			if v, err = e.WritePhrase(phrases[r], allowShared); err != nil {
				return v, err
			}
		}
		return v, nil
	}
	scratch := -1
	if !isHexCell(v.CursorText) && e.songPlaying(v) {
		if scratch, err = e.FreeSongRow(track, songRow); err != nil {
			return e.View(), err
		}
	}
	if scratch < 0 { // the chain exists, nothing plays, or no free place: in place
		return write(songRow)
	}
	if v, err = write(scratch); err != nil {
		return v, e.scratchErr(err, scratch, track, songRow)
	}
	if v, err = e.OpenSongCell(scratch, track, false); err != nil {
		return v, e.scratchErr(err, scratch, track, songRow)
	}
	chain, ok := cursorHex(v)
	if !ok {
		return v, errorf("no chain at song row %02X track %d after building it (%s)", scratch, track, v.Summary())
	}
	// Building took a while: the user may have filled the cell meanwhile.
	if v, err = e.OpenSongCell(songRow, track, false); err != nil {
		return v, e.scratchErr(err, scratch, track, songRow)
	}
	if isHexCell(v.CursorText) {
		return v, &Interference{fmt.Sprintf("song row %02X track %d now holds chain %s, put there while omm8 "+
			"built chain %02X at song row %02X: left both as they are; stopped",
			songRow, track, strings.TrimSpace(*v.CursorText), chain, scratch)}
	}
	if v, err = e.SetSong(map[SongCell]*int{{songRow, track}: &chain}); err != nil {
		return v, e.scratchErr(err, scratch, track, songRow)
	}
	if _, err = e.SetSong(map[SongCell]*int{{scratch, track}: nil}); err != nil {
		return e.View(), fmt.Errorf("%w (chain %02X is at song row %02X and still at row %02X track %d: clear that one)",
			err, chain, songRow, scratch, track)
	}
	// Back to the row written, not the end of the song where it was built.
	return e.OpenSongCell(songRow, track, false)
}

// scratchErr takes a chain built out of the way back out of the song after
// a failure of omm8's own, and says so; the chain and its phrase stay in
// the project, unused. When the user stepped in, or the call was
// cancelled, omm8 presses nothing more and says where the chain was left.
func (e *Editor) scratchErr(err error, scratch, track, songRow int) error {
	// A missed double tap left a chain in use there, not one omm8 built:
	// emptying it would empty the player's phrases.
	var missed *missedTap
	if errors.As(err, &missed) && !missed.cleared {
		return fmt.Errorf("%w (song row %02X track %d holds a chain in use, left by the missed double tap: "+
			"m8_set_song can empty that cell; the chain itself is untouched)", err, scratch, track)
	}
	if !IsInterference(err) && e.ctx.Err() == nil {
		v, oerr := e.OpenSongCell(scratch, track, false)
		chain, ok := cursorHex(v)
		switch {
		case oerr == nil && !ok:
			return fmt.Errorf("%w (nothing was left at song row %02X track %d)", err, scratch, track)
		case oerr == nil:
			// Emptied first: an unused chain or phrase that keeps its content
			// is what the M8's double tap offers next, and is then not new.
			if cerr := e.emptyChain(chain); cerr == nil {
				if _, cerr = e.SetSong(map[SongCell]*int{{scratch, track}: nil}); cerr == nil {
					e.OpenSongCell(songRow, track, false)
					return fmt.Errorf("%w (chain %02X, built at song row %02X track %d, was emptied and taken out "+
						"of the song again)", err, chain, scratch, track)
				}
			}
		}
	}
	return fmt.Errorf("%w (the new chain is at song row %02X track %d, not yet at row %02X: "+
		"m8_set_song can empty that cell)", err, scratch, track, songRow)
}

// emptyChain empties a chain omm8 built, and the phrases in it, which it
// created with it.
func (e *Editor) emptyChain(chain int) error {
	v, err := e.OpenChainNumber(chain)
	if err != nil {
		return err
	}
	var phrases []int
	for _, r := range v.Rows {
		if n, ok := hex(r.Cells["phrase"]); ok && !slices.Contains(phrases, n) {
			phrases = append(phrases, n)
		}
	}
	for _, p := range phrases {
		if _, err := e.SetPhrase(p, nil, true, false); err != nil {
			return err
		}
	}
	_, err = e.SetChain(chain, nil, true, false)
	return err
}

// FreeSongRow finds a song row in track where a chain can be built without
// being played: an empty cell between empty cells, at the end of the song
// and more than a row away from avoid. -1 when the end of the song has none.
func (e *Editor) FreeSongRow(track, avoid int) (int, error) {
	last := songRows - 1
	v, err := e.OpenSongCell(last, track, false)
	if err != nil {
		return -1, err
	}
	cells := map[int]string{}
	for _, r := range v.Rows {
		if track-1 < len(r.Tracks) {
			cells[r.Row] = r.Tracks[track-1]
		}
	}
	empty := func(r int) bool {
		if r > last {
			return true
		}
		c, seen := cells[r]
		return seen && !isHexCell(&c)
	}
	for r := last; r > 0; r-- {
		if abs(r-avoid) > 1 && empty(r-1) && empty(r) && empty(r+1) {
			return r, nil
		}
	}
	return -1, nil
}

// setHexAt moves to (row, column) and sets the cell: nil leaves it alone,
// "" clears it.
func (e *Editor) setHexAt(row int, column string, value *string) (view.View, error) {
	if value == nil {
		return e.View(), nil
	}
	n, err := hexArg(*value)
	if err != nil {
		return view.View{}, err
	}
	// Already so on screen (a note inserted or deleted fills or clears its
	// step's volume and instrument): no need to go there.
	v := e.View()
	for _, r := range v.Rows {
		if text, ok := r.Cells[column]; ok && r.Row == row && hexEq(*value, text) {
			return v, nil
		}
	}
	if _, err := e.MoveCursor(&row, column); err != nil {
		return view.View{}, err
	}
	return e.setHex(n, 0)
}

// writeFX sets the effect slots of a row; nil slots are left alone.
func (e *Editor) writeFX(row int, fx []*FX) (view.View, error) {
	v := e.View()
	var err error
	for i, f := range fx {
		if f == nil {
			continue
		}
		value := f.Value
		if value == "" {
			value = "00"
		}
		if v, err = e.setFX(row, i+1, f.Command, value); err != nil {
			return v, err
		}
	}
	return v, nil
}

// rowReceipts makes the receipts of a phrase or table row tell the truth,
// once omm8 is done with it: a note inserted on an empty step fills its
// volume and instrument with the last values used, and the effect picker
// carries the last value over, so a cell's first edit can find a value
// omm8 itself put there, and those filled cells have no edit of their own.
// Every cell of the row that changed gets a receipt, and the receipts made
// since (the receipt count when the row was started) take their before
// from was, the view before the row was touched. An older receipt, from an
// earlier write of the same action, keeps its before.
func (e *Editor) rowReceipts(was view.View, row, since int) {
	// Recorded while the row is still the action's: a note inserted or
	// deleted fills or clears its volume and instrument (setNote waits for
	// that), in cells omm8 may not visit, and the observer may only get to
	// them once the action is over.
	now := e.View()
	if e.model != nil {
		e.model.Observe(now, time.Now(), true)
	}
	if was.Number == nil || now.Number == nil || *now.Number != *was.Number || now.Kind != was.Kind ||
		row >= len(was.Rows) || row >= len(now.Rows) {
		return
	}
	for _, c := range e.columns(was.Kind) {
		before, after := strings.TrimSpace(was.Rows[row].Cells[c]), strings.TrimSpace(now.Rows[row].Cells[c])
		key := model.GridKey(was.Kind, *was.Number, row, c)
		i, ok := e.receiptIdx[key]
		if !ok && before == after {
			continue
		}
		r := e.receiptFor(key, before)
		if !ok || i >= since {
			r.Before = before
		}
		r.After = after
	}
}

// WriteTable writes rows into the table on screen, top to bottom. The rows
// are checked first, as WritePhrase checks its steps, so a bad value
// changes nothing.
func (e *Editor) WriteTable(rows map[int]TableRow) (view.View, error) {
	v := e.View()
	if err := CheckTableRows(rows); err != nil {
		return v, err
	}
	if err := e.checkVolumes(tableVolumes(rows)); err != nil {
		return v, err
	}
	if v.Kind != "table" {
		return v, errorf("not in a table (%s)", v.Summary())
	}
	for _, r := range sortedKeys(rows) {
		if err := e.writeTableRow(r, rows[r]); err != nil {
			return e.View(), err
		}
	}
	return e.View(), nil
}

// writeTableRow writes one table row, and then makes its receipts
// (rowReceipts), after a failure too.
func (e *Editor) writeTableRow(row int, t TableRow) error {
	defer e.rowReceipts(e.View(), row, len(e.receipts))
	if _, err := e.setHexAt(row, "transpose", t.Transpose); err != nil {
		return err
	}
	if _, err := e.setHexAt(row, "volume", t.Volume); err != nil {
		return err
	}
	_, err := e.writeFX(row, t.FX)
	return err
}

// writeStep writes one phrase step.
func (e *Editor) writeStep(row int, s Step) (view.View, error) {
	v := e.View()
	defer e.rowReceipts(v, row, len(e.receipts))
	var err error
	if s.Note != nil {
		if _, err = e.MoveCursor(&row, "note"); err != nil {
			return v, err
		}
		if v, err = e.setNote(*s.Note); err != nil {
			return v, err
		}
	}
	if s.Volume != nil {
		if v, err = e.setHexAt(row, "volume", s.Volume); err != nil {
			return v, err
		}
	}
	if s.Instrument != nil {
		if v, err = e.setHexAt(row, "instrument", s.Instrument); err != nil {
			return v, err
		}
	}
	if len(s.FX) > 0 {
		if v, err = e.writeFX(row, s.FX); err != nil {
			return v, err
		}
	}
	return v, nil
}

// WritePhrase writes steps into the phrase on screen, then checks them.
// A phrase used elsewhere is refused unless allowShared.
func (e *Editor) WritePhrase(steps map[int]Step, allowShared bool) (view.View, error) {
	v := e.View()
	if err := CheckSteps(steps); err != nil {
		return v, err
	}
	if err := e.checkVolumes(stepVolumes(steps)); err != nil {
		return v, err
	}
	if v.Kind != "phrase" {
		return v, errorf("not in a phrase (%s)", v.Summary())
	}
	uses, oneChain := e.phraseUses(deref(v.Number))
	if v.Shared && !allowShared && !oneChain {
		return v, errorf("phrase %02X is used elsewhere (title mark %s%s): editing it changes every use; clone it or allow_shared. "+
			"omm8 takes the mark for repeats within one chain only once it has read every song row (m8_read song, rows 256) "+
			"and every chain in them, and that chain is in one song cell", deref(v.Number), quote(v.Marks), uses)
	}
	// The M8 marks a phrase used by several chain rows, not one whose chain
	// plays in several song cells: the model knows those cells.
	if where, n := e.phraseSongCells(deref(v.Number)); n > 1 && !allowShared {
		return v, errorf("phrase %02X plays in %d song cells (%s): editing it changes every one; allow_shared=true does that, "+
			"or clone the chain in the one cell to change (m8_clone with deep) and write there", deref(v.Number), n, where)
	}
	if v.Shared && !allowShared {
		// The mark says only "used more than once": a phrase repeated in
		// one chain (a blues chain), in one song cell, with every chain of
		// the song read, is not shared (bug 48, dev-write-9).
		e.receipts = append(e.receipts, &Receipt{Cell: fmt.Sprintf("phrase %02X", deref(v.Number)),
			Notes: []string{"title mark " + quote(v.Marks) + " taken as the repeats within one chain" + uses +
				", in one song cell; no other chain of the song uses it"}})
	}
	var err error
	for _, r := range sortedKeys(steps) {
		if v, err = e.writeStep(r, steps[r]); err != nil {
			return v, err
		}
	}
	var problems []string
	for _, r := range sortedKeys(steps) {
		s := steps[r]
		if r >= len(v.Rows) {
			continue
		}
		got := v.Rows[r].Cells
		if s.Note != nil && normNote(strings.Trim(got["note"], "-")) != normNote(*s.Note) {
			problems = append(problems, fmt.Sprintf("row %X note %s != %s", r, quote(got["note"]), quote(*s.Note)))
		}
		for _, f := range []struct {
			name string
			want *string
		}{{"volume", s.Volume}, {"instrument", s.Instrument}} {
			if f.want != nil && !hexEq(got[f.name], *f.want) {
				problems = append(problems, fmt.Sprintf("row %X %s %s != %s", r, f.name, quote(got[f.name]), quote(*f.want)))
			}
		}
	}
	if problems != nil {
		return v, errorf("phrase check failed: %s", strings.Join(problems, "; "))
	}
	return v, nil
}

// sortedKeys lists a map's keys in order, so writes run top to bottom.
func sortedKeys[V any](m map[int]V) []int { return slices.Sorted(maps.Keys(m)) }

// emptyCell tells whether a chain or phrase cell holds nothing: dashes, or
// a value of 00 (an effect's value, a transpose) that does nothing.
func emptyCell(column, text string) bool {
	t := strings.TrimSpace(text)
	if strings.Trim(t, "-") == "" {
		return true
	}
	if strings.HasSuffix(column, "_value") || column == "transpose" {
		n, ok := hex(t)
		return ok && n == 0
	}
	return false
}

// OpenExisting shows the chain at (song row, track), or with chainRow
// the phrase at that row of it, and never creates anything: an empty cell
// is an error.
func (e *Editor) OpenExisting(songRow, track int, chainRow *int) (view.View, error) {
	v, err := e.OpenSongCell(songRow, track, false)
	if err != nil {
		return v, err
	}
	if !isHexCell(v.CursorText) {
		return v, errorf("song row %02X track %d is empty: nothing to open (m8_write_phrase creates)", songRow, track)
	}
	if v, err = e.GotoView("chain"); err != nil || chainRow == nil {
		return v, err
	}
	if v, err = e.MoveCursor(chainRow, "phrase"); err != nil {
		return v, err
	}
	if !isHexCell(v.CursorText) {
		return v, errorf("chain row %X is empty: no phrase to open (m8_write_phrase creates)", *chainRow)
	}
	return e.GotoView("phrase")
}

// phraseUses says where omm8 has seen phrase in chains ("; in chain 0B rows
// 0, 2", or "" when nowhere), and whether those uses explain a shared mark
// on their own: two or more, all in one chain, which is in one song cell,
// with every chain of the song known (dev-write-9). A chain omm8 has not
// read could use the phrase too.
func (e *Editor) phraseUses(phrase int) (where string, oneChain bool) {
	if e.model == nil {
		return "", false
	}
	keys := e.model.ChainRows(phrase)
	if len(keys) == 0 {
		return "", false
	}
	var parts []string
	for i, k := range keys {
		if i == 0 || keys[i-1].Number != k.Number {
			parts = append(parts, fmt.Sprintf("chain %02X row %X", k.Number, k.Row))
		} else {
			parts[len(parts)-1] += fmt.Sprintf(", %X", k.Row)
		}
	}
	where = "; in " + strings.Join(parts, "; ")
	if len(keys) < 2 || len(parts) != 1 {
		return where, false
	}
	song, known := e.model.SongChains(songRows, e.layout().Song.Tracks)
	return where, known && song[keys[0].Number] == 1
}

// chainCells names the song cells holding chain: those on the song view v
// and those the model knows, in song order.
func (e *Editor) chainCells(v view.View, chain int) []string {
	keys := map[model.Key]bool{}
	for _, r := range v.Rows {
		for t, c := range r.Tracks {
			if n, ok := hex(c); ok && n == chain {
				keys[model.SongKey(r.Row, t+1)] = true
			}
		}
	}
	if e.model != nil {
		for _, k := range e.model.SongCells(chain) {
			keys[k] = true
		}
	}
	sorted := slices.SortedFunc(maps.Keys(keys), func(a, b model.Key) int {
		if a.Row != b.Row {
			return a.Row - b.Row
		}
		return a.Track - b.Track
	})
	var names []string
	for _, k := range sorted {
		names = append(names, k.Name())
	}
	return names
}

// phraseSongCells says in which song cells omm8 has seen the chains that
// hold phrase ("chain 05 in song row 00 track 1, song row 04 track 1"), and
// how many cells that is.
func (e *Editor) phraseSongCells(phrase int) (string, int) {
	if e.model == nil || phrase < 0 {
		return "", 0
	}
	var parts []string
	n, last := 0, -1
	for _, k := range e.model.ChainRows(phrase) { // by chain, then row
		if k.Number == last {
			continue // a chain holding it on several rows
		}
		last = k.Number
		cells := e.model.SongCells(k.Number)
		if len(cells) == 0 {
			continue
		}
		var names []string
		for _, c := range cells {
			names = append(names, c.Name())
		}
		n += len(cells)
		parts = append(parts, fmt.Sprintf("chain %02X in %s", k.Number, strings.Join(names, ", ")))
	}
	return strings.Join(parts, "; "), n
}

// Clone copies the chain or phrase in the cell under the cursor into a new
// number, with the M8's clone, and puts the new number in the cell: a chain
// in the song view (deep: its phrases are cloned too), a phrase in a chain.
// It returns the new number. A press dropped (the cell unchanged) is tried
// again, twice at most.
//
// The clone opens a selection (SHIFT+OPTION) and EDIT clones from it. EDIT
// is tapped only once the selection shows: without it, SHIFT+EDIT pastes
// the M8's copy buffer. A selection left open (EDIT dropped) is closed,
// which copies the cell; a paste found afterwards is said as such.
func (e *Editor) Clone(deep bool) (view.View, int, error) {
	v := e.View()
	key, ok := cellKey(v)
	switch {
	case !ok || !(key.Kind == model.Song || key.Kind == model.Chain && key.Column == "phrase"):
		return v, 0, errorf("nothing to clone under the cursor (%s): a chain in the song view or a phrase in a chain", v.Summary())
	case deep && key.Kind != model.Song:
		return v, 0, errorf("deep clones a chain and its phrases: only in the song view")
	case !isHexCell(v.CursorText):
		return v, 0, errorf("%s is empty: nothing to clone", key.Name())
	}
	before := cursorValue(v)
	was, _ := hex(before)
	edits := 1
	if deep {
		edits = 2
	}
	if err := safety.CheckConn(e.ctx, e.conn, wire.Shift|wire.Edit, 1, &e.prof.Firmware); err != nil {
		return v, 0, &Error{err.Error()}
	}
	if e.model != nil {
		e.model.Expect(key)
	}
	cell := v.Position()
	if e.at == nil {
		e.placed(v)
	}
	w := v
	shown := 0 // clones whose selection showed, and so had EDIT tapped
	for try := 0; try < 3; try++ {
		if err := sleep(e.ctx, e.prof.Firmware.Edit.DoubleTap-time.Since(e.lastEditAny)); err != nil {
			return w, 0, err
		}
		// The chord lands wherever the cursor is: check it is still on the
		// cell, as any edit does.
		if _, err := e.conn.WaitContentQuiet(e.ctx, e.waits().EditCell.Quiet, e.waits().EditCell.Limit); err != nil {
			return w, 0, err
		}
		if w = e.View(); w.Position() != cell {
			return w, 0, leftCell(key, "cloning it", w)
		}
		e.Log = append(e.Log, fmt.Sprintf("clone (shift held: option, edit*%d)", edits))
		tapped, err := e.conn.Clone(e.ctx, edits, func() bool {
			s := e.waitFor(func(s view.View) bool { return selecting(s, v) }, e.waits().Selected)
			return selecting(s, v)
		})
		e.lastEditAny = time.Now()
		if err != nil {
			e.closeSelection(v.Kind)
			return e.View(), 0, err
		}
		if !tapped {
			e.Log = append(e.Log, "(no selection showed: EDIT not tapped)")
			if w, err = e.closeClone(v, cell, key, before); err != nil {
				return w, 0, err
			}
			continue
		}
		shown++
		w = e.waitFor(func(w view.View) bool { return w.Position() != cell || cursorValue(w) != before }, e.waits().LateCell)
		if selecting(w, v) { // EDIT dropped: the selection is still open
			if w, err = e.closeClone(v, cell, key, before); err != nil {
				return w, 0, err
			}
			continue
		}
		if w.Position() != cell {
			if err := e.pasted(v, w, key); err != nil {
				return w, 0, err
			}
			return w, 0, leftCell(key, "cloning it", w)
		}
		if cursorValue(w) != before {
			break
		}
	}
	after := cursorValue(w)
	now, ok := hex(after)
	switch {
	case shown == 0:
		return w, 0, errorf("%s was not cloned: three times the M8 showed no selection after SHIFT+OPTION "+
			"(presses dropped?), and omm8 tapped no EDIT, which would have pasted the copy buffer", key.Name())
	case !ok || now == was:
		return w, 0, errorf("%s still shows %s after three clones: the M8 has no free number left?", key.Name(), quote(after))
	}
	if e.model != nil {
		e.model.Wrote(key, after)
	}
	e.receiptFor(key, before).After = after
	return w, now, nil
}

// selecting tells whether w shows a selection opened on the cell of v: the
// same view, without a cursor (the M8 draws none on a selection's moving
// end when it holds a chain or phrase).
func selecting(w, v view.View) bool {
	return w.Kind == v.Kind && w.Position().Number == v.Position().Number && w.CursorRow == nil
}

// closeClone closes a selection a clone may have left open, and puts the
// cursor back on cell. Closing one copies the cell into the M8's copy
// buffer: the receipt says so.
func (e *Editor) closeClone(v view.View, cell view.Position, key model.Key, before string) (view.View, error) {
	pressed, err := e.closeSelection(v.Kind)
	if err != nil || !pressed {
		return e.View(), err
	}
	// Outside the song view OPTION is pressed only on a selection; in it,
	// closing one moves the cursor below it.
	w := e.View()
	if v.Kind != "song" || w.Position() != cell {
		e.receiptFor(key, before).note("a clone's selection stayed open (a press dropped): OPTION closed it, " +
			"which copied this cell into the M8's copy buffer")
	}
	if w.Position() == cell {
		return w, nil
	}
	row := cell.Row
	return e.MoveCursor(&row, cell.Column)
}

// closeSelection presses OPTION to close a selection omm8 opened that may
// still be open (a press dropped, the call cancelled): OPTION copies it
// into the M8's copy buffer and leaves selection mode. In the song view
// OPTION does nothing outside a selection; in other views (kind) it is
// pressed only when no cursor shows. It runs even when the call was
// cancelled, for a moment at most, and tells whether it pressed.
func (e *Editor) closeSelection(kind string) (bool, error) {
	ctx := e.ctx
	defer func() { e.ctx = ctx }()
	var cancel context.CancelFunc
	e.ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), e.waits().Closed+e.waits().Copied)
	defer cancel()
	if w := e.View(); w.Kind != kind || kind != "song" && w.CursorRow != nil {
		return false, nil
	}
	if _, err := e.Press("option"); err != nil {
		return true, err
	}
	e.waitFor(func(w view.View) bool { return w.CursorRow != nil }, e.waits().Copied)
	return true, nil
}

// pasted is the *Error of a clone that pasted instead: SHIFT+EDIT without
// the OPTION tap pastes the M8's copy buffer. v is the view before, w
// after: the same view, the cursor gone down from the cell, and cells on
// screen changed. Each changed cell gets a receipt. It is nil when w
// doesn't look so.
func (e *Editor) pasted(v, w view.View, key model.Key) error {
	if w.Kind != v.Kind || w.Position().Number != v.Position().Number || w.CursorRow == nil || *w.CursorRow <= *v.CursorRow {
		return nil
	}
	now := map[model.Key]string{}
	for _, c := range screenCells(w, e.columns(w.Kind)) {
		now[c.key] = c.text
	}
	var changed []string
	for _, c := range screenCells(v, e.columns(v.Kind)) {
		if a, ok := now[c.key]; ok && a != c.text {
			e.receiptFor(c.key, c.text).After = a
			changed = append(changed, c.key.Name())
		}
	}
	if len(changed) == 0 {
		return nil
	}
	more := ""
	if len(changed) > 4 {
		more = fmt.Sprintf(" and %d more", len(changed)-4)
	}
	return errorf("%s was not cloned: the M8 missed the clone's OPTION, and SHIFT+EDIT pasted its copy buffer at the "+
		"cursor instead (it went from row %02X to %02X; changed on screen: %s%s). In the song view a paste inserts: "+
		"the rows below moved down too, and m8_set_song can put them back",
		key.Name(), *v.CursorRow, *w.CursorRow, strings.Join(changed[:min(len(changed), 4)], ", "), more)
}

// screenCell is a grid cell on screen.
type screenCell struct {
	key  model.Key
	text string
}

// screenCells lists the cells of a song or chain view on screen, row by
// row, in the order of cols.
func screenCells(v view.View, cols []string) []screenCell {
	var out []screenCell
	for _, r := range v.Rows {
		for i, c := range cols {
			switch {
			case v.Kind == "song" && i < len(r.Tracks):
				out = append(out, screenCell{model.SongKey(r.Row, i+1), strings.TrimSpace(r.Tracks[i])})
			case v.Kind != "song" && v.Number != nil:
				out = append(out, screenCell{model.GridKey(v.Kind, *v.Number, r.Row, c), strings.TrimSpace(r.Cells[c])})
			}
		}
	}
	return out
}

// DeepenClone makes chain clone's phrases its own, clone being a deep
// clone of the chain orig, read before the clone (once cloned, it may be in
// no song cell to open it from). A deep clone whose second EDIT the M8
// dropped is shallow: clone then shares orig's phrases, and a write to
// them would change orig too. Each phrase clone shares is cloned once,
// and the copy put on every row that held it, as the M8's deep clone
// does. It returns the phrases it cloned, by the number they had.
func (e *Editor) DeepenClone(orig Grid, clone int) (map[string]string, error) {
	c, err := e.ReadGrid("chain", clone)
	if err != nil {
		return nil, err
	}
	origs := map[string]bool{}
	for _, cells := range orig.Rows {
		if p := cells["phrase"]; p != "" {
			origs[p] = true
		}
	}
	copies := map[string]string{}
	later := map[int]ChainRow{} // rows of a phrase already cloned
	for r := range e.layout().GridRows {
		p := c.Rows[fmt.Sprintf("%X", r)]["phrase"]
		if !origs[p] {
			continue
		}
		if n, ok := copies[p]; ok {
			later[r] = ChainRow{Phrase: &n}
			continue
		}
		row := r
		if _, err := e.MoveCursor(&row, "phrase"); err != nil {
			return copies, err
		}
		_, n, err := e.Clone(false)
		if err != nil {
			return copies, err
		}
		copies[p] = fmt.Sprintf("%02X", n)
	}
	if len(later) > 0 {
		if _, err := e.SetChain(clone, later, false, false); err != nil {
			return copies, err
		}
	}
	return copies, nil
}

// EmptyChain empties a chain and the phrases in it, which must be used
// nowhere else. For a chain omm8 built itself.
func (e *Editor) EmptyChain(chain int) error { return e.emptyChain(chain) }
