package editor

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"omm8/internal/model"
	"omm8/internal/view"
)

// Chains and phrases have no number-based navigation on the M8: they are
// reached through the song cell or chain row that holds them. omm8 first
// tries where the model saw them. When the M8 shows another number there,
// the model was out of date (the user changed the song meanwhile): that
// visit has corrected the model, and omm8 looks again on the screen.

// shows tells whether v is the chain or phrase view of number.
func shows(v view.View, kind string, number int) bool {
	return v.Kind == kind && v.Number != nil && *v.Number == number
}

// isEditError tells whether err is an edit that could not be done (an
// *Error), not a failure of the M8 or the user taking over.
func isEditError(err error) bool {
	var e *Error
	return errors.As(err, &e)
}

// songRows is the length of an M8 song, on every model.
const songRows = 256

// nearFirst orders chains to look for phrase in: nearest its number
// first. A chain is often made with its phrases, so their numbers are
// close (a new project's chain FE holds phrase FE): reading the chains
// on screen in plain order took 30 s to reach FE.
func nearFirst(chains []int, phrase int) {
	slices.SortFunc(chains, func(a, b int) int {
		if d := abs(a-phrase) - abs(b-phrase); d != 0 {
			return d
		}
		return a - b
	})
}

// OpenChainNumber shows chain number, from any screen, looking for it in
// the whole song when it isn't where omm8 saw it or on screen.
func (e *Editor) OpenChainNumber(chain int) (view.View, error) { return e.openChain(chain, true) }

// openChain shows chain number: where the model saw it, then on the song
// rows on screen, then (whole) in the rest of the song.
func (e *Editor) openChain(chain int, whole bool) (view.View, error) {
	v, err := e.Home()
	if err != nil {
		return v, err
	}
	if shows(v, "chain", chain) {
		return v, nil
	}
	// Where the model saw the chain. An edit error (the cell is now empty,
	// so there is no chain to enter) means the model was out of date too.
	if e.model != nil {
		if row, track, ok := e.model.FindSongCell(chain); ok {
			v, err = e.openSongCell(row, track)
			if err == nil && shows(v, "chain", chain) {
				return v, nil
			}
			if err != nil && !isEditError(err) {
				return v, err
			}
		}
	}
	// On the song rows on screen, recorded in the model (which then knows
	// every song cell there, as a refusal to edit a shared chain says).
	if _, err = e.GotoView("song"); err != nil {
		return e.View(), err
	}
	if v, err = e.Observe(); err != nil {
		return v, err
	}
	row, track, ok := songCellOnScreen(v, chain)
	if !ok && whole { // in the rest of the song: omm8 may not have seen it yet (a new session)
		err := e.eachSongPage(func(page map[int]map[int]string) bool {
			row, track, ok = songCellIn(page, chain)
			return ok
		})
		if err != nil {
			return e.View(), err
		}
	}
	if !ok {
		return e.View(), errorf("chain %02X is in no song cell: put it in the song with m8_set_song", chain)
	}
	if v, err = e.openSongCell(row, track); err != nil {
		return v, err
	}
	if !shows(v, "chain", chain) {
		return v, errorf("song row %02X track %d holds chain %s, not %02X", row, track, numText(v.Number), chain)
	}
	return v, nil
}

// songCellOnScreen finds the first song cell of the song view v holding
// chain.
func songCellOnScreen(v view.View, chain int) (row, track int, ok bool) {
	for _, r := range v.Rows {
		for t, c := range r.Tracks {
			if n, isHex := hex(c); isHex && n == chain {
				return r.Row, t + 1, true
			}
		}
	}
	return 0, 0, false
}

// eachSongPage reads the song a screen of rows at a time, from row 00,
// until found says to stop.
func (e *Editor) eachSongPage(found func(page map[int]map[int]string) bool) error {
	n := e.layout().GridRows
	for first := 0; first < songRows; first += n {
		page, err := e.ReadSong(first, n)
		if err != nil {
			return err
		}
		if found(page) {
			return nil
		}
	}
	return nil
}

// songCellIn finds the first song cell holding chain in rows read by
// ReadSong.
func songCellIn(song map[int]map[int]string, chain int) (row, track int, ok bool) {
	for _, r := range sortedKeys(song) {
		for _, t := range sortedKeys(song[r]) {
			if n, isHex := hex(song[r][t]); isHex && n == chain {
				return r, t, true
			}
		}
	}
	return 0, 0, false
}

// openSongCell opens the chain in a song cell.
func (e *Editor) openSongCell(row, track int) (view.View, error) {
	if v, err := e.GotoView("song"); err != nil {
		return v, err
	}
	if v, err := e.MoveCursor(&row, fmt.Sprintf("track%d", track)); err != nil {
		return v, err
	}
	return e.GotoView("chain")
}

// numText shows an optional number for messages.
func numText(n *int) string {
	if n == nil {
		return "None"
	}
	return fmt.Sprintf("%02X", *n)
}

// OpenPhraseNumber shows phrase number, from any screen, looking for it
// in the chains of the whole song when it isn't where omm8 saw it or on
// screen.
func (e *Editor) OpenPhraseNumber(phrase int) (view.View, error) { return e.openPhrase(phrase, true) }

// openPhrase shows phrase number: where the model saw it, then in the
// chains of the song rows on screen, then (whole) in those of the rest of
// the song.
func (e *Editor) openPhrase(phrase int, whole bool) (view.View, error) {
	start, err := e.Home()
	if err != nil {
		return start, err
	}
	if shows(start, "phrase", phrase) {
		return start, nil
	}
	// Where the model saw the phrase. An edit error (the chain is no longer
	// in the song) means the model was out of date: look on the screen.
	if e.model != nil {
		if chain, row, ok := e.model.FindChainRow(phrase); ok {
			v, err := e.openChainRow(chain, row, whole)
			if err == nil && shows(v, "phrase", phrase) {
				return v, nil
			}
			if err != nil && !isEditError(err) {
				return v, err
			}
		}
	}
	// In the chain on screen when the write started, then in the chains of
	// the song rows on screen.
	chain, row, ok := 0, 0, false
	if start.Kind == "chain" && start.Number != nil {
		row, ok = chainRowOnScreen(start, phrase)
		chain = *start.Number
	}
	if !ok {
		if chain, row, ok, err = e.discoverPhrase(phrase, whole); err != nil {
			return start, err
		}
	}
	if !ok {
		return start, errorf("phrase %02X is in none of the chains of the song: put it in a chain with m8_set_chain", phrase)
	}
	v, err := e.openChainRow(chain, row, whole)
	if err != nil {
		return v, err
	}
	if !shows(v, "phrase", phrase) {
		return v, errorf("chain %02X row %X holds phrase %s, not %02X", chain, row, numText(v.Number), phrase)
	}
	return v, nil
}

// chainRowOnScreen finds the first row of the chain view v holding phrase.
func chainRowOnScreen(v view.View, phrase int) (row int, ok bool) {
	for _, r := range v.Rows {
		if n, isHex := hex(r.Cells["phrase"]); isHex && n == phrase {
			return r.Row, true
		}
	}
	return 0, false
}

// openChainRow opens the phrase in a chain row (whole: see openChain).
func (e *Editor) openChainRow(chain, row int, whole bool) (view.View, error) {
	if v, err := e.openChain(chain, whole); err != nil {
		return v, err
	}
	if v, err := e.MoveCursor(&row, "phrase"); err != nil {
		return v, err
	}
	return e.GotoView("phrase")
}

// discoverPhrase looks for phrase in the chains of the song rows on
// screen, then (whole) in those of the rest of the song (omm8 may not have
// seen them yet, in a new session), reading each chain (they then are
// known to the model).
func (e *Editor) discoverPhrase(phrase int, whole bool) (chain, row int, ok bool, err error) {
	v, err := e.GotoView("song")
	if err != nil {
		return 0, 0, false, err
	}
	var chains []int
	for _, r := range v.Rows {
		for _, c := range r.Tracks {
			if n, isHex := hex(c); isHex && !slices.Contains(chains, n) {
				chains = append(chains, n)
			}
		}
	}
	nearFirst(chains, phrase)
	if chain, row, ok, err = e.searchChains(chains, phrase); ok || err != nil || !whole {
		return chain, row, ok, err
	}
	var serr error
	err = e.eachSongPage(func(page map[int]map[int]string) bool {
		var more []int
		for _, r := range sortedKeys(page) {
			for _, c := range page[r] {
				if n, isHex := hex(c); isHex && !slices.Contains(chains, n) && !slices.Contains(more, n) {
					more = append(more, n)
				}
			}
		}
		nearFirst(more, phrase)
		chains = append(chains, more...)
		chain, row, ok, serr = e.searchChains(more, phrase)
		return ok || serr != nil
	})
	if err == nil {
		err = serr
	}
	return chain, row, ok, err
}

// searchChains reads chains, in order, until one holds phrase.
func (e *Editor) searchChains(chains []int, phrase int) (chain, row int, ok bool, err error) {
	holds := func(rows map[int]map[string]string) (int, bool) {
		for _, r := range sortedKeys(rows) {
			if n, isHex := hex(rows[r]["phrase"]); isHex && n == phrase {
				return r, true
			}
		}
		return 0, false
	}
	for _, c := range chains {
		if e.model != nil {
			if known, ok := e.model.Grid("chain", c); ok && !known.Stale {
				if r, ok := holds(known.Rows); ok {
					return c, r, true, nil
				}
				continue // known not to hold it
			}
		}
		if _, err := e.OpenChainNumber(c); err != nil { // not known: look
			return 0, 0, false, err
		}
		w, err := e.Observe()
		if err != nil {
			return 0, 0, false, err
		}
		if r, ok := chainRowOnScreen(w, phrase); ok {
			return c, r, true, nil
		}
	}
	return 0, 0, false, nil
}

// -- whole-state writes ----------------------------------------------------------

// SongCell is a song row and a track 1-8.
type SongCell struct{ Row, Track int }

// SetSong sets song cells to chain numbers; nil empties a cell.
func (e *Editor) SetSong(cells map[SongCell]*int) (view.View, error) {
	v, err := e.Home()
	if err != nil {
		return v, err
	}
	keys := make([]SongCell, 0, len(cells))
	for k := range cells {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b SongCell) int {
		if a.Row != b.Row {
			return a.Row - b.Row
		}
		return a.Track - b.Track
	})
	for _, k := range keys {
		chain := cells[k]
		want := ""
		if chain != nil {
			want = fmt.Sprintf("%02X", *chain)
		}
		if e.model != nil {
			if have, ok := e.model.Fresh(model.SongKey(k.Row, k.Track)); ok && have == want {
				continue // already so, seen since the last stale mark
			}
		}
		if _, err = e.GotoView("song"); err != nil {
			return v, err
		}
		row := k.Row
		if _, err = e.MoveCursor(&row, fmt.Sprintf("track%d", k.Track)); err != nil {
			return e.View(), err
		}
		if v, err = e.setHex(chain, 0); err != nil {
			return v, err
		}
	}
	return v, nil
}

// usedAt says where omm8 saw chain in the song, for a refusal: "; in song
// row 10 track 1, song row 11 track 2".
func (e *Editor) usedAt(chain int) string {
	if e.model == nil {
		return ""
	}
	var names []string
	for _, k := range e.model.SongCells(chain) {
		names = append(names, k.Name())
	}
	if len(names) == 0 {
		return ""
	}
	return "; in " + strings.Join(names, ", ")
}

// SetChain sets chain rows. exact: rows not given are emptied, fields not
// given cleared. A chain used in several song cells is refused unless
// allowShared.
func (e *Editor) SetChain(chain int, rows map[int]ChainRow, exact, allowShared bool) (view.View, error) {
	if err := CheckChainRows(rows); err != nil {
		return e.View(), err
	}
	v, err := e.OpenChainNumber(chain)
	if err != nil {
		return v, err
	}
	if v.Shared && !allowShared {
		return v, errorf("chain %02X is used elsewhere in the song (title mark %s%s): editing it changes every use; "+
			"allow_shared=true does that, or use another chain, or empty the song cells it shouldn't be in (m8_set_song)", chain, quote(v.Marks), e.usedAt(chain))
	}
	for r := range gridLen {
		want, given := rows[r]
		if !given && !exact {
			continue
		}
		if r >= len(v.Rows) {
			break
		}
		have := v.Rows[r].Cells
		for _, f := range []struct {
			col   string
			value *string
			def   *int
		}{{"phrase", want.Phrase, nil}, {"transpose", want.Transpose, ptr(0)}} {
			if f.value == nil && !exact {
				continue
			}
			target := f.def
			if f.value != nil && *f.value != "" {
				if target, err = hexArg(*f.value); err != nil {
					return v, err
				}
			}
			h, isHex := hex(have[f.col])
			if (target == nil && !isHex) || (target != nil && isHex && h == *target) {
				continue
			}
			if _, err = e.MoveCursor(&r, f.col); err != nil {
				return e.View(), err
			}
			if _, err = e.setHex(target, 0); err != nil {
				return e.View(), err
			}
		}
	}
	return e.View(), nil
}

// SetPhrase sets phrase steps; only cells that differ are touched. exact:
// steps not given are emptied and fields not given cleared.
func (e *Editor) SetPhrase(phrase int, steps map[int]Step, exact, allowShared bool) (view.View, error) {
	if err := CheckSteps(steps); err != nil {
		return e.View(), err
	}
	if err := e.checkVolumes(stepVolumes(steps)); err != nil {
		return e.View(), err
	}
	v, err := e.OpenPhraseNumber(phrase)
	if err != nil {
		return v, err
	}
	diff := map[int]Step{}
	for r := range min(gridLen, len(v.Rows)) {
		want, given := steps[r]
		if !given && !exact {
			continue
		}
		if d := stepDiff(v.Rows[r].Cells, want, exact); d != nil {
			diff[r] = *d
		}
	}
	if len(diff) == 0 {
		return v, nil
	}
	return e.WritePhrase(diff, allowShared)
}

// SetTable sets rows of table number (OpenTable).
func (e *Editor) SetTable(number int, rows map[int]TableRow, exact bool) (view.View, error) {
	if err := CheckTableRows(rows); err != nil {
		return e.View(), err
	}
	if err := e.checkVolumes(tableVolumes(rows)); err != nil {
		return e.View(), err
	}
	v, err := e.OpenTable(number)
	if err != nil {
		return v, err
	}
	diff := map[int]TableRow{}
	for r := range min(gridLen, len(v.Rows)) {
		want, given := rows[r]
		if !given && !exact {
			continue
		}
		if d := tableDiff(v.Rows[r].Cells, want, exact); d != nil {
			diff[r] = *d
		}
	}
	if len(diff) == 0 {
		return v, nil
	}
	return e.WriteTable(diff)
}

// -- reads -----------------------------------------------------------------------

// Observe records the settled screen in the model, and returns it.
func (e *Editor) Observe() (view.View, error) {
	if _, err := e.conn.WaitContentQuiet(e.ctx, e.waits().Record.Quiet, e.waits().Record.Limit); err != nil {
		return view.View{}, err
	}
	if e.obs != nil {
		if v, ok := e.obs.ObserveNow(); ok {
			return v, nil
		}
	}
	v := e.View()
	if e.model != nil {
		// The wait above has a limit: the M8 may still be drawing.
		if time.Since(e.conn.State().LastContent) < e.waits().Record.Quiet {
			e.model.ObserveDrawing(v, time.Now(), true)
		} else {
			e.model.Observe(v, time.Now(), true)
		}
	}
	return v, nil
}

// ReadSong reads song rows first..first+count-1: row -> track -> chain,
// non-empty rows only.
func (e *Editor) ReadSong(first, count int) (map[int]map[int]string, error) {
	out := map[int]map[int]string{}
	end := min(first+count, songRows)
	for row, pass := first, 0; row < end; pass++ {
		if _, err := e.GotoView("song"); err != nil {
			return out, err
		}
		r := row
		if pass > 0 {
			// The last row of the next page: the screen then scrolls a whole
			// page. Aimed at row, the cursor would scroll it one row a pass
			// when the first page did not start on a multiple of the page.
			// Not on the first pass: a jump of 16 rows could then page past
			// rows not yet read.
			r = min(row+e.layout().GridRows-1, songRows-1)
		}
		if _, err := e.MoveCursor(&r, ""); err != nil {
			return out, err
		}
		// A row left out (its label half drawn) or a cell half drawn would
		// read as empty, and an insert trusts these reads not to push a
		// chain out of the song: read the page again until it is whole.
		var v view.View
		var err error
		for try := 0; ; try++ {
			if v, err = e.Observe(); err != nil {
				return out, err
			}
			missing := songPageMissing(v, max(row, first), min(end, v.FirstRow+e.layout().GridRows))
			if missing < 0 {
				break
			}
			if try == 2 {
				return out, errorf("song row %02X could not be read whole (%s)", missing, v.Summary())
			}
		}
		for _, sr := range v.Rows {
			if sr.Row < first || sr.Row >= first+count {
				continue
			}
			tracks := map[int]string{}
			for t, c := range sr.Tracks {
				if _, ok := hex(c); ok {
					tracks[t+1] = c
				}
			}
			if len(tracks) > 0 {
				out[sr.Row] = tracks
			} else {
				delete(out, sr.Row)
			}
		}
		next := v.FirstRow + e.layout().GridRows
		if next <= row {
			return out, errorf("song rows did not scroll past %02X (%s)", row, v.Summary())
		}
		row = next
	}
	return out, nil
}

// Grid is a chain, phrase or table as agents read it.
type Grid struct {
	// Number is the chain or phrase read, when it was reached by its
	// place in the song.
	Number string                       `json:"number,omitempty"`
	Shared bool                         `json:"shared"`
	Rows   map[string]map[string]string `json:"rows"`
}

// ReadGrid reads a chain, phrase or table.
func (e *Editor) ReadGrid(kind string, number int) (Grid, error) {
	var err error
	switch kind {
	case "chain":
		_, err = e.OpenChainNumber(number)
	case "phrase":
		_, err = e.OpenPhraseNumber(number)
	case "table":
		_, err = e.OpenTable(number)
	case "groove":
		_, err = e.OpenGroove(number)
	default:
		err = errorf("no grid kind %s", quote(kind))
	}
	if err != nil {
		return Grid{}, err
	}
	v, err := e.Observe()
	if err != nil {
		return Grid{}, err
	}
	if v.Kind != kind || v.Number == nil || *v.Number != number {
		return Grid{}, errorf("expected %s %02X on screen, got %s", kind, number, v.Summary())
	}
	return Grid{Shared: e.gridShared(v), Rows: GridRows(e.columns(kind), v.Rows)}, nil
}

// ReadGridAt reads the chain in a song cell, or the phrase on a row of
// that chain (chainRow not nil), without knowing its number.
func (e *Editor) ReadGridAt(songRow, track int, chainRow *int) (Grid, error) {
	kind := "chain"
	if chainRow != nil {
		kind = "phrase"
	}
	if _, err := e.OpenExisting(songRow, track, chainRow); err != nil {
		return Grid{}, err
	}
	v, err := e.Observe()
	if err != nil {
		return Grid{}, err
	}
	if v.Kind != kind || v.Number == nil {
		return Grid{}, errorf("expected a %s on screen, got %s", kind, v.Summary())
	}
	return Grid{Number: fmt.Sprintf("%02X", *v.Number), Shared: e.gridShared(v), Rows: GridRows(e.columns(kind), v.Rows)}, nil
}

// gridShared tells whether the chain, phrase or table v shows is used in
// several places: its title mark, or for a phrase a chain that holds it
// in several song cells, which the M8 does not mark.
func (e *Editor) gridShared(v view.View) bool {
	if _, n := e.phraseSongCells(deref(v.Number)); v.Kind == "phrase" && n > 1 {
		return true
	}
	return v.Shared
}

// songPageMissing is the first song row from..to-1 the song view v
// doesn't show whole (left out, or a cell neither a chain nor "--"), or
// -1 when they all are.
func songPageMissing(v view.View, from, to int) int {
	whole := map[int]bool{}
	for _, sr := range v.Rows {
		whole[sr.Row] = true
		for _, c := range sr.Tracks {
			if c = strings.TrimSpace(c); !hex2.MatchString(c) && c != "--" {
				whole[sr.Row] = false
			}
		}
	}
	for r := from; r < to; r++ {
		if !whole[r] {
			return r
		}
	}
	return -1
}
