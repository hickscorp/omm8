package editor

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"omm8/internal/model"
	"omm8/internal/view"
	"omm8/internal/wire"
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
	for r := range 16 {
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
	for r := range min(16, len(v.Rows)) {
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

// SetTable sets rows of the table of instrument number.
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
	for r := range min(16, len(v.Rows)) {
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
	if _, err := e.conn.WaitContentQuiet(e.ctx, 50*time.Millisecond, time.Second); err != nil {
		return view.View{}, err
	}
	if e.obs != nil {
		if v, ok := e.obs.ObserveNow(); ok {
			return v, nil
		}
	}
	v := e.View()
	if e.model != nil {
		e.model.Observe(v, time.Now(), true)
	}
	return v, nil
}

// ReadSong reads song rows first..first+count-1: row -> track -> chain,
// non-empty rows only.
func (e *Editor) ReadSong(first, count int) (map[int]map[int]string, error) {
	out := map[int]map[int]string{}
	end := min(first+count, songRows)
	for row := first; row < end; {
		if _, err := e.GotoView("song"); err != nil {
			return out, err
		}
		r := row
		if _, err := e.MoveCursor(&r, ""); err != nil {
			return out, err
		}
		v, err := e.Observe()
		if err != nil {
			return out, err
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
	return Grid{Shared: v.Shared, Rows: GridRows(e.columns(kind), v.Rows)}, nil
}

// ReadInstrument reads an instrument's parameters.
// Its modulators are under "mods" (an instrument of type NONE has none).
func (e *Editor) ReadInstrument(number int) (map[string]any, error) {
	if _, err := e.GotoNumbered("instrument", number); err != nil {
		return nil, err
	}
	v, err := e.Observe()
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for k, p := range v.Params {
		out[k] = p
	}
	if v.Params["TYPE"] == "NONE" || e.prof.Firmware.Nav.Mods.Kind == "" {
		return out, nil
	}
	m, err := e.openMods()
	if err != nil {
		return out, err
	}
	out["mods"] = m.Params
	_, err = e.closeMods()
	return out, err
}

// -- MIDI mapping ----------------------------------------------------------------

// CCSender sends MIDI control changes to the M8.
type CCSender interface {
	CC(channel, cc, value int) error
}

// MIDIMap maps MIDI CC cc to parameter label of instrument number: it holds
// OPTION on the parameter while the CC arrives (the M8's own gesture). It
// returns the M8's message (ASSIGNED MIDIMAP).
func (e *Editor) MIDIMap(midi CCSender, instrument int, label string, cc, channel int) (string, error) {
	if !e.prof.Hardware.MIDI {
		return "", errorf("%s has no MIDI over USB", e.prof.Hardware.Name)
	}
	if _, err := e.GotoNumbered("instrument", instrument); err != nil {
		return "", err
	}
	v, err := e.MoveToParam(label)
	if err != nil {
		return "", err
	}
	// Send the CC at about the parameter's current level, so the mapping
	// does not move the sound. The M8's 00-FF is twice MIDI's 00-7F.
	level := 64
	if v.CursorText != nil && len(*v.CursorText) >= 2 {
		if n, ok := hex((*v.CursorText)[:2]); ok {
			level = min(int(math.RoundToEven(float64(n)/2)), 127)
		}
	}
	if err := e.conn.SetButtons(wire.Option); err != nil {
		return "", err
	}
	sendErr := e.sendMapCC(midi, channel, cc, level)
	// Always let go of OPTION, even if sending failed.
	releaseErr := e.conn.SetButtons(0)
	if sendErr != nil {
		return "", sendErr
	}
	if releaseErr != nil {
		return "", releaseErr
	}
	deadline := time.Now().Add(time.Second)
	w := e.View()
	for !strings.Contains(w.Message, "MIDIMAP") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		w = e.View()
	}
	if strings.Contains(w.Message, "MIDIMAP") {
		return w.Message, nil
	}
	// A parameter has one mapping: mapping it again to the same CC changes
	// nothing, and the M8 says nothing. The CC then moves the parameter.
	follows, err := e.followsCC(midi, channel, cc, level, model.InstrumentKey(instrument, label))
	if err != nil {
		return "", err
	}
	if follows {
		return fmt.Sprintf("already mapped: %s follows CC %d", label, cc), nil
	}
	return "", errorf("the M8 did not confirm the mapping (message: %s), and %s does not follow CC %d; "+
		"is CC MAP CHAN (MIDI settings) set to ALL or this channel?", quote(w.Message), label, cc)
}

// followsCC tells whether the parameter under the cursor follows CC cc:
// it nudges the CC by a step from level and watches the value on screen,
// then sends level again. The nudge is 2 of 00-FF, too small to hear.
func (e *Editor) followsCC(midi CCSender, channel, cc, level int, key model.Key) (bool, error) {
	shown := func() string {
		v := e.View()
		if v.CursorText == nil {
			return ""
		}
		return strings.TrimSpace(*v.CursorText)
	}
	// Start from a settled screen: a redraw still on its way would look like
	// the parameter following.
	if _, err := e.conn.WaitContentQuiet(e.ctx, 50*time.Millisecond, 500*time.Millisecond); err != nil {
		return false, err
	}
	before := shown()
	nudged := level + 1
	if level >= 127 {
		nudged = level - 1
	}
	if e.model != nil {
		e.model.Expect(key) // the nudge is omm8's, not the user's
	}
	if err := midi.CC(channel, cc, nudged); err != nil {
		return false, err
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for shown() == before && time.Now().Before(deadline) {
		if err := sleep(e.ctx, 20*time.Millisecond); err != nil {
			return false, err
		}
	}
	follows := shown() != before
	// Put the level back, whether or not it moved anything.
	if err := midi.CC(channel, cc, level); err != nil {
		return follows, err
	}
	return follows, nil
}

// sendMapCC sends the CC twice with pauses around it, while OPTION is held:
// the M8 assigns the first CC it hears and wants a second one to settle.
func (e *Editor) sendMapCC(midi CCSender, channel, cc, level int) error {
	steps := []time.Duration{150 * time.Millisecond, 100 * time.Millisecond}
	for _, pause := range steps {
		if err := sleep(e.ctx, pause); err != nil {
			return err
		}
		if err := midi.CC(channel, cc, level); err != nil {
			return err
		}
	}
	return sleep(e.ctx, 150*time.Millisecond)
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
	return Grid{Number: fmt.Sprintf("%02X", *v.Number), Shared: v.Shared, Rows: GridRows(e.columns(kind), v.Rows)}, nil
}
