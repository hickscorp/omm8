package editor

import (
	"context"
	"slices"
	"strings"
	"time"

	"omm8/internal/view"
	"omm8/internal/wire"
)

// pickCommand sets the effect command under the cursor to target with the
// picker that EDIT+UP opens. edit+left/right only cycles within a
// group of commands (the instrument's own, the sequencer's, the mixer's),
// while the picker lists every group, one open at a time: moving down past
// a group's last row opens the next. Letting go of EDIT writes the command
// under the picker's cursor. When target is not offered, the picker goes
// back to the cell's command before letting go, so nothing changes.
func (e *Editor) pickCommand(target string) (view.View, error) {
	doing := "choosing " + target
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
	before := ""
	if v.CursorText != nil {
		before = strings.TrimSpace(*v.CursorText)
	}
	if before == target {
		return v, nil
	}
	if e.model != nil {
		e.model.Expect(key)
	}
	// A lone EDIT soon after another is a double tap: let the window pass.
	if err := sleep(e.ctx, e.prof.Firmware.Edit.DoubleTap-time.Since(e.lastEditAny)); err != nil {
		return v, err
	}
	e.Log = append(e.Log, "edit~ (the effect picker)")
	if err := e.conn.Hold(e.ctx, wire.Edit, 0); err != nil {
		return v, err
	}
	released := false
	release := func() error {
		released = true
		err := e.conn.Release(context.WithoutCancel(e.ctx))
		e.lastEditAny, e.lastEditTap = time.Now(), time.Now()
		e.Log = append(e.Log, "(EDIT let go)")
		return err
	}
	defer func() {
		if !released {
			_ = release()
		}
	}()
	// UP with EDIT held opens the picker on the cell's command (holding EDIT
	// alone doesn't, and LEFT/RIGHT cycle the command instead).
	if err := e.heldPress(wire.Up, 1); err != nil {
		return v, err
	}
	if p := e.waitFor(func(w view.View) bool { return w.Kind == "picker" }, time.Second); p.Kind != "picker" {
		_ = release()
		return e.View(), errorf("the effect picker did not open on %s (%s)", key.Name(), p.Summary())
	}
	found, err := e.pickerFind(target)
	// An empty cell has no command to go back to: what letting go writes
	// is cleared afterwards.
	wasEmpty := strings.Trim(before, "-") == ""
	if (err != nil || !found) && !wasEmpty {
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
	if rerr := release(); rerr != nil && err == nil {
		err = rerr
	}
	w := e.waitFor(func(w view.View) bool { return w.Kind != "picker" }, time.Second)
	// The view under the picker is redrawn once it closes, and a read in
	// between can catch the cursor or its cell half drawn ('A N' for DEL,
	// during playback): wait for the cell omm8 expects, then for the text
	// to settle, before taking a difference for someone else's doing.
	want := func(w view.View) bool {
		if w.Kind == "picker" || w.Position() != v.Position() {
			return false
		}
		return err != nil || !found || w.CursorText != nil && strings.TrimSpace(*w.CursorText) == target
	}
	if !want(w) {
		if w = e.waitFor(want, 600*time.Millisecond); !want(w) {
			if _, qerr := e.conn.WaitContentQuiet(e.ctx, 40*time.Millisecond, 400*time.Millisecond); qerr == nil {
				w = e.View()
			}
		}
	}
	if w.Position() != v.Position() {
		if err != nil && IsInterference(err) {
			return w, err
		}
		return w, &Interference{"the cursor left " + key.Name() + " while omm8 was " + doing +
			" (now " + w.Summary() + "): the user is using the M8; stopped"}
	}
	after := ""
	if w.CursorText != nil {
		after = strings.TrimSpace(*w.CursorText)
	}
	if wasEmpty && (err != nil || !found) && strings.Trim(after, "-") != "" {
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
	r := e.receiptFor(key, before)
	r.After = after
	r.presses++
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

// pickerBack moves the open picker back to the cell's own command before
// EDIT is let go. It runs even when the call was cancelled, for a few
// seconds at most. A closed picker reports false: nothing to walk back.
func (e *Editor) pickerBack(command string) (bool, error) {
	ctx := e.ctx
	defer func() { e.ctx = ctx }()
	var cancel context.CancelFunc
	e.ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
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
	_, err := e.conn.WaitTextUpdate(e.ctx, since, 150*time.Millisecond, 15*time.Millisecond, 120*time.Millisecond)
	return err
}

// waitFor polls the view until ok or the wait ends, and returns the last.
func (e *Editor) waitFor(ok func(view.View) bool, wait time.Duration) view.View {
	deadline := time.Now().Add(wait)
	v := e.View()
	for !ok(v) && time.Now().Before(deadline) {
		if sleep(e.ctx, 15*time.Millisecond) != nil {
			break
		}
		v = e.View()
	}
	return v
}
