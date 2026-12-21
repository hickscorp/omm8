package editor

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"omm8/internal/view"
)

// grooveRows is how many steps a groove can have.
const grooveRows = 16

// OpenGroove shows groove number: from a phrase view, the hop to the groove
// view (it shows a groove: the phrase's, or the last one), then steps to
// the number. The groove view opens only from a phrase, so the song needs
// one.
func (e *Editor) OpenGroove(number int) (view.View, error) {
	v, err := e.reachGroove()
	if err != nil {
		return v, err
	}
	return e.stepTo(v, e.prof.Firmware.Nav.Groove.Kind, number)
}

// reachGroove opens the groove view on whichever groove it shows.
func (e *Editor) reachGroove() (view.View, error) {
	hop := e.prof.Firmware.Nav.Groove
	if hop.Kind == "" {
		return e.View(), errorf("omm8 doesn't know how to reach the groove view on this M8")
	}
	v := e.knownView(e.waits().Known)
	if v.Kind != hop.Kind {
		var err error
		if v, err = e.GotoView("phrase"); err != nil {
			// The M8 doesn't go right from an empty song cell or chain
			// row: go through cells that hold something.
			if v, err = e.reachInstruments(); err != nil {
				return v, annotate(err, "; the groove view opens from a phrase view, so the song needs one")
			}
		}
		for range 2 { // presses are sometimes dropped during playback
			if v, err = e.pressUntil(hop.There, func(w view.View) bool { return w.Kind == hop.Kind }, e.waits().Moved); err != nil {
				return v, err
			}
			if v.Kind == hop.Kind {
				break
			}
		}
		if v.Kind != hop.Kind {
			return v, errorf("%s did not open the groove view (%s)", hop.There, v.Summary())
		}
	}
	e.at = nil
	return v, nil
}

// noBigStep is a big step past any byte: adjust steps with edit+left/right
// only.
const noBigStep = 0x100

// SetGroove makes groove number exactly ticks: one value per step (00
// skips a step), the rows after them emptied, which ends the groove there.
// Where edit+up/down moves the swing (the profile's GrooveSwing), ticks
// step one press a tick. A row that can't be set puts the rows the call
// moved back as they were.
func (e *Editor) SetGroove(number int, ticks []int) (view.View, error) {
	if len(ticks) == 0 || len(ticks) > grooveRows {
		return e.View(), errorf("a groove has 1 to %d steps, not %d (a new project's are 06 06)", grooveRows, len(ticks))
	}
	for i, t := range ticks {
		if t < 0 || t > 0xFF {
			return e.View(), errorf("step %d: ticks must be 00-FF", i)
		}
	}
	v, err := e.OpenGroove(number)
	if err != nil {
		return v, err
	}
	big := 0 // the column's own
	if e.prof.Firmware.Edit.GrooveSwing {
		big = noBigStep
	}
	was := make([]*int, grooveRows) // each row as it was; nil when empty
	var moved []int                 // the rows this call pressed on
	for r := range grooveRows {
		var want *int
		if r < len(ticks) {
			want = &ticks[r]
		}
		have := ""
		if r < len(v.Rows) {
			have = strings.TrimSpace(v.Rows[r].Cells["ticks"])
		}
		n, ok := hex(have)
		if want == nil && !ok || want != nil && ok && n == *want {
			continue
		}
		if ok {
			was[r] = &n
		}
		row := r
		if v, err = e.MoveCursor(&row, "ticks"); err != nil {
			return e.grooveBack(number, moved, was, big, err)
		}
		moved = append(moved, r)
		if v, err = e.setHex(want, big); err != nil {
			return e.grooveBack(number, moved, was, big, err)
		}
	}
	if v, err = e.Observe(); err != nil {
		return v, err
	}
	var problems []string
	for r := range min(grooveRows, len(v.Rows)) {
		got := strings.TrimSpace(v.Rows[r].Cells["ticks"])
		want := "--"
		if r < len(ticks) {
			want = fmt.Sprintf("%02X", ticks[r])
		}
		if got != want {
			problems = append(problems, fmt.Sprintf("step %X shows %s, not %s", r, quote(got), want))
		}
	}
	if problems != nil {
		return v, errorf("groove %02X check failed: %s", number, strings.Join(problems, "; "))
	}
	return v, nil
}

// grooveBack sets the rows of groove number that SetGroove pressed on
// before it failed with err back to what they were (was, nil for empty),
// last first, so that a failed write leaves the groove as it found it.
// Only after an edit that could not be done: when the user is using the
// M8, omm8 presses nothing more.
func (e *Editor) grooveBack(number int, rows []int, was []*int, big int, err error) (view.View, error) {
	var ee *Error
	if !errors.As(err, &ee) || len(rows) == 0 || e.ctx.Err() != nil {
		return e.View(), err
	}
	var back, stuck []string
	for _, r := range slices.Backward(rows) {
		before := "--"
		if was[r] != nil {
			before = fmt.Sprintf("%02X", *was[r])
		}
		row := r
		_, berr := e.OpenGroove(number)
		var v view.View
		if berr == nil {
			v, berr = e.MoveCursor(&row, "ticks")
		}
		if n, ok := cursorHex(v); berr == nil && (was[r] == nil && !ok || was[r] != nil && ok && n == *was[r]) {
			continue // as it was
		}
		if berr == nil {
			_, berr = e.setHex(was[r], big)
		}
		if berr != nil {
			stuck = append(stuck, fmt.Sprintf("step %X", r))
			if IsInterference(berr) {
				break
			}
			continue
		}
		back = append(back, fmt.Sprintf("step %X %s", r, before))
	}
	more := ""
	if len(back) > 0 {
		more += "; put back what this call had set: " + strings.Join(back, ", ")
	}
	if len(stuck) > 0 {
		more += "; could not put back " + strings.Join(stuck, ", ")
	}
	return e.View(), annotate(err, more)
}
