package editor

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"omm8/internal/model"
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
// a new chain or phrase, then checks in its view that it is new (empty and
// unshared). A missed double tap (a press dropped during playback) inserts
// the last number used instead: then the cell is cleared again and the
// double tap tried once more, before an error is returned.
func (e *Editor) createHere(what, child string) (view.View, error) {
	for try := 1; ; try++ {
		v, err := e.createTap(what, child)
		if m, ok := err.(*missedTap); ok && m.cleared && try < 2 {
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

func (m *missedTap) Unwrap() error { return m.error }

// createTap double-taps EDIT and checks what it created.
func (e *Editor) createTap(what, child string) (view.View, error) {
	v, err := e.editPress("edit*2", "creating a "+what, nowFilled)
	if err != nil {
		return v, err
	}
	cell := v.Position()
	if !isHexCell(v.CursorText) {
		return v, errorf("could not create a %s (%s)", what, v.Summary())
	}
	number := *v.CursorText
	inner, err := e.GotoView(child)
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
	if _, err := e.Press("shift+left"); err != nil { // back to the cell, to undo the insert
		return inner, err
	}
	back := e.placed(e.View())
	for range 2 { // presses are sometimes dropped during playback
		if back.CursorText == nil || *back.CursorText != number {
			break
		}
		if back, err = e.editPress("edit+option", "removing it again", nowEmpty); err != nil {
			if !IsInterference(err) {
				return back, err
			}
			back = e.placed(e.View())
		}
	}
	cleared := back.Position() == cell && back.CursorText != nil && !isHexCell(back.CursorText)
	return back, &missedTap{errorf("%s %s inserted by EDIT is not new (%s; a missed double tap inserts the last "+
		"number used); removed it again", what, number, e.notNew(inner)), cleared}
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
		if _, err := e.createHere("chain", "chain"); err != nil {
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
		return e.createHere("phrase", "phrase")
	}
	return e.GotoView("phrase")
}

// WritePhraseAt writes steps into the phrase at (song row, track, chain
// row), creating what is missing. While the song plays, a new chain is
// not built in its song cell: there it would be empty for a while, and an
// empty or short chain makes its track run ahead of the others. It is
// built in a song cell no track reaches, then put in its song cell once
// its phrase is written.
func (e *Editor) WritePhraseAt(songRow, track, chainRow int, steps map[int]Step, allowShared bool) (view.View, error) {
	if err := CheckSteps(steps); err != nil {
		return e.View(), err
	}
	if err := e.checkVolumes(stepVolumes(steps)); err != nil {
		return e.View(), err
	}
	if songRow < 0 || songRow >= songRows || track < 1 || track > 8 || chainRow < 0 || chainRow > 15 {
		return e.View(), errorf("no song row %02X, track %d, chain row %X (rows 00-FF, tracks 1-8, chain rows 0-F)",
			songRow, track, chainRow)
	}
	v, err := e.OpenSongCell(songRow, track, false)
	if err != nil {
		return v, err
	}
	scratch := -1
	if !isHexCell(v.CursorText) && e.songPlaying(v) {
		if scratch, err = e.FreeSongRow(track, songRow); err != nil {
			return e.View(), err
		}
	}
	if scratch < 0 { // the chain exists, nothing plays, or no free place: in place
		if _, err := e.OpenPhrase(songRow, track, chainRow); err != nil {
			return e.View(), err
		}
		return e.WritePhrase(steps, allowShared)
	}
	if _, err := e.OpenPhrase(scratch, track, chainRow); err != nil {
		return e.View(), e.scratchErr(err, scratch, track, songRow)
	}
	if v, err = e.WritePhrase(steps, allowShared); err != nil {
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

// songPlaying tells whether the song plays, from the view and what omm8
// last saw.
func (e *Editor) songPlaying(v view.View) bool {
	if len(v.PlayingTracks) > 0 || v.PlayRow != nil || len(e.sounding(v)) > 0 {
		return true
	}
	if e.model != nil {
		ui := e.model.UI()
		return len(ui.Playing) > 0 || ui.PlayRow != nil || len(ui.Sounding()) > 0
	}
	return false
}

// sounding is the track display's notes without those the model knows
// were left shown by a keyjazz omm8 played (model.HoldNotes).
func (e *Editor) sounding(v view.View) map[int]string {
	if e.model == nil {
		return v.NowPlaying
	}
	ui := model.UI{NowPlaying: v.NowPlaying, Held: e.model.UI().Held}
	return ui.Sounding()
}

// plays is songPlays without the held keyjazz notes.
func (e *Editor) plays(v view.View) bool { return playing(v) || len(e.sounding(v)) > 0 }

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

// SetInstrument shows instrument number and sets its type, its
// parameters, and the parameters of its modulators (mods, by their names
// on the modulators' view: "MOD1", "MOD1 DEST"...).
func (e *Editor) SetInstrument(number int, typ string, params, mods map[string]string) (view.View, error) {
	// Refuse a text or multi-cell parameter before pressing anything, so
	// nothing is half done.
	for l, value := range params {
		if slices.Contains(e.layout().TextParams, l) {
			return e.View(), errorf("%s is text, which omm8 can't type yet: use m8_press (EDIT held shows the character picker)", l)
		}
		if view.MultiCell(value) {
			return e.View(), multiCellErr(l, value)
		}
	}
	for l, value := range mods {
		if view.MultiCell(value) {
			return e.View(), multiCellErr(l, value)
		}
	}
	v, err := e.GotoNumbered("instrument", number)
	if err != nil {
		return v, err
	}
	// The modulators' names are checked on their view before anything
	// changes, so a typo changes nothing. An instrument of type NONE has
	// no modulators until it has a type: then setMods checks them.
	none := strings.TrimSpace(v.Params["TYPE"]) == "NONE"
	if len(mods) > 0 && none && typ == "" {
		return v, errorf("instrument %02X has no type (NONE), so no modulators: give it a type too", number)
	}
	if len(mods) > 0 && !none {
		m, err := e.openMods()
		if err != nil {
			return m, err
		}
		if err := checkMods(m, mods); err != nil {
			e.closeMods()
			return m, err
		}
		if v, err = e.closeMods(); err != nil {
			return v, err
		}
	}
	if typ != "" {
		if v, err = e.SetParam("TYPE", typ); err != nil {
			return v, err
		}
		// From NONE, the instrument's settings are omm8's work: a later
		// TYPE change may lose them (LOSE CHANGES TO INSTRUMENT?).
		if none && e.model != nil && strings.TrimSpace(e.params()["TYPE"].Value) != "NONE" {
			e.model.SetUp(number)
		}
	}
	labels := paramOrder(params)
	// Before the first value changes: a label whose value is several cells
	// on screen (an FM synth's RATIO, LEV/FB) is refused.
	shown := e.params()
	for _, l := range labels {
		if p, ok := shown[l]; ok && view.MultiCell(p.Value) {
			return v, multiCellErr(l, p.Value)
		}
	}
	for i, l := range labels {
		if v, err = e.SetParam(l, params[l]); err != nil {
			return e.putBack(labels[:i], shown, typ, err)
		}
	}
	if len(mods) > 0 {
		return e.setMods(mods)
	}
	return v, nil
}

// paramOrder is the order SetInstrument sets params in: the named values
// first, which may turn out not to be in their list, so that a bad name
// fails before the hex values have changed; each kind sorted, as maps
// have no order.
func paramOrder(params map[string]string) []string {
	labels := slices.Sorted(maps.Keys(params))
	slices.SortStableFunc(labels, func(a, b string) int {
		ha := hex2.MatchString(strings.ToUpper(strings.TrimSpace(params[a])))
		hb := hex2.MatchString(strings.ToUpper(strings.TrimSpace(params[b])))
		switch {
		case ha == hb:
			return 0
		case hb:
			return -1
		}
		return 1
	})
	return labels
}

// putBack sets the parameters labels, already set by a call that then
// failed with err, back to their values in was, so that a failed call
// leaves them as they were. Only after an edit that could not be done:
// when the user is using the M8, omm8 presses nothing more. A TYPE the
// call changed stays: changing it back would lose what the M8 carried
// over to the new type.
func (e *Editor) putBack(labels []string, was map[string]view.Param, typ string, err error) (view.View, error) {
	var ee *Error
	if !errors.As(err, &ee) {
		return e.View(), err
	}
	var back, stuck []string
	for _, l := range labels {
		before := strings.TrimSpace(was[l].Value)
		if _, berr := e.SetParam(l, before); berr != nil {
			stuck = append(stuck, l)
			continue
		}
		back = append(back, l+" "+before)
	}
	more := ""
	if len(back) > 0 {
		more += "; put back what this call had set: " + strings.Join(back, ", ")
	}
	if len(stuck) > 0 {
		more += "; could not put back " + strings.Join(stuck, ", ") + ", which keep the values asked for"
	}
	if typ != "" {
		more += "; TYPE stays " + strings.TrimSpace(e.params()["TYPE"].Value)
	}
	return e.View(), annotate(err, more)
}

// OpenTable shows the table of instrument number.
func (e *Editor) OpenTable(instrument int) (view.View, error) {
	if _, err := e.GotoNumbered("instrument", instrument); err != nil {
		return view.View{}, err
	}
	return e.GotoView("table")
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

// WriteTable writes rows into the table on screen.
func (e *Editor) WriteTable(rows map[int]TableRow) (view.View, error) {
	v := e.View()
	if v.Kind != "table" {
		return v, errorf("not in a table (%s)", v.Summary())
	}
	var err error
	for _, r := range sortedKeys(rows) {
		t := rows[r]
		defer e.rowReceipts(v, r, len(e.receipts))
		if _, err = e.setHexAt(r, "transpose", t.Transpose); err != nil {
			return e.View(), err
		}
		if _, err = e.setHexAt(r, "volume", t.Volume); err != nil {
			return e.View(), err
		}
		if _, err = e.writeFX(r, t.FX); err != nil {
			return e.View(), err
		}
	}
	return e.View(), nil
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
	if v.Shared && !allowShared {
		uses, oneChain := e.phraseUses(deref(v.Number))
		if !oneChain {
			return v, errorf("phrase %02X is used elsewhere (title mark %s%s): editing it changes every use; clone it or allow_shared",
				deref(v.Number), quote(v.Marks), uses)
		}
		// The mark says only "used more than once": a phrase repeated in
		// one chain (a blues chain) is not shared with anything else that
		// omm8 has seen (bug 48).
		e.receipts = append(e.receipts, &Receipt{Cell: fmt.Sprintf("phrase %02X", deref(v.Number)),
			Notes: []string{"title mark " + quote(v.Marks) + " taken as the repeats within one chain" + uses +
				"; omm8 has not read every chain, so check with m8_read if another chain may use it"}})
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
func sortedKeys[V any](m map[int]V) []int {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// -- playback -------------------------------------------------------------------

// playing tells whether the song view shows a play marker. The markers are
// on the playing rows, which can be scrolled off screen: then only the
// track display shows that the song plays (songPlays).
func playing(v view.View) bool { return len(v.PlayingTracks) > 0 }

// songPlays tells whether the song plays, read in the song view: from its
// play markers, or from the track display on its right, which shows the
// notes of the playing tracks wherever the cursor is. A note shown there
// can also be a preview (keyjazz, a MIDI note): Play and Stop check what
// PLAY did.
func songPlays(v view.View) bool { return playing(v) || len(v.NowPlaying) > 0 }

// Play plays the song from songRow (restarting if it is playing).
func (e *Editor) Play(songRow int) (view.View, error) {
	if _, err := e.GotoView("song"); err != nil {
		return view.View{}, err
	}
	v, err := e.MoveCursor(&songRow, "")
	if err != nil {
		return v, err
	}
	if e.plays(v) {
		// PLAY toggles: pressed again before the stop shows, it would start
		// the song again, so each press waits well past the 0.1 s a stop
		// takes to show (as Stop does); one that still shows playback then
		// was dropped, as presses are during playback.
		marked := playing(v)
		for range 3 {
			if v, err = e.pressUntil("play", func(w view.View) bool { return !e.plays(w) || !marked && playing(w) },
				1500*time.Millisecond); err != nil {
				return v, err
			}
			if !marked && playing(v) {
				// Only notes showed, and PLAY started the song from the cursor:
				// they were a preview.
				return v, nil
			}
			if !e.plays(v) {
				break
			}
		}
		if e.plays(v) {
			return v, errorf("pressed PLAY three times to restart from row %02X but the song still plays", songRow)
		}
	}
	// The song plays from the cursor row, which is on screen: its markers show.
	if v, err = e.pressUntil("play", playing, 800*time.Millisecond); err != nil {
		return v, err
	}
	if !playing(v) {
		return v, errorf("pressed PLAY but nothing plays (empty song row?)")
	}
	return v, nil
}

// Stop stops the song. PLAY toggles playback, and only an empty track
// display shows the song stopped wherever the song view is scrolled: the
// play markers can be off screen, and a note shown there can be a preview
// (keyjazz, a MIDI note) on a stopped song, which PLAY then starts. So
// Stop presses PLAY until the track display is empty: twice for a
// preview, and once more for a press dropped on the way. A keyjazz note
// omm8 played is known not to sound: it presses nothing for that.
func (e *Editor) Stop() (view.View, error) {
	v, err := e.GotoView("song")
	if err != nil || !e.plays(v) {
		return v, err
	}
	for range 3 {
		// A stop clears the display at once on the M8 (0.1 s), but PLAY
		// toggles: a press made before a slow screen showed the stop would
		// start the song again. Wait well past it.
		if v, err = e.pressUntil("play", func(w view.View) bool { return !e.plays(w) }, 1500*time.Millisecond); err != nil {
			return v, err
		}
		if !e.plays(v) {
			return v, nil
		}
	}
	return v, errorf("pressed PLAY three times but the song is still playing")
}

// -- project ---------------------------------------------------------------------

// promptOpen tells whether a prompt is on screen.
func (e *Editor) promptOpen() bool {
	return view.PromptText(e.lines(), e.layout().Prompt) != nil
}

// NewProject is PROJECT > NEW, confirmed: the current song is lost unless
// saved. Only when the user asked for it.
func (e *Editor) NewProject() (view.View, error) {
	if v, err := e.gotoProjectItem("PROJECT", "NEW"); err != nil {
		return v, err
	}
	if err := e.pressUnchecked(wire.Edit); err != nil {
		return view.View{}, err
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && !e.promptOpen() {
		if err := sleep(e.ctx, 20*time.Millisecond); err != nil {
			return view.View{}, err
		}
	}
	v := e.View()
	if v.CursorText == nil || strings.TrimSpace(*v.CursorText) != e.layout().Prompt.OK {
		return v, errorf("expected the NEW prompt with OK selected (%s)", v.Summary())
	}
	if err := e.pressUnchecked(wire.Edit); err != nil {
		return v, err
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && e.promptOpen() {
		if err := sleep(e.ctx, 50*time.Millisecond); err != nil {
			return v, err
		}
	}
	return e.GotoView("song")
}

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
// on their own: two or more, all in one chain.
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
	return "; in " + strings.Join(parts, "; "), len(keys) >= 2 && len(parts) == 1
}
