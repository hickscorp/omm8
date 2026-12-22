// Package editor navigates and edits the M8 through its buttons, checking
// every move and every value on screen.
//
// Every operation reads the screen, presses buttons, reads the screen again
// and corrects, so it does not depend on exact step sizes or timing.
// Navigation follows the M8's own model: a phrase is reached through a song
// cell (track and song row) and a chain row.
//
// Each edited cell gets a receipt: its value before and after. A value the
// presses can't explain, or a cursor that moved, means the user is using
// the M8: the editor stops with an *Interference error rather than fight
// over the cursor.
package editor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"omm8/internal/device"
	"omm8/internal/model"
	"omm8/internal/observer"
	"omm8/internal/profile"
	"omm8/internal/raster"
	"omm8/internal/safety"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// Error is an edit that could not be done.
type Error struct{ Msg string }

// Error is the message.
func (e *Error) Error() string { return e.Msg }

// errorf formats an *Error.
func errorf(format string, a ...any) error { return &Error{fmt.Sprintf(format, a...)} }

// annotate adds more to an error's message, keeping its kind.
func annotate(err error, more string) error {
	var i *Interference
	var e *Error
	switch {
	case errors.As(err, &i):
		return &Interference{i.Msg + more}
	case errors.As(err, &e):
		return &Error{e.Msg + more}
	}
	return fmt.Errorf("%w%s", err, more)
}

// Interference is a screen change omm8's own presses can't explain: the
// user is using the M8.
type Interference struct{ Msg string }

// Error is the message.
func (e *Interference) Error() string { return e.Msg }

// Receipt is what one cell held before omm8 edited it, and after.
type Receipt struct {
	Cell   string   `json:"cell"`
	Before string   `json:"before"`
	After  string   `json:"after"`
	Notes  []string `json:"notes,omitempty"`
}

// note adds a note to the receipt, once: an edit made in several batches
// of presses would otherwise repeat it.
func (r *Receipt) note(text string) {
	if !slices.Contains(r.Notes, text) {
		r.Notes = append(r.Notes, text)
	}
}

// droppedNote is the receipt note for a press the M8 dropped.
const droppedNote = "a press was dropped and repeated"

// Editor is one action on the M8. It carries the action's context, like a
// request, and is not safe for concurrent use: there is one cursor.
type Editor struct {
	ctx   context.Context
	conn  *device.Conn
	model *model.Model
	obs   *observer.Observer
	prof  profile.Profile

	// Log is every chord pressed, in order.
	Log []string

	receipts   []*Receipt
	receiptIdx map[model.Key]int
	// stillTracks are the tracks the song view showed with no play marker
	// while other tracks had one, when omm8 wrote their song cells.
	stillTracks map[int]bool
	at          *view.Position // where the editor last put the cursor
	// trackWas is the song cursor before the mixer's track row moved
	// its track, on the way to the mix's EQ: ReadEQ puts it back.
	// mixerWas is the mixer's cursor when the mix's EQ opened from the
	// mixer itself, where no song view showed the track.
	trackWas    *view.Position
	mixerWas    *place
	trail       trail     // what Restore puts back besides the view (nav.go)
	lastEditTap time.Time // last lone EDIT
	lastEditAny time.Time // last chord with EDIT
	started     time.Time // when the action began
	// playerPresses is the connection's count of the player's button
	// states (State.PlayerPresses) when the action began.
	playerPresses int
	stopped       bool // Stop pressed PLAY to stop the song
}

// New returns an editor for one action. model and obs may be nil.
func New(ctx context.Context, conn *device.Conn, m *model.Model, obs *observer.Observer) *Editor {
	return &Editor{ctx: ctx, conn: conn, model: m, obs: obs, prof: conn.Profile(), receiptIdx: map[model.Key]int{},
		started: time.Now(), playerPresses: conn.State().PlayerPresses}
}

// layout is the firmware's screen layout (coordinates, columns, prompts).
func (e *Editor) layout() *profile.Layout { return &e.prof.Firmware.Layout }

// Receipts lists the cells whose value changed, or that have notes, with
// the notes on how the song cells changed will play (silentNote,
// flowNotes). It tells the model the chains put in the song
// (recordChains): call it once, when the action ends.
func (e *Editor) Receipts() []Receipt {
	flow := e.flowNotes()
	var out []Receipt
	for i, r := range e.receipts {
		r := e.silentNote(r)
		if n := flow[i]; len(n) > 0 {
			c := *r
			c.Notes = append(slices.Clone(r.Notes), n...)
			r = &c
		}
		if r.Before != r.After || len(r.Notes) > 0 {
			out = append(out, *r)
		}
	}
	e.recordChains()
	return out
}

// Stopped tells whether the action stopped the song on purpose (Stop).
func (e *Editor) Stopped() bool { return e.stopped }

// sleep waits d, or until ctx ends (then it returns the context's error).
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// -- reading ---------------------------------------------------------------------

// View parses the screen as it is now. The cursor's animation erases its
// corners before drawing them in the next colour: a read in between finds
// no cursor, so it tries again briefly (the profile's Waits.Cursor).
func (e *Editor) View() view.View {
	var v view.View
	blink := e.waits().Cursor
	for range blink.Tries {
		e.conn.WithScreen(func(s *raster.Screen) { v = view.ParseWith(s, e.layout()) })
		if v.CursorText != nil || v.Kind == "unknown" {
			return e.saw(v)
		}
		time.Sleep(blink.Gap)
	}
	return e.saw(v)
}

// lines is the screen's text.
func (e *Editor) lines() []string {
	var l []string
	e.conn.WithScreen(func(s *raster.Screen) { l = s.Lines() })
	return l
}

// params is the parameter layout of the screen.
func (e *Editor) params() map[string]view.Param {
	var p map[string]view.Param
	e.conn.WithScreen(func(s *raster.Screen) { p = view.ParamLayout(s, e.layout()) })
	return p
}

// knownView is the view, waiting up to wait while its title is unreadable
// (mid-redraw). It returns the last view read, which may still be
// "unknown".
func (e *Editor) knownView(wait time.Duration) view.View {
	deadline := time.Now().Add(wait)
	v := e.View()
	for v.Kind == "unknown" && time.Now().Before(deadline) {
		if sleep(e.ctx, e.waits().Poll) != nil {
			break
		}
		v = e.View()
	}
	return v
}

// -- waiting for the screen -----------------------------------------------------

// waits are how long the editor waits for the screen (Hardware.Waits):
// after a press (Redraw), before an edit (EditCell), after a prompt or a
// picker opens or closes (Prompt), and how often it reads it again (Poll).
func (e *Editor) waits() *profile.Waits { return &e.prof.Hardware.Waits }

// waitRedraw waits for the text a press redraws: since is the screen's
// character count (State.Chars) before the press.
func (e *Editor) waitRedraw(since int) error {
	r := e.waits().Redraw
	_, err := e.conn.WaitTextUpdate(e.ctx, since, r.First, r.Quiet, r.Limit)
	return err
}

// settle waits for the view's text to stop changing, after a prompt or a
// picker opened or closed. It fails only when the context ends.
func (e *Editor) settle() error {
	_, err := e.conn.WaitContentQuiet(e.ctx, e.waits().Prompt.Quiet, e.waits().Prompt.Limit)
	return err
}

// waitFor polls the view until ok or the wait ends, and returns the last
// view read. It stops early, without an error, when the context ends.
func (e *Editor) waitFor(ok func(view.View) bool, wait time.Duration) view.View {
	deadline := time.Now().Add(wait)
	v := e.View()
	for !ok(v) && time.Now().Before(deadline) {
		if sleep(e.ctx, e.waits().Poll) != nil {
			break
		}
		v = e.View()
	}
	return v
}

// -- pressing --------------------------------------------------------------------

// Press presses each chord of a sequence, waits for the text it redraws,
// and reads the screen. A press that changes nothing (against a limit)
// costs the wait for its first redraw. A chord the safety guard refuses
// is an *Error, and nothing after it is pressed.
func (e *Editor) Press(chords string) (view.View, error) {
	toks, err := device.ParseSequence(chords)
	if err != nil {
		return view.View{}, err
	}
	e.Log = append(e.Log, chords)
	t := e.prof.Hardware.Press
	for _, tok := range toks {
		if err := e.waitDoubleTap(tok.Chord); err != nil {
			return view.View{}, err
		}
		if refused := safety.CheckConn(e.ctx, e.conn, tok.Chord, tok.Count, &e.prof.Firmware); refused != nil {
			return view.View{}, &Error{refused.Error()}
		}
		if err := e.playerPressed(tok.Chord); err != nil {
			return view.View{}, err
		}
		since := e.conn.State().Chars
		if err := e.conn.Tap(e.ctx, tok.Chord, tok.Count, t.Hold, t.Gap); err != nil {
			return view.View{}, err
		}
		e.pressedEdit(tok.Chord)
		if err := e.waitRedraw(since); err != nil {
			return view.View{}, err
		}
	}
	return e.View(), nil
}

// waitDoubleTap lets the M8's double-tap window pass before a chord with
// EDIT. Two EDIT presses close together are a double tap when either is
// a lone EDIT (on an empty cell: a new chain or phrase, replacing the
// value just inserted), so a lone EDIT waits after any chord with EDIT,
// and a chord with EDIT after a lone EDIT. Other chords don't wait.
func (e *Editor) waitDoubleTap(chord wire.Buttons) error {
	if chord&wire.Edit == 0 {
		return nil
	}
	last := e.lastEditTap
	if chord == wire.Edit {
		last = e.lastEditAny
	}
	return sleep(e.ctx, e.prof.Firmware.Edit.DoubleTap-time.Since(last))
}

// pressedEdit notes the time of a chord just pressed, when it has EDIT,
// for waitDoubleTap.
func (e *Editor) pressedEdit(chord wire.Buttons) {
	if chord&wire.Edit == 0 {
		return
	}
	e.lastEditAny = time.Now()
	if chord == wire.Edit {
		e.lastEditTap = e.lastEditAny
	}
}

// playerPressed is an *Interference once the player has sent a button
// state through omm8 (the web UI, m8c through the bridge) since the action
// began. The screen alone misses a press half the time: it may not show
// yet, or look like one of omm8's own moves, and a write that went on, or
// a cursor put back, would undo the player's move. next is omm8's chord
// about to be pressed. A button the player still holds says so, as the
// connection would (*device.PlayerHeldError).
func (e *Editor) playerPressed(next wire.Buttons) error {
	if e.conn.State().PlayerPresses == e.playerPresses {
		return nil
	}
	if held := e.conn.PlayerHeld(); held != 0 {
		return &device.PlayerHeldError{Held: held, Press: next}
	}
	return &Interference{fmt.Sprintf("the user pressed a button on the M8 before omm8's %s: "+
		"the user is using the M8; stopped", next)}
}

// pressUnchecked presses chord once without the safety guard, for actions
// the user asked for (a new project, a save) or prompts omm8 answers
// itself, and waits for the screen to settle. It still keeps out of the
// double-tap window.
func (e *Editor) pressUnchecked(chord wire.Buttons) error {
	if (chord|e.conn.Held())&wire.Edit != 0 {
		if err := e.measured(); err != nil {
			return err
		}
	}
	if err := e.waitDoubleTap(chord); err != nil {
		return err
	}
	if err := e.playerPressed(chord); err != nil {
		return err
	}
	t := e.prof.Hardware.Press
	e.Log = append(e.Log, chord.String()+" (allowed)")
	err := e.conn.Tap(e.ctx, chord, 1, t.Hold, t.Gap)
	e.pressedEdit(chord)
	if err != nil {
		return err
	}
	_, err = e.conn.WaitSettled(e.ctx, e.waits().Pressed.Quiet, e.waits().Pressed.Limit)
	return err
}

// measured refuses EDIT on an M8 omm8 never measured, as the safety guard
// does, for the presses that go past the guard (pressUnchecked, holdEdit)
// and before saving or loading starts: allowed or not, EDIT then writes
// where a misread screen says.
func (e *Editor) measured() error {
	if err := safety.Unmeasured(e.conn); err != nil {
		return &Error{err.Error()}
	}
	return nil
}

// holdEdit holds EDIT down, out of the double-tap window, for a picker
// (the effect picker, the character picker). what names it in the log.
// releaseEdit must follow when it succeeds; when it fails, nothing is left
// held.
func (e *Editor) holdEdit(what string) error {
	if err := e.measured(); err != nil {
		return err
	}
	if err := e.waitDoubleTap(wire.Edit); err != nil {
		return err
	}
	if err := e.playerPressed(wire.Edit); err != nil {
		return err
	}
	e.Log = append(e.Log, "edit~ ("+what+")")
	if err := e.conn.Hold(e.ctx, wire.Edit, 0); err != nil {
		// A cancel just as EDIT went down keeps it down: let go, or the
		// player's arrows would change values.
		_ = e.releaseEdit()
		return err
	}
	return nil
}

// releaseEdit lets go of EDIT (and anything held with it), even when the
// action was cancelled: a button left down would keep editing.
func (e *Editor) releaseEdit() error {
	err := e.conn.Release(context.WithoutCancel(e.ctx))
	e.lastEditAny, e.lastEditTap = time.Now(), time.Now()
	e.Log = append(e.Log, "(EDIT let go)")
	return err
}

// pressUntil presses, then waits until changed(view) or the wait ends. It
// returns the last view read; only a failed press or the context ending
// is an error, not a view that never changed.
func (e *Editor) pressUntil(chords string, changed func(view.View) bool, wait time.Duration) (view.View, error) {
	if _, err := e.Press(chords); err != nil {
		return view.View{}, err
	}
	v := e.waitFor(changed, wait)
	if !changed(v) {
		return v, e.ctx.Err()
	}
	return v, nil
}

// -- receipts and interference ------------------------------------------------

// cellKey is the model key of the cell under the cursor.
func cellKey(v view.View) (model.Key, bool) {
	if v.CursorRow == nil || v.CursorColumn == nil {
		return model.Key{}, false
	}
	col := *v.CursorColumn
	switch v.Kind {
	case "song", "live":
		var t int
		if _, err := fmt.Sscanf(col, "track%d", &t); err == nil {
			return model.SongKey(*v.CursorRow, t), true
		}
	case "chain", "phrase", "table", "groove":
		if v.Number != nil {
			return model.GridKey(v.Kind, *v.Number, *v.CursorRow, col), true
		}
	case "instrument":
		if v.Number != nil {
			return model.InstrumentKey(*v.Number, col), true
		}
	case "mixer":
		return model.MixerKey(col), true
	case model.Effects:
		return model.EffectsKey(col), true
	case model.Pool:
		return model.PoolKey(*v.CursorRow, col), true
	case model.Scale:
		if v.Number != nil {
			return model.ScaleKey(*v.Number, col), true
		}
	case "project":
		return model.ProjectKey(col), true
	case model.Mods:
		if v.Number != nil {
			return model.ModsKey(*v.Number, col), true
		}
	}
	if model.IsEQ(v.Kind) {
		return model.Key{Kind: v.Kind, Column: col}, true
	}
	return model.Key{}, false
}

// placed records v's cursor as where the editor put it, so a later move by
// someone else shows up as interference. It returns v.
func (e *Editor) placed(v view.View) view.View {
	p := v.Position()
	e.at = &p
	return v
}

// fmtPos describes a cursor position for error messages, as Summary does:
// the row decimal, and no row or column where there is none.
func fmtPos(p view.Position) string {
	out := p.Kind
	if p.Row >= 0 {
		out += fmt.Sprintf(" row %d", p.Row)
	}
	if p.Column != "" {
		out += " " + p.Column
	}
	return out
}

// checkPlace fails with Interference if the cursor is not where the editor
// last put it. doing says what the editor was about to do.
func (e *Editor) checkPlace(v view.View, doing string) error {
	if e.at != nil && v.Position() != *e.at {
		return &Interference{fmt.Sprintf("the cursor moved to %s while omm8 was %s (expected %s): "+
			"the user is using the M8; stopped", v.Summary(), doing, fmtPos(*e.at))}
	}
	return nil
}

// check tells whether a cell's new value is what the presses can produce:
// "" if so, "dropped" if a press was dropped, "twice" if relative presses
// landed twice (a retry after a late draw), or what went wrong.
type check func(before, after string) string

// nowEmpty accepts a cell that reads empty ("--", "---") after a delete.
func nowEmpty(_, after string) string {
	if strings.Trim(after, "-") == "" {
		return ""
	}
	return fmt.Sprintf("shows %s after a delete", raster.Quote(after))
}

// nowFilled accepts a cell that holds something after an insert.
func nowFilled(_, after string) string {
	if after != "" && strings.Trim(after, "-") != "" {
		return ""
	}
	return "still empty after EDIT"
}

// editPress presses edit chords on the cell under the cursor, with a
// receipt. Before: the cursor must still be where the editor put it. After:
// on the same cell, with a value chk accepts (nil accepts any). A cursor
// that moved, or a value chk refuses, is an *Interference.
func (e *Editor) editPress(chords, doing string, chk check) (view.View, error) {
	v, key, err := e.startEdit(doing)
	if err != nil {
		return v, err
	}
	before := cursorValue(v)
	// Presses cut short (the call cancelled) may have stepped the cell part
	// of the way: read it once the M8 has drawn it, the cancel ignored, so
	// the receipt tells what changed.
	cut := func(err error) (view.View, error) {
		_, _ = e.conn.WaitContentQuiet(context.WithoutCancel(e.ctx), e.waits().EditCell.Quiet, e.waits().EditCell.Limit)
		w := e.View()
		if after := cursorValue(w); w.Position() == v.Position() && after != before {
			if e.model != nil {
				e.model.Wrote(key, after)
			}
			e.receiptFor(key, before).After = after
		}
		return w, err
	}
	w, err := e.Press(chords)
	if err != nil {
		return cut(err)
	}
	// A press that took the cursor away may have opened a prompt: omm8
	// confirms the loss of an instrument it set up itself, and cancels
	// anything else.
	confirmed := false
	if w.Position() != v.Position() && key.Kind == model.Instrument && key.Column == "TYPE" &&
		e.model != nil && e.model.OwnInstrument(key.Number) {
		w, confirmed = e.confirmLoss(w)
	}
	if w.Position() != v.Position() {
		if err := e.promptErr(w, doing); err != nil {
			return e.View(), err
		}
		return w, leftCell(key, doing, w)
	}
	after := cursorValue(w)
	// A cell that still shows its old value may only be drawn late (the
	// playhead redraws the screen all the time, so the press's own wait
	// ends early), or the press was dropped: wait for the cell, then press
	// again, before blaming anyone (bug 43).
	retried := 0
	for chk != nil && after == before && chk(before, after) != "" && retried < 2 {
		cell := v.Position()
		w = e.waitFor(func(u view.View) bool {
			return u.Position() != cell || cursorValue(u) != before
		}, e.waits().LateCell)
		if w.Position() != cell {
			return w, leftCell(key, doing, w)
		}
		if after = cursorValue(w); after != before {
			break
		}
		retried++
		if w, err = e.Press(chords); err != nil {
			return cut(err)
		}
		if w.Position() != cell {
			return w, leftCell(key, doing, w)
		}
		if after = cursorValue(w); after == before {
			continue
		}
		// The first presses may have landed after all, drawn later than
		// LateCell: then the value moves on, and relative chords (edit+up)
		// applied twice. Wait for it, so chk sees the value as it ends.
		late := after
		w = e.waitFor(func(u view.View) bool {
			return u.Position() != cell || cursorValue(u) != late
		}, e.waits().LateCell)
		if w.Position() != cell {
			return w, leftCell(key, doing, w)
		}
		after = cursorValue(w)
	}
	if e.model != nil {
		e.model.Wrote(key, after)
	}
	if key.Kind == model.Song && len(v.PlayingTracks) > 0 && !slices.Contains(v.PlayingTracks, key.Track) {
		if e.stillTracks == nil {
			e.stillTracks = map[int]bool{}
		}
		e.stillTracks[key.Track] = true
	}
	r := e.receiptFor(key, before)
	r.After = after
	if confirmed {
		r.note("confirmed " + e.layout().Prompt.LoseInstrument + ": omm8 set this instrument up itself")
	}
	if retried > 0 {
		r.note(droppedNote)
	}
	if chk == nil {
		return w, nil
	}
	switch problem := chk(before, after); problem {
	case "":
	case "dropped":
		r.note(droppedNote)
	case "twice":
		if retried == 0 {
			return w, &Interference{fmt.Sprintf("%s: moved twice as far as omm8's presses while omm8 was %s: someone else edited it; stopped",
				key.Name(), doing)}
		}
		// Not someone else's edit: the caller reads the value and goes on
		// from it (adjust plans its next presses from there).
		r.note("the M8 drew omm8's first presses late, and they landed as well as the retry's: the value moved twice as far")
	default:
		return w, &Interference{fmt.Sprintf("%s: %s while omm8 was %s: someone else edited it; stopped",
			key.Name(), problem, doing)}
	}
	return w, nil
}

// startEdit gets ready to edit the cell under the cursor: it waits for
// the cell to be drawn, checks that the cursor is still where the editor
// put it, and tells the model the change to come is omm8's. It returns
// the view and the cell's key; a cursor that moved is an *Interference,
// and a cursor on no editable cell an *Error.
func (e *Editor) startEdit(doing string) (view.View, model.Key, error) {
	if _, err := e.conn.WaitContentQuiet(e.ctx, e.waits().EditCell.Quiet, e.waits().EditCell.Limit); err != nil {
		return view.View{}, model.Key{}, err
	}
	v := e.View()
	if err := e.checkPlace(v, doing); err != nil {
		return v, model.Key{}, err
	}
	if e.at == nil {
		e.placed(v)
	}
	key, ok := cellKey(v)
	if !ok {
		return v, key, errorf("no editable cell under the cursor (%s)", v.Summary())
	}
	if e.model != nil {
		e.model.Expect(key)
	}
	return v, key, nil
}

// leftCell is the *Interference of a cursor that left the cell omm8 was
// editing: w is where it is now.
func leftCell(key model.Key, doing string, w view.View) error {
	return &Interference{fmt.Sprintf("the cursor left %s while omm8 was %s (now %s): "+
		"the user is using the M8; stopped", key.Name(), doing, w.Summary())}
}

// promptErr cancels a prompt omm8's own press opened, and says so as an
// *Error; nil when no prompt opened.
func (e *Editor) promptErr(w view.View, doing string) error {
	q, cancelled := e.ownPrompt(w)
	switch {
	case q == "":
		return nil
	case !cancelled:
		return errorf("the M8 asked %q while omm8 was %s, and CANCEL did not close it: "+
			"ask the user to answer it on the M8", q, doing)
	}
	return errorf("the M8 asked %q while omm8 was %s: omm8 answered CANCEL, nothing changed. "+
		"This change needs the user's go-ahead (changing the type of an edited instrument loses its settings; "+
		"omm8 confirms it only for an instrument it set up itself, from NONE, since it connected)", q, doing)
}

// receiptFor returns the receipt of a cell, starting one (with the value the
// cell held before the first edit) if the cell has none yet.
func (e *Editor) receiptFor(key model.Key, before string) *Receipt {
	if i, ok := e.receiptIdx[key]; ok {
		return e.receipts[i]
	}
	r := &Receipt{Cell: key.Name(), Before: before}
	e.receiptIdx[key] = len(e.receipts)
	e.receipts = append(e.receipts, r)
	return r
}

// IsInterference tells whether err means the user is using the M8: an
// *Interference, or a press the connection did not send because the
// player holds a button (*device.PlayerHeldError).
func IsInterference(err error) bool {
	var i *Interference
	var held *device.PlayerHeldError
	return errors.As(err, &i) || errors.As(err, &held)
}

// quote shows s in quotes for messages.
func quote(s string) string { return raster.Quote(s) }

// confirmLoss answers OK to LOSE CHANGES TO INSTRUMENT?, asked by a TYPE
// change on an instrument omm8 set up itself: only omm8's own work is lost.
// It tells whether the question was answered and gone; anything else is
// left for ownPrompt to cancel.
func (e *Editor) confirmLoss(w view.View) (view.View, bool) {
	p := e.layout().Prompt
	// The prompt can take a moment to be read.
	if w.Prompt == nil {
		if e.settle() != nil {
			return w, false
		}
		w = e.View()
	}
	if p.LoseInstrument == "" || w.Prompt == nil || *w.Prompt != p.LoseInstrument || cursorValue(w) != p.OK {
		return w, false
	}
	if err := e.pressUnchecked(wire.Edit); err != nil {
		return e.View(), false
	}
	w = e.waitFor(func(v view.View) bool { return v.Prompt == nil }, e.waits().Confirmed)
	return w, w.Prompt == nil
}

// ownPrompt cancels a confirmation prompt omm8's own press opened (such as
// LOSE CHANGES TO INSTRUMENT? when a TYPE changes). The prompt can take a
// moment to be read, so it waits for the screen to settle first. question
// is the prompt's text ("" when there is none), and cancelled tells
// whether OPTION closed it.
func (e *Editor) ownPrompt(w view.View) (question string, cancelled bool) {
	if w.Prompt == nil {
		if e.settle() != nil {
			return "", false
		}
		w = e.View()
	}
	if w.Prompt == nil {
		return "", false
	}
	// The first OPTION is sometimes missed while the prompt is drawn: a few
	// tries, as Home does.
	for range 3 {
		v, err := e.pressUntil("option", func(v view.View) bool { return v.Prompt == nil }, e.waits().Closed)
		if err != nil {
			break
		}
		if v.Prompt == nil {
			return *w.Prompt, true
		}
	}
	return *w.Prompt, false
}

// cursorValue is the text of the cell under the cursor, trimmed; "" when
// there is no cursor. A value whose minus sign is drawn left of the
// cursor (an EQ GAIN, a scale OFFSET) keeps it: its parameter has it.
func cursorValue(v view.View) string {
	if v.CursorText == nil {
		return ""
	}
	t := strings.TrimSpace(*v.CursorText)
	if v.CursorColumn != nil && t != "" && strings.TrimSpace(v.Params[*v.CursorColumn]) == "-"+t {
		return "-" + t
	}
	return t
}

// silentNote returns r with a note when it put a chain in an empty song
// cell of a track that showed no play marker while the song played (bug
// 46). r itself is left alone. Such a track isn't always silent: one empty
// on the row playback started from plays the chains above it, with no
// marker on screen (md/protocol-notes.md), and PlayingTracks sees only the
// markers of the rows shown, so the note's "isn't playing" can be wrong.
func (e *Editor) silentNote(r *Receipt) *Receipt {
	var row, track int
	if n, _ := fmt.Sscanf(r.Cell, "song row %X track %d", &row, &track); n != 2 || !e.stillTracks[track] ||
		strings.Trim(r.Before, "-") != "" || strings.Trim(r.After, "-") == "" {
		return r
	}
	c := *r
	c.Notes = append(slices.Clone(r.Notes), fmt.Sprintf("track %d isn't playing: it starts at the next restart "+
		"(m8_play) or cue (m8_midi_cue in live mode, at the next quantize point)", track))
	return &c
}
