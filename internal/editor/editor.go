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

func (e *Interference) Error() string { return e.Msg }

// Receipt is what one cell held before omm8 edited it, and after.
type Receipt struct {
	Cell    string   `json:"cell"`
	Before  string   `json:"before"`
	After   string   `json:"after"`
	Notes   []string `json:"notes,omitempty"`
	presses int
}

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

	receipts    []*Receipt
	receiptIdx  map[model.Key]int
	at          *view.Position // where the editor last put the cursor
	lastEditTap time.Time      // last lone EDIT
	lastEditAny time.Time      // last chord with EDIT
}

// New returns an editor for one action. model and obs may be nil.
func New(ctx context.Context, conn *device.Conn, m *model.Model, obs *observer.Observer) *Editor {
	return &Editor{ctx: ctx, conn: conn, model: m, obs: obs, prof: conn.Profile(), receiptIdx: map[model.Key]int{}}
}

// layout is the firmware's screen layout (coordinates, columns, prompts).
func (e *Editor) layout() *profile.Layout { return &e.prof.Firmware.Layout }

// Receipts lists the cells whose value changed, or that have notes.
func (e *Editor) Receipts() []Receipt {
	var out []Receipt
	for _, r := range e.receipts {
		if r.Before != r.After || len(r.Notes) > 0 {
			out = append(out, *r)
		}
	}
	return out
}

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
// no cursor, so it tries again briefly.
func (e *Editor) View() view.View {
	var v view.View
	for range 10 {
		e.conn.WithScreen(func(s *raster.Screen) { v = view.ParseWith(s, e.layout()) })
		if v.CursorText != nil || v.Kind == "unknown" {
			return v
		}
		time.Sleep(8 * time.Millisecond)
	}
	return v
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

// knownView is the view, waiting while its title is unreadable (mid-redraw).
func (e *Editor) knownView(wait time.Duration) view.View {
	deadline := time.Now().Add(wait)
	v := e.View()
	for v.Kind == "unknown" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
		v = e.View()
	}
	return v
}

// -- pressing --------------------------------------------------------------------

// Press presses each chord of a sequence, waits for the text it redraws,
// and reads the screen. A press that changes nothing (against a limit)
// costs the wait for its first redraw.
func (e *Editor) Press(chords string) (view.View, error) {
	toks, err := device.ParseSequence(chords)
	if err != nil {
		return view.View{}, err
	}
	e.Log = append(e.Log, chords)
	t := e.prof.Hardware.Press
	for _, tok := range toks {
		if tok.Chord&wire.Edit != 0 {
			// Two EDIT presses close together are a double tap when either
			// is a lone EDIT (on an empty cell: a new chain or phrase,
			// replacing the value just inserted). Let the window pass.
			last := e.lastEditTap
			if tok.Chord == wire.Edit {
				last = e.lastEditAny
			}
			if err := sleep(e.ctx, e.prof.Firmware.Edit.DoubleTap-time.Since(last)); err != nil {
				return view.View{}, err
			}
		}
		if refused := safety.CheckConn(e.ctx, e.conn, tok.Chord, tok.Count, &e.prof.Firmware); refused != nil {
			return view.View{}, &Error{refused.Error()}
		}
		since := e.conn.State().Chars
		if err := e.conn.Tap(e.ctx, tok.Chord, tok.Count, t.Hold, t.Gap); err != nil {
			return view.View{}, err
		}
		if tok.Chord&wire.Edit != 0 {
			e.lastEditAny = time.Now()
			if tok.Chord == wire.Edit {
				e.lastEditTap = e.lastEditAny
			}
		}
		if _, err := e.conn.WaitTextUpdate(e.ctx, since, 150*time.Millisecond, 15*time.Millisecond, 120*time.Millisecond); err != nil {
			return view.View{}, err
		}
	}
	return e.View(), nil
}

// pressUnchecked presses without the safety guard, for actions the user
// asked for (a new project).
func (e *Editor) pressUnchecked(chord wire.Buttons) error {
	t := e.prof.Hardware.Press
	e.Log = append(e.Log, chord.String()+" (allowed)")
	if err := e.conn.Tap(e.ctx, chord, 1, t.Hold, t.Gap); err != nil {
		return err
	}
	_, err := e.conn.WaitSettled(e.ctx, 30*time.Millisecond, 300*time.Millisecond)
	return err
}

// pressUntil presses, then waits until changed(view) or the wait ends.
func (e *Editor) pressUntil(chords string, changed func(view.View) bool, wait time.Duration) (view.View, error) {
	if _, err := e.Press(chords); err != nil {
		return view.View{}, err
	}
	deadline := time.Now().Add(wait)
	v := e.View()
	for !changed(v) && time.Now().Before(deadline) {
		if err := sleep(e.ctx, 15*time.Millisecond); err != nil {
			return v, err
		}
		v = e.View()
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
	case "chain", "phrase", "table":
		if v.Number != nil {
			return model.GridKey(v.Kind, *v.Number, *v.CursorRow, col), true
		}
	case "instrument":
		if v.Number != nil {
			return model.InstrumentKey(*v.Number, col), true
		}
	case "mixer":
		return model.MixerKey(col), true
	case "project":
		return model.ProjectKey(col), true
	case model.Mods:
		if v.Number != nil {
			return model.ModsKey(*v.Number, col), true
		}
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

// fmtPos describes a cursor position for error messages.
func fmtPos(p view.Position) string {
	row, col := "None", "None"
	if p.Row >= 0 {
		row = fmt.Sprint(p.Row)
	}
	if p.Column != "" {
		col = p.Column
	}
	return fmt.Sprintf("%s row %s %s", p.Kind, row, col)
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
// "" if so, "dropped" if a press was dropped, or what went wrong.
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
// on the same cell, with a value chk accepts.
func (e *Editor) editPress(chords, doing string, chk check) (view.View, error) {
	if _, err := e.conn.WaitContentQuiet(e.ctx, 25*time.Millisecond, 250*time.Millisecond); err != nil {
		return view.View{}, err
	}
	v := e.View()
	if err := e.checkPlace(v, doing); err != nil {
		return v, err
	}
	if e.at == nil {
		e.placed(v)
	}
	key, ok := cellKey(v)
	if !ok {
		return v, errorf("no editable cell under the cursor (%s)", v.Summary())
	}
	if e.model != nil {
		e.model.Expect(key)
	}
	before := ""
	if v.CursorText != nil {
		before = strings.TrimSpace(*v.CursorText)
	}
	w, err := e.Press(chords)
	if err != nil {
		return w, err
	}
	confirmed := false
	if w.Position() != v.Position() && key.Kind == model.Instrument && key.Column == "TYPE" &&
		e.model != nil && e.model.OwnInstrument(key.Number) {
		w, confirmed = e.confirmLoss(w)
	}
	if w.Position() != v.Position() {
		if q, cancelled := e.ownPrompt(w); q != "" {
			if !cancelled {
				return e.View(), errorf("the M8 asked %q while omm8 was %s, and CANCEL did not close it: "+
					"ask the user to answer it on the M8", q, doing)
			}
			return e.View(), errorf("the M8 asked %q while omm8 was %s: omm8 answered CANCEL, nothing changed. "+
				"This change needs the user's go-ahead (changing the type of an edited instrument loses its settings; "+
				"omm8 confirms it only for an instrument it set up itself, from NONE, since it connected)", q, doing)
		}
		return w, &Interference{fmt.Sprintf("the cursor left %s while omm8 was %s (now %s): "+
			"the user is using the M8; stopped", key.Name(), doing, w.Summary())}
	}
	after := cursorValue(w)
	// A cell that still shows its old value may only be drawn late (the
	// playhead redraws the screen all the time, so the press's own wait
	// ends early), or the press was dropped: wait for the cell, then press
	// again, before blaming anyone (bug 43).
	retried := 0
	for chk != nil && after == before && chk(before, after) != "" && retried < 2 {
		w = e.waitFor(func(v view.View) bool {
			return v.Position() != w.Position() || cursorValue(v) != before
		}, 400*time.Millisecond)
		if w.Position() != v.Position() {
			break
		}
		if after = cursorValue(w); after != before {
			break
		}
		retried++
		if w, err = e.Press(chords); err != nil {
			return w, err
		}
		if w.Position() != v.Position() {
			return w, &Interference{fmt.Sprintf("the cursor left %s while omm8 was %s (now %s): "+
				"the user is using the M8; stopped", key.Name(), doing, w.Summary())}
		}
		after = cursorValue(w)
	}
	if e.model != nil {
		e.model.Wrote(key, after)
	}
	r := e.receiptFor(key, before)
	r.After = after
	if confirmed {
		r.Notes = append(r.Notes, "confirmed "+e.layout().Prompt.LoseInstrument+": omm8 set this instrument up itself")
	}
	if toks, err := device.ParseSequence(chords); err == nil {
		for _, t := range toks {
			r.presses += t.Count * (1 + retried)
		}
	}
	if retried > 0 {
		r.Notes = append(r.Notes, "a press was dropped and repeated")
	}
	if chk != nil {
		switch problem := chk(before, after); problem {
		case "":
		case "dropped":
			if retried == 0 {
				r.Notes = append(r.Notes, "a press was dropped and repeated")
			}
		default:
			return w, &Interference{fmt.Sprintf("%s: %s while omm8 was %s: someone else edited it; stopped",
				key.Name(), problem, doing)}
		}
	}
	return w, nil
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

// IsInterference tells whether err means the user is using the M8.
func IsInterference(err error) bool {
	var i *Interference
	return errors.As(err, &i)
}

// quote shows s in quotes for messages.
func quote(s string) string { return raster.Quote(s) }

// ownPrompt tells whether omm8's own press opened a confirmation prompt
// (such as LOSE CHANGES TO INSTRUMENT? when a TYPE changes): the prompt
// can take a moment to be read, so it waits for the screen to settle. Such a
// prompt is cancelled: question is its text ("" when there is none), and
// cancelled tells whether OPTION closed it.
// confirmLoss answers OK to LOSE CHANGES TO INSTRUMENT?, asked by a TYPE
// change on an instrument omm8 set up itself: only omm8's own work is lost.
// It tells whether the question was answered and gone; anything else is
// left for ownPrompt to cancel.
func (e *Editor) confirmLoss(w view.View) (view.View, bool) {
	p := e.layout().Prompt
	if w.Prompt == nil {
		if _, err := e.conn.WaitContentQuiet(e.ctx, 40*time.Millisecond, 400*time.Millisecond); err != nil {
			return w, false
		}
		w = e.View()
	}
	if p.LoseInstrument == "" || w.Prompt == nil || *w.Prompt != p.LoseInstrument ||
		w.CursorText == nil || strings.TrimSpace(*w.CursorText) != p.OK {
		return w, false
	}
	// A lone EDIT soon after another is a double tap: let the window pass.
	if err := sleep(e.ctx, e.prof.Firmware.Edit.DoubleTap-time.Since(e.lastEditAny)); err != nil {
		return w, false
	}
	if err := e.pressUnchecked(wire.Edit); err != nil {
		return e.View(), false
	}
	e.lastEditAny, e.lastEditTap = time.Now(), time.Now()
	w = e.waitFor(func(v view.View) bool { return v.Prompt == nil }, 1500*time.Millisecond)
	return w, w.Prompt == nil
}

func (e *Editor) ownPrompt(w view.View) (question string, cancelled bool) {
	if w.Prompt == nil {
		if _, err := e.conn.WaitContentQuiet(e.ctx, 40*time.Millisecond, 400*time.Millisecond); err != nil {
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
		v, err := e.pressUntil("option", func(v view.View) bool { return v.Prompt == nil }, 600*time.Millisecond)
		if err != nil {
			break
		}
		if v.Prompt == nil {
			return *w.Prompt, true
		}
	}
	return *w.Prompt, false
}

// cursorValue is the text of the cell under the cursor, trimmed.
func cursorValue(v view.View) string {
	if v.CursorText == nil {
		return ""
	}
	return strings.TrimSpace(*v.CursorText)
}
