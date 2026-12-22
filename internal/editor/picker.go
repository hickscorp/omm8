package editor

import (
	"context"
	"slices"
	"strings"

	"omm8/internal/model"
	"omm8/internal/view"
	"omm8/internal/wire"
)

// pickCommand sets the effect command under the cursor to target with the
// picker that EDIT+UP opens. edit+left/right only cycles within a
// group of commands (the instrument's own, the sequencer's, the mixer's),
// while the picker lists every group, one open at a time: moving down past
// a group's last row opens the next. Letting go of EDIT writes the command
// under the picker's cursor. When target is not offered, the picker goes
// back to the cell's command before letting go, so nothing changes, and
// the result is an *Error.
func (e *Editor) pickCommand(target string) (view.View, error) {
	doing := "choosing " + target
	v, key, err := e.startEdit(doing)
	if err != nil {
		return v, err
	}
	before := cursorValue(v)
	if before == target {
		return v, nil
	}
	opened, found, err := e.pickWithEditHeld(key, before, target)
	if !opened {
		return e.View(), err
	}
	w := e.pickerClosed(v, target, found && err == nil)
	if w.Position() != v.Position() {
		if IsInterference(err) {
			return w, err
		}
		return w, leftCell(key, doing, w)
	}
	after := cursorValue(w)
	// An empty cell has no command to go back to: what letting go wrote
	// is cleared now.
	if isEmpty(before) && (err != nil || !found) && !isEmpty(after) {
		e.placed(w)
		if c, cerr := e.editPress("edit+option", "clearing what the picker left", nowEmpty); cerr == nil {
			w, after = c, "---"
		} else if err == nil {
			err = cerr
		}
	}
	if e.model != nil {
		e.model.Wrote(key, after)
	}
	e.receiptFor(key, before).After = after
	if err != nil {
		return w, err
	}
	if !found {
		return w, errorf("command %q not offered here (see m8_docs effects)", target)
	}
	if after != target {
		return w, &Interference{key.Name() + ": the picker chose " + quote(target) + " but the cell shows " +
			quote(after) + ": someone else edited it; stopped"}
	}
	return w, nil
}

// pickWithEditHeld holds EDIT, opens the effect picker with UP, moves its
// cursor to target, and lets go of EDIT, which writes the command under
// the picker's cursor. When target is not there, it first walks back to
// the cell's own command (before) unless the cell was empty. found tells
// whether target was chosen, and opened whether the picker opened at all
// (when not, err says why and nothing was written). EDIT is let go
// whatever happens.
func (e *Editor) pickWithEditHeld(key model.Key, before, target string) (opened, found bool, err error) {
	if err := e.holdEdit("the effect picker"); err != nil {
		return false, false, err
	}
	defer func() {
		if rerr := e.releaseEdit(); rerr != nil && err == nil {
			err = rerr
		}
	}()
	// UP with EDIT held opens the picker on the cell's command (holding EDIT
	// alone doesn't, and LEFT/RIGHT cycle the command instead).
	if err := e.heldPress(wire.Up, 1); err != nil {
		return false, false, err
	}
	if p := e.waitFor(func(w view.View) bool { return w.Kind == "picker" }, e.waits().Picker); p.Kind != "picker" {
		return false, false, errorf("the effect picker did not open on %s (%s)", key.Name(), p.Summary())
	}
	found, err = e.pickerFind(target)
	if (err != nil || !found) && !isEmpty(before) {
		// Letting go of EDIT writes the command under the picker's cursor:
		// walk back to the cell's own command first, even when the call was
		// cancelled, so a failure leaves the cell as it was.
		back, berr := e.pickerBack(before)
		if err == nil && berr != nil {
			err = berr
		}
		if err == nil && !back {
			err = errorf("command %q not offered here, and the picker lost %q: "+
				"check %s on the screen", target, before, key.Name())
		}
	}
	return true, found, err
}

// pickerClosed waits for the effect picker to close and the view under it
// to be drawn again, and returns that view; v is the view the picker was
// opened from. chose tells whether the picker chose target.
func (e *Editor) pickerClosed(v view.View, target string, chose bool) view.View {
	w := e.waitFor(func(w view.View) bool { return w.Kind != "picker" }, e.waits().Picker)
	// The view under the picker is redrawn once it closes, and a read in
	// between can catch the cursor or its cell half drawn ('A N' for DEL,
	// during playback): wait for the cell omm8 expects, then for the text
	// to settle, before taking a difference for someone else's doing.
	want := func(w view.View) bool {
		if w.Kind == "picker" || w.Position() != v.Position() {
			return false
		}
		return !chose || cursorValue(w) == target
	}
	if want(w) {
		return w
	}
	if w = e.waitFor(want, e.waits().Picked); !want(w) && e.settle() == nil {
		w = e.View()
	}
	return w
}

// isEmpty tells whether a cell's text is empty: dashes or nothing.
func isEmpty(text string) bool { return strings.Trim(text, "-") == "" }

// pickerBack moves the open picker back to the cell's own command before
// EDIT is let go. It runs even when the call was cancelled, for a few
// seconds at most. A closed picker reports false: nothing to walk back.
func (e *Editor) pickerBack(command string) (bool, error) {
	ctx := e.ctx
	defer func() { e.ctx = ctx }()
	var cancel context.CancelFunc
	e.ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), e.waits().PickerBack)
	defer cancel()
	if p := e.View(); p.Kind != "picker" {
		return false, nil
	}
	return e.pickerFind(command)
}

// pickerFind moves the open picker's cursor to command, going down through
// the groups first, then up. It reports whether it got there.
func (e *Editor) pickerFind(command string) (bool, error) {
	dir, stuck := wire.Down, 0
	for range 80 {
		p := e.View()
		if p.Kind == "unknown" {
			// A screen cleared to be drawn anew (another group of commands)
			// shows no view for a moment: not the user's doing yet.
			p = e.waitFor(func(w view.View) bool { return w.Kind != "unknown" }, e.waits().Picker)
		}
		if p.Kind != "picker" || p.Chosen == nil {
			return false, &Interference{"the effect picker closed (" + p.Summary() + "): the user is using the M8; stopped"}
		}
		if p.CursorText != nil && *p.CursorText == command {
			return true, nil
		}
		cr, cc := p.Chosen[0], p.Chosen[1]
		var chord wire.Buttons
		n := 0
		if r, c, ok := findChoice(p.Choices, command); ok {
			switch {
			case r != cr: // rows first: a shorter row would pull the column in
				chord, n = wire.Down, r-cr
				if n < 0 {
					chord, n = wire.Up, -n
				}
			default:
				chord, n = wire.Right, c-cc
				if n < 0 {
					chord, n = wire.Left, -n
				}
			}
		} else { // not in this group: leave it past its last (or first) row
			chord, n = dir, len(p.Choices)-cr
			if dir == wire.Up {
				n = cr + 1
			}
		}
		if err := e.heldPress(chord, n); err != nil {
			return false, err
		}
		q := e.View()
		if q.Chosen != nil && *q.Chosen == *p.Chosen && slices.EqualFunc(q.Choices, p.Choices, slices.Equal) {
			// Nothing moved: a dropped press, or the end of the list.
			if stuck++; stuck < 2 {
				continue
			}
			if dir == wire.Up {
				return false, nil
			}
			dir, stuck = wire.Up, 0
			continue
		}
		stuck = 0
	}
	return false, nil
}

// findChoice is where a command is among the picker's rows.
func findChoice(choices [][]string, command string) (row, col int, ok bool) {
	for r, cs := range choices {
		if c := slices.Index(cs, command); c >= 0 {
			return r, c, true
		}
	}
	return 0, 0, false
}

// heldPress taps a direction n times while EDIT stays down, and waits for
// the screen to show it.
func (e *Editor) heldPress(dir wire.Buttons, n int) error {
	e.Log = append(e.Log, dir.String()+"~ (in the picker)")
	since := e.conn.State().Chars
	if err := e.conn.Hold(e.ctx, dir, n); err != nil {
		return err
	}
	return e.waitRedraw(since)
}
